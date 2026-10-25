package main

// Native shop cards. Only structured text/links/images cross the API; third-party
// HTML, browser cookies and arbitrary CDP commands never cross into the library.
import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

//go:embed store_catalog_extract.js
var catalogExtractor string

type catalogCard struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	URL      string           `json:"url"`
	Thumb    string           `json:"thumb,omitempty"`
	Shop     string           `json:"shop,omitempty"`
	Price    string           `json:"price,omitempty"`
	Desc     string           `json:"desc,omitempty"`
	Images   []string         `json:"images,omitempty"`
	Variants []freeVariation  `json:"variants,omitempty"`
	Library  *extensionLookup `json:"library,omitempty"`
	Tags     []string         `json:"tags,omitempty"`
	Category string           `json:"category,omitempty"`
}
type catalogResult struct {
	Status  string        `json:"status"`
	Notice  string        `json:"notice,omitempty"`
	URL     string        `json:"url"`
	Cards   []catalogCard `json:"cards"`
	More    bool          `json:"more"`
	Page    int           `json:"page"`
	ViewURL string        `json:"viewURL,omitempty"`
	Total   *int          `json:"total,omitempty"`
}

var catalogTopic = regexp.MustCompile(`^/topic/[0-9]+(?:/[^?#]*)?$`)
var catalogDigits = regexp.MustCompile(`^[0-9]{1,20}$`)

func catalogURL(platform, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	switch platform {
	case "booth":
		if (u.Hostname() == "booth.pm" || strings.HasSuffix(u.Hostname(), ".booth.pm")) && parseBoothRef(raw) != "" {
			return "https://booth.pm/ja/items/" + parseBoothRef(raw)
		}
	case "ripper":
		if u.Hostname() == "forum.ripper.store" && catalogTopic.MatchString(u.Path) {
			return "https://forum.ripper.store" + u.EscapedPath()
		}
	case "xianyu":
		if u.Hostname() == "www.goofish.com" && u.Path == "/item" && catalogDigits.MatchString(u.Query().Get("id")) {
			return "https://www.goofish.com/item?id=" + u.Query().Get("id")
		}
	}
	return ""
}

func catalogImage(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(raw) > 4096 {
		return ""
	}
	for _, host := range []string{"booth.pximg.net", "alicdn.com", "ripper.store"} {
		if u.Hostname() == host || strings.HasSuffix(u.Hostname(), "."+host) {
			return u.String()
		}
	}
	return ""
}

func catalogSearchURL(platform, query string, page int) string {
	q := url.Values{}
	switch platform {
	case "booth":
		raw, _ := catalogBoothURL(query, page, url.Values{"adult": {"include"}})
		return raw
	case "ripper":
		q.Set("term", query)
		q.Set("in", "posts")
		q.Set("showAs", "topics")
		q.Set("page", strconv.Itoa(page))
		return "https://forum.ripper.store/search?" + q.Encode()
	default:
		q.Set("q", query)
		return "https://www.goofish.com/search?" + q.Encode()
	}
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

// Serialize shared-profile reads, but do not hold the old interactive session's
// lock. Each read owns a temporary background tab and always closes only that tab.
var catalogChromeGate = make(chan struct{}, 1)

func catalogChrome(ctx context.Context, c storeBrowserSettings, platform, raw string, detail bool, page int) (catalogResult, error) {
	out := catalogResult{Status: "unavailable", URL: raw, Page: page, Cards: []catalogCard{}, ViewURL: c.ViewURL}
	select {
	case catalogChromeGate <- struct{}{}:
		defer func() { <-catalogChromeGate }()
	default:
		out.Notice = "另一个商店请求正在读取，请稍后重试"
		return out, nil
	}
	endpoint, err := fnosDebuggerURL(ctx, c)
	if err != nil {
		return out, err
	}
	conn, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: storeBrowserHTTP})
	if err != nil {
		return out, errors.New("无法连接 NAS Chrome")
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	client := fnosCDP{conn: conn}
	var created struct {
		ID string `json:"targetId"`
	}
	if err = client.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank", "background": true}, "", &created); err != nil || created.ID == "" {
		return out, errors.New("无法创建商店读取标签")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if client.call(cleanup, "Target.closeTarget", map[string]any{"targetId": created.ID}, "", nil) != nil {
			// A canceled read invalidates its WebSocket. Cleanup gets a fresh
			// connection, never enumerates or closes someone else's tabs.
			fresh, _, dialErr := websocket.Dial(cleanup, endpoint, &websocket.DialOptions{HTTPClient: storeBrowserHTTP})
			if dialErr == nil {
				defer fresh.CloseNow()
				fresh.SetReadLimit(1 << 20)
				gc := fnosCDP{conn: fresh}
				_ = gc.call(cleanup, "Target.closeTarget", map[string]any{"targetId": created.ID}, "", nil)
			}
		}
	}()
	var attached struct {
		ID string `json:"sessionId"`
	}
	if client.call(ctx, "Target.attachToTarget", map[string]any{"targetId": created.ID, "flatten": true}, "", &attached) != nil {
		return out, errors.New("商店读取会话连接失败")
	}
	var nav struct {
		Error string `json:"errorText"`
	}
	if client.call(ctx, "Page.navigate", map[string]any{"url": raw}, attached.ID, &nav) != nil || nav.Error != "" {
		return out, errors.New("商店页面打开失败，请检查 Chrome 代理")
	}
	args, _ := json.Marshal(map[string]any{"platform": platform, "detail": detail, "url": raw})
	expression := "(" + catalogExtractor + ")(" + string(args) + ")"
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			out.Status = "unavailable"
			out.Cards = []catalogCard{}
			out.URL, out.Page, out.ViewURL = raw, page, c.ViewURL
			out.Notice = "页面读取超时，请检查登录或稍后重试"
			return out, nil
		case <-timer.C:
		}
		var result struct {
			Result struct {
				Value json.RawMessage `json:"value"`
			} `json:"result"`
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		if client.call(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "returnByValue": true}, attached.ID, &result) != nil {
			return out, errors.New("商店页面读取中断，请重试")
		}
		if len(result.Exception) == 0 && json.Unmarshal(result.Result.Value, &out) == nil && out.Status != "loading" {
			out.URL = raw
			out.Page = page
			out.ViewURL = c.ViewURL
			out.More = platform == "ripper" && out.More
			return out, nil
		}
		timer.Reset(600 * time.Millisecond)
	}
}

func (lib *library) handleStoreCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a := currentUser(r)
	if a == nil || a.Role == roleGuest || !a.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "需要商品来源与 BOOTH 权限"})
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "需要 GET"})
		return
	}
	q := r.URL.Query()
	platform := q.Get("platform")
	if platform != "booth" && platform != "ripper" && platform != "xianyu" {
		writeJSON(w, 400, map[string]string{"error": "不支持的商店"})
		return
	}
	query := strings.TrimSpace(q.Get("q"))
	page, valid := extensionPageInt(q, "page", 1, 100)
	if !valid || page < 1 || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 500 || (platform == "xianyu" && page != 1) {
		writeJSON(w, 400, map[string]string{"error": "搜索词或页码无效"})
		return
	}
	detail := q.Get("url")
	if detail != "" {
		detail = catalogURL(platform, detail)
		if detail == "" {
			writeJSON(w, 400, map[string]string{"error": "不是所选商店的商品或帖子链接"})
			return
		}
	}
	raw := catalogSearchURL(platform, query, page)
	if platform == "booth" && detail == "" {
		var bad error
		raw, bad = catalogBoothURL(query, page, q)
		if bad != nil {
			writeJSON(w, 400, map[string]string{"error": bad.Error()})
			return
		}
	}
	if detail != "" {
		raw = detail
	}
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	var out catalogResult
	var err error
	if platform == "booth" {
		out, err = catalogBooth(ctx, raw, detail, page)
	} else {
		if a.Role != roleAdmin {
			writeJSON(w, 403, map[string]string{"error": "RipperStore、闲鱼使用 NAS Chrome 共享登录，仅管理员可读取"})
			return
		}
		c := lib.storeBrowserConfig()
		if c.Mode != "fnos" || !validFnosCDP(c.CDPURL) {
			writeJSON(w, 200, catalogResult{Status: "setup_required", Notice: "请先连接飞牛 Chrome，登录后即可读取搜索结果", URL: raw, Cards: []catalogCard{}})
			return
		}
		if query == "" && detail == "" {
			writeJSON(w, 200, catalogResult{Status: "idle", Notice: "请输入商品名或商品号", URL: raw, Cards: []catalogCard{}})
			return
		}
		out, err = catalogChrome(ctx, c, platform, raw, detail != "", page)
	}
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	// Sanitize browser output again on the server. Match against the current
	// account's visible index on every response, never cache library matches.
	cards := make([]catalogCard, 0, min(60, len(out.Cards)))
	for _, card := range out.Cards {
		card.URL = catalogURL(platform, card.URL)
		if card.URL == "" {
			continue
		}
		card.Name = sourceGPTClip(card.Name, 500)
		card.Desc = sourceGPTClip(card.Desc, 6000)
		card.Shop = sourceGPTClip(card.Shop, 150)
		card.Price = sourceGPTClip(card.Price, 80)
		card.Thumb = catalogImage(card.Thumb)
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
			if img = catalogImage(img); img != "" && len(images) < 12 {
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
		cards = append(cards, card)
		if len(cards) >= 60 {
			break
		}
	}
	if len(out.Cards) > 0 && len(cards) == 0 {
		out.Status = "unavailable"
		out.Notice = "网页结果无法识别，请到原站检查"
	}
	out.Cards = cards
	writeJSON(w, 200, out)
}
