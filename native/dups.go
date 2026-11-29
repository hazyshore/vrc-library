package main

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// 可能重复的素材：
//   - 同一个文件：文件名（不分大小写）和大小都相同的压缩包出现在不同素材里。多模型都能用的素材
//     （比如同一款发型）在「单模型适配」下给不同模型各放一份是故意的，不算（0.148.17）；同一个模型下放了两份、
//     或者单模型和多模型分类里各放一份仍算；
//   - 已解压（kind = unzip）：压缩包和它解压出来的文件夹（名字一样、大小差不多）各算一个素材；
//   - 同一个 BOOTH 商品：同一个商品号、同一个版本出现在不同分类文件夹里。多模型版（FullSet 等）和
//     「单模型适配」下某个模型的单独版是不同购买选项，不算；同一文件夹里按包拆开的也不算。
// 同一个商品的几份（多模型版）各自装了不同的模型、后来的那份带来了之前没有的模型时，不算重复，标为「可补全」
// （kind = merge，同一文件夹里的也算），可以合并成一个商品文件夹（见 merge.go）。
// 只标出来，不会自动改动文件。
// 已知 BOOTH 号不同的素材不合组；未绑定素材只有明确指向一个商品号时才并入该商品。

type dupRef struct {
	Kind  string `json:"kind"`  // file | booth | merge
	Count int    `json:"count"` // 一共几处
	group string
}

const dupMinSize = 64 << 10 // 小于 64 KB 的压缩包（说明、小工具）不参与比对

func (lib *library) buildDups() {
	lib.mu.RLock()
	index := lib.index
	if index == nil {
		lib.mu.RUnlock()
		return
	}
	items := index.Items
	avatarOf := make(map[string]string, len(items))
	boothOf := make(map[string]string, len(items))
	for _, item := range items {
		avatarOf[item.ID] = lib.singleAvatarOf(item)
		boothOf[item.ID] = item.Booth
	}
	fileAv := lib.fileAvatars
	lib.mu.RUnlock()

	parent := map[string]string{}
	var find func(string) string
	find = func(id string) string {
		if p, ok := parent[id]; ok && p != id {
			root := find(p)
			parent[id] = root
			return root
		}
		parent[id] = id
		return id
	}
	union := func(a, b string) {
		ra, rb := find(a), find(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}
	fileLinked := map[string]bool{}
	unzipLinked := map[string]bool{}
	mergeable := map[string]bool{}
	type mixedLink struct {
		unbound, known string
		unzip          bool
	}
	var mixed []mixedLink
	joinMatch := func(a, b string, unzip bool) {
		union(a, b)
		if unzip {
			unzipLinked[a], unzipLinked[b] = true, true
		} else {
			fileLinked[a], fileLinked[b] = true, true
		}
	}
	linkMatch := func(a, b string, unzip bool) {
		if boothOf[a] == boothOf[b] {
			joinMatch(a, b, unzip)
			return
		}
		if boothOf[a] == "" {
			mixed = append(mixed, mixedLink{a, b, unzip})
		} else if boothOf[b] == "" {
			mixed = append(mixed, mixedLink{b, a, unzip})
		}
	}

	byFile := map[string][]string{}
	byBooth := map[string][]*Item{}
	for _, item := range items {
		if item.Kind == "image" || item.Kind == "pack" {
			continue
		}
		for _, f := range item.Files {
			if f.Size < dupMinSize {
				continue
			}
			key := strings.ToLower(f.Name) + "\x00" + strconv.FormatInt(f.Size, 10)
			for _, other := range byFile[key] {
				if other == item.ID {
					continue
				}
				// 单模型适配下不同模型的文件夹里各放一份：给每个模型都备一份，不算重复
				if a, b := avatarOf[other], avatarOf[item.ID]; a != "" && b != "" && a != b {
					continue
				}
				linkMatch(other, item.ID, false)
			}
			if !containsString(byFile[key], item.ID) {
				byFile[key] = append(byFile[key], item.ID)
			}
		}
		if booth := boothOf[item.ID]; booth != "" && len(item.Files) > 0 {
			byBooth[booth] = append(byBooth[booth], item)
		}
	}
	// 压缩包和它解压出来的文件夹：名字一样（去掉商品号、版本号、符号后）、大小差不多
	linkUnzipped(items, func(a, b string) { linkMatch(a, b, true) })
	for _, list := range byBooth {
		if len(list) < 2 {
			continue
		}
		// 按「版本」分开比：多模型（FullSet 等）的放一组，单模型适配下每个模型各一组。
		// FullSet 与某个模型的单独版是同一商品的不同购买选项，不算重复；同名同大小的文件仍按「同一个压缩包」标出。
		buckets := map[string][]*Item{}
		for _, item := range list {
			a := avatarOf[item.ID]
			buckets[a] = append(buckets[a], item)
		}
		for a, bucket := range buckets {
			if a == "" && complements(bucket, fileAv) {
				// 多模型版、后来的带来了新模型：整组可补全（同一文件夹里按包拆开的也算）
				for _, item := range bucket[1:] {
					union(bucket[0].ID, item.ID)
				}
				for _, item := range bucket {
					mergeable[item.ID] = true
				}
				continue
			}
			// 同一文件夹里按包拆开的几个配对只算一处：按素材自己所在的文件夹取一个代表。
			// 同一个分类下的两个素材文件夹各算一处（如「着色器」里同一商品存了两个文件夹）。
			seen := map[string]string{}
			for _, item := range bucket {
				d := treePath(item.Root, item.Base)
				if _, ok := seen[d]; !ok {
					seen[d] = item.ID
				}
			}
			if len(seen) < 2 {
				continue
			}
			var reps []string
			for _, id := range seen {
				reps = append(reps, id)
			}
			sort.Strings(reps)
			for _, id := range reps[1:] {
				union(reps[0], id)
			}
		}
	}
	// 先对未绑定的连通组收集所有相邻商品号，再合组，避免第三份素材串起不同商品。
	// 保存合组前的根，后续 union 改变根时也不会改变已判定的归属。
	type boothCandidate struct {
		id        string
		ambiguous bool
	}
	candidates := map[string]boothCandidate{}
	unboundRoots := map[string]string{}
	for _, link := range mixed {
		root := find(link.unbound)
		unboundRoots[link.unbound] = root
		booth := boothOf[link.known]
		candidate := candidates[root]
		if candidate.id == "" {
			candidate.id = booth
		} else if candidate.id != booth {
			candidate.ambiguous = true
		}
		candidates[root] = candidate
	}
	for _, link := range mixed {
		if !candidates[unboundRoots[link.unbound]].ambiguous {
			joinMatch(link.unbound, link.known, link.unzip)
		}
	}
	groups := map[string][]string{}
	for id := range parent {
		r := find(id)
		groups[r] = append(groups[r], id)
	}
	result := map[string]*dupRef{}
	members := map[string][]string{}
	for g, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		kind := "booth"
		if mergeable[ids[0]] {
			kind = "merge"
		}
		allUnzip := true
		for _, id := range ids {
			allUnzip = allUnzip && unzipLinked[id]
		}
		if allUnzip {
			kind = "unzip"
		}
		for _, id := range ids {
			if fileLinked[id] {
				kind = "file"
				break
			}
		}
		sort.Strings(ids)
		members[g] = ids
		for _, id := range ids {
			result[id] = &dupRef{Kind: kind, Count: len(ids), group: g}
		}
	}
	lib.mu.Lock()
	lib.dups, lib.dupMembers = result, members
	lib.refreshKeptDupsLocked()
	lib.mu.Unlock()
}

// 解压对应：压缩包大小和解压后的文件夹大小在这个倍数范围内才算（unitypackage 解压后通常差不多大）
const unzipMinRatio, unzipMaxRatio = 0.5, 4.0

var (
	unzipBoothPrefix = regexp.MustCompile(`^\d{5,9}[\s_-]+`)
	unzipVersionTail = regexp.MustCompile(`(?i)[\s_-]*v(er)?\.?\s*\d+([._]\d+)*$|[\s_-]+\d+([._]\d+)+$`)
)

// unzipKey：比较「压缩包名」和「解压出来的文件夹名」用的名字：去掉开头的商品号、结尾的版本号、
// 精简标题去掉的噪声、大小写和所有符号。太短（少于 4 个字）的不比，免得误认。
func unzipKey(name string) string {
	s := strings.TrimSpace(name)
	s = unzipBoothPrefix.ReplaceAllString(s, "")
	s = cleanTitle(s)
	s = unzipVersionTail.ReplaceAllString(s, "")
	var b strings.Builder
	for _, r := range foldText(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	if len([]rune(b.String())) < 4 {
		return ""
	}
	return b.String()
}

// linkUnzipped：将符合名称和大小条件的解压文件夹与压缩包交给判重逻辑。
func linkUnzipped(items []*Item, match func(a, b string)) {
	type archiveRef struct {
		item *Item
		size int64
	}
	byKey := map[string][]archiveRef{}
	for _, item := range items {
		if item.Kind != "pair" && item.Kind != "folder" {
			continue
		}
		for _, f := range item.Files {
			if strings.Contains(f.Name, "/") || f.Size < dupMinSize {
				continue
			}
			ext := strings.ToLower(path.Ext(f.Name))
			if ext != ".zip" && ext != ".rar" && ext != ".7z" {
				continue
			}
			if key := unzipKey(strings.TrimSuffix(f.Name, path.Ext(f.Name))); key != "" {
				byKey[key] = append(byKey[key], archiveRef{item, f.Size})
			}
		}
	}
	for _, item := range items {
		if item.Kind != "extracted" || len(item.Parts) > 0 || item.Size <= 0 {
			continue
		}
		key := unzipKey(item.Title)
		if key == "" {
			continue
		}
		for _, a := range byKey[key] {
			if a.item.ID == item.ID {
				continue
			}
			ratio := float64(item.Size) / float64(a.size)
			if ratio < unzipMinRatio || ratio > unzipMaxRatio {
				continue
			}
			match(a.item.ID, item.ID)
		}
	}
}

// itemAvatarSet：素材里各压缩包的模型合在一起；看不出的返回 nil。
func itemAvatarSet(item *Item, fileAv map[string]map[string][]string) map[string]bool {
	per := fileAv[item.ID]
	if len(per) == 0 {
		return nil
	}
	set := map[string]bool{}
	for _, names := range per {
		for _, n := range names {
			set[n] = true
		}
	}
	return set
}

// complements：同一商品的几份，按入库先后看，后来的有没有带来之前没有的模型。有一份看不出装了什么就不下结论。
func complements(bucket []*Item, fileAv map[string]map[string][]string) bool {
	if len(bucket) < 2 {
		return false
	}
	ordered := append([]*Item(nil), bucket...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Added < ordered[j].Added })
	covered := map[string]bool{}
	adds := false
	for i, item := range ordered {
		set := itemAvatarSet(item, fileAv)
		if set == nil {
			return false
		}
		for n := range set {
			if !covered[n] && i > 0 {
				adds = true
			}
		}
		for n := range set {
			covered[n] = true
		}
	}
	return adds
}

// dupView：列表里的重复信息，带上其他几处的位置，卡片上就能看到另一个在哪。调用方需持有读锁。
type dupOther struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Display string `json:"display,omitempty"`
	Path    string `json:"path"` // 所在分类（树路径）
	Size    int64  `json:"size"`
}

type dupView struct {
	Kind   string     `json:"kind"`
	Count  int        `json:"count"`
	Others []dupOther `json:"others"`
}

func (lib *library) dupView(item *Item) *dupView {
	d := lib.dups[item.ID]
	if d == nil || lib.keptDups[item.ID] {
		return nil
	}
	v := &dupView{Kind: d.Kind, Count: d.Count, Others: []dupOther{}}
	for _, id := range lib.dupMembers[d.group] {
		other := lib.item(id)
		if other == nil || id == item.ID {
			continue
		}
		o := dupOther{ID: id, Title: other.Title, Path: treePath(other.Root, other.Dir), Size: other.Size}
		if clean := cleanTitle(other.Title); clean != other.Title {
			o.Display = clean
		}
		v.Others = append(v.Others, o)
	}
	return v
}

// dupGroupCount：可能重复的组数（不含可补全）。调用方需持有读锁。
func (lib *library) dupGroupCount() int { return lib.groupCount(false) }

// mergeGroupCount：可补全的组数。调用方需持有读锁。
func (lib *library) mergeGroupCount() int { return lib.groupCount(true) }

func (lib *library) groupCount(merge bool) int {
	n := 0
	for _, ids := range lib.dupMembers {
		if d := lib.dups[ids[0]]; d != nil && !lib.keptDups[ids[0]] && (d.Kind == "merge") == merge {
			n++
		}
	}
	return n
}
