package main

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// 搭配图里贴 BOOTH 链接 / 商品号：库里有绑着这个商品的素材就用库里的；没有就读 BOOTH 商品资料（名称、店铺、第一张商品图）。
// 商品图经 /api/board-image 转一道：同源图片画进画布后还能导出，直接用 booth.pximg.net 的图浏览器会拦下导出。
// 只转发商品资料里给出的 booth.pximg.net 地址，不接受前端给的网址。

type boardBoothRef struct {
	Name, Shop, ShopURL, Image string
	at                time.Time
}

var boardBoothCache = struct {
	sync.Mutex
	m map[string]*boardBoothRef
}{m: map[string]*boardBoothRef{}}

const boardBoothTTL = time.Hour

// boardBoothInfo：先看已经抓过的商品资料，再看最近读过的，都没有才访问 BOOTH。商品不存在时返回 nil。
func (lib *library) boardBoothInfo(id string) (*boardBoothRef, error) {
	lib.mu.RLock()
	info := lib.boothCache[id]
	var ref *boardBoothRef
	if info != nil && info.Status == "ok" && info.Name != "" && len(info.Images) > 0 {
		ref = &boardBoothRef{Name: info.Name, Shop: info.Shop, ShopURL: info.ShopURL, Image: info.Images[0]}
	}
	lib.mu.RUnlock()
	if ref != nil {
		return ref, nil
	}
	boardBoothCache.Lock()
	cached := boardBoothCache.m[id]
	boardBoothCache.Unlock()
	if cached != nil && time.Since(cached.at) < boardBoothTTL {
		return cached, nil
	}
	card, err := boothCardByID(id, searchMaxImages)
	if err != nil || card == nil {
		return nil, err
	}
	ref = &boardBoothRef{Name: card.Name, Shop: card.Shop, ShopURL: card.shopURL, at: time.Now()}
	if len(card.images) > 0 {
		ref.Image = card.images[0]
	}
	boardBoothCache.Lock()
	if len(boardBoothCache.m) > 500 {
		boardBoothCache.m = map[string]*boardBoothRef{}
	}
	boardBoothCache.m[id] = ref
	boardBoothCache.Unlock()
	return ref, nil
}

// handleBoardBooth：GET /api/board-booth?ref=链接或商品号
func (lib *library) handleBoardBooth(w http.ResponseWriter, r *http.Request) {
	id := parseBoothRef(strings.TrimSpace(r.URL.Query().Get("ref")))
	if id == "" {
		writeJSON(w, 400, map[string]string{"error": "不是 BOOTH 商品链接或商品号"})
		return
	}
	lib.mu.RLock()
	vis := lib.visibilityFor(r)
	if !vis.streamBoothVisible(lib, id, "") {
		lib.mu.RUnlock()
		writeJSON(w, 404, map[string]string{"error": "这个商品当前不可见"})
		return
	}
	var items []map[string]any
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if item.Booth != id || vis != nil && !vis.allows(lib, item) {
				continue
			}
			items = append(items, map[string]any{"id": item.ID, "title": item.Title, "display": cleanTitle(item.Title), "cover": item.Cover, "booth": item.Booth})
		}
	}
	lib.mu.RUnlock()
	out := map[string]any{"booth": id, "items": items}
	ref, err := lib.boardBoothInfo(id)
	if ref != nil && vis != nil && vis.streamer && streamAdultText(ref.Name) {
		writeJSON(w, 404, map[string]string{"error": "这个商品当前不可见"})
		return
	}
	switch {
	case err != nil && len(items) == 0:
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	case ref == nil && err == nil && len(items) == 0:
		writeJSON(w, 404, map[string]string{"error": "BOOTH 上没有这个商品（可能已下架）"})
		return
	case ref != nil:
		out["name"], out["shop"] = ref.Name, ref.Shop
		out["shopUrl"] = ref.ShopURL
		if ref.Image != "" {
			out["image"] = "api/board-image?booth=" + id
		}
	}
	writeJSON(w, 200, out)
}

// handleBoardImage：GET /api/board-image?booth=商品号，转发这个商品的第一张商品图。
func (lib *library) handleBoardImage(w http.ResponseWriter, r *http.Request) {
	id := parseBoothRef(r.URL.Query().Get("booth"))
	if id == "" {
		http.Error(w, "商品号不对", 400)
		return
	}
	vis := lib.visibilityFor(r)
	lib.mu.RLock()
	visible := vis.streamBoothVisible(lib, id, "")
	lib.mu.RUnlock()
	if !visible {
		http.Error(w, "没有商品图", 404)
		return
	}
	ref, err := lib.boardBoothInfo(id)
	if err != nil || ref == nil || !strings.HasPrefix(ref.Image, "https://booth.pximg.net/") || vis != nil && vis.streamer && streamAdultText(ref.Name) {
		http.Error(w, "没有商品图", 404)
		return
	}
	request, err := http.NewRequest(http.MethodGet, ref.Image, nil)
	if err != nil {
		http.Error(w, "没有商品图", 404)
		return
	}
	request.Header.Set("User-Agent", boothUserAgent)
	request.Header.Set("Referer", "https://booth.pm/")
	response, err := boothClient.Do(request)
	if err != nil {
		http.Error(w, "读不到商品图", 502)
		return
	}
	defer response.Body.Close()
	kind := response.Header.Get("Content-Type")
	if response.StatusCode != http.StatusOK || !strings.HasPrefix(kind, "image/") {
		http.Error(w, "读不到商品图", 502)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	io.Copy(w, io.LimitReader(response.Body, 12<<20))
}
