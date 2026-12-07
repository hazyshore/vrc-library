package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"path"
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
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || body.Path == "" || strings.Contains(body.Path, "..") {
		writeJSON(w, 400, map[string]string{"error": "文件夹路径无效"})
		return
	}
	if body.Mode != "" && body.Mode != "item" && body.Mode != "category" {
		writeJSON(w, 400, map[string]string{"error": "未知的处理方式"})
		return
	}
	lib.mu.Lock()
	if lib.settings.FolderModes == nil {
		lib.settings.FolderModes = map[string]string{}
	}
	if body.Mode == "" {
		delete(lib.settings.FolderModes, body.Path)
	} else {
		lib.settings.FolderModes[body.Path] = body.Mode
	}
	lib.mu.Unlock()
	if err := lib.saveSettings(); err != nil {
		writeJSON(w, 500, map[string]string{"error": "设置保存失败：" + err.Error()})
		return
	}
	go lib.rescan()
	writeJSON(w, 200, map[string]bool{"ok": true})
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
