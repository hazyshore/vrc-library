package main

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
)

//go:embed shortcuts.html
var shortcutsPage []byte

const wheelShortcutPath = "/api/wheel-shortcut"

type wheelShortcut struct {
	Key   string `json:"key"`
	Ctrl  bool   `json:"ctrl"`
	Alt   bool   `json:"alt"`
	Shift bool   `json:"shift"`
}

var defaultWheelShortcut = wheelShortcut{Key: "Q", Alt: true}

func (s wheelShortcut) valid() bool {
	if len(s.Key) != 1 || (!s.Ctrl && !s.Alt) || s.conflictsWithSwitch() {
		return false
	}
	key := s.Key[0]
	return key >= 'A' && key <= 'Z' || key >= '0' && key <= '9'
}

func (s wheelShortcut) conflictsWithSwitch() bool {
	return s.Key == "L" && s.Ctrl && !s.Alt
}

func (s wheelShortcut) label() string {
	var parts []string
	if s.Ctrl {
		parts = append(parts, "Ctrl")
	}
	if s.Alt {
		parts = append(parts, "Alt")
	}
	if s.Shift {
		parts = append(parts, "Shift")
	}
	return strings.Join(append(parts, s.Key), "+")
}

func (a *desktopApp) currentWheelShortcut() *wheelShortcut {
	if shortcut := a.wheelShortcut.Load(); shortcut != nil {
		return shortcut
	}
	return &defaultWheelShortcut
}

func (a *desktopApp) setWheelShortcut(shortcut wheelShortcut) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.cfg
	next.WheelShortcut = nil
	if shortcut != defaultWheelShortcut {
		next.WheelShortcut = &shortcut
	}
	if err := a.writeConfig(next); err != nil {
		return err
	}
	a.cfg = next
	a.wheelShortcut.Store(next.WheelShortcut)
	return nil
}

func (a *desktopApp) handleWheelShortcut(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		// 素材库可读取提示，只有客户端自己的快捷键设置页可保存。
		if r.Header.Get("Origin") != strings.TrimSuffix(homeURL, "/") {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "请在桌面版快捷键设置中保存"})
			return
		}
		var shortcut wheelShortcut
		if err := json.NewDecoder(r.Body).Decode(&shortcut); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无法读取快捷键"})
			return
		}
		if shortcut.conflictsWithSwitch() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "这个组合与 Ctrl+L 切换素材库冲突，请换一个。"})
			return
		}
		if !shortcut.valid() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请至少选择 Ctrl 或 Alt，并搭配一个字母或数字。"})
			return
		}
		if err := a.setWheelShortcut(shortcut); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "无法保存快捷键：" + err.Error()})
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "请求方式不支持"})
		return
	}
	current := a.currentWheelShortcut()
	writeJSON(w, http.StatusOK, map[string]any{"current": current, "default": defaultWheelShortcut, "label": current.label()})
}
