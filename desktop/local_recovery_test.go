package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecoveryRequiresDesktopHome(t *testing.T) {
	app := &desktopApp{}
	for _, origin := range []string{"", "null", "http://127.0.0.1:18893", "https://nas.example", "http://wails.localhost"} {
		req := httptest.NewRequest("POST", homeURL+"local/recovery", strings.NewReader(`{"action":"list"}`))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-VRC-Desktop", "1")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		want := 403
		if origin == "http://wails.localhost" {
			want = 409
		}
		if w.Code != want {
			t.Fatalf("origin %q: %d", origin, w.Code)
		}
	}
}
