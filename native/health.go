package main

import (
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// 压缩包健康检查：利用读取适配模型时已经读过的压缩包目录，标出
//   - 损坏 / 下载不完整：目录读不出来（加密读不到文件名的不算问题）；
//   - 分卷不全：.part1.rar / .7z.001 这类分卷编号不连续或缺第一卷，或读取时找不到后面的分卷；
//   - 空文件：0 字节；
// 另外列出资源库里浏览器没下载完的临时文件（.crdownload / .part 等）。

type healthIssue struct {
	Kind string `json:"kind"` // broken | volumes | empty | encrypted
	File string `json:"file"`
	Msg  string `json:"msg"`
}

type tempFile struct {
	Path  string `json:"path"` // 树路径（含授权目录序号）
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
}

var (
	tempDownloadExts = map[string]bool{".crdownload": true, ".part": true, ".download": true, ".opdownload": true, ".partial": true}
	volumePart       = regexp.MustCompile(`(?i)^(.*)\.part0*(\d+)\.rar$`)
	volumeNum        = regexp.MustCompile(`(?i)^(.*\.(?:7z|zip|rar))\.0*(\d+)$`)
)

// isProblem：需要处理的问题（加密只是提示）。
func (h healthIssue) isProblem() bool { return h.Kind != "encrypted" }

// itemHealth：一个素材的问题。调用方需持有读锁。
func (lib *library) itemHealth(item *Item) []healthIssue {
	var issues []healthIssue
	if item.Root >= len(lib.rootPaths()) {
		return nil
	}
	base := displayPath(lib.rootPaths()[item.Root], item.Base)
	volumes := map[string][]int{}
	for _, f := range item.Files {
		if f.Size == 0 {
			issues = append(issues, healthIssue{Kind: "empty", File: f.Name, Msg: "文件是空的（0 字节），可能下载失败"})
			continue
		}
		if m := volumePart.FindStringSubmatch(f.Name); m != nil {
			n, _ := strconv.Atoi(m[2])
			volumes[strings.ToLower(m[1])+".rar"] = append(volumes[strings.ToLower(m[1])+".rar"], n)
		} else if m := volumeNum.FindStringSubmatch(f.Name); m != nil {
			n, _ := strconv.Atoi(m[2])
			volumes[strings.ToLower(m[1])] = append(volumes[strings.ToLower(m[1])], n)
		}
		if !listable(f.Name) {
			continue
		}
		entry := lib.listings[filepath.Join(base, f.Name)]
		if entry == nil || entry.Err == "" || entry.Size != f.Size {
			continue
		}
		issues = append(issues, classifyListError(f.Name, entry.Err))
	}
	for name, nums := range volumes {
		sort.Ints(nums)
		missing := []string{}
		next := 1
		for _, n := range nums {
			for ; next < n; next++ {
				missing = append(missing, strconv.Itoa(next))
			}
			next = n + 1
		}
		if len(missing) > 0 {
			issues = append(issues, healthIssue{Kind: "volumes", File: name, Msg: "分卷不全，缺第 " + strings.Join(missing, "、") + " 卷"})
		}
	}
	// 分卷不全最先说（同一组的第一卷读不出来是它导致的），其次空文件、损坏，加密最后
	rank := map[string]int{"volumes": 0, "empty": 1, "broken": 2, "encrypted": 3}
	sort.SliceStable(issues, func(i, j int) bool { return rank[issues[i].Kind] < rank[issues[j].Kind] })
	return issues
}

func classifyListError(name, err string) healthIssue {
	lower := strings.ToLower(err)
	switch {
	case strings.Contains(lower, "encrypt") || strings.Contains(lower, "password"):
		return healthIssue{Kind: "encrypted", File: name, Msg: "加密的压缩包，读不到里面的文件名（不是损坏）"}
	case strings.Contains(lower, "volume") || strings.Contains(lower, "no such file") || strings.Contains(lower, "cannot find") || strings.Contains(lower, "multi"):
		return healthIssue{Kind: "volumes", File: name, Msg: "分卷不全：找不到后面的分卷"}
	case strings.Contains(lower, "eof") || strings.Contains(lower, "unexpected end") || strings.Contains(lower, "truncat"):
		return healthIssue{Kind: "broken", File: name, Msg: "文件不完整，可能没下载完（" + err + "）"}
	default:
		return healthIssue{Kind: "broken", File: name, Msg: "压缩包无法读取，可能已损坏（" + err + "）"}
	}
}

// buildHealth：重新计算全部素材的问题。在重新匹配之后调用。
func (lib *library) buildHealth() {
	lib.mu.RLock()
	if lib.index == nil {
		lib.mu.RUnlock()
		return
	}
	result := map[string][]healthIssue{}
	for _, item := range lib.index.Items {
		if issues := lib.itemHealth(item); len(issues) > 0 {
			result[item.ID] = issues
		}
	}
	lib.mu.RUnlock()
	lib.mu.Lock()
	lib.health = result
	lib.mu.Unlock()
}

// hasProblem：有需要处理的问题。调用方需持有读锁。
func (lib *library) hasProblem(id string) bool {
	for _, h := range lib.health[id] {
		if h.isProblem() {
			return true
		}
	}
	return false
}

func (lib *library) problemCount() int {
	n := 0
	for id := range lib.health {
		if lib.hasProblem(id) {
			n++
		}
	}
	return n
}

// 有压缩包、还没有 Booth 商品号的素材（「检查…」里的「没有 Booth 号」）；仅图片的不算
func needsBooth(item *Item) bool {
	return item.Booth == "" && item.Source == nil && item.NoSource == "" && item.Kind != "image" && item.Kind != "pack" && !noBoothNeeded(item)
}

// 旧设置按顶层分类名匹配，默认跳过 VRCA、VRCW。新版也可以按素材库内的路径选择子分类。
var defaultNoBoothDirs = []string{"VRCA", "VRCW"}

var noBoothDirs = struct {
	sync.RWMutex
	m     map[string]bool
	paths []string
}{m: map[string]bool{"vrca": true, "vrcw": true}}

func setNoBoothDirs(names, paths []string) {
	m := map[string]bool{}
	for _, n := range names {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			m[n] = true
		}
	}
	noBoothDirs.Lock()
	noBoothDirs.m = m
	noBoothDirs.paths = paths // 设置保存时替换切片，发布后的内容不再修改。
	noBoothDirs.Unlock()
}

// currentNoBoothDirs：调用方持有读锁。
func (lib *library) currentNoBoothDirs() []string {
	if lib.settings.NoBoothDirs == nil {
		return defaultNoBoothDirs
	}
	return *lib.settings.NoBoothDirs
}

// Resolve legacy names separately for each authorized root. Keep names that
// don't exist in the current tree so a temporarily unavailable folder retains its rule.
// Caller holds lib.mu.
func (lib *library) noBoothFolderSelections() (paths, unmatched []string) {
	selected := map[string]bool{}
	for _, p := range lib.settings.NoBoothFolderPaths {
		selected[p] = true
	}
	names := lib.currentNoBoothDirs()
	matched := make(map[string]bool, len(names))
	for _, name := range names {
		matched[strings.ToLower(strings.TrimSpace(name))] = false
	}
	if lib.tree != nil {
		for _, root := range lib.tree.Children {
			for _, folder := range root.Children {
				key := strings.ToLower(folder.Name)
				if _, ok := matched[key]; ok {
					selected[folder.Path] = true
					matched[key] = true
				}
			}
		}
	}
	unmatched = []string{}
	for _, name := range names {
		if !matched[strings.ToLower(strings.TrimSpace(name))] {
			unmatched = append(unmatched, name)
		}
	}
	paths = make([]string, 0, len(selected))
	for p := range selected {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths, unmatched
}

// noBoothNeeded：放在上面这些分类下，或者文件全是 .vrca / .vrcw 的素材，不算缺 Booth 号
// （不进「缺 Booth 号」筛选和批量找）。真要绑定也可以在详情里手动找。
func noBoothNeeded(item *Item) bool {
	top, _, _ := strings.Cut(item.Base, "/")
	noBoothDirs.RLock()
	skip := noBoothDirs.m[strings.ToLower(strings.TrimSpace(top))]
	if !skip && len(noBoothDirs.paths) > 0 {
		rel := treePath(item.Root, item.Base)
		for _, p := range noBoothDirs.paths {
			if underPath(rel, p) {
				skip = true
				break
			}
		}
	}
	noBoothDirs.RUnlock()
	if skip {
		return true
	}
	if len(item.Files) == 0 {
		return false
	}
	for _, f := range item.Files {
		if ext := strings.ToLower(path.Ext(f.Name)); ext != ".vrca" && ext != ".vrcw" {
			return false
		}
	}
	return true
}

// noSourceCount：标为无公开来源的素材数（「检查…」里的「无公开来源」）。调用方持有读锁。
func (lib *library) noSourceCount() int {
	n := 0
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if item.NoSource != "" {
				n++
			}
		}
	}
	return n
}

func (lib *library) noBoothCount() int {
	n := 0
	for _, item := range lib.index.Items {
		if needsBooth(item) {
			n++
		}
	}
	return n
}
