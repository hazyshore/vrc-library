package main

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// 在 BOOTH 上找用的搜索线索：一个素材给出最多 3 个搜索词（依次试），以及文件名里带的商品号。
//   「AK-105_VRChat_Prefab_Ver1.06」→「AK-105 Prefab」
//   「Kipfel_1.0.3」→「Kipfel」；「Cute Dress_Kikyo」→「Cute Dress」
//   「Hoodie@ShopName」→「Hoodie ShopName」「Hoodie」；「ShopName_Hoodie」→「ShopName Hoodie」「Hoodie ShopName」
//   「booth_1234567_xxx.zip」→ 商品号 1234567（取商品资料核对封面 / 名称）
//   「RoomMe_Shinano」→「RoomMe」「Room Me」「Room Me Shinano」（驼峰词拆开、再带上模型名；后半只是模型名的不单独搜）
//   「WishList_Cosmi」→ … 最后只搜「WishList」，在店铺的商品里按名字相近（Cosmi ≈ Comsi）和封面认

const maxSearchQueries = 4

// A translated product name often consists of two uninterrupted script blocks.
// Keep each block intact, including spaces within the English product name.
const cjkName = `[\p{Han}\p{Hiragana}\p{Katakana}ー][\p{Han}\p{Hiragana}\p{Katakana}ー 0-9]*`
const latinName = `[A-Za-z][A-Za-z0-9 '.-]*`

var bilingualTitles = []*regexp.Regexp{
	regexp.MustCompile("^(" + cjkName + ")[ -]*(" + latinName + ")$"),
	regexp.MustCompile("^(" + latinName + ")[ -]*(" + cjkName + ")$"),
}

func bilingualSearchNames(main string, m *matcher) []string {
	for _, pattern := range bilingualTitles {
		parts := pattern.FindStringSubmatch(main)
		if parts == nil {
			continue
		}
		a, b := strings.Trim(parts[1], " -"), strings.Trim(parts[2], " -")
		if len(titleKey(a)) < 3 || len(titleKey(b)) < 3 || isAvatarWord(m, a) || isAvatarWord(m, b) {
			return nil
		}
		if isLatin(a) {
			return []string{a, b}
		}
		return []string{b, a}
	}
	return nil
}

var (
	// 版本号：Ver1.06、v1.0.3、version 2、(V1.0)
	versionWord = regexp.MustCompile(`(?i)(^|[\s_.\-(\[])(v|ver|version)\.?\s*\d+([._]\d+)*[a-z]?([\s_\-)\]]|$)`)
	// 末尾的纯数字版本：_1.0.3、_1_0、 1.2
	trailingVersion = regexp.MustCompile(`[\s_\-]\d+([._]\d+)+[a-z]?\s*$`)
	// 对搜索没帮助的通用词
	genericToken = regexp.MustCompile(`(?i)\b(vrchat|vrc|unity|unitypackage|booth|downloads?)\b`)
	// 附属的材质包：去掉后缀可能找得到本体（只当候选，照样要比对封面）
	materialPack = regexp.MustCompile(`(?i)\s+materials?\s*pack\s*$`)
	shopSuffix   = regexp.MustCompile(`@([\p{L}\p{N}._\-]+)`)
	authorPrefix = regexp.MustCompile(`^([^_\s]{2,50})_(.+)$`)
	// 文件名里写明的商品号：booth_123456、item 123456、商品番号123456
	labelledID = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:booth(?:[\s_:/#\-]*(?:items?|id))?|items?|商品(?:番号|\s*id))[\s_:/#=\-]*(\d{4,9})(?:[^\p{N}]|$)`)
	// 没写明的 6–8 位数字（排除日期、版本号后面的数字、字母相连的）
	bareID = regexp.MustCompile(`(?:^|[^\p{L}\p{N}.])(\d{6,8})(?:[^\p{N}.]|$)`)
)

var genericPrefix = map[string]bool{"assets": true, "asset": true, "package": true, "packages": true, "vrchat": true, "vrc": true, "unity": true,
	"booth": true, "new": true, "free": true, "material": true, "materials": true, "texture": true, "textures": true}

// searchQueries：按顺序试的搜索词（至少一个，除非标题清理后什么都不剩）。
func (lib *library) searchQueries(item *Item) []string {
	return buildSearchQueries(item.Title, lib.queryMatcher())
}

func buildSearchQueries(title string, m *matcher) []string {
	name := norm.NFKC.String(title)
	var out []string
	seen := map[string]bool{}
	add := func(q string) {
		q = strings.Join(strings.Fields(q), " ")
		if len(titleKey(q)) < 2 || len(out) >= maxSearchQueries {
			return
		}
		// 只是词序不同（「AK-105 Prefab」「Prefab AK-105」）在 BOOTH 上搜出来一样，算重复
		words := strings.Fields(strings.ToLower(q))
		sort.Strings(words)
		if key := strings.Join(words, " "); !seen[key] {
			seen[key] = true
			out = append(out, q)
		}
	}
	shop := ""
	if s := shopSuffix.FindStringSubmatch(name); s != nil {
		shop = trailingVersion.ReplaceAllString(versionWord.ReplaceAllString(s[1], " "), "")
		shop = strings.Trim(shop, "_- .")
		name = shopSuffix.ReplaceAllString(name, " ")
	}
	main := cleanQuery(name, m)
	last := ""
	if shop != "" {
		add(main + " " + shop)
		add(main)
	} else {
		add(main)
		for _, alias := range bilingualSearchNames(main, m) {
			add(alias)
		}
		// 「RoomMe」在 BOOTH 上叫「Room Me」：文件名里连写的驼峰词拆开再搜一次
		add(camelBoundary.ReplaceAllString(main, "$1 $2"))
		// 「CatEye_Shinano」：光搜「Cat Eye」同名的太多，要找的排到一页以外；带上去掉的模型名能缩小范围
		add(camelBoundary.ReplaceAllString(cleanQuery(name, nil), "$1 $2"))
		// 「作者_商品名」：整串搜不到时，去掉前半的作者名只搜商品名（BOOTH 商品标题里常常不带作者名）。
		// 前半带数字的（AK-105、No1）多半是型号，不当作者；后半只是模型名（「_Shinano」）的不单独搜。
		if p := authorPrefix.FindStringSubmatch(strings.TrimSpace(name)); p != nil {
			author := p[1]
			if !isAvatarWord(m, author) && !genericPrefix[strings.ToLower(author)] && !strings.ContainsAny(author, "0123456789") {
				if rest := cleanQuery(p[2], m); len(titleKey(rest)) >= 4 && !isAvatarWord(m, rest) {
					add(rest)
				}
				// 最后只搜作者 / 店铺名：商品名拼得和 BOOTH 上不一样（「Cosmi」其实叫「Comsi」）时，
				// 靠 matchScore 把店里名字相近的商品排到前面再比封面
				last = author
			}
		}
	}
	if len(out) > 0 {
		if q := materialPack.ReplaceAllString(out[0], ""); q != out[0] {
			add(q)
		}
	}
	if last != "" {
		add(last)
	}
	return out
}

// cleanQuery：在 cleanTitle（去括号里的促销、适配人数、FULL SET 等）之上，再去掉版本号、通用词、首尾的模型名。
func cleanQuery(name string, m *matcher) string {
	s := versionWord.ReplaceAllString(name, " ")
	s = versionWord.ReplaceAllString(s, " ") // 相邻的两个版本号（共享分隔符）要两遍
	s = trailingVersion.ReplaceAllString(s, " ")
	s = cleanTitle(s)
	s = plainQuery(trailingVersion.ReplaceAllString(s, " ")) // 下划线换成空格后，「VRChat」等才是单独的词
	if t := genericToken.ReplaceAllString(s, " "); len(titleKey(t)) >= 3 {
		s = t
	}
	words := strings.Fields(s)
	// 末尾的模型名（「_Kikyo」「for Airi」）说的是适配哪个模型，不是商品名
	for len(words) > 1 && isAvatarWord(m, words[len(words)-1]) {
		words = words[:len(words)-1]
		if len(words) > 1 && strings.EqualFold(words[len(words)-1], "for") {
			words = words[:len(words)-1]
		}
	}
	// 开头一串模型名（「Kaguya Mizuki Rurune 衣服名」）：两个以上才去掉，单个可能就是商品名的一部分
	lead := 0
	for lead < len(words)-1 && isAvatarWord(m, words[lead]) {
		lead++
	}
	if lead >= 2 {
		words = words[lead:]
	}
	q := strings.Join(words, " ")
	if len(titleKey(q)) < 2 {
		return plainQuery(cleanTitle(name))
	}
	return q
}

// plainQuery：装饰符号（✧₊⁺ 之类）和下划线对搜索没用，换成空格。
func plainQuery(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '-' || r == '.' {
			return r
		}
		return ' '
	}, s)), " ")
}

// isAvatarWord：这个词本身就是某个模型的名字或别名（只认单个词，「Maya Moe」这种多词名不拆）。
func isAvatarWord(m *matcher, word string) bool {
	if m == nil {
		return false
	}
	key := foldText(word)
	if key == "" {
		return false
	}
	if isLatin(word) {
		for _, e := range m.byWord[key] {
			if len(e.words) == 1 {
				return true
			}
		}
		return false
	}
	for _, e := range m.cjk {
		if e.fragment == key {
			return true
		}
	}
	return false
}

// queryMatcher：模型名单变了才重建。
var queryMatcherCache struct {
	sync.Mutex
	key string
	m   *matcher
}

func (lib *library) queryMatcher() *matcher {
	lib.mu.RLock()
	names, alias := lib.singleNames, lib.aliasText()
	lib.mu.RUnlock()
	key := strings.Join(names, "\x00") + "\x01" + alias
	queryMatcherCache.Lock()
	defer queryMatcherCache.Unlock()
	if queryMatcherCache.m == nil || queryMatcherCache.key != key {
		queryMatcherCache.key, queryMatcherCache.m = key, newMatcher(names, alias)
	}
	return queryMatcherCache.m
}

// filenameBoothIDs：标题和压缩包文件名里的商品号，写明的在前，最多 2 个。
func filenameBoothIDs(item *Item) []string {
	texts := []string{item.Title}
	for _, f := range item.Files {
		if archiveExts[strings.ToLower(f.Ext)] || strings.EqualFold(f.Ext, ".unitypackage") {
			texts = append(texts, strings.TrimSuffix(f.Name, f.Ext))
		}
	}
	var labelled, bare []string
	for _, t := range texts {
		t = norm.NFKC.String(t)
		for _, m := range labelledID.FindAllStringSubmatch(t, -1) {
			labelled = append(labelled, m[1])
		}
		for _, m := range bareID.FindAllStringSubmatch(t, -1) {
			if !dateLike(m[1]) {
				bare = append(bare, m[1])
			}
		}
	}
	var out []string
	for _, id := range append(labelled, bare...) {
		if !containsString(out, id) && len(out) < 2 {
			out = append(out, id)
		}
	}
	return out
}

// dateLike：20241212、202412 这种年月日 / 年月。
func dateLike(s string) bool {
	if len(s) != 8 && len(s) != 6 {
		return false
	}
	y, mo := atoiSafe(s[:4]), atoiSafe(s[4:6])
	if y < 1990 || y > 2099 || mo < 1 || mo > 12 {
		return false
	}
	if len(s) == 6 {
		return true
	}
	d := atoiSafe(s[6:])
	return d >= 1 && d <= 31
}

// boothCardByID：按商品号取一张候选卡片（商品名、店铺、价格、前 maxImages 张商品图）。商品不存在时返回 nil。
func boothCardByID(id string, maxImages int) (*boothCandidate, error) {
	response, err := boothGet("https://booth.pm/ja/items/" + id + ".json")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone {
		return nil, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, statusError(response.StatusCode)
	}
	var raw struct {
		Name  string `json:"name"`
		Price string `json:"price"`
		Shop  struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"shop"`
		Images []struct {
			Original string `json:"original"`
		} `json:"images"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&raw) != nil {
		return nil, &boothFetchError{pause: 10 * time.Minute, msg: "BOOTH 返回内容无法解析"}
	}
	c := &boothCandidate{ID: id, URL: "https://booth.pm/ja/items/" + id, Name: raw.Name, Shop: raw.Shop.Name, Price: raw.Price, CoverDist: -1}
	c.shopURL = raw.Shop.URL
	for _, img := range raw.Images {
		if strings.HasPrefix(img.Original, "https://booth.pximg.net/") && len(c.images) < maxImages {
			c.images = append(c.images, img.Original)
		}
	}
	if len(c.images) > 0 {
		c.Thumb = c.images[0]
	}
	return c, nil
}

// idCandidates：文件名里的商品号对应的商品（取不到的跳过；BOOTH 拒绝访问时把错误交给调用方暂停）。
func idCandidates(item *Item) ([]boothCandidate, error) {
	var out []boothCandidate
	for _, id := range filenameBoothIDs(item) {
		c, err := boothCardByID(id, searchMaxImages)
		if err != nil {
			return out, err
		}
		if c != nil {
			out = append(out, *c)
		}
	}
	return out, nil
}
