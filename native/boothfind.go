package main

import (
	"encoding/json"
	"fmt"
	"html"
	"image"
	"io"
	"math/bits"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// 在 BOOTH 上找：没有商品号（或认错了）的素材，按标题搜 BOOTH，列出候选（商品图、商品名、店铺、价格），
// 并把本地封面和候选的商品图做感知哈希比对，标出「封面一致」。由用户确认后绑定；也可以直接粘贴链接或商品号。
// 绑定记在应用设置里，按第一个压缩包的文件名 + 大小认素材（移动、改文件夹名后仍认得），
// 之后按平常流程补资料、补图、写回下载说明——说明里带商品链接，应用数据丢了也能从说明读回。

type boothCandidate struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Shop       string   `json:"shop"`
	shopURL    string
	Price      string   `json:"price"`
	URL        string   `json:"url"`
	Thumb      string   `json:"thumb"`
	CoverDist  int      `json:"coverDist"` // 本地封面与商品图最接近的哈希距离（0–64）；-1 没法比
	CoverMatch bool     `json:"coverMatch"`
	TitleScore float64  `json:"titleScore"` // 0–1
	Current    bool     `json:"current,omitempty"`
	images     []string // 卡片里的商品图（缩略图）
}

const (
	coverMatchMax   = 10 // 64 位哈希里不超过 10 位不同算同一张图
	searchMaxCards  = 10 // 比封面 / 给用户看的候选数
	searchPageCards = 60 // 一页搜索结果全读进来，按名字排序后再取前 searchMaxCards 个
	searchMaxImages = 3
)

var (
	cardSplit   = regexp.MustCompile(`<li class="item-card[ "]`)
	cardID      = regexp.MustCompile(`data-product-id="(\d+)"`)
	cardPrice   = regexp.MustCompile(`data-product-price="(\d+)"`)
	cardTitle   = regexp.MustCompile(`item-card__title-anchor[^>]*>([^<]*)<`)
	cardShop    = regexp.MustCompile(`item-card__shop-name">([^<]*)<`)
	cardImage   = regexp.MustCompile(`data-original="(https://booth\.pximg\.net/[^"]+)"`)
	bindPattern = regexp.MustCompile(`^\s*(\d{4,9})\s*$`)
)

// parseBoothSearch 从 BOOTH 搜索结果页里取商品卡片。
func parseBoothSearch(page string) []boothCandidate {
	var out []boothCandidate
	seen := map[string]bool{}
	for _, chunk := range cardSplit.Split(page, -1)[1:] {
		id := cardID.FindStringSubmatch(chunk)
		if id == nil || seen[id[1]] {
			continue
		}
		seen[id[1]] = true
		c := boothCandidate{ID: id[1], URL: "https://booth.pm/ja/items/" + id[1], CoverDist: -1}
		if m := cardTitle.FindStringSubmatch(chunk); m != nil {
			c.Name = strings.TrimSpace(html.UnescapeString(m[1]))
		}
		if m := cardShop.FindStringSubmatch(chunk); m != nil {
			c.Shop = strings.TrimSpace(html.UnescapeString(m[1]))
		}
		if m := cardPrice.FindStringSubmatch(chunk); m != nil {
			c.Price = "¥ " + commaInt(atoiSafe(m[1]))
		}
		for _, m := range cardImage.FindAllStringSubmatch(chunk, -1) {
			if !containsString(c.images, m[1]) && len(c.images) < searchMaxImages {
				c.images = append(c.images, m[1])
			}
		}
		if len(c.images) > 0 {
			c.Thumb = c.images[0]
		}
		out = append(out, c)
		if len(out) >= searchPageCards {
			break
		}
	}
	return out
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// parseBoothRef 接受商品号或任何带 /items/<号> 的 BOOTH 链接。
func parseBoothRef(s string) string {
	if m := bindPattern.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	if m := boothURL.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// titleKey：比较标题用，只留字母、数字和文字。
func titleKey(s string) []rune {
	var out []rune
	for _, r := range foldText(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, r)
		}
	}
	return out
}

// titleScore：本地标题整段出现在商品名里算 1，否则按相邻两字（bigram）的重合程度。
func titleScore(local, remote string) float64 {
	a, b := titleKey(local), titleKey(remote)
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if strings.Contains(string(b), string(a)) {
		return 1
	}
	if len(a) < 2 || len(b) < 2 {
		return 0
	}
	grams := map[string]int{}
	for i := 0; i+1 < len(a); i++ {
		grams[string(a[i:i+2])]++
	}
	hit := 0
	for i := 0; i+1 < len(b); i++ {
		g := string(b[i : i+2])
		if grams[g] > 0 {
			grams[g]--
			hit++
		}
	}
	// 以本地标题为准：本地标题的字大多出现在商品名里就算像（商品名常带「〇〇アバター対応」等后缀）
	return float64(hit) / float64(len(a)-1)
}

// wordScore：按词比。本地标题里每个 3 字以上的词，商品名里出现了、有拼写相近的词（错一个字、两个字对调；
// 8 字以上允许错两个），或者就是店铺名，算对上；返回对上的比例。
// 「WishList Cosmi」对 WishList 店的「♡~ Comsi Hair ~♡」得 1，对同店别的商品得 0.5。
func wordScore(local string, c boothCandidate) float64 {
	shop := string(titleKey(c.Shop))
	whole := string(titleKey(c.Name))
	var remote [][]rune
	for _, w := range strings.Fields(plainQuery(c.Name)) {
		if k := titleKey(w); len(k) >= 3 {
			remote = append(remote, k)
		}
	}
	total, hit := 0, 0
	for _, w := range strings.Fields(plainQuery(local)) {
		k := titleKey(w)
		if len(k) < 3 {
			continue
		}
		total++
		if string(k) == shop || strings.Contains(whole, string(k)) {
			hit++
			continue
		}
		allow := 1
		if len(k) >= 8 {
			allow = 2
		}
		for _, r := range remote {
			if len(k) >= 4 && editDistance(k, r) <= allow {
				hit++
				break
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float64(hit) / float64(total)
}

// editDistance：增、删、改一个字或相邻两字对调各算 1（OSA 距离）。
func editDistance(a, b []rune) int {
	if d := len(a) - len(b); d > 2 || d < -2 {
		return 3
	}
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}

// matchScore：候选和本地标题有多像（0–1），取整段比较和按词比较里高的那个。
func matchScore(local string, c boothCandidate) float64 {
	return max(titleScore(local, c.Name), wordScore(local, c))
}

// rankCands：一页搜索结果里，名字像（≥ 0.5）的按像的程度排到前面，其余保持 BOOTH 的顺序；只留前 searchMaxCards 个。
// 搜店铺名、搜得太宽时，要找的商品常常不在前十个里。
func rankCands(local string, cands []boothCandidate) []boothCandidate {
	for i := range cands {
		cands[i].TitleScore = matchScore(local, cands[i])
	}
	var near, rest []boothCandidate
	for _, c := range cands {
		if c.TitleScore >= 0.5 {
			near = append(near, c)
		} else {
			rest = append(rest, c)
		}
	}
	sort.SliceStable(near, func(i, j int) bool { return near[i].TitleScore > near[j].TitleScore })
	out := append(near, rest...)
	if len(out) > searchMaxCards {
		out = out[:searchMaxCards]
	}
	return out
}

// dHash：缩成 9×8 灰度（按块取平均），比较左右相邻的明暗，得到 64 位指纹。
func dHash(img image.Image) uint64 {
	const w, h = 9, 8
	b := img.Bounds()
	var sum [h][w]float64
	var cnt [h][w]int
	stepX, stepY := max(1, b.Dx()/240), max(1, b.Dy()/240)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		gy := (y - b.Min.Y) * h / b.Dy()
		for x := b.Min.X; x < b.Max.X; x += stepX {
			gx := (x - b.Min.X) * w / b.Dx()
			r, g, bl, _ := img.At(x, y).RGBA()
			sum[gy][gx] += 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bl)
			cnt[gy][gx]++
		}
	}
	var hash uint64
	for y := 0; y < h; y++ {
		for x := 0; x+1 < w; x++ {
			hash <<= 1
			if sum[y][x]/float64(max(1, cnt[y][x])) > sum[y][x+1]/float64(max(1, cnt[y][x+1])) {
				hash |= 1
			}
		}
	}
	return hash
}

type subImager interface {
	SubImage(r image.Rectangle) image.Image
}

// coverHashes：整张图一个指纹；不是正方形的再加一个居中正方形的（BOOTH 缩略图是裁成正方形的）。
func coverHashes(img image.Image) []uint64 {
	hashes := []uint64{dHash(img)}
	b := img.Bounds()
	if s, ok := img.(subImager); ok && b.Dx() != b.Dy() {
		side := min(b.Dx(), b.Dy())
		x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
		hashes = append(hashes, dHash(s.SubImage(image.Rect(x0, y0, x0+side, y0+side))))
	}
	return hashes
}

func (lib *library) localCoverHashes(item *Item) []uint64 {
	if item.Cover == "" {
		return nil
	}
	file, _, ok := lib.resolveFile(item.ID, item.Cover)
	if !ok {
		return nil
	}
	handle, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer handle.Close()
	config, _, err := image.DecodeConfig(handle)
	if err != nil || config.Width*config.Height > maxThumbPixels {
		return nil
	}
	if _, err := handle.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	thumbSlots <- struct{}{}
	defer func() { <-thumbSlots }()
	img, _, err := image.Decode(handle)
	if err != nil {
		return nil
	}
	return coverHashes(img)
}

// fetchThumbHash 下载 BOOTH 搜索结果里的缩略图（300px，图片服务器上的静态文件）算指纹。
func fetchThumbHash(src string) (uint64, bool) {
	request, err := http.NewRequest(http.MethodGet, src, nil)
	if err != nil {
		return 0, false
	}
	request.Header.Set("User-Agent", boothUserAgent)
	request.Header.Set("Referer", "https://booth.pm/")
	response, err := boothClient.Do(request)
	if err != nil {
		return 0, false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, false
	}
	img, _, err := image.Decode(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return 0, false
	}
	return dHash(img), true
}

// compareCovers 给每个候选算与本地封面最接近的距离；同时最多 4 个下载。
func compareCovers(local []uint64, cands []boothCandidate) {
	if len(local) == 0 {
		return
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range cands {
		for _, src := range cands[i].images {
			wg.Add(1)
			go func(c *boothCandidate, src string) {
				defer wg.Done()
				slots <- struct{}{}
				h, ok := fetchThumbHash(src)
				<-slots
				if !ok {
					return
				}
				best := 64
				for _, l := range local {
					best = min(best, bits.OnesCount64(l^h))
				}
				thumbMu.Lock()
				if c.CoverDist < 0 || best < c.CoverDist {
					c.CoverDist = best
				}
				thumbMu.Unlock()
			}(&cands[i], src)
		}
	}
	wg.Wait()
	for i := range cands {
		cands[i].CoverMatch = cands[i].CoverDist >= 0 && cands[i].CoverDist <= coverMatchMax
	}
}

var thumbMu sync.Mutex

const (
	deepCoverCands  = 2  // 每次最多给几个名字很像的候选翻商品页
	deepCoverImages = 16 // 商品页最多比前几张图
)

// deepCovers：名字很像（≥ 0.8）、比过的几张图却都对不上封面的候选，取商品页的图片（最多 deepCoverImages 张）再比一次。
// 本地封面常常是某个模型的版本图（商品页的第 2、第 5 张），不是商品首图，搜索结果卡片只带前三张。
// 每次最多翻 deepCoverCands 个候选；商品页走 boothGet（和其他 BOOTH 访问共用节奏），图片取 300px 缩略图。
func deepCovers(local []uint64, cands []boothCandidate, title string) error {
	if len(local) == 0 {
		return nil
	}
	checked := 0
	for i := range cands {
		c := &cands[i]
		if c.CoverMatch || checked >= deepCoverCands || matchScore(title, *c) < 0.8 {
			continue
		}
		checked++
		card, err := boothCardByID(c.ID, deepCoverImages)
		if err != nil {
			return err
		}
		if card == nil {
			continue
		}
		seen := map[string]bool{}
		for _, src := range c.images {
			seen[path.Base(src)] = true
		}
		var more []string
		for _, src := range card.images {
			if !seen[path.Base(src)] {
				more = append(more, smallBoothImage(src))
			}
		}
		if len(more) == 0 {
			continue
		}
		one := []boothCandidate{*c}
		one[0].images = more
		compareCovers(local, one)
		c.images = append(c.images, more...)
		c.CoverDist, c.CoverMatch = one[0].CoverDist, one[0].CoverMatch
	}
	return nil
}

// smallBoothImage：商品图换成图片服务器上的 300px 缩略图（和搜索结果卡片里的一样），比封面用不着原图。
func smallBoothImage(src string) string {
	const host = "https://booth.pximg.net/"
	if rest, ok := strings.CutPrefix(src, host); ok && !strings.HasPrefix(rest, "c/") {
		return host + "c/300x300_a2_g5/" + rest
	}
	return src
}

func searchBooth(query string) ([]boothCandidate, error) {
	return searchBoothForAudience(query, true)
}

func searchBoothForAudience(query string, includeAdult bool) ([]boothCandidate, error) {
	// adult=include：BOOTH 搜索默认隐藏成人商品（光有 adult=t 的 Cookie 不够），不加就永远搜不到 R18 素材
	raw := "https://booth.pm/ja/search/" + url.PathEscape(query)
	if includeAdult {
		raw += "?adult=include"
	}
	response, err := boothGet(raw)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, statusError(response.StatusCode)
	}
	page, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return parseBoothSearch(string(page)), nil
}

// handleBoothSearch：GET /api/booth-search?id=素材&q=搜索词（可省略）
func (lib *library) handleBoothSearch(w http.ResponseWriter, r *http.Request) {
	vis := lib.visibilityFor(r)
	lib.mu.RLock()
	item := lib.item(r.URL.Query().Get("id"))
	visible := vis.allows(lib, item)
	lib.mu.RUnlock()
	if item == nil || !visible {
		writeJSON(w, 404, map[string]string{"error": "素材已不存在，请刷新后重试"})
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	queries := lib.searchQueries(item)
	// 用的是建议的搜索词（没改过）时，搜不到就接着试其他几个；自己改过的只搜那一个
	tries := []string{query}
	if len(queries) > 0 && (query == "" || query == queries[0]) {
		query, tries = queries[0], queries
	}
	// suggest=1：只给建议的搜索词（窗口打开时填进搜索框），不访问 BOOTH，等用户确认后再搜
	if r.URL.Query().Get("suggest") == "1" {
		writeJSON(w, 200, map[string]string{"query": query})
		return
	}
	if query == "" {
		writeJSON(w, 400, map[string]string{"error": "请输入搜索词"})
		return
	}
	var (
		local []uint64
		wg    sync.WaitGroup
	)
	wg.Add(1)
	go func() { defer wg.Done(); local = lib.localCoverHashes(item) }()
	title := query
	if len(queries) > 0 {
		title = queries[0]
	}
	var cands []boothCandidate
	var err error
	includeAdult := vis == nil || !vis.streamer
	for _, q := range tries {
		if cands, err = searchBoothForAudience(q, includeAdult); err != nil || len(cands) > 0 {
			query = q
			break
		}
	}
	if err == nil && len(cands) == 0 {
		// 标题太长搜不到时，用前三个词再搜一次
		if words := strings.Fields(query); len(words) > 3 {
			query = strings.Join(words[:3], " ")
			cands, err = searchBoothForAudience(query, includeAdult)
		}
	}
	cands = rankCands(title, cands)
	// 文件名里带商品号的：对应的商品放在最前面（搜索结果里已有的不重复）
	if err == nil {
		var ids []boothCandidate
		ids, err = idCandidates(item)
		for _, c := range ids {
			dup := false
			for _, o := range cands {
				dup = dup || o.ID == c.ID
			}
			if !dup {
				cands = append([]boothCandidate{c}, cands...)
			}
		}
	}
	wg.Wait()
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	if vis != nil && vis.streamer {
		lib.mu.RLock()
		visible := cands[:0]
		for _, candidate := range cands {
			if vis.streamBoothVisible(lib, candidate.ID, candidate.Name) {
				visible = append(visible, candidate)
			}
		}
		cands = visible
		lib.mu.RUnlock()
	}
	compareCovers(local, cands)
	if err := deepCovers(local, cands, title); err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	for i := range cands {
		cands[i].TitleScore = matchScore(title, cands[i])
		cands[i].Current = cands[i].ID == item.Booth
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].CoverMatch != cands[j].CoverMatch {
			return cands[i].CoverMatch
		}
		return cands[i].TitleScore > cands[j].TitleScore+0.2
	})
	if cands == nil {
		cands = []boothCandidate{}
	}
	writeJSON(w, 200, map[string]any{"query": query, "results": cands, "hasCover": len(local) > 0})
}

// bindKey：有压缩包的按第一个压缩包的文件名 + 大小（与入库时间认素材的方法相同），否则按素材 ID。
func bindKey(item *Item) string {
	if key := contentKey(item); key != "" {
		return key
	}
	return "id:" + item.ID
}

// applyBinds：扫描完装入索引时，用手动绑定的商品号覆盖自动识别的。调用方持有写锁。
func (lib *library) applyBinds(items []*Item) {
	if len(lib.settings.BoothBinds) == 0 && len(lib.settings.ImportBindings) == 0 {
		return
	}
	for _, item := range items {
		if id := lib.settings.BoothBinds[bindKey(item)]; id != "" {
			item.Booth = id
		} else if id := lib.settings.ImportBindings[importBindingKey(item)]; id != "" {
			item.Booth = id
		}
	}
}

// handleBoothBind：POST /api/booth-bind {id, booth}；booth 为商品号或链接，空字符串表示解除绑定。
func (lib *library) handleBoothBind(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		ID       string `json:"id"`
		Booth    string `json:"booth"`
		Rename   bool   `json:"rename"`   // 顺便把文件改成「商品号 商品名」（需要「整理」权限）
		SyncName bool   `json:"syncName"` // 只修正当前绑定的文件名
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	booth := ""
	if strings.TrimSpace(body.Booth) != "" {
		if booth = parseBoothRef(body.Booth); booth == "" {
			writeJSON(w, 400, map[string]string{"error": "认不出商品号：请粘贴 BOOTH 商品链接（…/items/数字）或直接输入商品号"})
			return
		}
	}
	rename := booth != "" && body.Rename && lib.canOrganize(r)
	lib.mu.Lock()
	item := lib.item(body.ID)
	if item == nil || !lib.visibilityFor(r).allows(lib, item) {
		lib.mu.Unlock()
		writeJSON(w, 404, map[string]string{"error": "素材已不存在，请刷新后重试"})
		return
	}
	key := bindKey(item)
	previous := item.Booth
	if body.SyncName && (!rename || booth != previous) {
		lib.mu.Unlock()
		writeJSON(w, 409, map[string]string{"error": "无法同步这个绑定的文件名，请刷新详情并核对商品号和整理权限"})
		return
	}
	if booth == "" {
		delete(lib.settings.ImportBindings, importBindingKey(item))
		delete(lib.settings.BoothBinds, key)
		if rev, ok := lib.settings.SourceReviews[key]; ok {
			rev.Confirmed = ""
			lib.settings.SourceReviews[key] = rev
		}
	} else if !body.SyncName {
		if rev, ok := lib.settings.SourceReviews[key]; ok && rev.Confirmed != "" && previous != booth {
			rev.Confirmed = ""
			lib.settings.SourceReviews[key] = rev
			item.Source = nil
		}
		if lib.settings.BoothBinds == nil {
			lib.settings.BoothBinds = map[string]string{}
		}
		lib.settings.BoothBinds[key] = booth
		item.Booth = booth
	}
	if rename {
		lib.holdForRenameLocked(item.ID)
	}
	lib.mu.Unlock()
	if !body.SyncName {
		if err := lib.saveSettings(); err != nil {
			if rename {
				lib.releaseRename(item.ID)
			}
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
	}
	// 换绑 / 解除：先删掉按旧商品号写的下载说明资料和下载的商品图
	var purged boothPurge
	if previous != "" && previous != booth {
		purged = lib.purgeBoothData(item, previous)
	}
	if booth == "" {
		lib.note(r, "bind", "解除「"+item.Title+"」的 Booth 号 "+previous+purgeText(purged))
		// 解除后回到自动识别：重新扫描一次
		go lib.rescan()
		writeJSON(w, 200, map[string]any{"ok": true, "unbound": true, "purged": purged})
		return
	}
	if !body.SyncName {
		lib.products.scheduleClean()
		lib.touchMatch(key)
	}
	needsScan := purged.Images > 0 || purged.Note
	defer func() {
		if needsScan {
			lib.scheduleUploadRescan() // 取商品名、改文件完成后再扫描。
		}
	}()
	if previous != "" && previous != booth {
		lib.note(r, "bind", "把「"+item.Title+"」的 Booth 号从 "+previous+" 换成 "+booth+purgeText(purged))
		lib.contrib(r, "bind", "改正「"+item.Title+"」的 Booth 号", lib.contribs.pts("bind"), []string{"bind:" + bindKey(item)}, nil)
	} else if previous != booth {
		lib.note(r, "bind", "给「"+item.Title+"」绑定 Booth 号 "+booth)
		lib.contrib(r, "bind", "给「"+item.Title+"」绑定 Booth 号", lib.contribs.pts("bind"), []string{"bind:" + bindKey(item)}, nil)
	}
	var renameError string
	if rename {
		name, err := lib.boothNameForRename(booth)
		if err != nil {
			lib.releaseRename(item.ID)
			writeJSON(w, 200, map[string]any{"ok": true, "booth": booth, "purged": purged, "renameError": err.Error()})
			go lib.rematch()
			return
		}
		done, skipped, err := lib.renameForBooth([]boothRenameReq{{item: item, booth: booth, name: name}})
		if len(done) > 0 {
			lib.tagMoves(r, renameBatchIDs(done)...)
			lib.note(r, "rename", "按 BOOTH 商品名改名为「"+done[0].NewName+"」")
			lib.carryKeys(done, map[string]string{item.ID: booth})
			lib.queueRefresh(done[0].newKey, booth)
			needsScan = true
			writeJSON(w, 200, map[string]any{"ok": true, "booth": booth, "renamed": done[0].NewName, "purged": purged})
			return
		}
		lib.releaseRename(item.ID)
		if err != nil {
			renameError = err.Error()
		} else if len(skipped) > 0 {
			renameError = skipped[0]
		} else if previous == booth {
			writeJSON(w, 200, map[string]any{"ok": true, "booth": booth, "nameInSync": true})
			return
		}
	}
	result, err := lib.refreshBooth(item)
	if err != nil {
		// 绑定已保存，只是这次没抓到资料；后台会照常重试
		writeJSON(w, 200, map[string]any{"ok": true, "booth": booth, "fetchError": err.Error(), "renameError": renameError, "purged": purged})
		go lib.rematch()
		return
	}
	result["booth"], result["purged"], result["renameError"] = booth, purged, renameError
	writeJSON(w, 200, result)
}

// readsNotes：读包里说明文件找商品号的压缩包（ZIP、RAR）；7z 多为固实压缩，读一个文件要解出前面的全部，不读。
func readsNotes(name string) bool {
	lower := strings.ToLower(name)
	return listable(name) && (strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".rar"))
}

// applyArchiveBooth：文件名和下载说明里都没有商品号的素材，用压缩包里说明文件写的商品号（见 archiveBooth）。
// 不用的情况：几个压缩包写的不一样；是某个模型本体的商品号；同一个号出现在 3 个以上不同标题的素材里
// （多半是说明里写的对应模型或着色器的链接）。调用方持有写锁。
func (lib *library) applyArchiveBooth(items []*Item) int {
	if len(lib.listings) == 0 {
		return 0
	}
	bodies := map[string]bool{}
	for _, item := range items {
		if item.Booth != "" {
			if category, model := lib.itemCategory(item); model != "" && category == "本体" {
				bodies[item.Booth] = true
			}
		}
	}
	found := map[*Item]string{}
	titles := map[string]map[string]bool{}
	for _, item := range items {
		if item.Booth != "" || lib.confirmedSource(item) != nil || item.Root >= len(lib.rootPaths()) {
			continue
		}
		base := displayPath(lib.rootPaths()[item.Root], item.Base)
		id := ""
		for _, f := range item.Files {
			entry := lib.listings[filepath.Join(base, f.Name)]
			if entry == nil || entry.Booth == "" {
				continue
			}
			if id != "" && id != entry.Booth {
				id = ""
				break
			}
			id = entry.Booth
		}
		if id == "" || bodies[id] {
			continue
		}
		found[item] = id
		if titles[id] == nil {
			titles[id] = map[string]bool{}
		}
		titles[id][string(titleKey(cleanTitle(item.Title)))] = true
	}
	n := 0
	for item, id := range found {
		if len(titles[id]) < 3 {
			item.Booth = id
			n++
		}
	}
	return n
}

func (lib *library) applyArchiveBoothLocked() {
	lib.mu.Lock()
	if lib.index != nil {
		lib.applyArchiveBooth(lib.index.Items)
	}
	lib.mu.Unlock()
}

func purgeText(p boothPurge) string {
	switch {
	case p.Images > 0 && p.Note:
		return fmt.Sprintf("，删掉了旧的 %d 张商品图和下载说明里的旧资料", p.Images)
	case p.Images > 0:
		return fmt.Sprintf("，删掉了旧的 %d 张商品图", p.Images)
	case p.Note:
		return "，删掉了下载说明里的旧资料"
	}
	return ""
}
