package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The browser parses the backup locally. Only relative paths in a selected
// library root reach this endpoint, including when the library lives on a NAS.
func (lib *library) handleMigrationPaths(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var req struct {
		Root  string   `json:"root"`
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil || len(req.Paths) > 256 {
		writeJSON(w, 400, map[string]string{"error": "目录核对请求无效"})
		return
	}
	if !slices.Contains(lib.rootPaths(), req.Root) {
		writeJSON(w, 400, map[string]string{"error": "请选择当前素材库已授权的目录"})
		return
	}
	root, err := os.OpenRoot(req.Root)
	if err != nil {
		writeJSON(w, 409, map[string]string{"error": "无法读取素材目录，请确认磁盘或网络共享已连接"})
		return
	}
	defer root.Close()
	kinds := make([]string, len(req.Paths))
	for i, rel := range req.Paths {
		if r.Context().Err() != nil {
			return
		}
		local, err := filepath.Localize(rel)
		if err != nil || !fs.ValidPath(rel) || strings.ContainsAny(rel, "\\:\x00") {
			kinds[i] = "unknown"
			continue
		}
		info, err := root.Stat(local)
		switch {
		case os.IsNotExist(err):
			kinds[i] = "missing"
		case err != nil:
			kinds[i] = "unknown"
		case info.IsDir():
			kinds[i] = "dir"
		case info.Mode().IsRegular():
			kinds[i] = "file"
		default:
			kinds[i] = "unknown"
		}
	}
	writeJSON(w, 200, kinds)
}
