package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDesktopLanguage(t *testing.T) {
	app := &desktopApp{dataDir: t.TempDir()}
	app.cfg.Mode = "server"
	app.cfg.Server = "https://library.example/subdir/"
	app.cfg.Root = "D:/素材库/管理"
	request := func(method, path, origin, body string, header bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if header {
			r.Header.Set("X-VRC-Desktop", "1")
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	const route = "/api/language"
	const source = "https://library.example"
	const ja = `{"value":"ja-JP","pending":true}`
	for _, tc := range []struct {
		origin, body string
		header       bool
		code         int
	}{
		{source, ja, false, 403}, {"https://unrelated.example", ja, true, 403},
		{source, `{"value":"invalid"}`, true, 400}, {source, ja, true, 200},
	} {
		if w := request("POST", route, tc.origin, tc.body, tc.header); w.Code != tc.code {
			t.Fatalf("language %d: %s", w.Code, w.Body)
		}
	}
	if app.text("素材库") != "ライブラリ" || !app.language().Pending {
		t.Fatal("preference not applied")
	}
	data, err := os.ReadFile(app.cfgPath())
	var saved config
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Root != app.cfg.Root || saved.Language != app.language() {
		t.Fatal("preference not saved alongside existing settings")
	}
	for _, url := range []string{"/", "/connection", "/projects", "/ai", "/modinfo", "/face", "/inbox", "/flow", "/shortcuts"} {
		w := request("GET", url, "", "", false)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "window.vrcDesktopLocale=") || !strings.Contains(w.Body.String(), "ライブラリ") || strings.Contains(w.Body.String(), app.cfg.Root) {
			t.Fatalf("language bootstrap for %s: %d", url, w.Code)
		}
	}
	if w := request("POST", route, source, `{"value":"en-US"}`, true); w.Code != 200 || app.text("素材库") != "Library" || app.language().Pending {
		t.Fatal("library update did not reach desktop")
	}
	for _, script := range []string{wheelScript, downloadPanelScript} {
		if !strings.Contains(app.toolScript(script), "desktopLocale") {
			t.Fatal("missing tool language")
		}
	}
	if w := request("GET", route, source, "", false); w.Code != 200 || !strings.Contains(w.Body.String(), "en-US") || strings.Contains(w.Body.String(), "example") {
		t.Fatal("bridge should expose language only")
	}
}
