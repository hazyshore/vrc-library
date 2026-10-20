package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

//go:embed source-verify.html
var sourceVerifyPage string

func (lib *library) handleSourceVerifyPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "需要 GET", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	_, _ = w.Write([]byte(sourceVerifyPage))
}

// The component key stays on the server. This is deliberately not a general
// reverse proxy: only two fixed verification endpoints can be reached.
func (lib *library) handleSourceVerify(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	lib.initSourceSearch()
	j := &lib.sourceSearch
	j.mu.Lock()
	config, running := j.config, j.running
	j.mu.Unlock()
	if running {
		writeJSON(w, 409, map[string]string{"error": "搜索仍在进行，请等待任务遇到验证并暂停后查看。"})
		return
	}
	path := "/verification"
	var body any
	if r.Method == http.MethodPost {
		var input map[string]any
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
			writeJSON(w, 400, map[string]string{"error": "验证操作格式错误"})
			return
		}
		switch input["action"] {
		case "click", "scroll", "key", "text", "discard":
		default:
			writeJSON(w, 400, map[string]string{"error": "不支持的验证操作"})
			return
		}
		body, path = input, "/verification/input"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	var result map[string]any
	if err := callSourceWorker(ctx, config, path, body, &result); err != nil {
		message := err.Error()
		if strings.Contains(message, "HTTP 404") {
			message = "浏览器组件尚不支持验证窗口，请先更新组件。"
		}
		writeJSON(w, 502, map[string]string{"error": message})
		return
	}
	writeJSON(w, 200, result)
}
