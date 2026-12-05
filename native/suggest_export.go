package main

// 导出整理数据（设置 → 整理建议，只有管理员）：评估、改进整理建议用。只读，下载一个 .json.gz：
// 素材（编号、标题、类型、所在分类、文件名、BOOTH 号）、分类树、商品文件夹、压缩包里的路径、商品介绍正文（前 4000 字）。
// 格式就是 suggest_eval_test.go 读的格式；BOOTH 资料另在「设置 → 备份」里导出。

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"time"
)

type exportItem struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Kind  string   `json:"kind"`
	Root  int      `json:"root"`
	Dir   string   `json:"dir"`
	Base  string   `json:"base"`
	Booth string   `json:"booth,omitempty"`
	Files []string `json:"files,omitempty"`
}

func (lib *library) handleSuggestExport(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(r) {
		writeJSON(w, 403, map[string]string{"error": "只有管理员能导出整理数据"})
		return
	}
	lib.mu.RLock()
	if lib.index == nil || lib.tree == nil {
		lib.mu.RUnlock()
		writeJSON(w, 409, map[string]string{"error": "资源库还没扫描完"})
		return
	}
	out := struct {
		Exported time.Time           `json:"exported"`
		Total    int                 `json:"total"`
		Items    []exportItem        `json:"items"`
		Tree     *treeNode           `json:"tree"`
		Products []string            `json:"productDirs,omitempty"`
		Listings map[string][]string `json:"listings"`
	}{Exported: time.Now(), Total: len(lib.index.Items), Tree: lib.tree, Products: lib.index.ProductDirs, Listings: map[string][]string{}}
	fetched := map[string]int64{}
	for _, item := range lib.index.Items {
		e := exportItem{ID: item.ID, Title: item.Title, Kind: item.Kind, Root: item.Root, Dir: item.Dir, Base: item.Base, Booth: item.Booth}
		var paths []string
		for _, f := range item.Files {
			e.Files = append(e.Files, f.Name)
			if item.Root < len(lib.rootPaths()) {
				if entry := lib.listings[filepath.Join(displayPath(lib.rootPaths()[item.Root], item.Base), f.Name)]; entry != nil {
					paths = append(paths, entry.Paths...)
				}
			}
		}
		if len(paths) > 0 {
			out.Listings[item.ID] = paths
		}
		if info := lib.boothCache[item.Booth]; info != nil && info.Status != "" && item.Booth != "" {
			fetched[item.Booth] = info.Fetched
		}
		out.Items = append(out.Items, e)
	}
	data, err := json.Marshal(out) // 分类树在读锁里序列化，免得扫描时被改
	lib.mu.RUnlock()
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	// 介绍正文要读文件，放到锁外面
	intros := map[string]string{}
	for id, at := range fetched {
		if text := lib.cachedIntro(id, at); text != "" {
			intros[id] = text
		}
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	all["intros"], _ = json.Marshal(intros)
	data, _ = json.Marshal(all)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="vrc-suggest-items-%s.json.gz"`, time.Now().Format("20060102")))
	z := gzip.NewWriter(w)
	_, _ = z.Write(data)
	_ = z.Close()
}
