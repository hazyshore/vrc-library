package main

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// 内置别名：模型文件夹名 | 其他写法。模型列表本身取自 NAS「单模型适配 Single」下的文件夹，
// 这里只补充日文 / 英文写法，用户可在设置里改。
const defaultAliases = `Airi | 愛莉 | あいり
Chiffon&Lime | シフォン
Chocolat | ショコラ
Flare | フレア
Fiona | フィオナ
Grus | グルス
Hakka | ハッカ | 薄荷
Imeris | イメリス
Karin | カリン
Kaguya | かぐや | カグヤ
Kikyo | 桔梗 | キキョウ
Kipfel | キプフェル
Kokoa | ココア
Komano | 狛乃
Lasyusha | ラシューシャ
Leefa | リーファ
Lime | ライム
Lumina | ルミナ
Mafuyu | 真冬
Mamehinata | まめひなた
Manuka | マヌカ
Maya | 舞夜
Mayo | まよ
Meiyun | めいゆん
Merino | メリノ
Midaris | ミダリス | 蠱惑のミダリス | 미다리스
Milfy | ミルフィ
Milltina | ミルティナ
Mizuki | 瑞希
Pmma | ピューマのぷまちゃん | ぷまちゃん
Ramune | ラムネ
Rindo | 竜胆 | リンドウ
Ririka | リリカ
Rumoka | るもか
Rurune | ルルネ
Rusk | ラスク
Sapphy | サフィー
Selestia | セレスティア
Shinano | しなの
Shinra | 森羅
Skimmia | スキミア
Soraha | ソラハ
Touka | 透華
Wolferia | ウルフェリア`

type AvatarRef struct {
	Name string   `json:"name"`
	Src  []string `json:"src"` // folder | name | archive | booth
}

type aliasEntry struct {
	avatar   string
	words    []string // 拉丁字母别名按词匹配
	fragment string   // 含日文 / 中文的别名按片段匹配
	explicit bool
}

type matcher struct {
	avatars []string
	byWord  map[string][]aliasEntry // 首词 → 别名
	cjk     []aliasEntry
	known   map[string]bool // 已认识的词（候选名过滤用）
}

// parseAliasText：每行「模型名 | 别名 | 别名」。
func parseAliasText(text string) map[string][]string {
	result := map[string][]string{}
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Split(line, "|")
		name := strings.TrimSpace(parts[0])
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		for _, alias := range parts[1:] {
			for _, a := range strings.Split(alias, ",") {
				if a = strings.TrimSpace(a); a != "" {
					result[name] = append(result[name], a)
				}
			}
		}
		if _, ok := result[name]; !ok {
			result[name] = nil
		}
	}
	return result
}

// BOOTH 本体商品号。只有确认是模型本体的商品号才登记在这里。
var boothAvatarNames = map[string]string{
	"4431242": "Meiyun",
	"6082686": "Airi",
	"6405390": "Chocolat",
	"7062407": "Pmma",
	"8775542": "Midaris",
}

var (
	avatarProductPrefix = regexp.MustCompile(`(?i)^[【〖\[]?\s*(?:オリジナル\s*3d\s*(?:モデル|アバター)|original\s*3d\s*(?:model|avatar))\s*[】〗\]]?\s*`)
	avatarQuotedName    = regexp.MustCompile(`(?i)^(?:「([^」]+)」|『([^』]+)』|【([^】]+)】|"([^"]+)")(?:\s*v(?:er)?\.?\s*\d+(?:\.\d+)*)?$`)
	avatarBilingualName = regexp.MustCompile(`^[^\x00-\x7F]+[-‐–—]\s*([A-Za-z][A-Za-z0-9 ]*?)\s*[-‐–—]?$`)
)

// 商品号开头的文件夹只有明确是模型本体时才参与适配识别。保留原路径，匹配只用模型名。
func avatarFolderName(folder string) string {
	if strings.IndexAny(folder, "0123456789") < 0 {
		return folder
	}
	id := boothFromName(folder)
	if id == "" {
		return folder
	}
	if name := boothAvatarNames[id]; name != "" {
		return name
	}
	_, title, _ := strings.Cut(folder, id)
	title = norm.NFKC.String(strings.TrimSpace(strings.TrimLeft(title, " \t　])】）-_:")))
	prefix := avatarProductPrefix.FindStringIndex(title)
	if prefix == nil {
		return ""
	}
	label := title[prefix[1]:]
	quoted := avatarQuotedName.FindStringSubmatch(label)
	if quoted != nil {
		label = strings.TrimSpace(strings.Join(quoted[1:], ""))
	}
	if bilingual := avatarBilingualName.FindStringSubmatch(label); bilingual != nil {
		return bilingual[1]
	}
	if quoted != nil {
		return label
	}
	return ""
}

// 同名分类优先。带商品号的本体文件夹仍可用作模型入口。
func avatarFoldersByName(folders []string) map[string]string {
	result := make(map[string]string, len(folders))
	for _, folder := range folders {
		if name := avatarFolderName(folder); name != "" && (result[name] == "" || name == folder) {
			result[name] = folder
		}
	}
	return result
}

// 已保存的模型筛选可能是旧版写入的模型文件夹原名。
func avatarFilterName(name string) string {
	if model := avatarFolderName(name); model != "" {
		return model
	}
	return name
}

func avatarSelections(names []string) []string {
	var result []string
	for _, name := range names {
		if model := avatarFolderName(name); model != "" && !containsString(result, model) {
			result = append(result, model)
		}
	}
	return result
}

func newMatcher(folderNames []string, aliasText string) *matcher {
	m := &matcher{byWord: map[string][]aliasEntry{}, known: map[string]bool{}}
	configured := parseAliasText(aliasText)
	seen := map[string]bool{}
	var names []string
	for _, folder := range folderNames {
		if n := avatarFolderName(folder); n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for n := range configured {
		if boothFromName(n) == "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool { return naturalLess(names[i], names[j]) })
	m.avatars = names

	// 同一个别名只归一个模型：完整文件夹名和设置里写明的别名优先于自动拆分出的片段。
	owner := map[string]aliasEntry{}
	add := func(avatar, alias string, explicit bool) {
		key := foldText(alias)
		if key == "" {
			return
		}
		entry := aliasEntry{avatar: avatar, explicit: explicit}
		if isLatin(alias) {
			entry.words = splitWords(alias, false)
			if len(entry.words) == 0 || len(strings.Join(entry.words, "")) < 3 {
				return
			}
			key = strings.Join(entry.words, " ")
		} else {
			if len([]rune(key)) < 2 {
				return
			}
			entry.fragment = key
		}
		if old, ok := owner[key]; ok && (old.explicit || !explicit) {
			return
		}
		owner[key] = entry
	}
	for _, name := range names {
		add(name, name, true)
		for _, alias := range configured[name] {
			add(name, alias, true)
		}
		for _, part := range autoAliases(name) {
			add(name, part, false)
		}
	}
	for _, entry := range owner {
		if entry.words != nil {
			m.byWord[entry.words[0]] = append(m.byWord[entry.words[0]], entry)
			for _, w := range entry.words {
				m.known[w] = true
			}
		} else {
			m.cjk = append(m.cjk, entry)
			m.known[entry.fragment] = true
		}
	}
	return m
}

// autoAliases：「Chiffon&Lime」→ Chiffon、Lime；「璃々Lili」→ 璃々、Lili；「Puma the Puma (Pmma)」→ Pmma。
func autoAliases(name string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '&' || r == '(' || r == ')' || r == '（' || r == '）' || r == '/' }) {
		part = strings.TrimSpace(part)
		if part != "" && part != name {
			out = append(out, part)
		}
	}
	// 拆开文字与拉丁字母混写的名字。
	var run []rune
	var latin bool
	flush := func() {
		if s := strings.TrimSpace(string(run)); s != "" && s != name {
			out = append(out, s)
		}
		run = run[:0]
	}
	for i, r := range name {
		isL := r < 0x80
		if i > 0 && isL != latin {
			flush()
		}
		latin = isL
		run = append(run, r)
	}
	flush()
	return out
}

func isLatin(s string) bool {
	for _, r := range s {
		if r >= 0x80 && !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// foldText：NFKC、小写、平假名并入片假名。
func foldText(s string) string {
	s = norm.NFKC.String(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 0x3041 && r <= 0x3096 {
			r += 0x60
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.TrimSpace(b.String())
}

// splitWords 把名称拆成小写词：按非字母数字、字母/数字交界、驼峰（含 VRCShinano 这种连写缩写）分开。
// keepCJK 为 true 时把连续的日文 / 中文也作为词返回（候选名统计用）。
func splitWords(s string, keepCJK bool) []string {
	runes := []rune(norm.NFKC.String(s))
	var words []string
	var cur []rune
	kind := 0 // 0 无 1 小写 2 大写 3 数字 4 其他文字
	flush := func() {
		if len(cur) > 0 {
			if kind != 4 || keepCJK {
				words = append(words, foldText(string(cur)))
			}
			cur = cur[:0]
		}
		kind = 0
	}
	for _, r := range runes {
		k := 0
		switch {
		case r < 0x80 && unicode.IsLower(r):
			k = 1
		case r < 0x80 && unicode.IsUpper(r):
			k = 2
		case unicode.IsDigit(r):
			k = 3
		case unicode.IsLetter(r) && r >= 0x80:
			k = 4
		}
		if k == 0 {
			flush()
			continue
		}
		switch {
		case kind == 0:
		case k == kind:
		case kind == 2 && k == 1:
			// "VRCShinano"：大写串的最后一个字母属于下一个词。
			if len(cur) > 1 {
				last := cur[len(cur)-1]
				cur = cur[:len(cur)-1]
				flush()
				cur = append(cur, last)
			}
		default:
			flush()
		}
		cur = append(cur, r)
		kind = k
	}
	flush()
	return words
}

// find 返回文本中出现的模型名。
func (m *matcher) find(text string, into map[string]bool) {
	if m == nil || text == "" {
		return
	}
	words := splitWords(text, false)
	for i, w := range words {
		for _, entry := range m.byWord[w] {
			if i+len(entry.words) > len(words) {
				continue
			}
			ok := true
			for j, ew := range entry.words {
				if words[i+j] != ew {
					ok = false
					break
				}
			}
			if ok {
				into[entry.avatar] = true
			}
		}
	}
	if len(m.cjk) > 0 && !isLatin(text) {
		folded := foldText(text)
		for _, entry := range m.cjk {
			if strings.Contains(folded, entry.fragment) {
				into[entry.avatar] = true
			}
		}
	}
}

func (m *matcher) findAll(texts []string) []string {
	found := map[string]bool{}
	for _, t := range texts {
		m.find(t, found)
	}
	return sortedKeys(found)
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return naturalLess(out[i], out[j]) })
	return out
}

// 候选名：同一层里成组出现的 unitypackage / prefab / 文件夹，去掉共有的词后剩下且不认识的部分，
// 往往就是没登记的模型名（例如 Outfit_Foo.unitypackage、Outfit_Bar.unitypackage 中的 Foo、Bar）。
var candidateStopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`ver version v pc quest android mobile fix fixed sdk vrcsdk full fullset set material materials mat texture textures tex psd option options base body nude naked shoes noshoes socks hair cloth clothes outfit costume prefab prefabs fbx unity unitypackage package readme read me assets asset animation anim fx menu param params parameters avatar avatars model models shader liltoon lil toon poiyomi poi mmd blend blender update new old sample demo preview type a b c d e f s m l xl ss sss data file files common shared normal default color colour black white red blue pink green purple yellow brown gray grey orange variation variations edition all access fullpack pack full-pack bundle complete dl download vn3 license manual install installer click one general setup guide tutorial free sale gift bonus extra limited the and for with of to in on by ja jp en kr cn zh copy`) {
		candidateStopWords[w] = true
	}
}

type candidate struct {
	Token   string `json:"token"`
	Count   int    `json:"count"`
	Example string `json:"example"`
	Booth   bool   `json:"booth,omitempty"` // 来自 BOOTH 购买选项，出现一次也列出
}

func candidateEntry(p string) (dir, base string, ok bool) {
	p = strings.TrimSuffix(p, "/")
	ext := strings.ToLower(pathExt(p))
	switch ext {
	case ".unitypackage", ".prefab", ".zip", ".7z", ".rar", ".vrca", ".vrcw":
	case "":
	default:
		return "", "", false
	}
	slash := strings.LastIndex(p, "/")
	dir, base = "", p
	if slash >= 0 {
		dir, base = p[:slash], p[slash+1:]
	}
	return dir, strings.TrimSuffix(base, pathExt(base)), true
}

func pathExt(p string) string {
	slash := strings.LastIndex(p, "/")
	dot := strings.LastIndex(p, ".")
	if dot <= slash || dot < len(p)-14 {
		return ""
	}
	return p[dot:]
}

func (m *matcher) candidatesFrom(paths []string, tally map[string]*candidate, example string, ignored map[string]bool) {
	groups := map[string][]string{}
	for _, p := range paths {
		if dir, base, ok := candidateEntry(p); ok && base != "" {
			groups[dir] = append(groups[dir], base)
		}
	}
	seenHere := map[string]bool{}
	for _, bases := range groups {
		if len(bases) < 2 || len(bases) > 80 {
			continue
		}
		tokenSets := make([][]string, len(bases))
		common := map[string]int{}
		for i, b := range bases {
			words := splitWords(b, true)
			tokenSets[i] = words
			uniq := map[string]bool{}
			for _, w := range words {
				uniq[w] = true
			}
			for w := range uniq {
				common[w]++
			}
		}
		for i, b := range bases {
			found := map[string]bool{}
			m.find(b, found)
			if len(found) > 0 {
				continue
			}
			var rest []string
			for _, w := range tokenSets[i] {
				if common[w] == len(bases) || candidateStopWords[w] || m.known[w] || isNumberish(w) {
					continue
				}
				rest = append(rest, w)
			}
			token := strings.Join(rest, " ")
			if n := len([]rune(token)); n < 3 || n > 24 || len(rest) > 3 || ignored[token] || seenHere[token] {
				continue
			}
			seenHere[token] = true
			c := tally[token]
			if c == nil {
				c = &candidate{Token: token, Example: example + " › " + b}
				tally[token] = c
			}
			c.Count++
		}
	}
}

func isNumberish(w string) bool {
	for _, r := range w {
		if !unicode.IsDigit(r) && r != '.' {
			return false
		}
	}
	return true
}

// candidatesFromVariations：BOOTH 购买选项通常一项一个模型（如「Kuroki」「【Moe】Noir Temptation」），
// 去掉商品名里的词后，认不出的部分作为候选名。
func (m *matcher) candidatesFromVariations(info *boothInfo, tally map[string]*candidate, example string, ignored map[string]bool) {
	if info == nil || info.Status != "ok" {
		return
	}
	nameWords := map[string]bool{}
	for _, w := range splitWords(info.Name, true) {
		nameWords[w] = true
	}
	for _, v := range info.Variations {
		found := map[string]bool{}
		m.find(v, found)
		if len(found) > 0 {
			continue
		}
		var rest []string
		for _, w := range splitWords(v, true) {
			if nameWords[w] || candidateStopWords[w] || m.known[w] || isNumberish(w) {
				continue
			}
			rest = append(rest, w)
		}
		token := strings.Join(rest, " ")
		if n := len([]rune(token)); n < 3 || n > 24 || len(rest) > 3 || ignored[token] {
			continue
		}
		c := tally[token]
		if c == nil {
			c = &candidate{Token: token, Example: example + " › BOOTH 选项「" + strings.TrimSpace(v) + "」", Booth: true}
			tally[token] = c
		}
		c.Count++
	}
}

// avatarJapanese：模型的日文名（只用于显示）。优先取模型别名里写的第一个日文名，其次用这张表。
// 表里的名字取自 BOOTH 购买选项里常见的「日文 / English」写法。
var avatarJapanese = map[string]string{
	"airi": "愛莉", "anon": "あのん", "binah": "ビナア", "cazalis": "カザリス", "chiffon&lime": "シフォン&ライム", "chocolat": "ショコラ",
	"ciel": "シエル", "eku": "エク", "eyo": "イヨ", "falria": "ファルリア", "fiona": "フィオナ", "flare": "フレア", "freina": "フレーナ",
	"grus": "グルス", "hakka": "薄荷", "horiz": "ホライズ", "ichigo": "イチゴ", "imeris": "イメリス", "iris": "イリス", "kaguya": "輝夜",
	"kanata": "彼方", "karin": "カリン", "kikyo": "桔梗", "kipfel": "キプフェル", "kokoa": "ここあ", "komano": "狛乃", "kumaly": "クマリ",
	"kuroki": "黒見", "kuronatu": "くろなつ", "kuuta": "くうた", "lapwing": "ラプウィング", "lasyusha": "ラシューシャ", "leefa": "リーファ",
	"liloumois": "リルモワ", "lime": "ライム", "lio": "リオ", "lumina": "ルミナ", "luruleah": "ルルリア", "mafuyu": "真冬",
	"mamehinata": "まめひなた", "manuka": "マヌカ", "mao": "真央", "marycia": "マリシア", "maya": "舞夜", "mayo": "まよ", "meiyun": "めいゆん",
	"merino": "メリノ", "midaris": "ミダリス", "milfy": "ミルフィ", "milltina": "ミルティナ", "minase": "水瀬", "misaki": "海咲", "mizuki": "瑞希", "moe": "萌",
	"nagi": "凪", "perula": "ペルラ", "plum": "プラム", "quiche": "キッシュ", "ramune": "ラムネ", "rinasciita": "リナシータ", "rindo": "竜胆",
	"ririka": "りりか", "riru": "りる", "rumoka": "るもか", "rurune": "ルルネ", "rusk": "ラスク", "sapphy": "サフィー", "selestia": "セレスティア",
	"shinano": "しなの", "shinra": "森羅", "shiratsume": "しらつめ", "sio": "しお", "skimmia": "スキミア", "soraha": "ソラハ", "touka": "透華",
	"urara": "うらら", "ururu": "うるる", "wolferia": "ウルフェリア", "yugiri": "ゆうぎり", "yumeka": "ゆめか",
}

// japaneseName：显示用的日文名；模型名本身就是日文时返回空。
func japaneseName(name string, configured map[string][]string) string {
	if !isLatin(name) {
		return ""
	}
	for _, alias := range configured[name] {
		if !isLatin(alias) {
			return alias
		}
	}
	return avatarJapanese[strings.ToLower(name)]
}

// avatarNameTokens：所有模型名、别名、日文名（折叠后），整理建议比较素材时跳过这些词。
func (lib *library) avatarNameTokens() map[string]bool {
	out := map[string]bool{}
	configured := parseAliasText(lib.aliasText())
	for _, name := range lib.avatarNames {
		out[foldText(name)] = true
		for _, a := range configured[name] {
			out[foldText(a)] = true
		}
	}
	for en, ja := range avatarJapanese {
		out[en] = true
		out[foldText(ja)] = true
	}
	return out
}
