package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
)

const live2DCoreSize = 207155
const live2DCoreSHA = "25ae938cb4fe282ce189b357bcc97e603d1e1f7ec78bf04150d401c23cdc792f"

// Serve the licensed, deployment-local Core in the same module scope as the framework.
func (lib *library) handleLive2DRenderer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodHead && r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	file, err := os.Open(lib.dataPath("live2d/live2dcubismcore.min.js"))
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
	sum := sha256.Sum256(core)
	if err != nil || hex.EncodeToString(sum[:]) != live2DCoreSHA {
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
