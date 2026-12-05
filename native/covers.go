package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// 没有预览图、但有 Booth 商品号的素材，从 BOOTH 下载商品图存进素材自己的文件夹（跟着素材走），
// 命名与 RipperStore 插件一致：
//   - 只有一个压缩包：一张，与压缩包同名（X.zip → X.jpg），扫描时自动配对；
//   - 多个压缩包：最多三张，Booth-商品号-01.jpg、-02、-03。
// 下载的是 BOOTH 的压缩版（_base_resized，几百 KB）。需要授权目录为「读写」。

const (
	maxCoverImages = 3
	maxCoverBytes  = 20 << 20
)

var coverExts = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"}

func boothGetImage(url string) (*http.Response, error) {
	boothWait()
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", boothUserAgent)
	request.Header.Set("Referer", "https://booth.pm/")
	response, err := boothClient.Do(request)
	if err != nil {
		// 图片服务器偶尔中途断开连接（EOF），隔 2 秒重试一次再算失败。
		time.Sleep(2 * time.Second)
		response, err = boothClient.Do(request.Clone(request.Context()))
	}
	if err != nil {
		return nil, &boothFetchError{pause: 5 * time.Minute, msg: "无法连接 BOOTH 图片服务器：" + err.Error()}
	}
	return response, nil
}

// fetchBoothImages 只读商品 JSON 的图片地址，用于旧缓存（0.4.1 以前抓的没有记录图片）。
func fetchBoothImages(id string) ([]string, bool, error) {
	response, err := boothGet("https://booth.pm/ja/items/" + id + ".json")
	if err != nil {
		return nil, false, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone {
		return nil, true, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, false, statusError(response.StatusCode)
	}
	var raw struct {
		Images []struct {
			Original string `json:"original"`
		} `json:"images"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&raw); err != nil {
		return nil, false, &boothFetchError{pause: 10 * time.Minute, msg: "BOOTH 返回内容无法解析"}
	}
	var urls []string
	for _, img := range raw.Images {
		if strings.HasPrefix(img.Original, "https://") && len(urls) < 10 {
			urls = append(urls, img.Original)
		}
	}
	return urls, false, nil
}

// coverNames 按插件规则给要保存的图命名（不含扩展名）。
func coverNames(item *Item, id string, count int) []string {
	// 散放在分类里的同名配对只能存一张同名图，否则重新扫描时多出来的图会变成「仅图片」。
	if item.Kind == "pair" || item.Kind == "folder" && len(item.Files) == 1 {
		return []string{pairStem(item.Files[0].Name, strings.ToLower(filepath.Ext(item.Files[0].Name)))}
	}
	if count > maxCoverImages {
		count = maxCoverImages
	}
	names := make([]string, count)
	for i := range names {
		names[i] = "Booth-" + id + "-0" + string(rune('1'+i))
	}
	return names
}

// downloadCovers 下载并保存商品图，返回保存的文件名。已存在同名文件时跳过那一张，不覆盖。
func downloadCovers(base string, item *Item, id string, urls []string) ([]string, error) {
	names := coverNames(item, id, len(urls))
	var saved []string
	for i, stem := range names {
		stem = previewStem(item, stem)
		if i >= len(urls) {
			break
		}
		// 之前已经补过（文件在、只是索引还没更新）：直接用，不重复下载。
		if existing := existingImage(base, stem); existing != "" {
			saved = append(saved, existing)
			continue
		}
		response, err := boothGetImage(urls[i])
		if err != nil {
			return saved, err
		}
		ext := coverExts[strings.Split(response.Header.Get("Content-Type"), ";")[0]]
		if response.StatusCode != http.StatusOK || ext == "" {
			response.Body.Close()
			if response.StatusCode == http.StatusTooManyRequests {
				return saved, imageRefused()
			}
			continue // 403 / 404 等：这张图已失效，跳过
		}
		name := stem + ext
		target := filepath.Join(base, name)
		if _, err := os.Stat(target); err == nil {
			response.Body.Close()
			continue
		}
		temporary, err := os.CreateTemp(base, ".vrclib-cover-*.tmp")
		if err != nil {
			response.Body.Close()
			return saved, err
		}
		tmpName := temporary.Name()
		written, err := io.Copy(temporary, io.LimitReader(response.Body, maxCoverBytes+1))
		response.Body.Close()
		if closeErr := temporary.Close(); err == nil {
			err = closeErr
		}
		if err == nil && written > maxCoverBytes {
			err = errors.New("图片过大")
		}
		if err == nil {
			_ = os.Chmod(tmpName, 0o664)
			err = os.Rename(tmpName, target)
		}
		os.Remove(tmpName)
		if err != nil {
			return saved, err
		}
		saved = append(saved, name)
	}
	return saved, nil
}

func existingImage(base, stem string) string {
	for _, ext := range []string{".jpg", ".png", ".webp", ".gif"} {
		if info, err := os.Stat(filepath.Join(base, stem+ext)); err == nil && info.Mode().IsRegular() {
			return stem + ext
		}
	}
	return ""
}

// nextCoverItem：没有封面、有商品号、还没试过补图的素材（多模型分类优先由调用顺序决定）。
func (lib *library) nextCoverItem() *Item {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	now := time.Now()
	if lib.index == nil || now.Before(lib.imagePausedUntil) || lib.settings.NoCoverFill {
		return nil
	}
	for _, item := range lib.order {
		if item.Booth == "" || !lib.needsCoverWriteLocked(item) || item.Kind == "image" || lib.coverTried[item.ID] ||
			lib.renameHeldLocked(item.ID) || lib.boothWriteDelayedLocked(boothWriteCover, item, now) {
			continue
		}
		if info := lib.boothCache[item.Booth]; info != nil && info.Status == "ok" {
			return item
		}
	}
	return nil
}

// fillCover 给一个素材补图；旧缓存没有图片地址时先读一次商品 JSON。
func (lib *library) fillCover(item *Item) error {
	lib.mu.Lock()
	if lib.coverTried[item.ID] || !lib.needsCoverWriteLocked(item) || item.Root >= len(lib.rootPaths()) ||
		lib.renameHeldLocked(item.ID) || lib.boothWriteDelayedLocked(boothWriteCover, item, time.Now()) {
		lib.mu.Unlock()
		return nil
	}
	lib.coverTried[item.ID] = true
	info := lib.boothCache[item.Booth]
	base := displayPath(lib.rootPaths()[item.Root], item.Base)
	lib.mu.Unlock()
	if info == nil || info.Status != "ok" {
		return nil
	}
	urls := info.Images
	if info.ImagesVer < 1 {
		fetched, gone, err := fetchBoothImages(item.Booth)
		if err != nil {
			lib.pauseBooth(err)
			lib.mu.Lock()
			delete(lib.coverTried, item.ID)
			lib.mu.Unlock()
			return err
		}
		lib.mu.Lock()
		if gone {
			info.Status = "gone"
		}
		info.Images, info.ImagesVer = fetched, 1
		lib.boothSinceSave++
		lib.mu.Unlock()
		urls = fetched
	}
	if len(urls) == 0 {
		return nil
	}
	beginOwnWrite()
	saved, err := downloadCovers(base, item, item.Booth, urls)
	lib.touchWatch(item.Root, item.Base)
	endOwnWrite()
	lib.mu.Lock()
	if len(saved) > 0 {
		lib.catalogRevision.Add(1)
		if item.Cover == "" {
			lib.coversAdded++
		}
		// 下载期间可能刚换上新扫描的索引：按 ID 同时更新当前索引里的那一条。
		for _, it := range lib.currentItems(item) {
			for _, name := range saved {
				if !containsString(it.Images, name) {
					it.Images = append(it.Images, name)
				}
			}
			if it.Cover == "" {
				it.Cover = saved[0]
			}
		}
	}
	if err == nil {
		lib.clearBoothWriteIssueLocked(boothWriteKey(boothWriteCover, item))
	} else if isBoothFileError(err) {
		lib.recordBoothWriteIssueLocked(boothWriteCover, item, "", err)
		delete(lib.coverTried, item.ID)
	}
	lib.mu.Unlock()
	if len(saved) > 0 {
		log.Printf("已从 BOOTH 补图：%s ← %s", path.Join(item.Base, saved[0]), item.Booth)
	}
	if err != nil {
		lib.pauseImages(err)
	}
	return err
}

// imageRefused：图片服务器说请求太多（429）——只暂停下图 10 分钟。
func imageRefused() error {
	return &boothFetchError{pause: 10 * time.Minute, msg: "BOOTH 图片服务器暂时拒绝请求（429），10 分钟后继续下图"}
}

// pauseImages：图片服务器出问题时只暂停补图和下商品图（单张图失效不会走到这里），搜索和补资料照常。
func (lib *library) pauseImages(err error) {
	var fe *boothFetchError
	if !errors.As(err, &fe) {
		return
	}
	lib.mu.Lock()
	lib.imagePausedUntil = time.Now().Add(fe.pause)
	lib.mu.Unlock()
	log.Printf("暂停下载 BOOTH 图片 %v：%s", fe.pause, fe.msg)
}

// currentItems：调用方持有写锁。返回这个素材对象本身，以及当前索引里同 ID 的对象（如果不同）。
func (lib *library) currentItems(item *Item) []*Item {
	out := []*Item{item}
	if cur := lib.item(item.ID); cur != nil && cur != item {
		out = append(out, cur)
	}
	return out
}

func (lib *library) pauseBooth(err error) {
	var fe *boothFetchError
	if !errors.As(err, &fe) {
		return
	}
	lib.mu.Lock()
	lib.boothPausedUntil = time.Now().Add(fe.pause)
	lib.boothError = fe.msg
	lib.mu.Unlock()
}

// ensureCover：打开没有封面的素材详情时立即补图（仍受同一节奏限制）。
func (lib *library) ensureCover(item *Item) {
	lib.mu.RLock()
	enabled := lib.settings.BoothEnabled && !lib.settings.NoCoverFill
	now := time.Now()
	paused := now.Before(lib.boothPausedUntil) || now.Before(lib.imagePausedUntil) ||
		lib.boothWriteDelayedLocked(boothWriteCover, item, now)
	need := item.Booth != "" && item.Cover == "" && item.Kind != "image" && !lib.coverTried[item.ID] && !lib.autoPreviewPausedLocked(item)
	lib.mu.RUnlock()
	if enabled && !paused && need {
		_ = lib.fillCover(item)
	}
}

func (lib *library) coverPendingCount() int {
	if lib.index == nil {
		return 0
	}
	n := 0
	for _, item := range lib.index.Items {
		if item.Booth != "" && lib.needsCoverWriteLocked(item) && item.Kind != "image" && !lib.coverTried[item.ID] {
			if info := lib.boothCache[item.Booth]; info == nil || info.Status == "ok" {
				n++
			}
		}
	}
	return n
}
