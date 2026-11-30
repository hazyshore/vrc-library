package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

const live2DCoreFile = "live2d/live2dcubismcore.min.js"
const live2DCoreSize = 207155
const live2DCoreSHA = "25ae938cb4fe282ce189b357bcc97e603d1e1f7ec78bf04150d401c23cdc792f"

func validLive2DCore(core []byte) bool {
	if len(core) != live2DCoreSize {
		return false
	}
	sum := sha256.Sum256(core)
	return hex.EncodeToString(sum[:]) == live2DCoreSHA
}

func (lib *library) handleInstallLive2DCore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	core, err := io.ReadAll(http.MaxBytesReader(w, r.Body, live2DCoreSize))
	if err != nil || !validLive2DCore(core) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Core 文件校验失败，请选择官方 Web R4（5-r.4）的原始文件"})
		return
	}
	target := lib.dataPath(live2DCoreFile)
	if err = os.MkdirAll(filepath.Dir(target), 0700); err == nil {
		err = writeBytesAtomic(target, core)
	}
	if err != nil {
		log.Printf("保存 Live2D Core: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "无法保存 Live2D Core，请检查应用数据目录的写入权限"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Serve the licensed, deployment-local Core in the same module scope as the framework.
func (lib *library) handleLive2DRenderer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodHead && r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	file, err := os.Open(lib.dataPath(live2DCoreFile))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != live2DCoreSize {
		http.NotFound(w, r)
		return
	}
	core, err := io.ReadAll(io.LimitReader(file, live2DCoreSize+1))
	if err != nil || !validLive2DCore(core) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	renderer, err := staticFiles.ReadFile("static/live2d/renderer-v1.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, _ = w.Write(core)
	_, _ = io.WriteString(w, "\n;\n")
	_, _ = w.Write(renderer)
}
