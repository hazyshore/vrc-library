package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

//go:embed locales.json
var desktopMessagesJSON []byte

//go:embed i18n.js
var desktopLocaleJS string

var desktopMessages = func() map[string][2]string {
	var messages map[string][2]string
	if err := json.Unmarshal(desktopMessagesJSON, &messages); err != nil {
		panic(err)
	}
	return messages
}()

// 空值指尚未选择，system 是明确选择跟随系统。登录后把启动页的选择同步到当前账号。
type languagePreference struct {
	Value   string `json:"value"`
	Pending bool   `json:"pending,omitempty"`
}

func (p languagePreference) valid() bool {
	switch p.Value {
	case "system", "zh-CN", "en-US", "ja-JP":
		return true
	}
	return false
}

var defaultUILanguage = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

func (p languagePreference) resolved() string {
	if p.valid() && p.Value != "system" {
		return p.Value
	}
	id, _, _ := defaultUILanguage.Call()
	switch id & 0x3ff {
	case 4:
		return "zh-CN"
	case 17:
		return "ja-JP"
	}
	return "en-US"
}

func (a *desktopApp) language() languagePreference {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Language
}

func (a *desktopApp) text(key string) string {
	pair, ok := desktopMessages[key]
	if !ok {
		return key
	}
	switch a.language().resolved() {
	case "en-US":
		return pair[0]
	case "ja-JP":
		return pair[1]
	}
	return key
}

func (a *desktopApp) handleLanguage(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var pref languagePreference
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&pref) != nil || !pref.valid() {
			writeJSON(w, 400, map[string]string{"error": "Invalid language"})
			return
		}
		a.mu.Lock()
		next := a.cfg
		next.Language = pref
		err := a.writeConfig(next)
		if err == nil {
			a.cfg = next
		}
		a.mu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": a.text("无法保存语言设置")})
			return
		}
		if a.ctx != nil {
			runtime.WindowSetTitle(a.ctx, a.text("VRC 素材库"))
			if hwnd := a.tray.window.Load(); hwnd != 0 {
				icon := trayIconFor(hwnd)
				icon.Flags = 4 // NIF_TIP
				copy(icon.Tip[:], windows.StringToUTF16(a.text("VRC 素材库")))
				icon.notify(trayNIMModify)
			}
		}
	} else if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "Method not allowed"})
		return
	}
	pref := a.language()
	writeJSON(w, 200, map[string]any{"value": pref.Value, "pending": pref.Pending, "resolved": pref.resolved()})
}

// WebView2 内嵌页面不能依赖额外的跨域请求，只注入当前语言和文案。
func (a *desktopApp) localeScript(source string) string {
	pref := a.language()
	lang := pref.resolved()
	words := make(map[string]string)
	if lang != "zh-CN" {
		idx := 0
		if lang == "ja-JP" {
			idx = 1
		}
		for k, pair := range desktopMessages {
			if source == "" || strings.Contains(source, k) {
				words[k] = pair[idx]
			}
		}
	}
	data, _ := json.Marshal(words)
	return "(" + desktopLocaleJS + ")(" + jsString(lang) + "," + jsString(pref.Value) + "," + string(data) + ")"
}

func (a *desktopApp) writePage(w http.ResponseWriter, page []byte) {
	script := "<script>window.vrcDesktopLocale=" + a.localeScript("") + ";</script>"
	_, _ = w.Write(bytes.Replace(page, []byte("</head>"), []byte(script+"</head>"), 1))
}

func (a *desktopApp) toolScript(code string) string {
	return "((locale)=>{const deskText=locale.text,deskMarkup=locale.markup;\n" + code + "\n})(" + a.localeScript(code) + ");"
}
