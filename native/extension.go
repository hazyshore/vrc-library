package main

// 扩展查询协议：只读本地索引，不抓商品页、不补资料、不改变绑定。
import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const extensionProtocol = 1

type extensionSource struct {
	Platform string `json:"platform"`
	URL      string `json:"url"`
}

type extensionMatch struct {
	ItemID        string           `json:"itemId"`
	Name          string           `json:"name"`
	Kind          string           `json:"kind"`
	MatchKind     string           `json:"matchKind"` // confirmed | candidate | name
	MatchedName   string           `json:"matchedName,omitempty"`
	NameScore     int              `json:"nameScore,omitempty"` // 排序分，不是拥有概率
	CategoryRef   string           `json:"categoryRef"`
	CategoryLabel string           `json:"categoryLabel"`
	Avatars       []string         `json:"avatars"`
	Versions      []string         `json:"versions"` // 仅从本地标题/文件名提取
	FileNames     []string         `json:"fileNames"`
	FileCount     int              `json:"fileCount"`
	ThumbnailURL  string           `json:"thumbnailUrl,omitempty"`
	LibraryURL    string           `json:"libraryUrl"`
	Source        *extensionSource `json:"source,omitempty"` // 素材现有的已绑定/已确认来源
}

type extensionLookup struct {
	ProtocolVersion int              `json:"protocolVersion"`
	Source          *extensionSource `json:"source,omitempty"`
	Name            string           `json:"name,omitempty"`
	Status          string           `json:"status"`
	Matches         []extensionMatch `json:"matches"`
	Total           int              `json:"total"`
	Offset          int              `json:"offset"`
	Limit           int              `json:"limit"`
	HasMore         bool             `json:"hasMore"`
	Scanning        bool             `json:"scanning"`
	IndexUpdated    int64            `json:"indexUpdated"`
	// 名字像、但已确认是另一个商品的本地素材有几个（不列出，也不算「疑似已有」）
	OtherProducts int `json:"otherProducts,omitempty"`
}

func (lib *library) handleExtension(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	batch := r.URL.Path == "/api/extension/lookup-batch"
	if want := map[bool]string{true: http.MethodPost, false: http.MethodGet}[batch]; r.Method != want {
		w.Header().Set("Allow", want)
		writeJSON(w, 405, map[string]string{"error": "需要 " + want})
		return
	}
	switch r.URL.Path {
	case "/api/extension/info", "/api/extension/lookup", "/api/extension/lookup-batch":
	default:
		writeJSON(w, 404, map[string]string{"error": "扩展接口不存在"})
		return
	}
	// 管理员在「设置 → 浏览器扩展」里可以整体关掉，或者不给访客用
	cfg := extensionSettings.get()
	user := currentUser(r)
	if cfg.Disabled {
		writeJSON(w, 403, map[string]any{"error": "管理员关闭了浏览器扩展查询", "disabled": true})
		return
	}
	if cfg.NoGuests && user != nil && user.Role == roleGuest {
		writeJSON(w, 403, map[string]any{"error": "管理员没有开放访客使用浏览器扩展", "disabled": true})
		return
	}
	switch r.URL.Path {
	case "/api/extension/info":
		writeJSON(w, 200, map[string]any{
			"protocolVersion": extensionProtocol, "libraryVersion": version,
			"authentication": "session", "readOnly": true, "productSupplement": true, "productAssist": true,
			"capabilities": []string{"source_lookup", "name_lookup", "item_links", "batch_lookup"},
			"platforms":    []string{"booth", "gumroad", "jinxxy", "payhip", "itch.io", "other_https"},
			"maxLimit":     50, "maxBatch": extensionMaxBatch, "nameMatch": cfg.nameMode(),
		})
		extensionUsage.record(user, r, 0)
	case "/api/extension/lookup":
		lib.handleExtensionLookup(w, r, cfg.nameMode())
		extensionUsage.record(user, r, 1)
	case "/api/extension/lookup-batch":
		if n := lib.handleExtensionBatch(w, r, cfg.nameMode()); n > 0 {
			extensionUsage.record(user, r, n)
		}
	}
}

func extensionPageInt(q url.Values, key string, fallback, max int) (int, bool) {
	if !q.Has(key) {
		return fallback, true
	}
	n, err := strconv.Atoi(q.Get(key))
	return n, err == nil && n >= 0 && n <= max && (key != "limit" || n > 0)
}

// extensionRequest：一个查询（商品链接和 / 或名称）检查后的样子。
type extensionRequest struct {
	source    *extensionSource
	name      string // 原名称
	queryName string // 规范化后的名称（空表示不按名称找）
}

// parseExtensionRequest：检查商品链接和名称；不对时返回给扩展看的说明。
func parseExtensionRequest(ref, name string) (extensionRequest, string) {
	name, ref = strings.TrimSpace(name), strings.TrimSpace(ref)
	if ref == "" && name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 256 {
		return extensionRequest{}, "需要商品链接或名称（名称最多 256 字）"
	}
	req := extensionRequest{name: name}
	if ref != "" {
		platform, canonical, err := canonicalSource(ref)
		if err != nil {
			return extensionRequest{}, err.Error()
		}
		req.source = &extensionSource{platform, canonical}
	}
	req.queryName = extensionNameKey(name)
	if name != "" && utf8.RuneCountInString(strings.ReplaceAll(req.queryName, " ", "")) < 2 {
		return extensionRequest{}, "名称需要至少两个有效文字或数字"
	}
	return req, ""
}

func (lib *library) handleExtensionLookup(w http.ResponseWriter, r *http.Request, mode string) {
	q := r.URL.Query()
	req, bad := parseExtensionRequest(q.Get("url"), q.Get("name"))
	if bad != "" {
		writeJSON(w, 400, map[string]string{"error": bad})
		return
	}
	offset, okOffset := extensionPageInt(q, "offset", 0, 1000000)
	limit, okLimit := extensionPageInt(q, "limit", 20, 50)
	if !okOffset || !okLimit {
		writeJSON(w, 400, map[string]string{"error": "offset 需为非负整数；limit 需为 1–50"})
		return
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		writeJSON(w, 503, map[string]string{"error": "素材索引尚未准备好，请稍后重试"})
		return
	}
	writeJSON(w, 200, lib.extensionLookupLocked(lib.visibilityFor(r), req, offset, limit, mode))
}

const extensionMaxBatch = 50

// handleExtensionBatch：POST {queries:[{url,name}], limit}，一次查最多 50 个商品（每个默认返回 5 个、最多 20 个匹配）。
// 某一个查询不对只在它自己的结果里报错，不影响其他的。返回实际查了几个（记使用情况用）。
func (lib *library) handleExtensionBatch(w http.ResponseWriter, r *http.Request, mode string) int {
	var body struct {
		Queries []struct {
			URL  string `json:"url"`
			Name string `json:"name"`
		} `json:"queries"`
		Limit int `json:"limit"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误，需要 {queries:[{url,name}]}"})
		return 0
	}
	if len(body.Queries) == 0 || len(body.Queries) > extensionMaxBatch {
		writeJSON(w, 400, map[string]string{"error": fmt.Sprintf("queries 需要 1–%d 个", extensionMaxBatch)})
		return 0
	}
	limit := body.Limit
	if limit == 0 {
		limit = 5
	}
	if limit < 1 || limit > 20 {
		writeJSON(w, 400, map[string]string{"error": "limit 需为 1–20"})
		return 0
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		writeJSON(w, 503, map[string]string{"error": "素材索引尚未准备好，请稍后重试"})
		return 0
	}
	vis := lib.visibilityFor(r)
	results := make([]any, len(body.Queries))
	for i, q := range body.Queries {
		req, bad := parseExtensionRequest(q.URL, q.Name)
		if bad != "" {
			results[i] = map[string]string{"error": bad}
			continue
		}
		results[i] = lib.extensionLookupLocked(vis, req, 0, limit, mode)
	}
	out := map[string]any{"protocolVersion": extensionProtocol, "results": results, "scanning": lib.scanning || lib.settling, "indexUpdated": int64(0)}
	if !lib.index.ScanTime.IsZero() {
		out["indexUpdated"] = lib.index.ScanTime.Unix()
	}
	writeJSON(w, 200, out)
	return len(body.Queries)
}

// extensionLookupLocked：查一个商品。调用方持有 lib.mu 的读锁。
// mode：名称匹配灵敏度（normal / strict / off，见 extensionConfig）。
func (lib *library) extensionLookupLocked(vis *visibility, req extensionRequest, offset, limit int, mode string) extensionLookup {
	source, queryName := req.source, req.queryName
	if mode == "off" {
		queryName = ""
	}
	minScore := 1
	if mode == "strict" {
		minScore = 80 // 只要名字完全一样或整段包含
	}
	out := extensionLookup{ProtocolVersion: extensionProtocol, Source: source, Name: req.name,
		Status: "no_visible_match", Matches: []extensionMatch{}, Offset: offset, Limit: limit,
		Scanning: lib.scanning || lib.settling}
	if !lib.index.ScanTime.IsZero() {
		out.IndexUpdated = lib.index.ScanTime.Unix()
	}
	scorer := newNameScorer(queryName)
	var confirmed, candidates, names []extensionMatch
	for _, item := range lib.index.Items {
		if !vis.allows(lib, item) {
			continue
		}
		bound := lib.extensionItemSource(item)
		if source != nil && bound != nil && bound.URL == source.URL {
			confirmed = append(confirmed, lib.extensionItemMatch(item, "confirmed", bound))
			continue
		}
		candidate := false
		if source != nil {
			for _, c := range lib.settings.SourceReviews[bindKey(item)].Candidates {
				if c.Rejected {
					continue
				}
				if _, u, err := canonicalSource(c.URL); err == nil && u == source.URL {
					candidate = true
					break
				}
			}
		}
		if candidate {
			candidates = append(candidates, lib.extensionItemMatch(item, "candidate", bound))
			continue
		}
		if queryName != "" {
			matchedName, score := lib.extensionItemName(item, scorer)
			if score < minScore {
				continue
			}
			// 已确认是另一个商品的素材：名字再像也不是这件，不当「疑似已有」，只计数
			if source != nil && bound != nil {
				out.OtherProducts++
				continue
			}
			m := lib.extensionItemMatch(item, "name", bound)
			m.MatchedName, m.NameScore = matchedName, score
			names = append(names, m)
		}
	}
	// 有准确来源匹配时不混入名称猜测；候选与名称线索可以并列核对。
	var matches []extensionMatch
	switch {
	case len(confirmed) > 0:
		out.Status, matches = "confirmed_match", confirmed
	case len(candidates) > 0:
		out.Status, matches = "candidate_match", append(candidates, names...)
	case len(names) > 0:
		out.Status, matches = "name_match", names
	}
	sort.Slice(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		if a.MatchKind != b.MatchKind {
			return a.MatchKind == "candidate"
		}
		if a.NameScore != b.NameScore {
			return a.NameScore > b.NameScore
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ItemID < b.ItemID
	})
	out.Total = len(matches)
	if offset < len(matches) {
		end := offset + limit
		if end > len(matches) {
			end = len(matches)
		}
		out.Matches = matches[offset:end]
		out.HasMore = end < len(matches)
	}
	return out
}

// 调用方持有 lib.mu 的读锁。返回最少字段，不暴露原始候选备注/密码/NAS 根路径。
func (lib *library) extensionItemSource(item *Item) *extensionSource {
	if item.Booth != "" {
		return &extensionSource{"booth", "https://booth.pm/ja/items/" + item.Booth}
	}
	if c := lib.confirmedSource(item); c != nil {
		if platform, u, err := canonicalSource(c.URL); err == nil {
			return &extensionSource{platform, u}
		}
	}
	return nil
}

func (lib *library) extensionItemMatch(item *Item, kind string, source *extensionSource) extensionMatch {
	m := extensionMatch{ItemID: item.ID, Name: item.Title, Kind: item.Kind, MatchKind: kind,
		CategoryRef: treePath(item.Root, item.Dir), CategoryLabel: item.Dir,
		Avatars: []string{}, Versions: []string{}, FileNames: []string{}, FileCount: len(item.Files),
		LibraryURL: "?item=" + url.QueryEscape(item.ID), Source: source}
	for _, a := range lib.avatarsByID[item.ID] {
		m.Avatars = append(m.Avatars, a.Name)
	}
	if item.Cover != "" {
		m.ThumbnailURL = "thumb?" + url.Values{"id": {item.ID}, "n": {item.Cover}, "w": {"320"}}.Encode()
	}
	seen := map[string]bool{}
	addVersion := func(text string) {
		for _, v := range versionToken.FindAllStringSubmatch(text, -1) {
			if !seen[v[1]] && len(m.Versions) < 20 {
				seen[v[1]] = true
				m.Versions = append(m.Versions, v[1])
			}
		}
	}
	addVersion(item.Title)
	for _, f := range item.Files {
		name := path.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		addVersion(name)
		if len(m.FileNames) < 20 {
			m.FileNames = append(m.FileNames, name)
		}
	}
	return m
}

// 规范化后的名字只取决于原名，记下来：一次查询要过一遍全库的标题和文件名，
// 每次都重新做 NFKC + 正则，1.5 万个素材在 NAS 上要一两秒，还一直占着读锁。
// 条目数随库里出现过的名字增长，超过上限就整个清掉重来（改名、删除多了也不会无限变大）。
var extensionKeyCache = struct {
	sync.RWMutex
	m map[string]string
}{m: map[string]string{}}

const extensionKeyCacheMax = 400000

func extensionNameKey(name string) string {
	extensionKeyCache.RLock()
	key, ok := extensionKeyCache.m[name]
	extensionKeyCache.RUnlock()
	if ok {
		return key
	}
	key = extensionNameKeyRaw(name)
	extensionKeyCache.Lock()
	if len(extensionKeyCache.m) >= extensionKeyCacheMax {
		extensionKeyCache.m = map[string]string{}
	}
	extensionKeyCache.m[name] = key
	extensionKeyCache.Unlock()
	return key
}

func extensionNameKeyRaw(name string) string {
	name = foldText(name)
	if ext := path.Ext(name); archiveExts[ext] || imageExts[ext] {
		name = strings.TrimSuffix(name, ext)
	}
	name = trailingVersion.ReplaceAllString(versionWord.ReplaceAllString(versionWord.ReplaceAllString(name, " "), " "), " ")
	// 仅统一装饰、大小写、全半角和版本，不删除适配模型或产品数字。
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return ' '
	}, name)), " ")
}

func extensionNameScore(query, name string) int {
	return newNameScorer(query).score(name)
}

// nameScorer：查询词这一边（去空格的串、词表、两字组合）只算一次；
// 另一边用的临时表反复清空复用。一次查询要和全库几万个名字比，不能每比一次都新建 map。
type nameScorer struct {
	compact string
	runes   int
	words   map[string]bool
	grams   map[[2]rune]bool
	other   map[string]bool  // 复用：对方的词
	seen    map[[2]rune]bool // 复用：对方的两字组合
}

func newNameScorer(query string) *nameScorer {
	s := &nameScorer{compact: strings.ReplaceAll(query, " ", ""), words: map[string]bool{},
		grams: map[[2]rune]bool{}, other: map[string]bool{}, seen: map[[2]rune]bool{}}
	s.runes = utf8.RuneCountInString(s.compact)
	for _, w := range strings.Fields(query) {
		s.words[w] = true
	}
	var prev rune
	for i, r := range []rune(s.compact) {
		if i > 0 {
			s.grams[[2]rune{prev, r}] = true
		}
		prev = r
	}
	return s
}

func (s *nameScorer) score(name string) int {
	if name == "" {
		return 0
	}
	a, b := s.compact, strings.ReplaceAll(name, " ", "")
	if a == b {
		return 100
	}
	short, long := s.runes, utf8.RuneCountInString(b)
	if short > long {
		short, long = long, short
	}
	if short >= 5 && short*100/long >= 35 && (strings.Contains(a, b) || strings.Contains(b, a)) {
		return 80 + short*10/long
	}
	clear(s.other)
	shared := 0
	for _, w := range strings.Fields(name) {
		if !s.other[w] && s.words[w] {
			shared++
		}
		s.other[w] = true
	}
	if shared >= 2 && 200*shared/(len(s.words)+len(s.other)) >= 65 {
		return 70 + 20*shared/(len(s.words)+len(s.other))
	}
	// 长名称可容忍少量拼写差异。短词不做编辑式猜测，避免大量误报。
	if short < 6 || short*100/long < 75 {
		return 0
	}
	clear(s.seen)
	hits := 0
	var prev rune
	first := true
	for _, r := range b {
		if !first {
			g := [2]rune{prev, r}
			if !s.seen[g] {
				s.seen[g] = true
				if s.grams[g] {
					hits++
				}
			}
		}
		prev, first = r, false
	}
	if dice := 200 * hits / (len(s.grams) + len(s.seen)); dice >= 82 {
		return 60 + dice/10
	}
	return 0
}

func (lib *library) extensionItemName(item *Item, scorer *nameScorer) (string, int) {
	best, score := "", 0
	try := func(name string) {
		if s := scorer.score(extensionNameKey(name)); s > score {
			best, score = name, s
		}
	}
	try(item.Title)
	for _, f := range item.Files {
		try(path.Base(strings.ReplaceAll(f.Name, "\\", "/")))
	}
	if c := lib.confirmedSource(item); c != nil {
		try(c.Name)
	}
	if info := lib.boothCache[item.Booth]; info != nil {
		try(info.Name)
	}
	return best, score
}
