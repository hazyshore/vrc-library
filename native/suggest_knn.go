package main

import (
	"math"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 整理建议（第二版）：找「最像的已分类素材」投票，再用你自己的分类回测定门槛。
//
//   特征：标题、BOOTH 商品名（权重 1）、BOOTH 标签（1.5）、店铺（1.2）、购买选项名（0.6）、
//         压缩包里的文件夹和文件名（0.7，如 Maid_Apron.prefab；没有 Booth 号的素材也有）、
//         商品介绍正文（0.4，只取前 4000 字）、BOOTH 类别（0.3）；模型名（Airi、Manuka…）不算，
//         它们在各分类里都有。每个词再乘以 IDF（越少见越有区分度），向量归一化后用余弦相似度。
//   打分：在这个文件夹的各子分类里，找与它最像的 10 个已分类素材，按相似度给它们所在的子分类投票；
//         子分类名里的关键词（女仆 → メイド 等）命中再加分。置信度 = 第一名得分占全部得分的比例。
//   回测：把已经分好的素材逐个当成「没分过」，用其余的素材猜它该去哪，统计猜对的比例，
//         按每个文件夹找出「置信度到多少时命中率能到 80%」，只对达到这个门槛的素材给建议；
//         再按猜中的子分类分别找门槛（「女仆」「泳装」这类好认的可以放宽），取两者较低的。
//         80% 是「保守」；设置里的推荐力度可以改成「平衡」65%、「积极」50%。
//   只有一个素材、而且这个素材就是整个文件夹的（如「めいどばにー Fullset」），是商品文件夹，不当子分类。
//   「单模型适配」里不给建议（各模型下的分类按资源种类分，由你自己放）。

const (
	knnK        = 10
	maxBacktest = 800 // 每个文件夹最多回测这么多个（按顺序等间隔抽样）
)

// suggestPrecision：推荐力度 → 回测要求的命中率。
func suggestPrecision(level string) float64 {
	switch level {
	case "balanced":
		return 0.65
	case "bold":
		return 0.50
	}
	return 0.80
}

// 压缩包里的路径中太常见、看不出风格的词
var pathStop = map[string]bool{"assets": true, "asset": true, "prefab": true, "prefabs": true, "material": true, "materials": true, "mat": true,
	"texture": true, "textures": true, "tex": true, "fbx": true, "mesh": true, "meshes": true, "model": true, "models": true, "anim": true,
	"animation": true, "animations": true, "animator": true, "controller": true, "shader": true, "shaders": true, "unitypackage": true,
	"readme": true, "png": true, "psd": true, "jpg": true, "common": true, "other": true, "others": true, "data": true, "source": true,
	"sources": true, "script": true, "scripts": true, "editor": true, "resources": true, "folder": true, "files": true, "file": true,
	"version": true, "update": true, "menu": true, "expression": true, "expressions": true, "parameters": true, "sample": true,
	"samples": true, "scene": true, "scenes": true, "modular": true, "liltoon": true, "poiyomi": true, "physbone": true, "blendshape": true,
	"normal": true, "mask": true, "emission": true, "matcap": true, "outline": true, "main": true, "color": true, "default": true,
	"option": true, "options": true, "item": true, "items": true, "blend": true, "unity": true}

// archiveText：压缩包里的文件夹和文件名（去掉扩展名和常见词），拼成一段文字。
func archiveText(paths []string) string {
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		for _, part := range strings.Split(strings.Trim(p, "/"), "/") {
			part = strings.TrimSuffix(part, path.Ext(part))
			for _, w := range splitWords(part, true) {
				if !seen[w] && !pathStop[w] {
					seen[w] = true
					out = append(out, w)
				}
			}
		}
	}
	return strings.Join(out, " ")
}

type suggestStats struct {
	Tested    int           `json:"tested"`    // 回测了多少个已分类素材
	Correct   int           `json:"correct"`   // 给出建议且猜对的
	Suggested int           `json:"suggested"` // 回测中达到门槛、给出了建议的
	Precision float64       `json:"precision"` // 给出建议时的命中率
	Coverage  float64       `json:"coverage"`  // 有建议的比例
	Top1      float64       `json:"top1"`      // 不设门槛时第一名就对的比例
	At        int64         `json:"at"`
	Folders   []folderStats `json:"folders,omitempty"` // 各文件夹的回测与建议数，核对用
}

type folderStats struct {
	Path      string `json:"path"`
	Targets   int    `json:"targets"`   // 子分类数
	Tested    int    `json:"tested"`    // 回测数
	Suggested int    `json:"suggested"` // 回测中给出建议的
	Correct   int    `json:"correct"`
	Direct    int    `json:"direct"`  // 本层还没分的素材
	Given     int    `json:"given"`   // 其中给出建议的
	Special   int    `json:"special"` // 单独放宽门槛的子分类数
}

type sparseVec map[string]float64

type introCacheEntry struct {
	fetched int64
	text    string
}

var (
	suggestBuildMu sync.Mutex
	introCacheMu   sync.Mutex
	introCache     = map[string]introCacheEntry{}
)

// cachedIntro：商品介绍正文（只读一次文件，商品资料重新抓取后才重读）。
func (lib *library) cachedIntro(id string, fetched int64) string {
	introCacheMu.Lock()
	defer introCacheMu.Unlock()
	if e, ok := introCache[id]; ok && e.fetched == fetched {
		return e.text
	}
	text := lib.readBoothIntro(id)
	if r := []rune(text); len(r) > 4000 {
		text = string(r[:4000])
	}
	introCache[id] = introCacheEntry{fetched, text}
	return text
}

// productFolder：没有子文件夹、只有一个素材，而且这个素材就是这个文件夹本身（素材文件夹 / 解压文件夹 / 图片包），
// 或者素材名和文件夹名一个包含另一个（「めいどばにー Fullset」里只有「めいどばにー」）。
func productFolder(c *treeNode, byPath map[string][]*Item) bool {
	items := byPath[c.Path]
	if len(c.Children) > 0 || len(items) != 1 {
		return false
	}
	switch items[0].Kind {
	case "folder", "extracted", "pack":
		return true
	}
	a, b := string(titleKey(c.Name)), string(titleKey(cleanTitle(items[0].Title)))
	return a != "" && b != "" && (strings.Contains(a, b) || strings.Contains(b, a))
}

// rawVector：带字段权重的词袋（还没乘 IDF）。
func rawVector(item *Item, info *boothInfo, intro, archive string, skip map[string]bool) sparseVec {
	v := sparseVec{}
	isName := func(w string) bool {
		if skip[w] {
			return true
		}
		for _, suffix := range []string{"専用", "用", "対応", "向け", "ちゃん", "チャン"} {
			if base := strings.TrimSuffix(w, suffix); base != w && skip[base] {
				return true
			}
		}
		return false
	}
	add := func(text string, weight float64, bigrams bool) {
		for _, w := range splitWords(foldText(text), true) {
			if isName(w) {
				continue
			}
			r := []rune(w)
			if isASCIIWord(w) {
				if len(r) >= 3 && !suggestStop[w] {
					v[w] = math.Max(v[w], weight)
				}
				continue
			}
			if len(r) < 2 {
				continue
			}
			v[w] = math.Max(v[w], weight)
			if bigrams && len(r) > 2 {
				for i := 0; i+2 <= len(r); i++ {
					b := string(r[i : i+2])
					v[b] = math.Max(v[b], weight*0.5)
				}
			}
		}
	}
	add(cleanTitle(item.Title), 1, true)
	add(archive, 0.7, true)
	if info != nil && info.Status != "" {
		add(info.Name, 1, true)
		for _, t := range info.Tags {
			if k := foldText(t); k != "" && !isName(k) {
				v["#"+k] = 1.5
			}
			add(t, 0.8, true)
		}
		if info.Shop != "" {
			v["@"+foldText(info.Shop)] = 1.2
		}
		if info.Category != "" {
			v["^"+foldText(info.Category)] = 0.3
		}
		for _, o := range info.Variations {
			add(o, 0.6, false)
		}
		add(info.Desc, 0.4, false)
		add(intro, 0.4, false)
	}
	return v
}

// buildSuggestions 重新计算全部建议与回测。在重新匹配之后调用；正在算时再次调用会在算完后补算一次。
func (lib *library) buildSuggestions() {
	// 大资源库每次要算几秒：一分钟内最多算一次，期间的请求合并到一分钟后补算
	lib.mu.Lock()
	big := lib.index != nil && len(lib.index.Items) > 3000
	wait := time.Minute - time.Since(time.Unix(lib.suggestStats.At, 0))
	if big && wait > 0 {
		if !lib.suggestScheduled {
			lib.suggestScheduled = true
			time.AfterFunc(wait, func() {
				lib.mu.Lock()
				lib.suggestScheduled = false
				lib.mu.Unlock()
				lib.buildSuggestions()
			})
		}
		lib.mu.Unlock()
		return
	}
	lib.mu.Unlock()
	if !suggestBuildMu.TryLock() {
		lib.mu.Lock()
		lib.suggestDirty = true
		lib.mu.Unlock()
		return
	}
	defer suggestBuildMu.Unlock()
	for {
		lib.buildSuggestionsOnce()
		lib.mu.Lock()
		again := lib.suggestDirty
		lib.suggestDirty = false
		lib.mu.Unlock()
		if !again {
			return
		}
	}
}

func (lib *library) buildSuggestionsOnce() {
	lib.mu.RLock()
	index, tree := lib.index, lib.tree
	if index == nil || tree == nil {
		lib.mu.RUnlock()
		return
	}
	products := map[string]bool{}
	for _, p := range index.ProductDirs {
		products[p] = true
	}
	skip := lib.avatarNameTokens() // 模型名（含日文写法）在各分类里都有，不参与比较
	type itemData struct {
		item    *Item
		info    *boothInfo
		archive string
	}
	items := make([]itemData, 0, len(index.Items))
	for _, item := range index.Items {
		var paths []string
		if item.Root < len(lib.roots) {
			base := displayPath(lib.roots[item.Root], item.Base)
			for _, f := range item.Files {
				if entry := lib.listings[filepath.Join(base, f.Name)]; entry != nil {
					paths = append(paths, entry.Paths...)
				}
			}
		}
		items = append(items, itemData{item, lib.boothCache[item.Booth], archiveText(paths)})
	}
	precision := suggestPrecision(lib.settings.SuggestLevel)
	lib.mu.RUnlock()

	// 特征与 IDF
	dictFeat := make(map[string]itemFeatures, len(items))
	raw := make(map[string]sparseVec, len(items))
	df := map[string]int{}
	byPath := map[string][]*Item{}
	for _, d := range items {
		intro := ""
		if d.info != nil && d.info.Status != "" && d.item.Booth != "" {
			intro = lib.cachedIntro(d.item.Booth, d.info.Fetched)
		}
		v := rawVector(d.item, d.info, intro, d.archive, skip)
		raw[d.item.ID] = v
		for w := range v {
			df[w]++
		}
		dictFeat[d.item.ID] = suggestFeatures(d.item, d.info, d.archive)
		p := treePath(d.item.Root, d.item.Dir)
		byPath[p] = append(byPath[p], d.item)
	}
	n := float64(len(items) + 1)
	vecs := make(map[string]sparseVec, len(raw))
	for id, v := range raw {
		out := sparseVec{}
		var norm float64
		for w, x := range v {
			idf := math.Log(n / float64(df[w]+1))
			if idf <= 0 {
				continue
			}
			out[w] = x * idf
			norm += out[w] * out[w]
		}
		if norm > 0 {
			norm = math.Sqrt(norm)
			for w := range out {
				out[w] /= norm
			}
		}
		vecs[id] = out
	}

	// 下载前预选分类：同一套向量，记下每个素材所在的分类
	cats := make(map[string]string, len(items))
	for _, d := range items {
		cats[d.item.ID] = itemCategory(d.item, products)
	}
	model := newDirModel(n, df, skip, vecs, cats)

	result := map[string][]suggestion{}
	var stats suggestStats
	var top1 int
	var walk func(node *treeNode)
	walk = func(node *treeNode) {
		if lib.singleDir != "" && node.Path == treePath(lib.singleRoot, lib.singleDir) {
			return
		}
		var targets []*treeNode
		for _, c := range node.Children {
			if !products[c.Path] && !productFolder(c, byPath) {
				targets = append(targets, c)
			}
		}
		if direct := byPath[node.Path]; len(targets) >= 2 {
			m := newKnnModel(targets, byPath, vecs, dictFeat)
			bt := m.backtest(precision)
			stats.Tested += bt.tested
			stats.Correct += bt.correct
			stats.Suggested += bt.suggested
			top1 += bt.top1
			fs := folderStats{Path: node.Path, Targets: len(targets), Tested: bt.tested, Suggested: bt.suggested, Correct: bt.correct, Direct: len(direct), Special: len(bt.perTarget)}
			for _, item := range direct {
				if s := m.suggest(item, bt); len(s) > 0 {
					result[item.ID] = s
					fs.Given++
				}
			}
			stats.Folders = append(stats.Folders, fs)
		}
		for _, c := range node.Children {
			walk(c)
		}
	}
	for _, root := range tree.Children {
		walk(root)
	}
	// 只留本层还有没分的素材的文件夹，按数量取前 30 个
	kept := stats.Folders[:0]
	for _, f := range stats.Folders {
		if f.Direct > 0 {
			kept = append(kept, f)
		}
	}
	sort.Slice(kept, func(a, b int) bool { return kept[a].Direct > kept[b].Direct })
	if len(kept) > 30 {
		kept = kept[:30]
	}
	stats.Folders = kept
	if stats.Tested > 0 {
		stats.Coverage = float64(stats.Suggested) / float64(stats.Tested)
		stats.Top1 = float64(top1) / float64(stats.Tested)
	}
	if stats.Suggested > 0 {
		stats.Precision = float64(stats.Correct) / float64(stats.Suggested)
	}
	stats.At = time.Now().Unix()
	lib.mu.Lock()
	lib.suggestions = result
	lib.suggestStats = stats
	lib.dirModel = model
	lib.mu.Unlock()
}

type knnModel struct {
	targets  []*treeNode
	terms    [][]string
	labeled  []*Item
	labels   []int
	vecs     map[string]sparseVec
	dict     map[string]itemFeatures
	postings map[string][]int // 词 → 含有它的已分类素材（下标）
}

func newKnnModel(targets []*treeNode, byPath map[string][]*Item, vecs map[string]sparseVec, dict map[string]itemFeatures) *knnModel {
	m := &knnModel{targets: targets, vecs: vecs, dict: dict, postings: map[string][]int{}}
	for i, c := range targets {
		m.terms = append(m.terms, dictTerms(c.Name))
		for p, items := range byPath {
			if p != c.Path && !strings.HasPrefix(p, c.Path+"/") {
				continue
			}
			for _, item := range items {
				k := len(m.labeled)
				m.labeled = append(m.labeled, item)
				m.labels = append(m.labels, i)
				for w := range vecs[item.ID] {
					m.postings[w] = append(m.postings[w], k)
				}
			}
		}
	}
	return m
}

type scoredTarget struct {
	i     int
	score float64
	near  []int // 最像的几个邻居（下标）
	terms []string
}

// score：各子分类的得分（从高到低），exclude 是回测时排除的自己。
func (m *knnModel) score(item *Item, exclude int) []scoredTarget {
	v := m.vecs[item.ID]
	sims := map[int]float64{}
	for w, x := range v {
		for _, k := range m.postings[w] {
			if k != exclude {
				sims[k] += x * m.vecs[m.labeled[k].ID][w]
			}
		}
	}
	type pair struct {
		k   int
		sim float64
	}
	near := make([]pair, 0, len(sims))
	for k, s := range sims {
		if s > 0.02 {
			near = append(near, pair{k, s})
		}
	}
	sort.Slice(near, func(a, b int) bool { return near[a].sim > near[b].sim })
	if len(near) > knnK {
		near = near[:knnK]
	}
	scores := make([]scoredTarget, len(m.targets))
	for i := range scores {
		scores[i].i = i
	}
	for _, p := range near {
		t := &scores[m.labels[p.k]]
		t.score += p.sim
		if len(t.near) < 2 {
			t.near = append(t.near, p.k)
		}
	}
	f := m.dict[item.ID]
	for i, terms := range m.terms {
		hits := 0
		for _, term := range terms {
			if hits < 2 && termHit(f, term) {
				scores[i].score += 0.35
				scores[i].terms = append(scores[i].terms, term)
				hits++
			}
		}
	}
	sort.SliceStable(scores, func(a, b int) bool { return scores[a].score > scores[b].score })
	return scores
}

func confidence(scores []scoredTarget) float64 {
	var total float64
	for _, s := range scores {
		total += s.score
	}
	if total <= 0 || len(scores) == 0 {
		return 0
	}
	return scores[0].score / total
}

type backtestResult struct {
	threshold                        float64
	perTarget                        map[int]float64 // 按猜中的子分类单独定的门槛（比 threshold 低时才有）
	tested, suggested, correct, top1 int
}

// thresholdFor：猜第 i 个子分类时用的门槛。
func (bt backtestResult) thresholdFor(i int) float64 {
	if t, ok := bt.perTarget[i]; ok && t < bt.threshold {
		return t
	}
	return bt.threshold
}

// lowestThreshold：samples 已按置信度从高到低排好，找命中率仍 ≥ 80% 的最低置信度（至少 min 个样本才算数）。
func lowestThreshold(confs []float64, oks []bool, min int, precision float64) (float64, bool) {
	best, found, correct := 0.0, false, 0
	for i, c := range confs {
		if c <= 0 {
			break
		}
		if oks[i] {
			correct++
		}
		if count := i + 1; count >= min && float64(correct)/float64(count) >= precision {
			best, found = c, true
		}
	}
	return best, found
}

// backtest：留一法回测，找到命中率达到 80% 的最低置信度门槛。
func (m *knnModel) backtest(precision float64) backtestResult {
	type sample struct {
		conf float64
		ok   bool
		pred int
	}
	var samples []sample
	step := 1
	if len(m.labeled) > maxBacktest {
		step = len(m.labeled)/maxBacktest + 1
	}
	res := backtestResult{threshold: 1.01}
	for k := 0; k < len(m.labeled); k += step {
		scores := m.score(m.labeled[k], k)
		if len(scores) == 0 || scores[0].score <= 0 {
			samples = append(samples, sample{0, false, -1})
			continue
		}
		ok := scores[0].i == m.labels[k]
		if ok {
			res.top1++
		}
		samples = append(samples, sample{confidence(scores), ok, scores[0].i})
	}
	res.tested = len(samples)
	sort.Slice(samples, func(a, b int) bool { return samples[a].conf > samples[b].conf })
	// 从高置信度往下累加，找命中率仍 ≥ 80% 的最低门槛（至少 5 个样本才算数）
	confs, oks := make([]float64, len(samples)), make([]bool, len(samples))
	for i, s := range samples {
		confs[i], oks[i] = s.conf, s.ok
	}
	if t, ok := lowestThreshold(confs, oks, 5, precision); ok {
		res.threshold = t
	} else if res.tested < 5 {
		// 已分类的素材太少、回测不出门槛时，只在非常有把握时给建议
		res.threshold = 0.7
	}
	// 再按猜中的子分类分别找门槛：子分类多、彼此相像的文件夹（如几十种衣服风格）整体到不了 80%，
	// 但其中好认的（女仆、泳装…）单独看可以
	byPred := map[int][]int{}
	for k, s := range samples {
		if s.pred >= 0 {
			byPred[s.pred] = append(byPred[s.pred], k)
		}
	}
	res.perTarget = map[int]float64{}
	for pred, ks := range byPred {
		c, o := make([]float64, len(ks)), make([]bool, len(ks))
		for j, k := range ks {
			c[j], o[j] = samples[k].conf, samples[k].ok
		}
		if t, ok := lowestThreshold(c, o, 4, precision); ok && t < res.threshold {
			res.perTarget[pred] = t
		}
	}
	for _, s := range samples {
		if s.pred >= 0 && s.conf > 0 && s.conf >= res.thresholdFor(s.pred) {
			res.suggested++
			if s.ok {
				res.correct++
			}
		}
	}
	return res
}

// suggest：达到门槛时给出建议（第一名 + 最多两个备选）。
func (m *knnModel) suggest(item *Item, bt backtestResult) []suggestion {
	scores := m.score(item, -1)
	if len(scores) == 0 || scores[0].score <= 0 || confidence(scores) < bt.thresholdFor(scores[0].i) {
		return nil
	}
	var out []suggestion
	for k, s := range scores {
		if k >= 3 || s.score <= 0 || (k > 0 && s.score < scores[0].score*0.3) {
			break
		}
		c := m.targets[s.i]
		var why []string
		why = append(why, s.terms...)
		for _, n := range s.near {
			why = append(why, "像「"+shortTitle(m.labeled[n].Title)+"」")
		}
		out = append(out, suggestion{Path: c.Path, Name: c.Name, Score: math.Round(s.score*100) / 100, Why: why})
	}
	return out
}

func shortTitle(title string) string {
	r := []rune(cleanTitle(title))
	if len(r) > 18 {
		return string(r[:18]) + "…"
	}
	return string(r)
}
