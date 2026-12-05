package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

// 「下载 BOOTH 全部商品图」：把商品页上的全部商品图（不含视频）存进素材自己的文件夹。
//   - 素材文件夹 / 解压文件夹 / 图片包：Booth-商品号-01.jpg、-02 …（与插件命名一致，已有的序号跳过）；
//   - 同名配对（含只有一个包的素材文件夹）：第一张就是已有的同名图，其余为「包名 [BOOTH-02].jpg」…，
//     扫描时 pairStem 会去掉这个标记，归到同一个素材里。
// 下载的是 BOOTH 的压缩版（_base_resized，通常几百 KB）；超过 2 MB 的在 NAS 上转成宽 1600 像素的 JPEG。

const (
	maxGalleryImages = 20
	galleryReencode  = 2 << 20
	galleryMaxWidth  = 1600
	imageInterval    = time.Second // 图片服务器是 CDN，每秒最多 1 张
)

var boothGallerySuffix = regexp.MustCompile(`\s\[BOOTH-\d+\]$`)

// imageInterval 可在测试里改小
var imageGap = imageInterval

var imageLimiter = struct {
	sync.Mutex
	next time.Time
}{}

func imageWait() {
	imageLimiter.Lock()
	defer imageLimiter.Unlock()
	if wait := time.Until(imageLimiter.next); wait > 0 {
		time.Sleep(wait)
	}
	imageLimiter.next = time.Now().Add(imageGap)
}

// galleryStem：第 i 张（从 0 开始）商品图保存用的文件名主体。
func galleryStem(item *Item, id string, i int) string {
	if item.Kind == "pair" || item.Kind == "image" || item.Kind == "folder" && len(item.Files) == 1 {
		stem := item.Title
		if len(item.Files) > 0 {
			stem = pairStem(item.Files[0].Name, strings.ToLower(filepath.Ext(item.Files[0].Name)))
		}
		if i == 0 {
			return stem
		}
		return fmt.Sprintf("%s [BOOTH-%02d]", stem, i+1)
	}
	return fmt.Sprintf("Booth-%s-%02d", id, i+1)
}

// galleryKey：记录哪些素材已经补过全部商品图（按位置，移动后会重新检查，已有的文件直接跳过）。
func galleryKey(item *Item) string { return treePath(item.Root, item.Base) + "\x00" + item.Kind }

func (lib *library) galleryEnabled() bool {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	return lib.settings.BoothEnabled && lib.settings.BoothGallery
}

// galleryNeededLocked：BOOTH 资料里的图比本地多、还没补过；旧版抓的资料里没有图片列表（ImagesVer < 1）的也算，
// 补的时候先读一次图片列表。调用方持有读锁。
func (lib *library) galleryNeededLocked(item *Item) bool {
	info := lib.boothCache[item.Booth]
	return !lib.autoPreviewPausedLocked(item) && info != nil && info.Status == "ok" && !info.GalleryDone[galleryKey(item)] &&
		(info.ImagesVer < 1 || len(info.Images) > len(item.Images))
}

// nextGalleryItem：需要补商品图的素材（见 galleryNeededLocked）。
func (lib *library) nextGalleryItem() *Item {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	now := time.Now()
	if lib.index == nil || now.Before(lib.imagePausedUntil) {
		return nil
	}
	for _, item := range lib.order {
		if item.Booth == "" || len(item.Parts) > 0 || lib.galleryTried[galleryKey(item)] ||
			lib.renameHeldLocked(item.ID) || lib.boothWriteDelayedLocked(boothWriteGallery, item, now) {
			continue
		}
		if lib.galleryNeededLocked(item) {
			return item
		}
	}
	return nil
}

func (lib *library) galleryPendingCount() int {
	if lib.index == nil {
		return 0
	}
	n := 0
	for _, item := range lib.index.Items {
		if item.Booth == "" || len(item.Parts) > 0 {
			continue
		}
		if lib.galleryNeededLocked(item) {
			n++
		}
	}
	return n
}

// fillGallery 给一个素材补全部商品图。
func (lib *library) fillGallery(item *Item) error {
	key := galleryKey(item)
	lib.mu.Lock()
	if lib.galleryTried[key] || item.Root >= len(lib.rootPaths()) || lib.renameHeldLocked(item.ID) || lib.autoPreviewPausedLocked(item) ||
		lib.boothWriteDelayedLocked(boothWriteGallery, item, time.Now()) {
		lib.mu.Unlock()
		return nil
	}
	lib.galleryTried[key] = true
	info := lib.boothCache[item.Booth]
	base := displayPath(lib.rootPaths()[item.Root], item.Base)
	hadImages := len(item.Images) > 0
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
			delete(lib.galleryTried, key)
			lib.mu.Unlock()
			return err
		}
		lib.mu.Lock()
		if gone {
			info.Status = "gone"
		}
		info.Images, info.ImagesVer = fetched, 1
		lib.mu.Unlock()
		urls = fetched
	}
	if len(urls) > maxGalleryImages {
		urls = urls[:maxGalleryImages]
	}
	var saved []string
	var failure error
	beginOwnWrite()
	defer endOwnWrite()
	for i, url := range urls {
		if i == 0 && hadImages {
			continue // 第一张是商品主图，素材里已经有了
		}
		stem := previewStem(item, galleryStem(item, item.Booth, i))
		if existingImage(base, stem) != "" {
			continue
		}
		name, err := downloadGalleryImage(url, base, stem)
		if err != nil {
			failure = err
			break
		}
		if name != "" {
			saved = append(saved, name)
			lib.touchWatch(item.Root, item.Base)
		}
	}
	lib.touchWatch(item.Root, item.Base)
	lib.mu.Lock()
	for _, it := range lib.currentItems(item) {
		for _, name := range saved {
			if !containsString(it.Images, name) {
				it.Images = append(it.Images, name)
			}
		}
		if it.Cover == "" && len(it.Images) > 0 {
			it.Cover = it.Images[0]
		}
	}
	if failure == nil {
		lib.clearBoothWriteIssueLocked(boothWriteKey(boothWriteGallery, item))
		if item.Cover != "" {
			lib.clearBoothWriteIssueLocked(boothWriteKey(boothWriteCover, item))
		}
		if info.GalleryDone == nil {
			info.GalleryDone = map[string]bool{}
		}
		info.GalleryDone[key] = true
		lib.boothSinceSave++
	} else if isBoothFileError(failure) {
		lib.recordBoothWriteIssueLocked(boothWriteGallery, item, "", failure)
		delete(lib.galleryTried, key)
	}
	lib.galleryAdded += len(saved)
	if len(saved) > 0 {
		lib.catalogRevision.Add(1)
	}
	lib.mu.Unlock()
	if len(saved) > 0 {
		log.Printf("已从 BOOTH 补 %d 张商品图：%s", len(saved), item.Base)
	}
	if failure != nil {
		lib.pauseImages(failure)
	}
	return failure
}

// downloadGalleryImage 下载一张商品图；非图片（如视频封面以外的内容）跳过；超过 2 MB 转成宽 1600 像素的 JPEG。
func downloadGalleryImage(url, base, stem string) (string, error) {
	imageWait()
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", boothUserAgent)
	request.Header.Set("Referer", "https://booth.pm/")
	response, err := boothClient.Do(request)
	if err != nil {
		time.Sleep(2 * time.Second)
		response, err = boothClient.Do(request.Clone(request.Context()))
	}
	if err != nil {
		return "", &boothFetchError{pause: 5 * time.Minute, msg: "无法连接 BOOTH 图片服务器：" + err.Error()}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return "", imageRefused()
	}
	ext := coverExts[strings.Split(response.Header.Get("Content-Type"), ";")[0]]
	if response.StatusCode != http.StatusOK || ext == "" {
		return "", nil // 不是图片（或已失效），跳过这一张
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxCoverBytes+1))
	if err != nil {
		return "", &boothFetchError{pause: 5 * time.Minute, msg: "下载 BOOTH 商品图中断：" + err.Error()}
	}
	if len(data) > maxCoverBytes {
		return "", nil
	}
	if len(data) > galleryReencode {
		if small, ok := shrinkImage(data); ok {
			data, ext = small, ".jpg"
		}
	}
	name := stem + ext
	target := filepath.Join(base, name)
	if _, err := os.Stat(target); err == nil {
		return "", nil
	}
	temporary, err := os.CreateTemp(base, ".vrclib-cover-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := temporary.Name()
	defer os.Remove(tmpName)
	if _, err = temporary.Write(data); err == nil {
		err = temporary.Close()
	} else {
		temporary.Close()
	}
	if err != nil {
		return "", err
	}
	_ = os.Chmod(tmpName, 0o664)
	if err = os.Rename(tmpName, target); err != nil {
		return "", err
	}
	return name, nil
}

// shrinkImage：缩到最宽 1600 像素、JPEG 质量 85。解码失败时保留原图。
func shrinkImage(data []byte) ([]byte, bool) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > galleryMaxWidth {
		h = h * galleryMaxWidth / w
		w = galleryMaxWidth
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, false
	}
	return out.Bytes(), true
}
