package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// 无商品号的解压文件夹、图片素材包整体识别默认只预览：两套规则的对比放在设置里。
// 名称明确带 BOOTH 号的文件夹在两套规则中都直接作为一个商品，不需要启用预览。

type PreviewSample struct {
	Path   string `json:"path"`
	Title  string `json:"title"`
	Kind   string `json:"kind,omitempty"`
	Merged int    `json:"merged"` // 旧规则下这个文件夹里显示成多少个零散素材
}

type RulePreview struct {
	Before       int             `json:"before"` // 旧规则素材总数
	After        int             `json:"after"`  // 新规则素材总数
	Extracted    int             `json:"extracted"`
	Packs        int             `json:"packs"`
	MergedItems  int             `json:"mergedItems"`  // 被合并掉的旧素材数
	NewItems     int             `json:"newItems"`     // 旧规则下完全没显示、新规则才出现的文件夹
	ImagesBefore int             `json:"imagesBefore"` // 「仅图片」素材数
	ImagesAfter  int             `json:"imagesAfter"`
	Samples      []PreviewSample `json:"samples"`
	KeptImages   []PreviewSample `json:"keptImages"` // 新规则下仍有较多「仅图片」的文件夹
}

func buildPreview(legacy, merged []*Item) *RulePreview {
	p := &RulePreview{Before: len(legacy), After: len(merged), Samples: []PreviewSample{}, KeptImages: []PreviewSample{}}
	type key struct {
		root int
		base string
	}
	roots := map[key]*PreviewSample{}
	for _, item := range merged {
		switch item.Kind {
		case "extracted", "pack":
			if item.Kind == "extracted" {
				p.Extracted++
			} else {
				p.Packs++
			}
			sample := &PreviewSample{Path: item.Base, Title: item.Title, Kind: item.Kind}
			if len(item.Parts) == 0 {
				roots[key{item.Root, item.Base}] = sample
			} else {
				// 散放工程文件：只统计被收拢的子文件夹，不能把整个分类算进去
				sample.Path = path.Join(item.Base, "（散放的工程文件）")
				for _, part := range item.Parts {
					if part != "" {
						roots[key{item.Root, path.Join(item.Base, part)}] = sample
					}
				}
			}
		case "image":
			p.ImagesAfter++
		}
	}
	for _, item := range legacy {
		if item.Kind == "image" {
			p.ImagesBefore++
		}
		// 沿路径往上找它落在哪个新素材文件夹里
		for dir := item.Base; dir != "" && dir != "."; dir = path.Dir(dir) {
			if sample := roots[key{item.Root, dir}]; sample != nil {
				sample.Merged++
				p.MergedItems++
				break
			}
		}
	}
	all := make([]PreviewSample, 0, len(roots))
	seenSample := map[*PreviewSample]bool{}
	for _, sample := range roots {
		if seenSample[sample] {
			continue
		}
		seenSample[sample] = true
		if sample.Merged == 0 {
			p.NewItems++
		}
		all = append(all, *sample)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Merged != all[j].Merged {
			return all[i].Merged > all[j].Merged
		}
		return naturalLess(all[i].Path, all[j].Path)
	})
	if len(all) > 60 {
		all = all[:60]
	}
	p.Samples = all
	// 新规则下仍然是「仅图片」的文件夹（真正的贴图、Matcap 等），按数量列出供检查
	counts := map[string]int{}
	for _, item := range merged {
		if item.Kind == "image" {
			counts[item.Dir]++
		}
	}
	for dir, n := range counts {
		p.KeptImages = append(p.KeptImages, PreviewSample{Path: dir, Merged: n})
	}
	sort.Slice(p.KeptImages, func(i, j int) bool { return p.KeptImages[i].Merged > p.KeptImages[j].Merged })
	if len(p.KeptImages) > 20 {
		p.KeptImages = p.KeptImages[:20]
	}
	return p
}

func (lib *library) handlePreview(w http.ResponseWriter, r *http.Request) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	var preview *RulePreview
	if lib.index != nil {
		preview = lib.index.Preview
	}
	modes := []map[string]string{}
	for p, mode := range lib.settings.FolderModes {
		modes = append(modes, map[string]string{"path": p, "mode": mode})
	}
	sort.Slice(modes, func(i, j int) bool { return modes[i]["path"] < modes[j]["path"] })
	writeJSON(w, 200, map[string]any{"enabled": lib.settings.MergeFolders, "preview": preview, "folderModes": modes, "scanning": lib.scanning})
}

// handleFolderMode：手动指定某个文件夹「整体算一个素材」(item)、「当作分类」(category) 或恢复自动判断 ("")。
func (lib *library) handleFolderMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		Path  string `json:"path"`
		Mode  string `json:"mode"`
		Notes string `json:"notes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || body.Path == "" || strings.Contains(body.Path, "..") {
		writeJSON(w, 400, map[string]string{"error": "文件夹路径无效"})
		return
	}
	if body.Mode != "" && body.Mode != "item" && body.Mode != "category" {
		writeJSON(w, 400, map[string]string{"error": "未知的处理方式"})
		return
	}
	if body.Notes != "" && (body.Mode != "item" || body.Notes != "merge" && body.Notes != "restore") {
		writeJSON(w, 400, map[string]string{"error": "下载说明操作无效"})
		return
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	old := lib.settings.FolderModes[body.Path]
	lib.mu.RUnlock()
	if body.Notes == "restore" && old != "item" {
		writeJSON(w, 400, map[string]string{"error": "请先将文件夹识别为单个素材"})
		return
	}
	// 新指定的文件夹主动整理一次。已有规则只在用户点「合并下载说明」时整理，
	// 不能让启动扫描、预览规则或还原后的重新扫描改写原件。
	group := body.Mode == "item" && old != "item"
	if old == "item" && body.Mode != "item" {
		body.Notes = "reset"
	}
	var message string
	if !group && body.Notes != "" {
		var err error
		message, err = lib.changeFolderNotes(body.Path, body.Notes)
		if err != nil {
			go lib.rescan()
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
	}
	if old != body.Mode {
		lib.mu.Lock()
		next := lib.settings
		next.FolderModes = maps.Clone(next.FolderModes)
		if next.FolderModes == nil {
			next.FolderModes = map[string]string{}
		}
		if body.Mode == "" {
			delete(next.FolderModes, body.Path)
		} else {
			next.FolderModes[body.Path] = body.Mode
		}
		err := writeJSONAtomic(lib.dataPath("settings.json"), next)
		if err == nil {
			lib.settings = next
			lib.catalogRevision.Add(1)
		}
		lib.mu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "设置保存失败：" + err.Error()})
			return
		}
	}
	if group {
		var err error
		message, err = lib.changeFolderNotes(body.Path, "merge")
		if err != nil {
			message = "已设为单个素材，说明整理未完成：" + err.Error()
		}
	}
	go lib.rescan()
	writeJSON(w, 200, map[string]any{"ok": true, "message": message})
}

func (lib *library) changeFolderNotes(key, action string) (string, error) {
	root, rel, err := lib.parseTreePath(key)
	if err != nil || rel == "" || treePath(root, rel) != key || !filepath.IsLocal(rel) || strings.ContainsAny(rel, "\\:") || slices.ContainsFunc(strings.Split(rel, "/"), skipName) {
		return "", errors.New("素材文件夹路径无效")
	}
	roots := lib.rootPaths()
	target := archiveTarget{root: roots[root], base: rel, folder: folderNoteBackup}
	if err := target.checkBase(); err != nil {
		if action == "reset" && errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	base := displayPath(roots[root], rel)
	if action != "merge" {
		if action == "reset" && !exists(target.dir()) {
			return "", nil
		}
		if err := restoreFolderNotes(base); err != nil {
			return "", err
		}
		return "已还原各版本的下载说明，正在重新扫描", nil
	}
	item, err := importedFolder(roots, root, rel)
	if err != nil {
		return "", err
	}
	names := folderNoteNames(item)
	if len(names) == 0 || len(names) == 1 && names[0] == folderNote {
		return "", nil
	}
	lib.mu.RLock()
	keep := lib.keepImportOriginalLocked(item)
	lib.mu.RUnlock()
	if keep {
		return "", errors.New("此素材设置了保留迁入原件")
	}
	if err := mergeFolderNotes(base, names); err != nil {
		return "", err
	}
	return "已合并下载说明，原件已备份到 " + folderNoteBackup, nil
}

func (lib *library) scanOptions() scanOptions {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	modes := make(map[string]string, len(lib.settings.FolderModes))
	for k, v := range lib.settings.FolderModes {
		modes[k] = v
	}
	titles := make(map[string]string, len(lib.boothCache))
	for id, info := range lib.boothCache {
		if info != nil && info.Name != "" {
			titles[id] = info.Name
		}
	}
	return scanOptions{MergeFolders: lib.settings.MergeFolders, FolderModes: modes, ImportFiles: maps.Clone(lib.settings.ImportFiles),
		BoothTitles: titles, BoothBinds: maps.Clone(lib.settings.BoothBinds)}
}
