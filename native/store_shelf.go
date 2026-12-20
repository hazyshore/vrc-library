package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"
)

// 每个素材库账号一份。原站同步与手动记录分开，重新同步不会抹掉用户自己加的商品。
type storeEntry struct {
	GameID     int64 `json:"-"`
	KeyID      int64 `json:"-"`
	Platform   string
	PayhipWish bool
	PayhipShop string
	URL        string
	Name       string
	Thumb      string
	Shop       string
	Price      string
	Wish       bool
	Manual     bool
	Synced     bool
	Revision   string
	Updated    int64
}
type storeShelf map[string]storeEntry

var shelfMu sync.Mutex

func (lib *library) shelfPath(user string) string {
	return lib.dataPath(fmt.Sprintf("store-shelf-%x.json", sha256.Sum256([]byte(user))))
}

func (lib *library) readShelf(user string) (storeShelf, error) {
	entries := storeShelf{}
	data, err := os.ReadFile(lib.shelfPath(user))
	if os.IsNotExist(err) {
		return entries, nil
	}
	if err != nil || json.Unmarshal(data, &entries) != nil || entries == nil {
		return nil, errors.New("读取个人商店记录失败")
	}
	return entries, nil
}

func storeRevision(c catalogCard) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Name+"\x00"+c.Price+"\x00"+c.Desc)))
}

func (entries storeShelf) list(platform, feed string, page int) catalogResult {
	var rows []storeEntry
	for _, e := range entries {
		if e.Platform == platform && ((feed == "wish" && (e.Wish || e.PayhipWish)) || (feed == "owned" && (e.Manual || e.Synced))) {
			rows = append(rows, e)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Updated == rows[j].Updated {
			return rows[i].URL < rows[j].URL
		}
		return rows[i].Updated > rows[j].Updated
	})
	count := len(rows)
	start := min((page-1)*48, count)
	end := min(start+48, count)
	out := catalogResult{Status: "ok", URL: storeBrowseURL(platform, "", 1), Page: page, More: end < count, Total: &count, Cards: []catalogCard{}}
	for _, e := range rows[start:end] {
		out.Cards = append(out.Cards, catalogCard{ID: e.URL, URL: e.URL, Name: e.Name, Shop: e.Shop, Price: e.Price, Thumb: e.Thumb})
	}
	return out
}

func (entries storeShelf) decorate(c *catalogCard, detail bool) {
	e, ok := entries[c.URL]
	if !ok {
		return
	}
	c.NeedsBaseline = e.Revision == ""
	c.Wished = e.Wish
	c.RemoteWish = e.PayhipWish
	c.PayhipShop = e.PayhipShop
	if c.Name == c.URL && e.Name != "" {
		c.Name = e.Name
	}
	c.Shop = firstNonEmpty(c.Shop, e.Shop)
	c.Thumb = firstNonEmpty(c.Thumb, e.Thumb)
	c.Price = firstNonEmpty(c.Price, e.Price)
	c.Synced = e.Synced
	if e.Manual || e.Synced {
		c.Owned = []string{"purchase"}
	}
	if detail && e.Revision != "" && c.Name != c.URL {
		c.Changed = e.Revision != storeRevision(*c)
	}
}

// 仅向官方接口发送本次令牌，响应只取商品公开字段。某页不足 500 条时仍需继续读到空页。
func itchLibrary(ctx context.Context, token string, client *http.Client) (storeShelf, error) {
	result := storeShelf{}
	for page := 1; page <= 100; page++ {
		req, err := http.NewRequestWithContext(ctx, "GET", "https://api.itch.io/profile/owned-keys?per_page=500&page="+strconv.Itoa(page), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := client.Do(req)
		if err != nil {
			return nil, errors.New("连接 itch.io 失败")
		}
		var body struct {
			Errors []string
			Keys   []struct {
				ID     int64
				GameID int64 `json:"game_id"`
				Game   struct {
					ID         int64
					URL, Title string
					Cover      string `json:"cover_url"`
					User       struct{ Username string }
				}
			} `json:"owned_keys"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&body)
		res.Body.Close()
		if res.StatusCode != 200 || err != nil || body.Keys == nil || len(body.Errors) > 0 {
			return nil, errors.New("读取 itch.io 已拥有商品失败，请检查授权或稍后再试")
		}
		if len(body.Keys) == 0 {
			return result, nil
		}
		for _, key := range body.Keys {
			g := key.Game
			ref := storeProductURL("itch.io", g.URL)
			if ref == "" {
				continue
			}
			if _, exists := result[ref]; exists {
				continue
			}
			gameID := g.ID
			if gameID == 0 {
				gameID = key.GameID
			}
			result[ref] = storeEntry{GameID: gameID, KeyID: key.ID, Platform: "itch.io", URL: ref, Name: sourceGPTClip(g.Title, 500), Shop: sourceGPTClip(g.User.Username, 150), Thumb: productImage(g.Cover), Synced: true}
		}
	}
	return nil, errors.New("已拥有清单过大，本次未保存")
}

func (lib *library) handleStoreShelf(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a := currentUser(r)
	if a == nil || a.Role == roleGuest || !a.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "需要商品来源权限"})
		return
	}
	if r.Method != "POST" {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		Platform, Action, Token string
		Links                   []string
		Titles                  map[string]string
		Card                    catalogCard
		Enabled                 bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&b) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	var fresh storeShelf
	var err error
	ref := storeProductURL(b.Platform, b.Card.URL)
	switch b.Action {
	case "sync":
		if b.Platform != "itch.io" || b.Token == "" || len(b.Token) > 4096 {
			writeJSON(w, 400, map[string]string{"error": "需要 itch.io 授权令牌"})
			return
		}
		job := lib.itchJobFor(a)
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		if !job.begin(cancel) {
			writeJSON(w, 409, map[string]string{"error": "正在同步 itch.io"})
			return
		}
		fresh, err = lib.syncItchShelf(ctx, a, b.Token)
		job.finish(err)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "count": len(fresh)})
		return
	case "import":
		if len(b.Links) == 0 || len(b.Links) > 200 {
			writeJSON(w, 400, map[string]string{"error": "每次可导入 1 至 200 个商品链接"})
			return
		}
		fresh = storeShelf{}
		for i, link := range b.Links {
			ref := storeProductURL(b.Platform, link)
			if ref == "" {
				writeJSON(w, 400, map[string]string{"error": fmt.Sprintf("第 %d 个链接与商店不符，请填写公开商品页", i+1)})
				return
			}
			name := firstNonEmpty(sourceGPTClip(b.Titles[ref], 150), ref)
			fresh[ref] = storeEntry{Platform: b.Platform, URL: ref, Name: name, Manual: true}
		}
	case "wish", "owned", "ack", "baseline":
		if ref == "" {
			writeJSON(w, 400, map[string]string{"error": "无效的商品链接"})
			return
		}
	default:
		writeJSON(w, 400, map[string]string{"error": "不支持此操作"})
		return
	}
	shelfMu.Lock()
	defer shelfMu.Unlock()
	entries, err := lib.readShelf(a.Name)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	if b.Action == "import" {
		for url, entry := range fresh {
			if prev, ok := entries[url]; ok {
				if prev.Name == "" || prev.Name == url {
					prev.Name = entry.Name
				}
				entry = prev
			}
			entry.Manual = true
			entry.Updated = time.Now().UnixMilli()
			entries[url] = entry
		}
	} else {
		e := entries[ref]
		switch b.Action {
		case "baseline":
			if e.Revision != "" {
				writeJSON(w, 200, map[string]bool{"ok": true})
				return
			}
		case "wish":
			e.Wish = b.Enabled
		case "owned":
			e.Manual = b.Enabled
		}
		if !e.Wish && !e.PayhipWish && !e.Manual && !e.Synced {
			delete(entries, ref)
		} else {
			e.Platform, e.URL = b.Platform, ref
			e.Name = firstNonEmpty(sourceGPTClip(b.Card.Name, 500), ref)
			e.Thumb = productImage(b.Card.Thumb)
			e.Shop = sourceGPTClip(b.Card.Shop, 150)
			e.Price = sourceGPTClip(b.Card.Price, 80)
			e.Updated = time.Now().UnixMilli()
			if e.Name != ref && (e.Revision == "" || b.Action == "ack") {
				e.Revision = storeRevision(b.Card)
			}
			entries[ref] = e
		}
	}
	if err := writeJSONAtomic(lib.shelfPath(a.Name), entries); err != nil {
		writeJSON(w, 500, map[string]string{"error": "保存个人商店记录失败"})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(fresh)})
}

func (lib *library) syncItchShelf(ctx context.Context, a *account, token string) (storeShelf, error) {
	fresh, err := itchLibrary(ctx, token, itchAPIClient)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !lib.currentStoreUser(a, false) {
		return nil, errors.New("账号或权限已变更，已取消同步")
	}
	return lib.mergeSyncedShelf(a, "itch.io", fresh, true)
}

func (lib *library) mergeSyncedShelf(a *account, platform string, fresh storeShelf, complete bool) (storeShelf, error) {
	shelfMu.Lock()
	defer shelfMu.Unlock()
	entries, err := lib.readShelf(a.Name)
	if err != nil {
		return nil, err
	}
	for url, e := range entries {
		if !complete || e.Platform != platform || !e.Synced {
			continue
		}
		e.Synced = false
		if e.Manual || e.Wish {
			entries[url] = e
		} else if _, ok := fresh[url]; !ok {
			delete(entries, url)
		}
	}
	for url, e := range fresh {
		prev := entries[url]
		e.Wish, e.Manual, e.Revision, e.Price, e.Updated = prev.Wish, prev.Manual, prev.Revision, prev.Price, prev.Updated
		entries[url] = e
	}
	if err := writeJSONAtomic(lib.shelfPath(a.Name), entries); err != nil {
		return nil, errors.New("保存个人商店记录失败")
	}
	lib.catalogRevision.Add(1)
	return fresh, nil
}
