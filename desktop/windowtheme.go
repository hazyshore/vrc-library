package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"unsafe"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

// 窗口主题（标题栏和 Mica 底色）：素材库有自己的深浅色设置，可能和 Windows 不一样。
// 深色页面压在浅色 Mica 上会发灰，所以素材库页面把设置告诉这里；桌面版自己的页面跟随系统，打开时换回来。

// ownPages：桌面版自己的页面。改模步骤页（/flow）盖在素材库上，不算。
var ownPages = map[string]bool{"/": true, "/projects": true, "/ai": true, "/modinfo": true, "/face": true, "/shortcuts": true}

var setDwmWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
var setWindowCompositionAttribute = user32.NewProc("SetWindowCompositionAttribute")

type windowAccentPolicy struct {
	State, Flags, Color, Animation uint32
}

type windowCompositionData struct {
	Attribute uint32
	Data      unsafe.Pointer
	Size      uintptr
}

// 普通素材库主题关闭窗口背景效果；桌面起始页使用原有 Mica。
// 旧系统使用与 Wails 相同的兼容接口，明确启停 BlurBehind。
func (a *desktopApp) setWindowMaterial(material string) error {
	if a.ctx == nil {
		return nil
	}
	hwnd := ourMainWindow()
	if hwnd == 0 {
		return fmt.Errorf("窗口尚未就绪")
	}
	if windows.RtlGetVersion().BuildNumber < 22621 {
		if err := setWindowCompositionAttribute.Find(); err != nil {
			return err
		}
		accent := windowAccentPolicy{}
		if material != "" {
			accent.State = 3 // ACCENT_ENABLE_BLURBEHIND
		}
		data := windowCompositionData{Attribute: 19, Data: unsafe.Pointer(&accent), Size: unsafe.Sizeof(accent)}
		result, _, err := setWindowCompositionAttribute.Call(hwnd, uintptr(unsafe.Pointer(&data)))
		if result == 0 {
			return fmt.Errorf("窗口透明效果切换失败：%v", err)
		}
		return nil
	}
	backdrop := int32(1) // DWMSBT_NONE
	if material == "glass" {
		backdrop = 3 // DWMSBT_TRANSIENTWINDOW / Desktop Acrylic
	} else if material == "mica" {
		backdrop = 2 // DWMSBT_MAINWINDOW / Mica
	}
	result, _, _ := setDwmWindowAttribute.Call(hwnd, 38, uintptr(unsafe.Pointer(&backdrop)), unsafe.Sizeof(backdrop))
	if int32(result) < 0 {
		return fmt.Errorf("窗口背景切换失败（0x%08x）", uint32(result))
	}
	return nil
}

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
		if err := a.setWindowMaterial("mica"); err != nil {
			log.Printf("窗口背景：%v", err)
		}
		return false
	}
	if r.Method != http.MethodPost || r.URL.Path != "/api/mod/window-theme" {
		return false
	}
	var body struct {
		Theme    string  `json:"theme"`
		Material *string `json:"material"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
		return true
	}
	if body.Material != nil && *body.Material != "" && *body.Material != "glass" {
		writeJSON(w, 400, map[string]string{"error": "未知窗口背景"})
		return true
	}
	a.setWindowTheme(body.Theme)
	if body.Material != nil {
		if err := a.setWindowMaterial(*body.Material); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return true
}
