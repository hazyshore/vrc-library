package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var payhipCode = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

type payhipSettings struct {
	Shops []string `json:"shops"`
	Auto  bool     `json:"auto"`
}
type payhipPage struct {
	Error string
	More  bool
	Cards []catalogCard
	OK    bool
}

func isolatedStore(r *http.Request) bool {
	p := r.URL.Query().Get("platform")
	return p == "gumroad" || p == "payhip"
}
func buyerProfile(platform string, a *account) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(platform+"\x00"+storeBrowserProfile(a))))
}

func (lib *library) payhipPath(a *account) string {
	return lib.dataPath("payhip-" + buyerProfile("payhip", a) + ".json")
}

func (lib *library) payhipSettings(a *account) payhipSettings {
	var cfg payhipSettings
	if data, err := os.ReadFile(lib.payhipPath(a)); err == nil {
		json.Unmarshal(data, &cfg)
	}
	return cfg
}

func payhipRequest(ctx context.Context, c storeBrowserSettings, a *account, body map[string]any) (payhipPage, error) {
	var result payhipPage
	ctx, cancel := context.WithTimeout(ctx, 32*time.Second)
	defer cancel()
	body["profile"] = buyerProfile("payhip", a)
	res, err := storeBrowserRequest(ctx, c, "/payhip", body)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 5<<20)).Decode(&result) != nil {
		return result, errors.New("请检查或更新独立浏览器组件")
	}
	if result.Error != "" || result.Cards == nil && !result.OK {
		return result, errors.New("请在专用浏览器中登录店铺并完成验证")
	}
	return result, nil
}

// 直接访问受限时，在当前用户专属的 Payhip 浏览器里读取公开资料。
func (lib *library) payhipFallback(ctx context.Context, a *account, detail, query string, out *catalogResult) {
	c := lib.storeBrowserConfig()
	if validStoreBrowserConfig(c) != nil {
		return
	}
	body := map[string]any{"action": "catalog"}
	if detail != "" {
		u, err := url.Parse(detail)
		if err != nil || !publicAssistURL.MatchString(detail) || storeProductURL("payhip", detail) != detail {
			return
		}
		code := strings.TrimPrefix(u.Path, "/b/")
		if !payhipCode.MatchString(code) {
			return
		}
		body = map[string]any{"action": "detail", "code": code, "host": u.Host}
	}
	data, err := payhipRequest(ctx, c, a, body)
	if err != nil {
		return
	}
	if detail == "" {
		if cards := payhipCatalogCards(data.Cards); len(cards) > 0 {
			out.Cards = cards
			out.filterListing(query)
		}
		return
	}
	var cards []catalogCard
	for _, card := range data.Cards {
		ref := storeProductURL("payhip", card.URL)
		if ref != detail || blockedProductName(card.Name) || strings.TrimSpace(card.Name) == "" {
			continue
		}
		cards = append(cards, catalogCard{ID: ref, URL: ref, Name: card.Name, Shop: card.Shop, Thumb: card.Thumb, Price: card.Price, Desc: card.Desc, Images: card.Images})
	}
	if len(cards) > 0 {
		out.Cards = cards
		out.Status = "ok"
		out.Notice = ""
	}
}

func (lib *library) payhipJob(a *account) *storeFileJob {
	j, _ := lib.storeFileJobs.LoadOrStore(lib.payhipPath(a), &storeFileJob{})
	return j.(*storeFileJob)
}

func (lib *library) schedulePayhip(a *account) {
	cfg := lib.payhipSettings(a)
	if !cfg.Auto || len(cfg.Shops) == 0 {
		return
	}
	j := lib.payhipJob(a)
	j.mu.Lock()
	due := !j.status.Running && time.Since(time.Unix(j.status.Checked, 0)) >= ownedSyncInterval
	j.mu.Unlock()
	if due {
		lib.startPayhip(a, cfg, j)
	}
}

func (lib *library) handlePayhipOwned(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a := currentUser(r)
	if a == nil || a.Role == roleGuest || !a.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "需要商品来源权限"})
		return
	}
	c := lib.storeBrowserConfig()
	cfg := lib.payhipSettings(a)
	j := lib.payhipJob(a)
	if r.Method == http.MethodPost {
		var b struct {
			Action string
			Shops  []string
			Auto   bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16000)).Decode(&b) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		switch b.Action {
		case "check":
			if validStoreBrowserConfig(c) != nil {
				writeJSON(w, 400, map[string]string{"error": "请先连接独立浏览器组件"})
				return
			}
			if len(b.Shops) == 0 || len(b.Shops) > 30 {
				writeJSON(w, 400, map[string]string{"error": "请填写 1 至 30 家 Payhip 店铺"})
				return
			}
			cfg = payhipSettings{Auto: b.Auto}
			for _, shop := range b.Shops {
				if !payhipCode.MatchString(shop) {
					writeJSON(w, 400, map[string]string{"error": "请填写 payhip.com 下的店铺名"})
					return
				}
				if !containsString(cfg.Shops, shop) {
					cfg.Shops = append(cfg.Shops, shop)
				}
			}
			if !lib.startPayhip(a, cfg, j) {
				writeJSON(w, 409, map[string]string{"error": "Payhip 同步进行中"})
				return
			}
		case "stop", "disconnect":
			j.mu.Lock()
			if j.cancel != nil {
				j.cancel()
			}
			j.mu.Unlock()
			if b.Action == "disconnect" {
				result, err := payhipRequest(r.Context(), c, a, map[string]any{"action": "disconnect"})
				if err != nil || !result.OK {
					writeJSON(w, 502, map[string]string{"error": "请检查组件后重试断开登录"})
					return
				}
				if err := lib.mergePayhip(a, nil, true, true); err != nil {
					writeJSON(w, 500, map[string]string{"error": err.Error()})
					return
				}
				if err := os.Remove(lib.payhipPath(a)); err != nil && !os.IsNotExist(err) {
					writeJSON(w, 500, map[string]string{"error": "清除店铺设置失败"})
					return
				}
				cfg = payhipSettings{}
			}
		default:
			writeJSON(w, 400, map[string]string{"error": "未知操作"})
			return
		}
	} else if r.Method != "GET" {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	writeJSON(w, 200, map[string]any{"shops": cfg.Shops, "auto": cfg.Auto, "configured": validStoreBrowserConfig(c) == nil, "task": j.snapshot(a.Streamer)})
}

func (lib *library) startPayhip(a *account, cfg payhipSettings, j *storeFileJob) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	if !j.begin(cancel) {
		cancel()
		return false
	}
	go func() {
		defer cancel()
		err := lib.syncPayhip(ctx, a, cfg, j)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		j.finish(err)
	}()
	return true
}

func readPayhipShop(ctx context.Context, c storeBrowserSettings, a *account, shop, kind string) (storeShelf, error) {
	result := storeShelf{}
	for page := 1; page <= 200; page++ {
		if page > 1 {
			if err := gumroadPause(ctx); err != nil {
				return nil, err
			}
		}
		data, err := payhipRequest(ctx, c, a, map[string]any{"action": kind, "shop": shop, "page": page})
		if err != nil {
			return nil, err
		}
		before := len(result)
		for _, card := range data.Cards {
			ref := storeProductURL("payhip", card.URL)
			if ref == "" {
				return nil, errors.New("店铺商品链接异常")
			}
			result[ref] = storeEntry{Platform: "payhip", Name: sourceGPTClip(firstNonEmpty(card.Name, ref), 450), Shop: sourceGPTClip(card.Shop, 150), URL: ref, Price: sourceGPTClip(card.Price, 80), Thumb: productImage(card.Thumb), PayhipShop: shop, Synced: kind == "owned", PayhipWish: kind == "wish"}
		}
		if !data.More {
			return result, nil
		}
		if len(result) == before {
			break
		}
	}
	return nil, errors.New("店铺分页未读完，请重试")
}

func (lib *library) syncPayhip(ctx context.Context, a *account, cfg payhipSettings, j *storeFileJob) error {
	c := lib.storeBrowserConfig()
	if err := writeJSONAtomic(lib.payhipPath(a), cfg); err != nil {
		return errors.New("保存店铺列表失败")
	}
	fresh := storeShelf{}
	complete := map[string]bool{"owned": true, "wish": true}
	for _, shop := range cfg.Shops {
		for _, kind := range []string{"owned", "wish"} {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !lib.currentStoreUser(a, false) {
				return errors.New("账号权限已变更")
			}
			j.mu.Lock()
			j.status.Message = "正在读取 Payhip · " + shop
			j.mu.Unlock()
			rows, err := readPayhipShop(ctx, c, a, shop, kind)
			if err != nil {
				complete[kind] = false
				j.problem(fmt.Errorf("%s · %s：%w", shop, map[string]string{"owned": "购买库", "wish": "愿望单"}[kind], err))
				continue
			}
			for ref, e := range rows {
				old := fresh[ref]
				if old.Synced {
					e.PayhipShop = old.PayhipShop
				}
				e.Synced = e.Synced || old.Synced
				e.PayhipWish = e.PayhipWish || old.PayhipWish
				fresh[ref] = e
			}
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return lib.mergePayhip(a, fresh, complete["owned"], complete["wish"])
}

// 只在对应清单完整读取后清理旧的同步标记。手动导入和本地愿望单独立保存。
func (lib *library) mergePayhip(a *account, fresh storeShelf, ownedOK, wishOK bool) error {
	shelfMu.Lock()
	defer shelfMu.Unlock()
	entries, err := lib.readShelf(a.Name)
	if err != nil {
		return err
	}
	for ref, old := range entries {
		if old.Platform != "payhip" {
			continue
		}
		if ownedOK {
			old.Synced = false
			old.PayhipShop = ""
		}
		if wishOK {
			old.PayhipWish = false
		}
		entries[ref] = old
	}
	for ref, e := range fresh {
		old := entries[ref]
		if old.Synced {
			e.PayhipShop = old.PayhipShop
		}
		e.Synced = e.Synced || old.Synced
		e.PayhipWish = e.PayhipWish || old.PayhipWish
		e.Manual, e.Wish, e.Revision, e.Updated = old.Manual, old.Wish, old.Revision, old.Updated
		entries[ref] = e
	}
	for ref, e := range entries {
		if e.Platform == "payhip" && !e.Manual && !e.Wish && !e.PayhipWish && !e.Synced {
			delete(entries, ref)
		}
	}
	if err := writeJSONAtomic(lib.shelfPath(a.Name), entries); err != nil {
		return errors.New("保存 Payhip 清单失败")
	}
	lib.catalogRevision.Add(1)
	return nil
}
