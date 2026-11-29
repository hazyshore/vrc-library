package main

import (
	"hash/fnv"
	"net/http"
	"sort"
	"strings"
)

// 「标签」页里的另外两栏：
//   - 模型素材表：我的模型（没设时取素材最多的几个）× 素材类型，一眼看出哪个模型哪类素材少；
//   - 店铺：本地有素材的 BOOTH 店铺，各有几个、主要是哪类、常见标签。
// 以及列表的「随机」排序。

// catOf：素材类型的短名（「衣服」「头发」「模型本体」…），选了模型或标签后按它细分。调用方持有读锁。
func (lib *library) catOf(item *Item) string {
	c, _ := lib.itemCategory(item)
	if c == "" {
		return ""
	}
	return shortCategory(c)
}

// categoryCounts：按类型计数，从多到少，最多 n 个。调用方持有读锁。
func (lib *library) categoryCounts(items []*Item, n int) []facetCount {
	m := map[string]int{}
	for _, item := range items {
		if c := lib.catOf(item); c != "" {
			m[c]++
		}
	}
	return topCounts(m, n)
}

func topCounts(m map[string]int, n int) []facetCount {
	out := []facetCount{}
	for k, c := range m {
		out = append(out, facetCount{Name: k, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// shuffleBySeed：「随机」排序。同一个 seed 顺序固定，翻页不会重复或漏掉；换 seed 就是「换一批」。
func shuffleBySeed(items []*Item, seed string) {
	key := make(map[*Item]uint64, len(items))
	for _, it := range items {
		h := fnv.New64a()
		h.Write([]byte(seed))
		h.Write([]byte{0})
		h.Write([]byte(it.ID))
		key[it] = h.Sum64()
	}
	sort.Slice(items, func(i, j int) bool { return key[items[i]] < key[items[j]] })
}

type gapRow struct {
	Name  string         `json:"name"`
	Total int            `json:"total"`
	Cells map[string]int `json:"cells"`
}

// handleGap：GET /api/gap。模型素材表。
func (lib *library) handleGap(w http.ResponseWriter, r *http.Request) {
	mine := lib.myAvatars(r)
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	vis := lib.visibilityFor(r) // 访客：只算看得到的素材
	names := mine
	if len(names) == 0 {
		for name := range lib.avatarCounts {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			if lib.avatarCounts[names[i]] != lib.avatarCounts[names[j]] {
				return lib.avatarCounts[names[i]] > lib.avatarCounts[names[j]]
			}
			return names[i] < names[j]
		})
		if len(names) > 12 {
			names = names[:12]
		}
	}
	rows := make([]gapRow, len(names))
	index := map[string]int{}
	for i, name := range names {
		rows[i] = gapRow{Name: name, Cells: map[string]int{}}
		index[name] = i
	}
	catTotal := map[string]int{}
	if lib.index != nil {
		for _, item := range lib.index.Items {
			refs := lib.avatarsByID[item.ID]
			if len(refs) == 0 || !vis.allows(lib, item) {
				continue
			}
			c := lib.catOf(item)
			if c == "" {
				c = "其他"
			}
			seen := map[int]bool{}
			for _, ref := range refs {
				i, ok := index[ref.Name]
				if !ok || seen[i] {
					continue
				}
				seen[i] = true
				rows[i].Cells[c]++
				rows[i].Total++
				catTotal[c]++
			}
		}
	}
	// 列：类型按总数从多到少，最多 9 列，剩下的并进「其他」
	cats := topCounts(catTotal, 0)
	if len(cats) > 9 {
		keep := map[string]bool{}
		for _, c := range cats[:8] {
			keep[c.Name] = true
		}
		other := 0
		for _, c := range cats[8:] {
			other += c.Count
		}
		for i := range rows {
			for name, n := range rows[i].Cells {
				if !keep[name] {
					delete(rows[i].Cells, name)
					rows[i].Cells["其他"] += n
				}
			}
		}
		cats = cats[:8:8]
		if keep["其他"] {
			for i := range cats {
				if cats[i].Name == "其他" {
					cats[i].Count += other
				}
			}
		} else {
			cats = append(cats, facetCount{Name: "其他", Count: other})
		}
	}
	writeJSON(w, 200, map[string]any{"avatars": rows, "cats": cats, "mine": len(mine) > 0})
}

type shopCover struct {
	ID    string `json:"id"`
	Cover string `json:"cover"`
}

type shopStat struct {
	Name   string      `json:"name"`
	Count  int         `json:"count"`
	Covers []shopCover `json:"covers"` // 最新的 3 个有封面的素材
	Latest string      `json:"latest,omitempty"`
	Types  []string    `json:"types"`
	Tags   []string    `json:"tags"`
}

// handleShops：GET /api/shops。本地有素材的店铺，按素材数从多到少。
func (lib *library) handleShops(w http.ResponseWriter, r *http.Request) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	vis := lib.visibilityFor(r) // 访客：只算看得到的素材
	out := []shopStat{}
	for shop, ids := range lib.shopItems {
		items := lib.itemsOf(ids)
		if vis != nil {
			kept := items[:0:0]
			for _, it := range items {
				if vis.allows(lib, it) {
					kept = append(kept, it)
				}
			}
			items = kept
		}
		if len(items) == 0 {
			continue
		}
		s := shopStat{Name: shop, Count: len(items), Covers: []shopCover{}, Types: []string{}, Tags: []string{}}
		newest := append([]*Item(nil), items...)
		sort.SliceStable(newest, func(i, j int) bool { return newest[i].Added > newest[j].Added })
		s.Latest = cleanTitle(newest[0].Title)
		for _, it := range newest {
			if it.Cover != "" && len(s.Covers) < 3 {
				s.Covers = append(s.Covers, shopCover{ID: it.ID, Cover: it.Cover})
			}
		}
		for _, c := range lib.categoryCounts(items, 1) {
			s.Types = append(s.Types, c.Name)
		}
		tags := map[string]int{}
		for _, it := range items {
			for _, k := range lib.itemCanon[it.ID] {
				if g, name, _ := strings.Cut(k, "/"); g != "其他" && g != "颜色" {
					tags[name]++
				}
			}
		}
		for _, t := range topCounts(tags, 5) {
			s.Tags = append(s.Tags, t.Name)
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > 600 {
		out = out[:600]
	}
	writeJSON(w, 200, map[string]any{"shops": out})
}

// avatarOverview：每个模型的头像和素材构成。调用方持有读锁。
// 头像优先用「单模型适配/模型名/」下本体的封面，其次是这个模型文件夹里的其他素材，最后是只适配这一个模型的素材。
func (lib *library) avatarOverview(vis *visibility) (map[string]shopCover, map[string][]facetCount, map[string]int) {
	portraits := map[string]shopCover{}
	totals := map[string]int{}
	rank := map[string]int{}
	counts := map[string]map[string]int{}
	if lib.index == nil {
		return portraits, nil, totals
	}
	set := func(name string, r int, item *Item) {
		if old, ok := rank[name]; !ok || r < old {
			rank[name] = r
			portraits[name] = shopCover{ID: item.ID, Cover: item.Cover}
		}
	}
	for _, item := range lib.index.Items {
		if !vis.allows(lib, item) {
			continue
		}
		refs := lib.avatarsByID[item.ID]
		c := lib.catOf(item)
		seen := map[string]bool{}
		for _, ref := range refs {
			if seen[ref.Name] {
				continue
			}
			seen[ref.Name] = true
			totals[ref.Name]++
			if counts[ref.Name] == nil {
				counts[ref.Name] = map[string]int{}
			}
			if c != "" {
				counts[ref.Name][c]++
			}
		}
		if item.Cover == "" {
			continue
		}
		if m := lib.singleAvatarOf(item); m != "" {
			if c == "模型本体" {
				set(m, 0, item)
			} else {
				set(m, 1, item)
			}
		} else if len(seen) == 1 {
			for name := range seen {
				set(name, 2, item)
			}
		}
	}
	types := map[string][]facetCount{}
	for name, m := range counts {
		types[name] = topCounts(m, 5)
	}
	return portraits, types, totals
}

// handlePeek：GET /api/peek?dir=。左侧分类悬停时的小卡片：最新 4 张封面、素材数、子分类数。
func (lib *library) handlePeek(w http.ResponseWriter, r *http.Request) {
	dir := strings.Trim(r.URL.Query().Get("dir"), "/")
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	var items []*Item
	vis := lib.visibilityFor(r)
	if lib.index != nil {
		for _, item := range lib.index.Items {
			p := treePath(item.Root, item.Dir)
			if (dir == "" || p == dir || strings.HasPrefix(p, dir+"/")) && vis.allows(lib, item) {
				items = append(items, item)
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Added > items[j].Added })
	covers := []shopCover{}
	for _, it := range items {
		if it.Cover != "" {
			covers = append(covers, shopCover{ID: it.ID, Cover: it.Cover})
			if len(covers) == 4 {
				break
			}
		}
	}
	subdirs := 0
	if node := findNode(lib.treeFor(vis), dir); node != nil {
		subdirs = len(node.Children)
	}
	writeJSON(w, 200, map[string]any{"covers": covers, "count": len(items), "subdirs": subdirs})
}
