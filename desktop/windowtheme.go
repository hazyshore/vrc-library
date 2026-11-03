package main

import (
	"encoding/json"
	"net/http"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// 窗口主题（标题栏和 Mica 底色）：素材库有自己的深浅色设置，可能和 Windows 不一样。
// 深色页面压在浅色 Mica 上会发灰，所以素材库页面把设置告诉这里；桌面版自己的页面跟随系统，打开时换回来。

// ownPages：桌面版自己的页面。改模步骤页（/flow）盖在素材库上，不算。
var ownPages = map[string]bool{"/": true, "/projects": true, "/ai": true, "/modinfo": true, "/face": true}

func (a *desktopApp) setWindowTheme(theme string) {
	if a.ctx == nil {
		return
	}
	switch theme {
	case "dark":
		wailsruntime.WindowSetDarkTheme(a.ctx)
	case "light":
		wailsruntime.WindowSetLightTheme(a.ctx)
	default:
		wailsruntime.WindowSetSystemDefaultTheme(a.ctx)
	}
}

// handleWindowTheme：POST /api/mod/window-theme {theme}，theme 是 dark、light 或空（跟随系统）。
func (a *desktopApp) handleWindowTheme(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet && ownPages[r.URL.Path] {
		a.setWindowTheme("")
		return false
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/mod/window-theme" {
		return false
	}
	var body struct {
		Theme string `json:"theme"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
		return true
	}
	a.setWindowTheme(body.Theme)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return true
}
