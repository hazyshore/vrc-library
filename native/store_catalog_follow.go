package main

// 关注店铺新品：用这个账号在「BOOTH 已购」里填的登录 Cookie 读 accounts.booth.pm/dashboard
// （BOOTH 的「フォロー新着商品」）。只取商品号、名称、店铺、价格和 booth.pximg.net 的图交给前端，
// Cookie 不回传页面；按素材库账号分开缓存 2 分钟，别的账号看不到。
import (
	"context"
	"errors"
	"html"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	followItem   = regexp.MustCompile(`href="https://(?:[\w-]+\.)?booth\.pm/(?:[\w-]+/)?items/(\d{1,12})"`)
	followImage  = regexp.MustCompile(`(?:data-original|src)="(https://booth\.pximg\.net/[^"]+)"`)
	followAlt    = regexp.MustCompile(`alt="([^"]{2,300})"`)
	followAnchor = regexp.MustCompile(`>\s*([^<>]{2,300}?)\s*</a>`)
	followPage   = regexp.MustCompile(`/dashboard\?(?:[^"]*&amp;|[^"]*&)?page=(\d{1,4})`)
)

var followCache = struct {
	sync.Mutex
	rows map[string]struct {
		at     time.Time
		result catalogResult
	}
}{rows: make(map[string]struct {
	at     time.Time
	result catalogResult
})}

// parseBoothFollow：一页关注新品。先按 BOOTH 通用的商品卡片读；页面不是这种写法时，
// 退一步按商品链接切块，取块里第一张图和图片说明 / 链接文字当名称。
func parseBoothFollow(page string, current int) ([]catalogCard, bool) {
	cards := []catalogCard{}
	for _, c := range parseBoothSearch(page) {
		cards = append(cards, catalogCard{ID: c.ID, Name: c.Name, URL: c.URL, Thumb: c.Thumb, Shop: c.Shop, Price: c.Price})
	}
	if len(cards) == 0 {
		locs := followItem.FindAllStringSubmatchIndex(page, -1)
		seen := map[string]bool{}
		for i := 0; i < len(locs); i++ {
			id := page[locs[i][2]:locs[i][3]]
			end := len(page)
			for j := i + 1; j < len(locs); j++ {
				if page[locs[j][2]:locs[j][3]] != id {
					end = locs[j][0]
					break
				}
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			chunk := page[locs[i][0]:end]
			c := catalogCard{ID: id, URL: "https://booth.pm/ja/items/" + id}
			if m := followImage.FindStringSubmatch(chunk); m != nil {
				c.Thumb = m[1]
			}
			if m := followAlt.FindStringSubmatch(chunk); m != nil {
				c.Name = strings.TrimSpace(html.UnescapeString(m[1]))
			} else if m := followAnchor.FindStringSubmatch(chunk); m != nil {
				c.Name = strings.TrimSpace(html.UnescapeString(m[1]))
			}
			if c.Name == "" {
				c.Name = "BOOTH 商品 " + id
			}
			cards = append(cards, c)
			if len(cards) >= 60 {
				break
			}
		}
	}
	more := false
	for _, m := range followPage.FindAllStringSubmatch(page, -1) {
		if n, _ := strconv.Atoi(m[1]); n > current {
			more = true
		}
	}
	return cards, more || catalogNext.MatchString(page)
}

// catalogFollow：没填 Cookie 或登录失效时返回 status=need_login（不算出错，前端提示去「BOOTH 已购」登录）
func (lib *library) catalogFollow(ctx context.Context, user string, page int) (catalogResult, error) {
	out := catalogResult{Status: "ok", URL: ownedAccountsBase + "/dashboard", Page: page, Cards: []catalogCard{}}
	if page > 1 {
		out.URL += "?page=" + strconv.Itoa(page)
	}
	if lib.boothAccount(user).Cookie == "" {
		out.Status, out.Notice = "need_login", "在「BOOTH 已购」里填好 BOOTH 登录后，这里会显示你关注的店铺的新品"
		return out, nil
	}
	key := user + "\x00" + strconv.Itoa(page)
	followCache.Lock()
	cached, ok := followCache.rows[key]
	followCache.Unlock()
	if ok && time.Since(cached.at) < 2*time.Minute {
		return cached.result, nil
	}
	body, err := lib.boothAccountGet(ctx, user, out.URL)
	if errors.Is(err, errBoothLoggedOut) {
		out.Status, out.Notice = "need_login", "BOOTH 登录已失效，请到「BOOTH 已购」重新填写登录 Cookie"
		return out, nil
	}
	if errors.Is(err, errOwnedNoPage) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Cards, out.More = parseBoothFollow(string(body), page)
	if len(out.Cards) == 0 && page == 1 && !strings.Contains(string(body), "items/") {
		out.Notice = "还没有关注店铺的新品（或 BOOTH 页面已变化，可点「原站」核对）"
	}
	followCache.Lock()
	if len(followCache.rows) > 100 {
		clear(followCache.rows)
	}
	followCache.rows[key] = struct {
		at     time.Time
		result catalogResult
	}{time.Now(), out}
	followCache.Unlock()
	return out, nil
}
