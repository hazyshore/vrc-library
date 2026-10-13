package main

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// 整理建议（第二版）：找「最像的已分类素材」投票，再用你自己的分类回测定门槛。
//
//   特征：标题、BOOTH 商品名（权重 1）、BOOTH 标签（1.5）、店铺（1.2）、购买选项名（0.6）、
//         商品介绍正文（0.4，只取前 4000 字）、BOOTH 类别（0.3）；模型名（Airi、Manuka…）不算，
//         它们在各分类里都有。每个词再乘以 IDF（越少见越有区分度），向量归一化后用余弦相似度。
//   打分：在这个文件夹的各子分类里，找与它最像的 10 个已分类素材，按相似度给它们所在的子分类投票；
//         子分类名里的关键词（女仆 → メイド 等）命中再加分。置信度 = 第一名得分占全部得分的比例。
//   回测：把已经分好的素材逐个当成「没分过」，用其余的素材猜它该去哪，统计猜对的比例，
//         按每个文件夹找出「置信度到多少时命中率能到 80%」，只对达到这个门槛的素材给建议。

const (
	knnK            = 10
	targetPrecision = 0.80
	maxBacktest     = 800 // 每个文件夹最多回测这么多个（按顺序等间隔抽样）
)

type suggestStats struct {
	Tested    int     `json:"tested"`    // 回测了多少个已分类素材
	Correct   int     `json:"correct"`   // 给出建议且猜对的
	Suggested int     `json:"suggested"` // 回测中达到门槛、给出了建议的
	Precision float64 `json:"precision"` // 给出建议时的命中率
	Coverage  float64 `json:"coverage"`  // 有建议的比例
	Top1      float64 `json:"top1"`      // 不设门槛时第一名就对的比例
	At        int64   `json:"at"`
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

// rawVector：带字段权重的词袋（还没乘 IDF）。
func rawVector(item *Item, info *boothInfo, intro string, skip map[string]bool) sparseVec {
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
		item *Item
		info *boothInfo
	}
	items := make([]itemData, 0, len(index.Items))
	for _, item := range index.Items {
		items = append(items, itemData{item, lib.boothCache[item.Booth]})
	}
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
		v := rawVector(d.item, d.info, intro, skip)
		raw[d.item.ID] = v
		for w := range v {
			df[w]++
		}
		dictFeat[d.item.ID] = suggestFeatures(d.item, d.info)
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

	result := map[string][]suggestion{}
	var stats suggestStats
	var top1 int
	var walk func(node *treeNode)
	walk = func(node *treeNode) {
		var targets []*treeNode
		for _, c := range node.Children {
			if !products[c.Path] {
				targets = append(targets, c)
			}
		}
		if direct := byPath[node.Path]; len(targets) >= 2 {
			m := newKnnModel(targets, byPath, vecs, dictFeat)
			bt := m.backtest()
			stats.Tested += bt.tested
			stats.Correct += bt.correct
			stats.Suggested += bt.suggested
			top1 += bt.top1
			for _, item := range direct {
				if s := m.suggest(item, bt.threshold); len(s) > 0 {
					result[item.ID] = s
				}
			}
		}
		for _, c := range node.Children {
			walk(c)
		}
	}
	for _, root := range tree.Children {
		walk(root)
	}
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
	tested, suggested, correct, top1 int
}

// backtest：留一法回测，找到命中率达到 80% 的最低置信度门槛。
func (m *knnModel) backtest() backtestResult {
	type sample struct {
		conf float64
		ok   bool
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
			samples = append(samples, sample{0, false})
			continue
		}
		ok := scores[0].i == m.labels[k]
		if ok {
			res.top1++
		}
		samples = append(samples, sample{confidence(scores), ok})
	}
	res.tested = len(samples)
	sort.Slice(samples, func(a, b int) bool { return samples[a].conf > samples[b].conf })
	// 从高置信度往下累加，找命中率仍 ≥ 80% 的最低门槛（至少 5 个样本才算数）
	correct := 0
	for i, s := range samples {
		if s.conf <= 0 {
			break
		}
		if s.ok {
			correct++
		}
		count := i + 1
		if count >= 5 && float64(correct)/float64(count) >= targetPrecision {
			res.threshold, res.suggested, res.correct = s.conf, count, correct
		}
	}
	// 已分类的素材太少、回测不出门槛时，只在非常有把握时给建议
	if res.suggested == 0 && res.tested < 5 {
		res.threshold = 0.7
	}
	return res
}

// suggest：达到门槛时给出建议（第一名 + 最多两个备选）。
func (m *knnModel) suggest(item *Item, threshold float64) []suggestion {
	scores := m.score(item, -1)
	if len(scores) == 0 || scores[0].score <= 0 || confidence(scores) < threshold {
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
