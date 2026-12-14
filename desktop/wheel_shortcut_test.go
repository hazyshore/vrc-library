package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestWheelShortcutSettings(t *testing.T) {
	const library = "https://nas.example"
	app := &desktopApp{dataDir: t.TempDir(), cfg: config{Mode: "server", Server: library + "/"}}
	request := func(method, origin, body string, wantStatus int, wantLabel string) {
		t.Helper()
		req := httptest.NewRequest(method, strings.TrimSuffix(homeURL, "/")+wheelShortcutPath, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-VRC-Desktop", "1")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != wantStatus {
			t.Fatalf("%s %q: got %d, want %d (%s)", method, body, w.Code, wantStatus, w.Body.String())
		}
		if wantLabel != "" {
			var result struct{ Label string }
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Label != wantLabel {
				t.Fatalf("response %s, want label %q (%v)", w.Body.String(), wantLabel, err)
			}
		}
	}
	readConfig := func() config {
		t.Helper()
		data, err := os.ReadFile(app.cfgPath())
		if err != nil {
			t.Fatal(err)
		}
		var saved config
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		return saved
	}
	const origin = "http://wails.localhost"
	const custom = `{"key":"7","ctrl":true,"shift":true}`
	request("GET", library, "", 200, "Alt+Q")
	request("POST", library, custom, 403, "")
	request("POST", origin, `{"key":"L","ctrl":true,"shift":true}`, 400, "")
	request("POST", origin, `{"key":"Q","shift":true}`, 400, "")
	request("POST", origin, custom, 200, "Ctrl+Shift+7")
	if saved := readConfig(); saved.WheelShortcut == nil || *saved.WheelShortcut != *app.currentWheelShortcut() || saved.Server != library+"/" {
		t.Fatalf("unexpected persisted settings: %+v", saved)
	}
	request("GET", library, "", 200, "Ctrl+Shift+7")
	request("POST", origin, `{"key":"Q","alt":true}`, 200, "Alt+Q")
	if readConfig().WheelShortcut != nil {
		t.Fatal("restoring defaults should clear the saved override")
	}
}
