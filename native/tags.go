package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// 详情里的「标签」和「同店铺」：都只用本地资源库里的素材。
//   - 每个 BOOTH 标签显示本地带这个标签的素材数和一张封面，点一下筛出全部；
//   - 同一个店铺的其他素材（不含同一个商品拆开的几个包）。

type tagCard struct {
	Tag     string `json:"tag"`
	Count   int    `json:"count"`             // 本地带这个标签的其他素材数
	CoverID string `json:"coverId,omitempty"` // 用哪个素材的封面
	Cover   string `json:"cover,omitempty"`
}

// 标签整理和搜索使用同一份商品资料。调用方持有 lib.mu 读锁。
func (lib *library) productTagInfo(item *Item) *boothInfo {
	info := lib.boothCache[item.Booth]
	if c := item.Source; item.Booth == "" && c != nil && c.Details != nil {
		info = &boothInfo{Status: "ok", Name: c.Name, Shop: c.Shop, Tags: c.Details.Tags}
	}
	m := lib.imported(item)
	if len(m.Tags) == 0 && m.Creator == "" {
		return info
	}
	out := boothInfo{}
	if info != nil {
		out = *info
	}
	out.Status = "ok"
	out.Shop = firstNonEmpty(out.Shop, m.Creator)
	out.Tags = mergeImportTags(out.Tags, m.Tags)
	return &out
}

// buildTagIndex：标签 / 店铺 → 素材 ID（按入库顺序，新的在前）。在重新匹配之后调用。
func (lib *library) buildTagIndex() {
	lib.mu.RLock()
	if lib.index == nil {
		lib.mu.RUnlock()
		return
	}
	tags := map[string][]string{}
	shops := map[string][]string{}
	// 规范标签（tagdict.go）：模型名和别名不进「其他」
	avatarWords := map[string]bool{}
	for _, text := range []string{lib.aliasText(), defaultAliases} {
		for name, aliases := range parseAliasText(text) {
			avatarWords[foldText(name)] = true
			for _, a := range aliases {
				avatarWords[foldText(a)] = true
			}
		}
	}
	for _, name := range lib.avatarNames {
		avatarWords[foldText(name)] = true
	}
	for _, name := range extraAvatarWords {
		avatarWords[foldText(name)] = true
	}
	for _, item := range lib.index.Items { // 店铺名也不当标签
		if info := lib.boothCache[item.Booth]; info != nil && info.Shop != "" {
			shop := foldText(info.Shop)
			avatarWords[shop] = true
			avatarWords[strings.ReplaceAll(shop, " ", "")] = true
			for _, part := range strings.FieldsFunc(shop, func(r rune) bool { return strings.ContainsRune(" ()|/・_", r) }) {
				if len([]rune(part)) >= 3 { // 「CYCR (Cyber Critter)」→「cycr」「cyber critter」也挡住
					avatarWords[part] = true
				}
			}
		}
	}
	canonItems := map[string][]string{}
	canonRaw := map[string]map[string]bool{}
	otherNames := map[string]string{} // 折叠后 → 第一次见到的写法
	for _, item := range lib.index.Items {
		info := lib.productTagInfo(item)
		if info != nil && info.Status != "ok" && len(info.Tags) == 0 {
			info = nil
		}
		keys, others := itemCanonTags(item, info, avatarWords, canonRaw)
		for _, k := range keys {
			canonItems[k] = append(canonItems[k], item.ID)
		}
		seenOther := map[string]bool{}
		for _, t := range others {
			f := foldText(t)
			if seenOther[f] {
				continue
			}
			seenOther[f] = true
			if otherNames[f] == "" {
				otherNames[f] = strings.TrimSpace(t)
			}
			key := "其他/" + otherNames[f]
			canonItems[key] = append(canonItems[key], item.ID)
		}
		if info == nil || info.Status != "ok" {
			continue
		}
		seen := map[string]bool{}
		for _, t := range info.Tags {
			k := foldText(t)
			if k != "" && !seen[k] {
				seen[k] = true
				tags[k] = append(tags[k], item.ID)
			}
		}
		if info.Shop != "" {
			shops[info.Shop] = append(shops[info.Shop], item.ID)
		}
	}
	groups := summarizeCanon(canonItems, canonRaw, lib.byID)
	itemCanon := map[string][]string{}
	tagText := map[string]*strings.Builder{}
	for key, ids := range canonItems {
		_, name, _ := strings.Cut(key, "/")
		name = strings.ToLower(name)
		for _, id := range ids {
			itemCanon[id] = append(itemCanon[id], key)
			if tagText[id] == nil {
				tagText[id] = &strings.Builder{}
			}
			tagText[id].WriteString(name + " ")
		}
	}
	itemTagText := map[string]string{}
	for _, item := range lib.index.Items {
		b := tagText[item.ID]
		if info := lib.productTagInfo(item); info != nil && len(info.Tags) > 0 {
			if b == nil {
				b = &strings.Builder{}
			}
			b.WriteString(strings.ToLower(strings.Join(info.Tags, " ")))
		}
		if b != nil {
			itemTagText[item.ID] = b.String()
		}
	}
	for gi := range groups {
		if groups[gi].Name == "其他" {
			continue
		}
		for ti := range groups[gi].Tags {
			t := &groups[gi].Tags[ti]
			t.Hint = facetHint(lib.tagFacets(lib.itemsOf(canonItems[t.Key]), nil, nil))
		}
	}
	lib.mu.RUnlock()
	lib.mu.Lock()
	lib.tagItems, lib.shopItems = tags, shops
	lib.canonItems, lib.canonGroups, lib.itemCanon, lib.itemTagText = canonItems, groups, itemCanon, itemTagText
	lib.canonRaw = canonRaw
	lib.mu.Unlock()
}

type facetCount struct {
	Name  string `json:"name"`
	Key   string `json:"key,omitempty"` // 规范标签 Key（常一起出现的标签）
	Count int    `json:"count"`
}

// tagFacets：一批素材主要是哪类（分类）、常适配哪些模型、还常带哪些别的标签。
// 选了标签后列表上方显示，用来接着缩小范围；「标签」页的悬停提示也用它。调用方持有读锁。
type tagFacets struct {
	Types   []facetCount `json:"types"`
	Avatars []facetCount `json:"avatars"`
	Paired  []facetCount `json:"paired"`
}

// tagFacets：paired 为 nil 时不统计常一起出现的标签；selected 是已经选了的规范标签（不再列出）。
func (lib *library) tagFacets(items []*Item, selected map[string]bool, paired map[string][]string) tagFacets {
	types, avatars, pair := map[string]int{}, map[string]int{}, map[string]int{}
	for _, item := range items {
		if c, _ := lib.itemCategory(item); c != "" {
			types[shortCategory(c)]++
		}
		seen := map[string]bool{}
		for _, a := range lib.avatarsByID[item.ID] {
			if !seen[a.Name] {
				seen[a.Name] = true
				avatars[a.Name]++
			}
		}
		if paired != nil {
			for _, k := range paired[item.ID] {
				if !selected[k] {
					pair[k]++
				}
			}
		}
	}
	top := func(m map[string]int, n int, keyed bool) []facetCount {
		out := []facetCount{}
		for k, c := range m {
			if keyed && c >= len(items) {
				continue // 每个都有，选了也缩小不了范围
			}
			f := facetCount{Name: k, Count: c}
			if keyed {
				_, f.Name, _ = strings.Cut(k, "/")
				f.Key = k
			}
			out = append(out, f)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Count != out[j].Count {
				return out[i].Count > out[j].Count
			}
			return out[i].Name < out[j].Name
		})
		if len(out) > n {
			out = out[:n]
		}
		return out
	}
	return tagFacets{Types: top(types, 4, false), Avatars: top(avatars, 6, false), Paired: top(pair, 14, true)}
}

// facetHint：「多为 衣服 120、头发 30 · 常配 Manuka 40」
func facetHint(f tagFacets) string {
	var parts []string
	var types []string
	for i, t := range f.Types {
		if i == 2 {
			break
		}
		types = append(types, fmt.Sprintf("%s %d", t.Name, t.Count))
	}
	if len(types) > 0 {
		parts = append(parts, "多为 "+strings.Join(types, "、"))
	}
	if len(f.Avatars) > 0 {
		parts = append(parts, fmt.Sprintf("常配 %s %d", f.Avatars[0].Name, f.Avatars[0].Count))
	}
	return strings.Join(parts, " · ")
}

// shortCategory：「衣服 Clothes」→「衣服」，「本体」→「模型本体」
func shortCategory(c string) string {
	if c == "本体" {
		return "模型本体"
	}
	if head, _, ok := strings.Cut(c, " "); ok && head != "" && !isASCII(head) {
		return head
	}
	return c
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// itemsOf：ID → 素材（跳过已经不在的）。调用方持有读锁。
func (lib *library) itemsOf(ids []string) []*Item {
	out := make([]*Item, 0, len(ids))
	for _, id := range ids {
		if it := lib.item(id); it != nil {
			out = append(out, it)
		}
	}
	return out
}

// handleTags：GET /api/tags。「标签」页：按分组列出规范标签和本地素材数，外加几个热门标签（带封面）。
func (lib *library) handleTags(w http.ResponseWriter, r *http.Request) {
	lib.mu.RLock()
	groups := lib.canonGroups
	canon := lib.canonItems
	vis := lib.visibilityFor(r)
	if vis != nil {
		// 访客：只算看得到的素材（成人内容、屏蔽的分类不进数量和封面）
		canon = map[string][]string{}
		for key, ids := range lib.canonItems {
			for _, id := range ids {
				if vis.allows(lib, lib.item(id)) {
					canon[key] = append(canon[key], id)
				}
			}
		}
		groups = summarizeCanon(canon, lib.canonRaw, lib.byID)
		for gi := range groups {
			if groups[gi].Name == "其他" {
				continue
			}
			for ti := range groups[gi].Tags {
				t := &groups[gi].Tags[ti]
				t.Hint = facetHint(lib.tagFacets(lib.itemsOf(canon[t.Key]), nil, nil))
			}
		}
	}
	tagged := map[string]bool{}
	for key, ids := range canon {
		if !strings.HasPrefix(key, "其他/") {
			for _, id := range ids {
				tagged[id] = true
			}
		}
	}
	total := 0
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if vis.allows(lib, item) {
				total++
			}
		}
	}
	lib.mu.RUnlock()
	if groups == nil {
		groups = []tagGroupStat{}
	}
	// 热门：风格、颜色、服装、主题里素材最多、封面不重复的 8 个
	var featured []tagStat
	usedCover := map[string]bool{}
	var pool []tagStat
	for _, g := range groups {
		if g.Name == "风格" || g.Name == "颜色" || g.Name == "服装" || g.Name == "季节" || g.Name == "主题" {
			pool = append(pool, g.Tags...)
		}
	}
	sort.SliceStable(pool, func(i, j int) bool { return pool[i].Count > pool[j].Count })
	for _, t := range pool {
		if len(featured) == 8 {
			break
		}
		if t.CoverID == "" || usedCover[t.CoverID] {
			continue
		}
		usedCover[t.CoverID] = true
		featured = append(featured, t)
	}
	if featured == nil {
		featured = []tagStat{}
	}
	writeJSON(w, 200, map[string]any{"groups": groups, "featured": featured, "tagged": len(tagged), "total": total})
}

// canonSet：同时带这几个规范标签的素材。调用方持有读锁。
func (lib *library) canonSet(keys []string) map[string]bool {
	set := map[string]bool{}
	for i, key := range keys {
		next := map[string]bool{}
		ids := lib.canonItems[key]
		if raw, ok := strings.CutPrefix(key, "其他/"); ok && len(ids) == 0 {
			// 已归类的原始标签仍可通过以前保存的筛选链接精确查找。
			if folded := foldText(raw); len(rawToCanon[folded]) > 0 {
				ids = lib.tagItems[folded]
			}
		}
		for _, id := range ids {
			if i == 0 || set[id] {
				next[id] = true
			}
		}
		set = next
	}
	return set
}

// tagCards：这个素材每个标签的本地情况。调用方需持有读锁。
func (lib *library) tagCards(item *Item, tags []string, vis *visibility) []tagCard {
	cards := []tagCard{}
	for _, t := range tags {
		c := tagCard{Tag: t}
		for _, id := range lib.tagItems[foldText(t)] {
			other := lib.item(id)
			if other == nil || id == item.ID || other.Booth == item.Booth || !vis.allows(lib, other) {
				continue
			}
			c.Count++
			if c.CoverID == "" && other.Cover != "" {
				c.CoverID, c.Cover = id, other.Cover
			}
		}
		cards = append(cards, c)
	}
	// 本地有同标签素材的排在前面，其余保持 BOOTH 上的顺序
	sort.SliceStable(cards, func(i, j int) bool { return cards[i].Count > 0 && cards[j].Count == 0 })
	return cards
}

// shopOthers：同一店铺的其他商品，每个商品取一个素材，最多 12 个。调用方需持有读锁。
func (lib *library) shopOthers(item *Item, shop string, vis *visibility) (views []itemView, total int) {
	views = []itemView{}
	identity := func(it *Item) string {
		if it.Booth != "" {
			return it.Booth
		}
		if it.Source != nil {
			return it.Source.URL
		}
		return ""
	}
	seen := map[string]bool{identity(item): true}
	for _, id := range lib.shopItems[shop] {
		other := lib.item(id)
		if other == nil || seen[identity(other)] || !vis.allows(lib, other) {
			continue
		}
		if item.Booth != "" && other.Booth == "" || item.Booth == "" && (other.Source == nil || item.Source == nil || other.Source.Platform != item.Source.Platform) {
			continue
		}
		seen[identity(other)] = true
		total++
		if len(views) < 12 {
			views = append(views, lib.view(other))
		}
	}
	return views, total
}

func hasTag(info *boothInfo, folded string) bool {
	if info == nil {
		return false
	}
	for _, t := range info.Tags {
		if foldText(t) == folded {
			return true
		}
	}
	return false
}
