package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// BOOTH 商品资料：读取公开的商品 JSON（标签、购买选项、价格）和商品页（完整商品介绍），
// 顺序低频抓取并永久缓存。默认关闭，由用户在设置里打开。

const (
	boothIntervalDefault = 3 * time.Second
	boothUserAgent       = "VRC-Library/0.3 (fnOS personal library browser)"
	boothMaxDescLen      = 6000
	boothIntroVer        = 1
)

type boothOption struct {
	Name  string `json:"name"`
	Price int    `json:"price"`
}

type boothInfo struct {
	Status      string          `json:"status"` // ok | gone
	Fetched     int64           `json:"fetched"`
	Name        string          `json:"name,omitempty"`
	Tags        []string        `json:"tags,omitempty"`
	Variations  []string        `json:"variations,omitempty"`
	Options     []boothOption   `json:"options,omitempty"`
	Desc        string          `json:"desc,omitempty"`
	Shop        string          `json:"shop,omitempty"`
	ShopURL     string          `json:"shopUrl,omitempty"`
	Price       string          `json:"price,omitempty"`
	Published   string          `json:"published,omitempty"`
	Category    string          `json:"category,omitempty"`
	Adult       bool            `json:"adult,omitempty"`
	IntroVer    int             `json:"introVer,omitempty"`    // 已抓取商品页介绍（正文存于 intros/<id>.txt）
	NoteDone    bool            `json:"noteDone,omitempty"`    // 已写进各素材的下载说明
	Images      []string        `json:"images,omitempty"`      // 商品图（压缩版）地址，补预览图用
	GalleryDone map[string]bool `json:"galleryDone,omitempty"` // 已补过全部商品图的素材（位置 + 类型）
	ImagesVer   int             `json:"imagesVer,omitempty"`
	Version     string          `json:"version,omitempty"`    // 商品名、介绍里最新的版本号
	VerDone     bool            `json:"verDone,omitempty"`    // 已提取过版本号
	VerRule     int             `json:"verRule,omitempty"`    // 提取时用的规则（versionRule），旧了就重新提取
	ChangeNote  string          `json:"changeNote,omitempty"` // 重新查看时发现的变化
	ChangedAt   int64           `json:"changedAt,omitempty"`
	GoneSince   int64           `json:"goneSince,omitempty"` // 发现下架的时间
}

// 经 boothNet：设了代理时先走代理，代理不可用时回退直连（netproxy.go）；超时留够代理失败后再直连的时间。
var boothClient = &http.Client{Timeout: 35 * time.Second, Transport: boothNet}

// boothInterval 两次 BOOTH 请求之间的最短间隔（测试里设为 0）。
var boothInterval = boothIntervalDefault

// boothLimiter 让后台抓取和打开详情时的按需抓取共用同一个节奏。
var boothLimiter = struct {
	sync.Mutex
	next time.Time
}{}

func boothWait() {
	boothLimiter.Lock()
	defer boothLimiter.Unlock()
	if wait := time.Until(boothLimiter.next); wait > 0 {
		time.Sleep(wait)
	}
	boothLimiter.next = time.Now().Add(boothInterval)
}

type boothFetchError struct {
	pause time.Duration
	msg   string
}

func (e *boothFetchError) Error() string { return e.msg }

func boothGet(url string) (*http.Response, error) {
	boothWait()
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", boothUserAgent)
	// 年龄确认 Cookie：与在 BOOTH 页面点「是」相同，R18 商品页才会给出介绍。
	request.AddCookie(&http.Cookie{Name: "adult", Value: "t"})
	response, err := boothClient.Do(request)
	if err != nil {
		return nil, &boothFetchError{pause: 5 * time.Minute, msg: "无法连接 BOOTH：" + err.Error()}
	}
	return response, nil
}

func statusError(code int) error {
	switch {
	case code == http.StatusTooManyRequests || code == http.StatusForbidden:
		return &boothFetchError{pause: 30 * time.Minute, msg: fmt.Sprintf("BOOTH 暂时拒绝请求（%d），30 分钟后继续", code)}
	default:
		return &boothFetchError{pause: 10 * time.Minute, msg: fmt.Sprintf("BOOTH 返回 %d，10 分钟后重试", code)}
	}
}

// fetchBooth 读取商品 JSON 与商品页；商品页读不到介绍时退回 JSON 里的简介。
func fetchBooth(id string) (*boothInfo, string, error) {
	response, err := boothGet("https://booth.pm/ja/items/" + id + ".json")
	if err != nil {
		return nil, "", err
	}
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone {
		response.Body.Close()
		return &boothInfo{Status: "gone", Fetched: time.Now().Unix(), IntroVer: boothIntroVer}, "", nil
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, "", statusError(response.StatusCode)
	}
	var raw struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Price       string `json:"price"`
		PublishedAt string `json:"published_at"`
		IsAdult     bool   `json:"is_adult"`
		Tags        []struct {
			Name string `json:"name"`
		} `json:"tags"`
		Variations []struct {
			Name  string `json:"name"`
			Price int    `json:"price"`
		} `json:"variations"`
		Shop struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"shop"`
		Category struct {
			Name string `json:"name"`
		} `json:"category"`
		Images []struct {
			Original string `json:"original"`
		} `json:"images"`
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&raw)
	response.Body.Close()
	if err != nil {
		return nil, "", &boothFetchError{pause: 10 * time.Minute, msg: "BOOTH 返回内容无法解析"}
	}
	info := &boothInfo{Status: "ok", Fetched: time.Now().Unix(), Name: raw.Name, Shop: raw.Shop.Name, ShopURL: raw.Shop.URL,
		Price: raw.Price, Published: raw.PublishedAt, Adult: raw.IsAdult, Category: raw.Category.Name, IntroVer: boothIntroVer}
	for _, t := range raw.Tags {
		info.Tags = append(info.Tags, t.Name)
	}
	for _, v := range raw.Variations {
		if v.Name != "" {
			info.Variations = append(info.Variations, v.Name)
		}
		info.Options = append(info.Options, boothOption{Name: v.Name, Price: v.Price})
	}
	for _, img := range raw.Images {
		if strings.HasPrefix(img.Original, "https://") && len(info.Images) < 10 {
			info.Images = append(info.Images, img.Original)
		}
	}
	info.ImagesVer = 1
	info.Desc = raw.Description
	if r := []rune(info.Desc); len(r) > boothMaxDescLen {
		info.Desc = string(r[:boothMaxDescLen])
	}

	intro := ""
	if page, err := boothGet("https://booth.pm/ja/items/" + id); err == nil {
		if page.StatusCode == http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(page.Body, 8<<20))
			intro = parseBoothPageIntro(body)
		}
		page.Body.Close()
	}
	if intro == "" {
		intro = clipIntro(raw.Description)
	}
	return info, intro, nil
}

var (
	boothExclusiveAvatar = regexp.MustCompile(`専用|专用|專用|전용|用[)）】〗\]」]`)
	boothAvatarHeading   = regexp.MustCompile(`(?i)^(?:対応(?:アバター|モデル)|対象(?:アバター|モデル)|サポート対象|使用アバター|适配模型|支持模型|適配模型|지원 아바타|대응 아바타|supported (?:avatars?|models?)\b|compatible (?:avatars?|models?)\b|base of (?:the )?avatar\b)`)
	boothOtherHeading    = regexp.MustCompile(`(?i)^(?:利用規約|使用方法|導入方法|導入手順|動作環境|更新履歴|クレジット|スペシャルサンクス|内容物|セット内容|ご利用上の注意|注意事項|credits?\b|terms of use\b|how to\b|installation\b|requirements\b|update history\b|special thanks\b|package contents\b|使用说明|使用条款|素材鸣谢|이용 약관|설치 방법|크레딧)`)
	boothAvatarLink      = regexp.MustCompile(`(?i)https?://(?:[a-z0-9-]+\.)?booth\.pm/(?:[a-z-]+/)?items/(\d{4,9})\b`)
)

// 商品名明确写了专用时，只从标题认 BOOTH 适配。其他商品可用标签、购买选项及说明中的适配段落补充。
func (m *matcher) boothAvatars(info *boothInfo) []string {
	if info == nil || info.Status != "ok" {
		return nil
	}
	found := map[string]bool{}
	m.find(info.Name, found)
	if len(found) > 0 && boothExclusiveAvatar.MatchString(info.Name) && !multiAvatar.MatchString(info.Name) {
		return sortedKeys(found)
	}
	for _, tag := range info.Tags {
		m.find(tag, found)
	}
	for _, option := range info.Variations {
		m.find(option, found)
	}
	supported := false
	for _, line := range strings.Split(info.Desc, "\n") {
		text := strings.TrimLeftFunc(line, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		if boothAvatarHeading.MatchString(text) {
			supported = true
		} else if boothOtherHeading.MatchString(text) || strings.HasPrefix(strings.TrimSpace(line), "## ") {
			supported = false
		}
		if !supported {
			continue
		}
		m.find(line, found)
		for _, link := range boothAvatarLink.FindAllStringSubmatch(line, -1) {
			if name := boothAvatarNames[link[1]]; name != "" {
				m.find(name, found)
			}
		}
	}
	return sortedKeys(found)
}

func (lib *library) introPath(id string) string {
	return filepath.Join(lib.dataDir, "intros", id+".txt")
}

func (lib *library) readBoothIntro(id string) string {
	data, err := os.ReadFile(lib.introPath(id))
	if err != nil {
		return ""
	}
	return string(data)
}

// storeBooth 写入缓存与介绍文件。
func (lib *library) storeBooth(id string, info *boothInfo, intro string) {
	previousIntro := ""
	if intro != "" {
		previousIntro = lib.readBoothIntro(id)
		if err := os.MkdirAll(filepath.Dir(lib.introPath(id)), 0o700); err == nil {
			_ = os.WriteFile(lib.introPath(id), []byte(intro), 0o600)
		}
	}
	lib.mu.Lock()
	old := lib.boothCache[id]
	if info.Status == "gone" && old != nil && (old.Status == "ok" || old.Status == "gone") {
		// 下架了：保留之前抓到的名称、标签、介绍等，只标记状态
		kept := *old
		kept.Status, kept.Fetched = "gone", time.Now().Unix()
		if kept.GoneSince == 0 {
			kept.GoneSince = kept.Fetched
		}
		info = &kept
	} else if info.Status == "ok" {
		info.Version, info.VerDone, info.VerRule = maxVersion(info.Name, info.Desc, intro), true, versionRule
		noteChanges(old, info)
		if old != nil && old.Status == "gone" {
			info.ChangeNote, info.ChangedAt = "商品页已恢复", time.Now().Unix()
		} else if old != nil && previousIntro != "" && intro != previousIntro && (old.ChangedAt == info.ChangedAt || !strings.Contains(info.ChangeNote, "介绍变化")) {
			if info.ChangedAt == old.ChangedAt {
				info.ChangeNote = "介绍变化"
			} else {
				info.ChangeNote += "；介绍变化"
			}
			info.ChangedAt = max(time.Now().Unix(), old.ChangedAt+1)
		}
		// 补图、写说明的记录沿用
		if old != nil {
			info.NoteDone, info.GalleryDone = old.NoteDone, old.GalleryDone
			if len(info.Images) == 0 {
				info.Images, info.ImagesVer = old.Images, old.ImagesVer
			}
		}
	}
	lib.boothCache[id] = info
	lib.catalogRevision.Add(1)
	lib.boothError = ""
	lib.boothSinceSave++
	lib.mu.Unlock()
}

func boothDone(info *boothInfo) bool {
	return info != nil && (info.Status == "gone" || info.IntroVer >= boothIntroVer)
}

// boothLoop 在开关打开时逐个抓取尚未缓存的商品，抓到一批就重新匹配。
func (lib *library) boothLoop() {
	for {
		// 扫描（含等待导入完成）期间暂停，扫完会被唤醒。
		if lib.scanBusy() {
			lib.waitBooth(10 * time.Second)
			continue
		}
		// 先把已抓到、但还没写进下载说明的资料写回去（不访问网络）。
		if id := lib.nextNoteBackfill(); id != "" {
			if !lib.writeNotesFor(id) && lib.nextNoteBackfill() == id {
				lib.waitBooth(30 * time.Second)
			}
			continue
		}
		lib.mu.RLock()
		enabled := lib.settings.BoothEnabled
		pausedUntil := lib.boothPausedUntil
		lib.mu.RUnlock()
		if !enabled || time.Now().Before(pausedUntil) {
			lib.waitBooth(30 * time.Second)
			continue
		}
		// 没有预览图的素材先补图（已抓过商品资料的）。
		if item := lib.nextCoverItem(); item != nil {
			lib.setBoothRunning(true)
			_ = lib.fillCover(item)
			continue
		}
		// 打开了「下载 BOOTH 全部商品图」时，再补其余商品图。
		if lib.galleryEnabled() {
			if item := lib.nextGalleryItem(); item != nil {
				lib.setBoothRunning(true)
				_ = lib.fillGallery(item)
				continue
			}
		}
		id := lib.nextBoothID()
		if id == "" {
			// 没有新商品要抓时，慢慢重新查看超过 30 天的商品：发现更新与下架
			if id = lib.nextRecheckID(); id != "" {
				lib.setBoothRunning(false)
				lib.waitBooth(recheckSpace)
				if err := lib.fetchAndStore(id); err == nil {
					lib.flushProductBooth(false)
					lib.buildUpdates()
				}
				continue
			}
			lib.setBoothRunning(false)
			lib.flushProductBooth(true)
			lib.waitBooth(2 * time.Minute)
			continue
		}
		lib.setBoothRunning(true)
		if err := lib.fetchAndStore(id); err != nil {
			continue
		}
		lib.writeNotesFor(id)
		lib.mu.Lock()
		flush := lib.boothSinceSave >= 20
		if flush {
			lib.boothSinceSave = 0
		}
		lib.mu.Unlock()
		if flush {
			lib.saveBooth()
			lib.rematch()
		}
	}
}

func (lib *library) fetchAndStore(id string) error {
	info, intro, err := fetchBooth(id)
	if err != nil {
		pause := time.Minute
		if fe, ok := err.(*boothFetchError); ok {
			pause = fe.pause
		}
		lib.mu.Lock()
		lib.boothPausedUntil = time.Now().Add(pause)
		lib.boothError = err.Error()
		lib.mu.Unlock()
		lib.support.record(supportIssue("BOOTH 抓取", err.Error()))
		log.Printf("BOOTH 抓取 %s 失败：%v", id, err)
		return err
	}
	lib.storeBooth(id, info, intro)
	return nil
}

// ensureBoothIntro：打开详情时，有商品号却还没有介绍的素材立即抓取一次（仍受同一节奏限制）。
func (lib *library) ensureBoothIntro(id string) {
	lib.mu.RLock()
	enabled := lib.settings.BoothEnabled
	paused := time.Now().Before(lib.boothPausedUntil)
	done := boothDone(lib.boothCache[id])
	lib.mu.RUnlock()
	if !enabled || paused || done {
		return
	}
	if lib.fetchAndStore(id) == nil {
		go func() {
			lib.writeNotesFor(id)
			lib.saveBooth()
			lib.rematch()
		}()
	}
}

func (lib *library) waitBooth(d time.Duration) {
	select {
	case <-lib.boothWake:
	case <-time.After(d):
	}
}

func (lib *library) setBoothRunning(running bool) {
	lib.mu.Lock()
	wasRunning := lib.boothRunning
	lib.boothRunning = running
	pending := lib.boothSinceSave
	if wasRunning && !running {
		lib.boothSinceSave = 0
	}
	lib.mu.Unlock()
	if wasRunning && !running && pending > 0 {
		lib.saveBooth()
		lib.rematch()
	}
}

// nextBoothID：先抓从未抓过的（多模型分类优先），再给旧缓存补商品介绍。
func (lib *library) nextBoothID() string {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		return ""
	}
	var later, refresh string
	for _, item := range lib.order {
		if item.Booth == "" {
			continue
		}
		cached := lib.boothCache[item.Booth]
		if cached == nil {
			if lib.singleAvatarOf(item) == "" {
				return item.Booth
			}
			if later == "" {
				later = item.Booth
			}
		} else if !boothDone(cached) && refresh == "" {
			refresh = item.Booth
		}
	}
	if later != "" {
		return later
	}
	return refresh
}

func (lib *library) boothProgress() (done, total int) {
	seen := map[string]bool{}
	for _, item := range lib.index.Items {
		if item.Booth == "" || seen[item.Booth] {
			continue
		}
		seen[item.Booth] = true
		total++
		if boothDone(lib.boothCache[item.Booth]) {
			done++
		}
	}
	return done, total
}

// saveBooth：在读锁内序列化（记录里的 GalleryDone 等会被别的协程修改），再在锁外写盘。
func (lib *library) saveBooth() {
	lib.mu.RLock()
	data, err := json.Marshal(lib.boothCache)
	lib.mu.RUnlock()
	if err == nil {
		err = writeBytesAtomic(lib.dataPath("booth.json"), data)
	}
	if err != nil {
		log.Printf("BOOTH 缓存保存失败：%v", err)
	}
}
