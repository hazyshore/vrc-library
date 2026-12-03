package main

import (
	"math"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// 下载前预选分类：照着「你自己已经怎么分的」来放。
//   1. 商品名里只认出一个模型（「【クマリ専用】」「for Kumaly」），而且不是「N アバター対応」：
//      去「单模型适配 / 这个模型」，再在这个模型下面挑子分类。
//   2. 否则在其他分类（不含单模型适配）里挑。
//   挑法：先找库里和这个商品最像的已分类素材（商品名、BOOTH 标签、店铺、类别，和「整理建议」同一套
//   词袋 + IDF + 余弦相似度），按它们所在的分类投票——用户把同类东西放在哪，新的就放哪。
//   分类名里的关键词（ネイル → 美甲 Nail）只加一点分；完全没有相似素材时才退回只看分类名关键词。
//   以前只看关键词、命中一样多时越深越优先，「テクスチャ」这种泛词会把美甲贴图选进很深的「…贴图和材质」文件夹。
//   3. 都没有：不推荐，页面从上次的位置打开。
// 只是预选，下载前照样可以改。

type dirSuggestion struct {
	Path string   `json:"path"`
	Name string   `json:"name"`
	Why  []string `json:"why,omitempty"`
}

// 「10アバター対応」「3 Avatars」「多アバター」：适配好几个模型的商品不进单模型
var multiAvatar = regexp.MustCompile(`(?i)(\d+)\s*(?:アバター|体|avatars?)|複数アバター|多アバター|マルチアバター`)

// 放着还没整理的素材的文件夹：里面的素材不能当「分在这里」的例子
var inboxDir = regexp.MustCompile(`(?i)未整理|未分类|未分類|待整理|unsorted|inbox`)

const (
	dirNeighbors = 12   // 投票的相似素材个数
	dirMinSim    = 0.05 // 相似度低于这个的不算
	dirMinVote   = 0.12 // 最高票低于这个就当没有相似素材，退回关键词
	dirTermBonus = 0.08 // 分类名关键词每命中一个加的分
)

// dirModel：已分类素材的向量和所在分类，由 buildSuggestionsOnce 顺便建好。
type dirModel struct {
	n        float64
	df       map[string]int
	skip     map[string]bool
	vecs     map[string]sparseVec // 素材 ID → 向量（已乘 IDF、归一化）
	cat      map[string]string    // 素材 ID → 它所在的分类（树路径）
	postings map[string][]string  // 词 → 含有它的素材 ID
}

// itemCategory：素材「放在哪个分类里」。商品文件夹（整个文件夹算一个素材，或只装着一个商品的文件夹）算它的上一级。
func itemCategory(item *Item, products map[string]bool) string {
	p := treePath(item.Root, item.Dir)
	if item.Dir != "" && (products[p] || (item.Base == item.Dir && (item.Kind == "folder" || item.Kind == "extracted" || item.Kind == "pack"))) {
		p = path.Dir(p)
	}
	if strings.Contains(p, "/") && inboxDir.MatchString(p) {
		return ""
	}
	return p
}

func newDirModel(n float64, df map[string]int, skip map[string]bool, vecs map[string]sparseVec, cats map[string]string) *dirModel {
	m := &dirModel{n: n, df: df, skip: skip, vecs: map[string]sparseVec{}, cat: cats, postings: map[string][]string{}}
	for id, c := range cats {
		if c == "" || !strings.Contains(c, "/") {
			continue
		}
		m.vecs[id] = vecs[id]
		for w := range vecs[id] {
			m.postings[w] = append(m.postings[w], id)
		}
	}
	return m
}

type dirNeighbor struct {
	id  string
	sim float64
}

// neighbors：和这个商品最像的已分类素材；within 不为空时只看这个分类下面的，skip 下面的不看。
func (m *dirModel) neighbors(title string, tags []string, category, within, skip string, include func(id, category string) bool) []dirNeighbor {
	raw := rawVector(&Item{Title: title}, &boothInfo{Status: "ok", Name: title, Tags: tags, Category: category}, "", "", m.skip)
	q := sparseVec{}
	var norm float64
	for w, x := range raw {
		idf := math.Log(m.n / float64(m.df[w]+1))
		if idf <= 0 {
			continue
		}
		q[w] = x * idf
		norm += q[w] * q[w]
	}
	if norm == 0 {
		return nil
	}
	norm = math.Sqrt(norm)
	sims := map[string]float64{}
	for w, x := range q {
		for _, id := range m.postings[w] {
			sims[id] += x / norm * m.vecs[id][w]
		}
	}
	var out []dirNeighbor
	for id, s := range sims {
		c := m.cat[id]
		if s < dirMinSim || (within != "" && !underPath(c, within)) || (skip != "" && underPath(c, skip)) || !include(id, c) {
			continue
		}
		out = append(out, dirNeighbor{id, s})
	}
	sort.Slice(out, func(a, b int) bool {
		return out[a].sim > out[b].sim || out[a].sim == out[b].sim && out[a].id < out[b].id
	})
	if len(out) > dirNeighbors {
		out = out[:dirNeighbors]
	}
	return out
}

func (lib *library) suggestDownloadDir(title string, tags []string, category string) *dirSuggestion {
	return lib.suggestDir(title, tags, category, nil, nil)
}

// allowed 非空时只向这些正式分类推荐；整理未整理素材时使用本轮的新模型。
func (lib *library) suggestDir(title string, tags []string, category string, allowed map[string]bool, model *dirModel) *dirSuggestion {
	m := lib.queryMatcher()
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.tree == nil {
		return nil
	}
	excluded := lib.settings.NoSuggestDirs
	feat := suggestFeatures(&Item{Title: title}, &boothInfo{Status: "ok", Tags: tags, Category: category}, "")
	nameHits := func(name string) []string {
		var words []string
		for _, t := range dictTerms(name) {
			if termHit(feat, t) > 0 {
				words = append(words, t)
			}
		}
		return words
	}
	// 关键词兜底：节点下名字命中词最多的文件夹，同样多时越深越具体
	var best func(node *treeNode, depth int, skip string) (*treeNode, int, []string)
	best = func(node *treeNode, depth int, skip string) (*treeNode, int, []string) {
		var out *treeNode
		score := 0
		var why []string
		for _, c := range node.Children {
			if c.Path == skip || suggestionPathExcluded(c.Path, excluded) || inboxDir.MatchString(c.Path) {
				continue
			}
			if words := nameHits(c.Name); len(words) > 0 && (allowed == nil || allowed[c.Path]) {
				if s := len(words)*10 + depth; s > score {
					out, score, why = c, s, []string{strings.Join(words, "、") + " → " + c.Name}
				}
			}
			if depth < 4 {
				if deeper, ds, dw := best(c, depth+1, skip); deeper != nil && ds > score {
					out, score, why = deeper, ds, dw
				}
			}
		}
		return out, score, why
	}
	// 相似素材投票：within 下面（为空时是全部，除 skip 下面）挑票最多的分类
	vote := func(within, skip string) *dirSuggestion {
		if model == nil {
			model = lib.dirModel
		}
		if model == nil {
			return nil
		}
		near := model.neighbors(title, tags, category, within, skip, func(id, cat string) bool {
			if len(excluded) == 0 {
				return true
			}
			item := lib.byID[id]
			return (allowed == nil || allowed[cat]) && !suggestionPathExcluded(cat, excluded) &&
				(item == nil || !suggestionItemExcluded(item, excluded)) && findNode(lib.tree, cat) != nil
		})
		votes := map[string]float64{}
		example := map[string]string{}
		count := map[string]int{}
		for _, nb := range near {
			c := model.cat[nb.id]
			if allowed != nil && !allowed[c] {
				continue
			}
			votes[c] += nb.sim
			count[c]++
			if example[c] == "" {
				if item := lib.byID[nb.id]; item != nil {
					example[c] = shortTitle(item.Title)
				}
			}
		}
		var top string
		var topScore float64
		var topWords []string
		for c, v := range votes {
			node := findNode(lib.tree, c)
			if node == nil {
				continue
			}
			words := nameHits(node.Name)
			s := v + dirTermBonus*float64(min(len(words), 2))
			if s > topScore || s == topScore && c < top {
				top, topScore, topWords = c, s, words
			}
		}
		if top == "" || votes[top] < dirMinVote {
			return nil
		}
		node := findNode(lib.tree, top)
		why := []string{"库里相似的 " + strconv.Itoa(count[top]) + " 个素材放在这里（如「" + example[top] + "」）"}
		if len(topWords) > 0 {
			why = append(why, "分类名也对得上："+strings.Join(topWords, "、"))
		}
		return &dirSuggestion{Path: node.Path, Name: node.Name, Why: why}
	}

	singlePath := ""
	if lib.singleDir != "" {
		singlePath = treePath(lib.singleRoot, lib.singleDir)
	}
	folders := lib.singleNames
	if allowed != nil {
		singlePath = ""
		var names []string
		for p := range allowed {
			parts := strings.Split(p, "/")
			if len(parts) >= 3 && isSingleDirName(parts[1]) {
				singlePath = strings.Join(parts[:2], "/")
				names = append(names, parts[2])
			}
		}
		m = newMatcher(names, lib.aliasText())
		folders = names
	}
	// 1. 单模型专用
	if singlePath != "" && !multiAvatar.MatchString(title) {
		single := avatarFoldersByName(folders)
		found := map[string]bool{}
		m.find(title, found)
		configured := parseAliasText(lib.aliasText())
		folded := foldText(title)
		for name := range single {
			if ja := japaneseName(name, configured); ja != "" && strings.Contains(folded, foldText(ja)) {
				found[name] = true
			}
		}
		if len(found) == 1 {
			var avatar string
			for a := range found {
				avatar = a
			}
			if node := findNode(lib.tree, singlePath+"/"+single[avatar]); single[avatar] != "" && node != nil && !suggestionPathExcluded(node.Path, excluded) {
				why := []string{"商品名里是 " + avatar + " 专用"}
				// 未整理跨目录分类先看模型下的类型名，避免相似衣服样本压过明确的妆容关键词。
				if allowed != nil {
					if sub, _, w := best(node, 1, ""); sub != nil {
						return &dirSuggestion{Path: sub.Path, Name: sub.Name, Why: append(why, w...)}
					}
				}
				if s := vote(node.Path, ""); s != nil && s.Path != node.Path {
					s.Why = append(why, s.Why...)
					return s
				}
				if sub, _, w := best(node, 1, ""); sub != nil {
					return &dirSuggestion{Path: sub.Path, Name: sub.Name, Why: append(why, w...)}
				}
				if allowed == nil || allowed[node.Path] {
					return &dirSuggestion{Path: node.Path, Name: node.Name, Why: why}
				}
				return nil
			}
		}
	}
	// 2. 其他分类：先看相似素材放在哪，没有再按分类名关键词
	if s := vote("", singlePath); s != nil {
		return s
	}
	if node, _, why := best(lib.tree, 0, singlePath); node != nil {
		return &dirSuggestion{Path: node.Path, Name: node.Name, Why: why}
	}
	return nil
}
