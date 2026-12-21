package main

import (
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// BOOTH 免费商品（含限时免费）：贴商品链接 → 读商品 JSON 里价格为 0 的版本的文件 → 记进自己的清单（来源「免费」）→ 排进下载队列。
// 下载和在商品页点「無料ダウンロード」一样：带登录 Cookie 打开 downloadables 链接，BOOTH 会把它记进自己的「免费下载」库，
// 以后「重新读取」也能读到。

// boothFreeItem：商品 JSON 里读到的免费文件。
type boothFreeItem struct {
	boothOwned
	Price      string          `json:"price"` // 商品页上显示的价格（「¥ 0」「¥ 500~」）
	Paid       int             `json:"paid"`  // 收费的版本数（有的商品免费版、支援版并列）
	Variations []freeVariation `json:"variations"`
	Images     []freeImage     `json:"images"`
	Desc       string          `json:"desc,omitempty"` // 商品介绍（截短）：限时免费的期限一般写在这里
	Tags       []string        `json:"-"`              // 标签和类别：预选下载分类用（downloaddir.go）
	Category   string          `json:"-"`
}

// freeVariation：商品的一个档位（版本）。免费的带文件编号（对应 Files），收费的只有名称和价格。
type freeVariation struct {
	Name    string   `json:"name"`
	Price   int      `json:"price"`
	SoldOut bool     `json:"soldOut,omitempty"`
	Files   []string `json:"files,omitempty"`
}

type freeImage struct {
	Full  string `json:"full"`
	Thumb string `json:"thumb"`
}

const (
	freeMaxImages = 12
	freeMaxDesc   = 1500
)

var freeDownloadURL = regexp.MustCompile(`/downloadables/(\d{1,12})(?:\?variation_id=(\d{1,12}))?`)

// fetchBoothFree：按商品号读免费文件。商品不存在、没有免费文件时返回说明。
func fetchBoothFree(id string) (*boothFreeItem, error) {
	res, err := boothGet(ownedDownloadBase + "/ja/items/" + id + ".json")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone {
		return nil, errors.New("BOOTH 上没有这个商品（可能已下架或设为不公开）")
	}
	if res.StatusCode != http.StatusOK {
		return nil, statusError(res.StatusCode)
	}
	type file struct {
		Name     string `json:"name"`
		FileSize string `json:"file_size"`
		URL      string `json:"url"`
	}
	var raw struct {
		Name        string `json:"name"`
		Price       string `json:"price"`
		Description string `json:"description"`
		Tags        []struct {
			Name string `json:"name"`
		} `json:"tags"`
		Category struct {
			Name string `json:"name"`
		} `json:"category"`
		Shop        struct {
			Name string `json:"name"`
		} `json:"shop"`
		Images []struct {
			Original string `json:"original"`
			Resized  string `json:"resized"`
		} `json:"images"`
		Variations []struct {
			Name         string `json:"name"`
			Price        int    `json:"price"`
			Status       string `json:"status"`
			EmptyStock   bool   `json:"is_empty_stock"`
			Downloadable *struct {
				Musics   []file `json:"musics"`
				NoMusics []file `json:"no_musics"`
			} `json:"downloadable"`
		} `json:"variations"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&raw) != nil {
		return nil, errors.New("BOOTH 返回的商品信息无法解析")
	}
	it := &boothFreeItem{boothOwned: boothOwned{ID: id, Title: raw.Name, Shop: raw.Shop.Name, Kinds: []string{"free"}, Files: []boothOwnedFile{}}, Price: raw.Price}
	it.Variations, it.Images = []freeVariation{}, []freeImage{}
	it.Category = raw.Category.Name
	for _, t := range raw.Tags {
		it.Tags = append(it.Tags, t.Name)
	}
	for _, img := range raw.Images {
		if !strings.HasPrefix(img.Original, "https://booth.pximg.net/") {
			continue
		}
		if it.Thumb == "" {
			it.Thumb = img.Original
		}
		if len(it.Images) < freeMaxImages {
			thumb := img.Resized
			if !strings.HasPrefix(thumb, "https://booth.pximg.net/") {
				thumb = img.Original
			}
			it.Images = append(it.Images, freeImage{Full: img.Original, Thumb: thumb})
		}
	}
	if d := []rune(strings.TrimSpace(raw.Description)); len(d) > freeMaxDesc {
		it.Desc = string(d[:freeMaxDesc]) + "…"
	} else {
		it.Desc = string(d)
	}
	seen := map[string]bool{}
	for _, v := range raw.Variations {
		fv := freeVariation{Name: strings.TrimSpace(v.Name), Price: v.Price, SoldOut: v.EmptyStock || v.Status == "sold_out"}
		if v.Price != 0 || v.Downloadable == nil {
			if v.Price != 0 {
				it.Paid++
			}
			it.Variations = append(it.Variations, fv)
			continue
		}
		for _, f := range append(v.Downloadable.NoMusics, v.Downloadable.Musics...) {
			m := freeDownloadURL.FindStringSubmatch(f.URL)
			if m == nil {
				continue
			}
			fv.Files = append(fv.Files, m[1])
			if seen[m[1]] {
				continue
			}
			seen[m[1]] = true
			it.Files = append(it.Files, boothOwnedFile{ID: m[1], Name: strings.TrimSpace(f.Name), Size: f.FileSize, Variation: m[2]})
		}
		it.Variations = append(it.Variations, fv)
	}
	return it, nil
}

// addOwnedItem：把一个商品放到这个账号清单的最前面（已有就合并来源和文件），并存盘。
func (lib *library) addOwnedItem(user string, it boothOwned) error {
	lib.boothOwnedItems(user)
	boothOwnedState.Lock()
	defer boothOwnedState.Unlock()
	st := ownedState(user)
	items := make([]boothOwned, 0, len(st.saved.Items)+1)
	merged := it
	for _, old := range st.saved.Items {
		if old.ID != it.ID {
			items = append(items, old)
			continue
		}
		merged.Kinds = old.Kinds
		if !containsString(merged.Kinds, "free") {
			merged.Kinds = append(append([]string{}, merged.Kinds...), "free")
		}
		merged.Files = append([]boothOwnedFile{}, old.Files...)
		for _, f := range it.Files {
			found := false
			for i, g := range merged.Files {
				if g.ID == f.ID {
					merged.Files[i], found = f, true
				}
			}
			if !found {
				merged.Files = append(merged.Files, f)
			}
		}
	}
	saved := boothOwnedSaved{Synced: st.saved.Synced, Items: append([]boothOwned{merged}, items...)}
	os.MkdirAll(lib.dataPath("booth-owned"), 0o700)
	if err := writeJSONAtomic(lib.ownedPath(user), saved); err != nil {
		return err
	}
	st.saved = saved
	return nil
}

// freeLookup：读商品（同一个商品 10 分钟内不重复读），记在这个账号的状态里供下载用。
func (lib *library) freeLookup(user, id string) (*boothFreeItem, error) {
	boothOwnedState.Lock()
	st := ownedState(user)
	if st.free != nil && st.free.ID == id && time.Since(st.freeAt) < 10*time.Minute {
		it := st.free
		boothOwnedState.Unlock()
		return it, nil
	}
	boothOwnedState.Unlock()
	it, err := fetchBoothFree(id)
	if err != nil {
		return nil, err
	}
	boothOwnedState.Lock()
	st.free, st.freeAt = it, time.Now()
	boothOwnedState.Unlock()
	return it, nil
}

// freeView：给页面看的免费商品（文件标上库里有没有）。
func (lib *library) freeView(it *boothFreeItem, vis *visibility) map[string]any {
	m := lib.queryMatcher()
	lib.mu.RLock()
	views := lib.boothOwnedViews([]boothOwned{it.boothOwned}, m, vis)
	lib.mu.RUnlock()
	return map[string]any{"item": views[0], "price": it.Price, "paid": it.Paid, "variations": it.Variations, "images": it.Images, "desc": it.Desc}
}

// queueBoothFree：只下载这个商品的免费文件（files 为空 = 全部）。先记进清单，下载队列从清单里取文件信息。
func (lib *library) queueBoothFree(user, id string, files []string) (int, error) {
	return lib.queueBoothFreeTo(user, id, files, false)
}

func (lib *library) queueBoothFreeTo(user, id string, files []string, existing bool) (int, error) {
	return lib.queueBoothFreeAt(user, id, files, "", existing)
}

// queueBoothFreeAt：at 见 queueOwnedDownloadsAt。
func (lib *library) queueBoothFreeAt(user, id string, files []string, at string, existing bool) (int, error) {
	it, err := lib.freeLookup(user, id)
	if err != nil {
		return 0, err
	}
	if len(it.Files) == 0 {
		return 0, errors.New("这个商品现在没有免费文件，不是免费鸡蛋")
	}
	acct := lib.boothAccount(user)
	if acct.Cookie == "" {
		return 0, errors.New("还没有填 BOOTH 登录 Cookie")
	}
	if acct.Target == "" && at == "" && !existing {
		return 0, errors.New("请先选择下载到哪个文件夹")
	}
	want := map[string]bool{}
	for _, f := range files {
		want[f] = true
	}
	var ids []string
	for _, f := range it.Files {
		if len(want) == 0 || want[f.ID] {
			ids = append(ids, f.ID)
		}
	}
	if len(ids) == 0 {
		return 0, errors.New("选的文件不在这个商品里")
	}
	if err := lib.addOwnedItem(user, it.boothOwned); err != nil {
		return 0, errors.New("保存失败：" + err.Error())
	}
	return lib.queueOwnedDownloadsAt(user, ids, at, existing)
}

/* ---------- 浏览 BOOTH 上的免费商品（VRChat 标签、价格上限 0，每页 60 个） ---------- */

// 分类就是 BOOTH 的 browse 路径名；空 = 全部
var freeCategories = []string{"3D衣装", "3Dキャラクター", "3D装飾品", "3D髪型", "3D靴", "3D小道具", "3Dテクスチャ",
	"3Dツール・システム", "3Dモーション・アニメーション", "3D環境・ワールド", "3Dモデル（その他）"}

type freeCard struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Shop  string `json:"shop"`
	ZH    string `json:"zh,omitempty"`   // 日报提供的译名
	Note  string `json:"note,omitempty"` // 部分免费商品的样品、试用等提示
	Thumb string `json:"thumb,omitempty"`
	Price string `json:"price,omitempty"` // 列表上的价格不是 0（「部分免费」模式下，标题写着無料 / Free 的）
	Owned bool   `json:"owned,omitempty"` // 在自己的已购 / 免费清单里
	Have  bool   `json:"have,omitempty"`  // 库里有素材绑着这个商品
}

type freePage struct {
	Cards []freeCard `json:"cards"`
	Total int        `json:"total"` // 「23,245件」
	Pages int        `json:"pages"`
	At    time.Time  `json:"-"` // 这一页是什么时候从 BOOTH 读的（机器人接口要报给对方）
}

// 「部分免费」：BOOTH 算商品价格时不算免费版本（「¥ 300~」，只有一个版本限时免费），按价格上限 0 筛不出来。
// 这时改搜标题写着「無料」或「Free」的商品，不限价格；价格不是 0 的要标题里真有这个词（排除只在介绍里提到的），点开再确认有没有免费版本。
var freeModes = map[string]string{"": "", "muryo": "無料", "free": "free"}

var (
	freeTitleWord = regexp.MustCompile(`(?i)無料|free`)
	freeNotFree   = regexp.MustCompile(`(?i)無料(アップデート|アプデ|配布中止|期間終了)|free\s*update`) // 免费更新不是免费商品
	freeTotal     = regexp.MustCompile(`対象商品\s*([\d,]{1,12})\s*件`)                   // 「対象商品 161 件」
	freeTotalAlt  = regexp.MustCompile(`([\d,]{1,12})(?:点を通販|件)`)                    // 网页标题「…161点を通販できる!」等
	freePageLink  = regexp.MustCompile(`[?&;]page=(\d{1,5})`)
)

// parseFreePage：列表页里的商品卡片（价格为 0 的；partial 时也要标题写着無料 / Free 的）、总件数和最大页码。
func parseFreePage(page string, partial bool) freePage {
	out := freePage{Cards: []freeCard{}, Pages: 1}
	seen := map[string]bool{}
	for _, chunk := range cardSplit.Split(page, -1)[1:] {
		id := cardID.FindStringSubmatch(chunk)
		if id == nil || seen[id[1]] {
			continue
		}
		c := freeCard{ID: id[1]}
		if m := cardTitle.FindStringSubmatch(chunk); m != nil {
			c.Name = strings.TrimSpace(html.UnescapeString(m[1]))
		}
		if p := cardPrice.FindStringSubmatch(chunk); p != nil && p[1] != "0" {
			if !partial || !freeTitleWord.MatchString(freeNotFree.ReplaceAllString(c.Name, "")) {
				continue
			}
			c.Price = "¥ " + commaInt(atoiSafe(p[1])) + "~"
		}
		seen[id[1]] = true
		if m := cardShop.FindStringSubmatch(chunk); m != nil {
			c.Shop = strings.TrimSpace(html.UnescapeString(m[1]))
		}
		if m := cardImage.FindStringSubmatch(chunk); m != nil {
			c.Thumb = m[1]
		}
		out.Cards = append(out.Cards, c)
	}
	m := freeTotal.FindStringSubmatch(page)
	if m == nil {
		m = freeTotalAlt.FindStringSubmatch(page)
	}
	if m != nil {
		out.Total = atoiSafe(strings.ReplaceAll(m[1], ",", ""))
	}
	for _, m := range freePageLink.FindAllStringSubmatch(page, -1) {
		if n := atoiSafe(m[1]); n > out.Pages && n <= 2000 {
			out.Pages = n
		}
	}
	return out
}

// freeListURL：分类、关键词、排序（new = 新到旧，空 = BOOTH 默认的人气顺序）、模式（见 freeModes）和页码拼成列表地址。
func freeListURL(cat, q, sort, mode string, page int) (string, error) {
	word, ok := freeModes[mode]
	if !ok {
		return "", errors.New("未知模式")
	}
	path := "/ja/items"
	if cat != "" {
		if !containsString(freeCategories, cat) {
			return "", errors.New("未知分类")
		}
		path = "/ja/browse/" + url.PathEscape(cat)
	}
	v := url.Values{}
	v.Set("tags[]", "VRChat")
	q = strings.TrimSpace(q)
	if len([]rune(q)) > 100 {
		return "", errors.New("关键词太长")
	}
	if word == "" {
		v.Set("max_price", "0")
	} else {
		q = strings.TrimSpace(word + " " + q)
	}
	switch {
	case q == "":
	case cat == "":
		// 不能用 /ja/items?q=：BOOTH 会跳转到 /ja/search/<词>，跳转时把 page 丢掉，翻到哪页都是第 1 页
		path = "/ja/search/" + url.PathEscape(strings.ReplaceAll(q, "/", " "))
	default:
		v.Set("q", q) // /ja/browse/<分类>?q= 不跳转，页码有效
	}
	if sort == "new" {
		v.Set("sort", "new")
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	return ownedDownloadBase + path + "?" + v.Encode(), nil
}

var freeListCache = struct {
	sync.Mutex
	pages map[string]freeListCached
}{pages: map[string]freeListCached{}}

type freeListCached struct {
	at   time.Time
	page freePage
}

// browseFree：读一页免费商品（同一页 10 分钟内不重复读），标上自己领过的和库里有的。
func (lib *library) browseFree(user string, vis *visibility, cat, q, sort, mode string, page int) (freePage, error) {
	return lib.browseFreeSince(user, vis, cat, q, sort, mode, page, time.Time{})
}

// browseFreeSince：缓存比 since 早的也重新读（机器人查「今天」时，跨了日本时间零点的旧缓存不能当今天的用）。
func (lib *library) browseFreeSince(user string, vis *visibility, cat, q, sort, mode string, page int, since time.Time) (freePage, error) {
	if page < 1 {
		page = 1
	}
	link, err := freeListURL(cat, q, sort, mode, page)
	if err != nil {
		return freePage{}, err
	}
	freeListCache.Lock()
	cached, ok := freeListCache.pages[link]
	freeListCache.Unlock()
	if !ok || time.Since(cached.at) > 10*time.Minute || cached.at.Before(since) {
		res, err := boothGet(link)
		if err != nil {
			return freePage{}, err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return freePage{Cards: []freeCard{}, Pages: 1}, nil
		}
		if res.StatusCode != http.StatusOK {
			return freePage{}, statusError(res.StatusCode)
		}
		if err != nil {
			return freePage{}, err
		}
		cached = freeListCached{at: time.Now(), page: parseFreePage(string(body), mode != "")}
		cached.page.At = cached.at
		freeListCache.Lock()
		if len(freeListCache.pages) > 200 {
			freeListCache.pages = map[string]freeListCached{}
		}
		freeListCache.pages[link] = cached
		freeListCache.Unlock()
	}
	return lib.markFreePage(user, vis, cached.page), nil
}

// 不把账号的领取记录和可见素材写回公开索引缓存。
func (lib *library) markFreePage(user string, vis *visibility, out freePage) freePage {
	out.Cards = append([]freeCard{}, out.Cards...)
	owned := map[string]bool{}
	for _, it := range lib.boothOwnedItems(user).Items {
		owned[it.ID] = true
	}
	have := map[string]bool{}
	lib.mu.RLock()
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if item.Booth != "" && (vis == nil || vis.allows(lib, item)) {
				have[item.Booth] = true
			}
		}
	}
	lib.mu.RUnlock()
	for i := range out.Cards {
		out.Cards[i].Owned, out.Cards[i].Have = owned[out.Cards[i].ID], have[out.Cards[i].ID]
	}
	return out
}
