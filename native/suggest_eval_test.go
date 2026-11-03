package main

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// 用真实素材库评估整理建议：VRC_SUGGEST_DATA=目录，里面放网页导出的 vrc-suggest-items.json.gz（素材和分类树）
// 和设置里导出的 vrc-library-backup-*.json.gz（BOOTH 资料、别名）。没设时跳过。
// 打印整体和每个文件夹的「第一名就猜对」比例、按门槛给建议时的命中率和覆盖率，以及最常混淆的子分类。
func TestSuggestEvalReal(t *testing.T) {
	dir := os.Getenv("VRC_SUGGEST_DATA")
	if dir == "" {
		t.Skip("没设 VRC_SUGGEST_DATA")
	}
	lib := loadEvalLibrary(t, dir)
	in := lib.suggestInputs()
	report := evalSuggestions(in)
	fmt.Print(report)
}

type evalTree struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	Count    int         `json:"count"`
	Children []*evalTree `json:"children"`
}

func loadEvalLibrary(t testing.TB, dir string) *library {
	t.Helper()
	readGz := func(name string, into any) {
		files, _ := filepath.Glob(filepath.Join(dir, name))
		if len(files) == 0 {
			t.Fatalf("%s 里没有 %s", dir, name)
		}
		f, err := os.Open(files[len(files)-1])
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		z, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(z).Decode(into); err != nil {
			t.Fatal(err)
		}
	}
	var data struct {
		Items []struct {
			ID, Title, Kind, Dir, Base, Booth string
			Root                              int
			Files                             []string
		} `json:"items"`
		Tree     *evalTree           `json:"tree"`
		Listings map[string][]string `json:"listings"` // 以后「导出整理数据」带上：素材 ID → 压缩包里的路径
		Intros   map[string]string   `json:"intros"`   // 商品号 → 介绍正文
		Products []string            `json:"productDirs"`
	}
	readGz("vrc-suggest-items*.json.gz", &data)
	var backup struct {
		Settings settings              `json:"settings"`
		Booth    map[string]*boothInfo `json:"booth"`
	}
	readGz("vrc-library-backup-*.json.gz", &backup)

	index := &Index{ProductDirs: data.Products}
	for _, root := range data.Tree.Children {
		index.Roots = append(index.Roots, root.Name)
	}
	var empty func(n *evalTree)
	empty = func(n *evalTree) {
		if n.Count == 0 && strings.Contains(n.Path, "/") {
			index.EmptyDirs = append(index.EmptyDirs, n.Path)
		}
		for _, c := range n.Children {
			empty(c)
		}
	}
	empty(data.Tree)
	lib := &library{roots: index.Roots, dataDir: t.TempDir(), listings: map[string]*listing{}, boothCache: backup.Booth, settings: backup.Settings,
		analyzeWake: make(chan struct{}, 1), boothWake: make(chan struct{}, 1), settleWake: make(chan struct{}, 1), coverTried: map[string]bool{}, galleryTried: map[string]bool{}}
	if lib.boothCache == nil {
		lib.boothCache = map[string]*boothInfo{}
	}
	for _, it := range data.Items {
		item := &Item{ID: it.ID, Title: it.Title, Kind: it.Kind, Root: it.Root, Dir: it.Dir, Base: it.Base, Booth: it.Booth}
		for _, name := range it.Files {
			item.Files = append(item.Files, FileEntry{Name: name})
		}
		if paths := data.Listings[it.ID]; len(paths) > 0 && len(item.Files) > 0 && it.Root < len(lib.roots) {
			lib.listings[filepath.Join(displayPath(lib.roots[it.Root], it.Base), item.Files[0].Name)] = &listing{Paths: paths}
		}
		index.Items = append(index.Items, item)
	}
	for id, text := range data.Intros {
		if info := lib.boothCache[id]; info != nil {
			introCache[id] = introCacheEntry{info.Fetched, text}
		}
	}
	lib.install(index)
	return lib
}

type evalFolder struct {
	path                                  string
	targets, tested, top1, suggested, hit int
	confused                              map[[2]string]int
}

// evalSuggestions：和正式计算同样的文件夹和门槛，汇总回测结果
func evalSuggestions(in *suggestInputs) string {
	var folders []*evalFolder
	var walk func(node *treeNode)
	walk = func(node *treeNode) {
		if in.single != "" && node.Path == in.single {
			return
		}
		if targets := in.targets(node); len(targets) >= 2 {
			m := newKnnModel(targets, in.byPath, in.vecs, in.dict)
			bt := m.backtest(in.precision)
			f := &evalFolder{path: node.Path, targets: len(targets), tested: bt.tested, top1: bt.top1, suggested: bt.suggested, hit: bt.correct, confused: map[[2]string]int{}}
			for _, s := range m.backtestSamples() {
				if !s.ok && s.pred >= 0 {
					f.confused[[2]string{targets[s.label].Name, targets[s.pred].Name}]++
				}
			}
			folders = append(folders, f)
		}
		for _, c := range node.Children {
			walk(c)
		}
	}
	for _, root := range in.tree.Children {
		walk(root)
	}
	var total evalFolder
	for _, f := range folders {
		total.tested += f.tested
		total.top1 += f.top1
		total.suggested += f.suggested
		total.hit += f.hit
	}
	pct := func(a, b int) string {
		if b == 0 {
			return "  -  "
		}
		return fmt.Sprintf("%5.1f%%", 100*float64(a)/float64(b))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "整体：回测 %d 个，第一名就对 %s；给建议的 %s（覆盖），其中命中 %s\n", total.tested, pct(total.top1, total.tested), pct(total.suggested, total.tested), pct(total.hit, total.suggested))
	sort.Slice(folders, func(a, c int) bool { return folders[a].tested > folders[c].tested })
	for _, f := range folders {
		if f.tested < 15 {
			continue
		}
		fmt.Fprintf(&b, "%-40s 子分类 %3d 回测 %4d  第一名 %s  覆盖 %s  命中 %s\n", f.path, f.targets, f.tested, pct(f.top1, f.tested), pct(f.suggested, f.tested), pct(f.hit, f.suggested))
		type pair struct {
			k [2]string
			n int
		}
		var pairs []pair
		for k, n := range f.confused {
			pairs = append(pairs, pair{k, n})
		}
		sort.Slice(pairs, func(a, c int) bool { return pairs[a].n > pairs[c].n })
		for i, p := range pairs {
			if i >= 3 || p.n < 3 {
				break
			}
			fmt.Fprintf(&b, "      %s → 猜成 %s ×%d\n", p.k[0], p.k[1], p.n)
		}
	}
	return b.String()
}

// 调参：VRC_SUGGEST_DATA 同上，VRC_SUGGEST_TUNE=1 时跑一组参数组合，打印整体和重点文件夹的回测结果
func TestSuggestTuneReal(t *testing.T) {
	dir := os.Getenv("VRC_SUGGEST_DATA")
	if dir == "" || os.Getenv("VRC_SUGGEST_TUNE") == "" {
		t.Skip("没设 VRC_SUGGEST_DATA / VRC_SUGGEST_TUNE")
	}
	lib := loadEvalLibrary(t, dir)
	in := lib.suggestInputs()
	saved := suggestTune
	defer func() { suggestTune = saved }()
	type combo struct {
		k            int
		power, bonus float64
		centroid     float64
	}
	var combos []combo
	for _, k := range []int{5, 10, 20} {
		for _, power := range []float64{1, 2} {
			for _, bonus := range []float64{0.2, 0.35, 0.6} {
				for _, centroid := range []float64{0, 0.5, 1} {
					combos = append(combos, combo{k, power, bonus, centroid})
				}
			}
		}
	}
	titles := []float64{1}
	switch os.Getenv("VRC_SUGGEST_TUNE") {
	case "base":
		combos = []combo{{10, 1, 0.35, 0}}
	case "now": // 现在用的参数
		combos = []combo{{suggestTune.K, suggestTune.Power, suggestTune.TermBonus, suggestTune.Centroid}}
		titles = []float64{suggestTune.TitleMul}
	case "title":
		combos = []combo{{10, 1, 0.35, 0.5}, {10, 2, 0.6, 0.5}, {20, 1, 0.35, 0.5}, {20, 1, 0.6, 0}, {10, 1, 0.6, 0.5}}
		titles = []float64{1, 2, 3, 4}
	}
	focus := []string{"多模型适配衣服", "发型", "饰品", "贴图"}
	for _, c := range combos {
		for _, tm := range titles {
			suggestTune.K, suggestTune.Power, suggestTune.TermBonus, suggestTune.Centroid, suggestTune.TitleMul = c.k, c.power, c.bonus, c.centroid, tm
			s := evalSummary(in, focus)
			fmt.Printf("K=%2d P=%.0f B=%.2f C=%.1f T=%.0f | %s\n", c.k, c.power, c.bonus, c.centroid, tm, s)
		}
	}
}

// evalSummary：整体和重点文件夹（名字含 focus 的、在第一层的）的第一名命中率 / 覆盖 / 命中
func evalSummary(in *suggestInputs, focus []string) string {
	type acc struct{ tested, top1, sug, hit int }
	var total acc
	parts := make([]acc, len(focus))
	var walk func(node *treeNode, depth int)
	walk = func(node *treeNode, depth int) {
		if in.single != "" && node.Path == in.single {
			return
		}
		if targets := in.targets(node); len(targets) >= 2 {
			bt := newKnnModel(targets, in.byPath, in.vecs, in.dict).backtest(in.precision)
			total.tested += bt.tested
			total.top1 += bt.top1
			total.sug += bt.suggested
			total.hit += bt.correct
			for i, f := range focus {
				if depth == 2 && strings.Contains(node.Name, f) {
					parts[i] = acc{bt.tested, bt.top1, bt.suggested, bt.correct}
				}
			}
		}
		for _, c := range node.Children {
			walk(c, depth+1)
		}
	}
	walk(in.tree, 0)
	f := func(a acc) string {
		if a.tested == 0 {
			return "-"
		}
		p := 0.0
		if a.sug > 0 {
			p = float64(a.hit) / float64(a.sug)
		}
		return fmt.Sprintf("%2.0f/%2.0f/%2.0f", 100*float64(a.top1)/float64(a.tested), 100*float64(a.sug)/float64(a.tested), 100*p)
	}
	out := "全部 " + f(total)
	for i, name := range focus {
		out += "  " + name + " " + f(parts[i])
	}
	return out
}

// 看猜错的：VRC_SUGGEST_MISS=文件夹名里的一段，打印这个文件夹里回测猜错的素材和它的标题 / BOOTH 标签
func TestSuggestMissReal(t *testing.T) {
	dir, want := os.Getenv("VRC_SUGGEST_DATA"), os.Getenv("VRC_SUGGEST_MISS")
	if dir == "" || want == "" {
		t.Skip("没设 VRC_SUGGEST_DATA / VRC_SUGGEST_MISS")
	}
	lib := loadEvalLibrary(t, dir)
	in := lib.suggestInputs()
	var walk func(node *treeNode, depth int)
	walk = func(node *treeNode, depth int) {
		if depth == 2 && strings.Contains(node.Name, want) {
			targets := in.targets(node)
			m := newKnnModel(targets, in.byPath, in.vecs, in.dict)
			n := 0
			for _, s := range m.backtestSamples() {
				if s.ok || n >= 40 {
					continue
				}
				n++
				item := m.labeled[s.k]
				info := lib.boothCache[item.Booth]
				tags, name := "", ""
				if info != nil {
					tags, name = strings.Join(info.Tags, ","), info.Name
				}
				pred := "（没有）"
				if s.pred >= 0 {
					pred = targets[s.pred].Name
				}
				fmt.Printf("[%s → %s %.2f] %s | %s | %s\n", targets[s.label].Name, pred, s.conf, item.Title, name, tags)
			}
		}
		for _, c := range node.Children {
			walk(c, depth+1)
		}
	}
	walk(in.tree, 0)
}
