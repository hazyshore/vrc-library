package main

// 原生商店页（store-catalog.js）：读取各商店公开的搜索页和商品资料，
// 只把结构化的文字、链接、图片交给前端。直连受限时可委托同账号的浏览器补全。
// （RipperStore、闲鱼按用户要求在 0.94.0 完全删除。）
import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type catalogCard struct {
	Body          *productBody     `json:"body,omitempty"`
	BodyHTML      string           `json:"bodyHTML,omitempty"`
	RemoteWish    bool             `json:"remoteWish,omitempty"`
	PayhipShop    string           `json:"payhipShop,omitempty"`
	NeedsBaseline bool             `json:"needsBaseline,omitempty"`
	Wished        bool             `json:"wished,omitempty"`
	Changed       bool             `json:"changed,omitempty"`
	Synced        bool             `json:"synced,omitempty"`
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	URL           string           `json:"url"`
	Thumb         string           `json:"thumb,omitempty"`
	Shop          string           `json:"shop,omitempty"`
	Price         string           `json:"price,omitempty"`
	Desc          string           `json:"desc,omitempty"`
	Images        []string         `json:"images,omitempty"`
	Variants      []freeVariation  `json:"variants,omitempty"`
	Library       *extensionLookup `json:"library,omitempty"`
	Tags          []string         `json:"tags,omitempty"`
	Category      string           `json:"category,omitempty"`
	Owned         []string         `json:"owned,omitempty"` // 在这个账号的「BOOTH 已购」里：purchase / gift / free
	Drop          *catalogDrop     `json:"drop,omitempty"`  // 愿望单里降价了
}
type catalogResult struct {
	Media   map[string]string `json:"media,omitempty"`
	Status  string            `json:"status"`
	Notice  string            `json:"notice,omitempty"`
	URL     string            `json:"url"`
	Cards   []catalogCard     `json:"cards"`
	More    bool              `json:"more"`
	Page    int               `json:"page"`
	ViewURL string            `json:"viewURL,omitempty"`
	Total   *int              `json:"total,omitempty"`
	Owned   *catalogOwned     `json:"owned,omitempty"`
	Wish    *catalogWishInfo  `json:"wish,omitempty"`
}

var catalogDigits = regexp.MustCompile(`^[0-9]{1,20}$`)

// catalogURL：BOOTH 商品链接统一成 https://booth.pm/ja/items/<号>；不是 BOOTH 商品链接返回空
func catalogURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	if (u.Hostname() == "booth.pm" || strings.HasSuffix(u.Hostname(), ".booth.pm")) && parseBoothRef(raw) != "" {
		return "https://booth.pm/ja/items/" + parseBoothRef(raw)
	}
	return ""
}

func catalogImage(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(raw) > 4096 {
		return ""
	}
	if u.Hostname() == "booth.pximg.net" || strings.HasSuffix(u.Hostname(), ".booth.pximg.net") {
		return u.String()
	}
	return ""
}

var catalogPublicCache = struct {
	sync.Mutex
	rows map[string]struct {
		at     time.Time
		result catalogResult
	}
}{rows: make(map[string]struct {
	at     time.Time
	result catalogResult
})}

func catalogBooth(ctx context.Context, raw, detail string, page int) (catalogResult, error) {
	key := raw + "\x00" + detail
	catalogPublicCache.Lock()
	cached, ok := catalogPublicCache.rows[key]
	catalogPublicCache.Unlock()
	if ok && time.Since(cached.at) < 2*time.Minute {
		return cached.result, nil
	}
	out := catalogResult{Status: "ok", URL: raw, Page: page, Cards: []catalogCard{}}
	if detail != "" {
		it, err := fetchBoothFree(parseBoothRef(detail))
		if err != nil {
			return out, err
		}
		card := catalogCard{ID: it.ID, Name: it.Title, Shop: it.Shop, URL: detail, Thumb: it.Thumb, Price: it.Price, Desc: it.Desc, Variants: it.Variations, Tags: it.Tags, Category: it.Category}
		for _, img := range it.Images {
			card.Images = append(card.Images, img.Full)
		}
		out.Cards = append(out.Cards, card)
	} else {
		boothWait()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		req.Header.Set("User-Agent", boothUserAgent)
		req.AddCookie(&http.Cookie{Name: "adult", Value: "t"})
		res, err := boothClient.Do(req)
		if err != nil {
			return out, errors.New("BOOTH 搜索连接失败，请检查网络后重试")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return out, statusError(res.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
		if err != nil || len(data) > 4<<20 {
			return out, errors.New("BOOTH 搜索页读取失败")
		}
		for _, c := range parseBoothSearch(string(data)) {
			out.Cards = append(out.Cards, catalogCard{ID: c.ID, Name: c.Name, URL: c.URL, Thumb: c.Thumb, Shop: c.Shop, Price: c.Price})
		}
		out.More = catalogNext.Match(data)
		out.Total = catalogBoothCount(string(data))
		if len(out.Cards) == 0 && (out.Total == nil || *out.Total != 0) {
			return out, errors.New("BOOTH 未返回可识别的商品列表，可能需要验证或网页已变化")
		}
	}
	catalogPublicCache.Lock()
	if len(catalogPublicCache.rows) > 100 {
		clear(catalogPublicCache.rows)
	}
	catalogPublicCache.rows[key] = struct {
		at     time.Time
		result catalogResult
	}{time.Now(), out}
	catalogPublicCache.Unlock()
	return out, nil
}

type catalogDrop struct {
	From int   `json:"from"`
	To   int   `json:"to"`
	At   int64 `json:"at"`
}

type catalogWishInfo struct {
	Synced int64  `json:"synced"`
	Drops  int    `json:"drops"`
	Error  string `json:"error,omitempty"`
}

// catalogOwned：这个账号的「BOOTH 已购」读到了多少件、什么时候读的，商店左边据此显示「读取已购」
type catalogOwned struct {
	HasCookie bool   `json:"hasCookie"`
	Synced    int64  `json:"synced"`
	Count     int    `json:"count"`
	Syncing   bool   `json:"syncing"`
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
	WishDrops int    `json:"wishDrops"` // 愿望单里有几件降价
}

func (lib *library) catalogOwnedStatus(user string) (catalogOwned, map[string][]string) {
	saved := lib.boothOwnedItems(user)
	acct := lib.boothAccount(user)
	boothOwnedState.Lock()
	st := ownedState(user)
	out := catalogOwned{HasCookie: acct.Cookie != "", Synced: saved.Synced, Count: len(saved.Items), Syncing: st.running, Message: st.message, Error: acct.Error}
	boothOwnedState.Unlock()
	out.WishDrops = lib.wishDrops(user)
	ids := make(map[string][]string, len(saved.Items))
	for _, it := range saved.Items {
		ids[it.ID] = it.Kinds
	}
	return out, ids
}

func (lib *library) handleStoreCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a := currentUser(r)
	if a == nil || a.Role == roleGuest || !a.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "需要商品来源与 BOOTH 权限"})
		return
	}
	offline := r.Method == http.MethodPost && r.URL.Query().Get("platform") == "payhip" && r.URL.Query().Get("import") == "catalog"
	if r.Method != http.MethodGet && !offline {
		writeJSON(w, 405, map[string]string{"error": "需要 GET"})
		return
	}
	q := r.URL.Query()
	vis := lib.visibilityFor(r)
	if vis != nil && vis.streamer {
		q.Del("adult")
	}
	var owned catalogOwned
	var ownedIDs map[string][]string
	if q.Get("platform") == "booth" || q.Get("owned") == "status" {
		if a.Role == roleAdmin {
			lib.claimLegacyOwned(a.Name)
		}
		owned, ownedIDs = lib.catalogOwnedStatus(a.Name)
	}
	if q.Get("owned") == "status" { // 读取已购时轮询用，不搜索
		writeJSON(w, 200, owned)
		return
	}
	platform := q.Get("platform")
	external := platform != "booth"
	if external && storeBrowseURL(platform, "", 1) == "" {
		writeJSON(w, 400, map[string]string{"error": "不支持的商店"})
		return
	}
	query := strings.TrimSpace(q.Get("q"))
	page, valid := extensionPageInt(q, "page", 1, 100)
	if !valid || page < 1 || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 500 {
		writeJSON(w, 400, map[string]string{"error": "搜索词或页码无效"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	var out catalogResult
	var err error
	var shelf storeShelf
	if external {
		shelf, err = lib.readShelf(a.Name)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
	}
	if offline {
		var body struct{ Cards []catalogCard }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body) != nil {
			writeJSON(w, 400, map[string]string{"error": "目录数据无效或过大"})
			return
		}
		out = catalogResult{Status: "ok", Page: 1, URL: payhipCatalogURL, Cards: payhipCatalogCards(body.Cards), Notice: "正在查看保存的 Payhip 目录。选择商品可尝试读取原站详情。"}
		if len(out.Cards) == 0 {
			writeJSON(w, 400, map[string]string{"error": "未找到 Payhip 公开商品，请在目录加载完成后再保存网页"})
			return
		}
	} else if external && (q.Get("feed") == "wish" || q.Get("feed") == "owned") {
		out = shelf.list(platform, q.Get("feed"), page)
	} else if external {
		detail := q.Get("url")
		if strings.HasPrefix(query, "https://") && detail == "" {
			detail = query
		}
		if detail != "" {
			if detail = storeProductURL(platform, detail); detail == "" {
				writeJSON(w, 400, map[string]string{"error": "商品链接与所选商店不符"})
				return
			}
		}
		out = catalogProducts(ctx, platform, query, detail, page)
		if out.Notice != "" && r.Header.Get("X-VRC-Request") == "1" {
			if detail != "" {
				if fresh, notice := lib.assists.read(r.Context(), a, detail); notice == "" {
					out.Cards, out.Status, out.Notice = []catalogCard{productCard(fresh)}, "ok", ""
				} else if platform == "payhip" {
					out.Notice += notice
				}
			} else if platform == "payhip" && out.Status == "unavailable" {
				// 只将固定目录地址交给扩展，搜索词留在服务端。
				if result, notice := lib.assists.wait(r.Context(), a, payhipCatalogURL); notice == "" {
					out.Cards = result.cards
					out.filterListing(query)
				} else {
					out.Notice += notice
				}
			}
		}
		if platform == "payhip" && out.Notice != "" && (out.Status == "unavailable" || detail != "") {
			lib.payhipFallback(r.Context(), a, detail, query, &out)
		}
	} else if q.Get("feed") == "follow" {
		// 关注店铺新品：带这个账号自己的 BOOTH 登录读（store_catalog_follow.go）
		out, err = lib.catalogFollow(ctx, a.Name, page)
	} else if q.Get("feed") == "wish" {
		// 愿望单（store_catalog_wish.go）：第一次和「重新读取」要一页页读，给它更长的时间
		wctx, wcancel := context.WithTimeout(r.Context(), 3*time.Minute)
		out, err = lib.catalogWish(wctx, a.Name, page, q.Get("refresh") == "1")
		wcancel()
	} else {
		detail := q.Get("url")
		var raw string
		if detail != "" {
			if detail = catalogURL(detail); detail == "" {
				writeJSON(w, 400, map[string]string{"error": "不是 BOOTH 商品链接"})
				return
			}
			raw = detail
		} else {
			var bad error
			if raw, bad = catalogBoothURL(query, page, q); bad != nil {
				writeJSON(w, 400, map[string]string{"error": bad.Error()})
				return
			}
		}
		out, err = catalogBooth(ctx, raw, detail, page)
	}
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	if !external && q.Get("feed") != "wish" {
		lib.wishRefreshIfStale(a.Name) // 愿望单太久没读：后台读一次，降价提醒才跟得上
	}
	// 返回前再清理一遍（按平台校验商品链接和图床），库内对应每次按当前账号的可见范围重算，不缓存
	cards := make([]catalogCard, 0, min(60, len(out.Cards)))
	for _, card := range out.Cards {
		cleanImage := catalogImage
		if external {
			card.URL = storeProductURL(platform, card.URL)
			cleanImage = productImage
		} else {
			card.URL = catalogURL(card.URL)
		}
		if card.URL == "" {
			continue
		}
		id := card.ID
		if id == "" {
			if m := boothURL.FindStringSubmatch(card.URL); m != nil {
				id = m[1]
			}
		}
		if vis != nil && vis.streamer {
			lib.mu.RLock()
			visible := vis.streamBoothVisible(lib, id, card.Name+" "+strings.Join(card.Tags, " "))
			lib.mu.RUnlock()
			if !visible {
				continue
			}
		}
		card.Name = sourceGPTClip(card.Name, 500)
		card.Desc = sourceGPTClip(card.Desc, 6000)
		card.Shop = sourceGPTClip(card.Shop, 150)
		card.Price = sourceGPTClip(card.Price, 80)
		card.Thumb = cleanImage(card.Thumb)
		card.Category = sourceGPTClip(card.Category, 100)
		tags := []string{}
		for _, tag := range card.Tags {
			if len(tags) >= 30 {
				break
			}
			tags = append(tags, sourceGPTClip(tag, 80))
		}
		card.Tags = tags
		images := []string{}
		for _, img := range card.Images {
			if img = cleanImage(img); img != "" && len(images) < 12 {
				images = append(images, img)
			}
		}
		card.Images = images
		req, bad := parseExtensionRequest(card.URL, sourceGPTClip(card.Name, 256))
		if bad == "" {
			lib.mu.RLock()
			if lib.index != nil {
				v := lib.extensionLookupLocked(lib.visibilityFor(r), req, 0, 5, extensionSettings.get().nameMode())
				card.Library = &v
			}
			lib.mu.RUnlock()
		}
		if external {
			shelf.decorate(&card, q.Get("url") != "")
		} else {
			card.Owned = ownedIDs[id]
		}
		cards = append(cards, card)
		if len(cards) >= 60 {
			break
		}
	}
	if len(out.Cards) > 0 && len(cards) == 0 && (vis == nil || !vis.streamer) {
		out.Status = "unavailable"
		out.Notice = "网页结果无法识别，请到原站检查"
	}
	out.Cards = cards
	if storeMediaEnabled() {
		out.Media = lib.catalogMedia.issue(a, cards)
	}
	if !external {
		out.Owned = &owned
	}
	writeJSON(w, 200, out)
}
