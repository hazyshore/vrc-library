package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
)

type localRecoveryClient struct {
	mu      sync.Mutex
	send    *json.Encoder
	receive *json.Decoder
}

func (a *desktopApp) handleLocalRecovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost || r.Header.Get("X-VRC-Desktop") != "1" ||
		r.Header.Get("Origin") != strings.TrimSuffix(homeURL, "/") {
		writeJSON(w, 403, map[string]string{"error": "请从桌面版起始页恢复本地账号"})
		return
	}
	var req struct{ Action, Name, Password string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil ||
		(req.Action != "list" && req.Action != "reset") {
		writeJSON(w, 400, map[string]string{"error": "无效的恢复请求"})
		return
	}
	a.local.mu.Lock()
	client := a.local.recovery
	running := a.local.cmd != nil
	a.local.mu.Unlock()
	if !running || client == nil {
		writeJSON(w, 409, map[string]string{"error": "请先打开本地素材库，再点登录页的「找回本地管理员」"})
		return
	}
	var reply struct {
		Names []string `json:"names,omitempty"`
		Error string   `json:"error,omitempty"`
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if err := client.send.Encode(req); err != nil || client.receive.Decode(&reply) != nil {
		writeJSON(w, 503, map[string]string{"error": "本地素材库连接已关闭，请重新打开"})
		return
	}
	if reply.Error != "" {
		writeJSON(w, 400, reply)
		return
	}
	writeJSON(w, 200, reply)
}
