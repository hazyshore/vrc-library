package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSourceVerifyAuthAndCSRF(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	if err := lib.accounts.adminAction("boss", "create", "member", "member-password", roleMember); err != nil {
		t.Fatal(err)
	}
	admin, _, _ := lib.accounts.login("boss", "boss-password", "1.1.1.1")
	member, _, _ := lib.accounts.login("member", "member-password", "2.2.2.2")
	for _, tc := range []struct {
		path, method, token, csrf string
		status                    int
	}{
		{"/source-verify", "GET", "", "", 401},
		{"/source-verify", "GET", member, "", 403},
		{"/api/source-verify", "GET", member, "", 403},
		{"/api/source-verify", "POST", admin, "", 403},
		{"/source-verify", "GET", admin, "", 200},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		if tc.token != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: tc.token})
		}
		if tc.csrf != "" {
			req.Header.Set(csrfHeader, tc.csrf)
		}
		w := httptest.NewRecorder()
		next := http.HandlerFunc(lib.handleSourceVerify)
		if tc.path == "/source-verify" {
			next = lib.handleSourceVerifyPage
		}
		lib.authMiddleware(next).ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
		if tc.status == 200 && (w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Frame-Options") != "DENY") {
			t.Fatal("missing viewer protections")
		}
	}
}

func TestSourceVerifyOnlyUsesFixedComponentEndpoints(t *testing.T) {
	token := strings.Repeat("test-key-", 6)
	var paths []string
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing server-side component key")
		}
		paths = append(paths, r.URL.Path)
		if r.Method == "POST" {
			var input map[string]any
			json.NewDecoder(r.Body).Decode(&input)
			if input["action"] != "click" || input["x"] != float64(0) {
				t.Error("human click altered")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"available":false}`))
	}))
	defer worker.Close()
	lib := newTestLibrary(t, t.TempDir())
	lib.initSourceSearch()
	lib.sourceSearch.config = sourceWorkerConfig{URL: worker.URL, Token: token}
	for _, tc := range []struct {
		method, body string
		status       int
	}{
		{"GET", "", 200}, {"POST", `{"action":"click","x":0,"y":20}`, 200},
		{"POST", `{"action":"navigate","url":"http://127.0.0.1/secret"}`, 400},
		{"POST", `{"action":"text","text":"` + strings.Repeat("a", 5000) + `"}`, 400},
	} {
		w := httptest.NewRecorder()
		lib.handleSourceVerify(w, httptest.NewRequest(tc.method, "/api/source-verify?path=/secret", strings.NewReader(tc.body)))
		if w.Code != tc.status || strings.Contains(w.Body.String(), token) {
			t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
		}
	}
	if strings.Join(paths, ",") != "/verification,/verification/input" {
		t.Fatal(paths)
	}
	lib.sourceSearch.running = true
	w := httptest.NewRecorder()
	lib.handleSourceVerify(w, httptest.NewRequest("GET", "/api/source-verify", nil))
	if w.Code != 409 || len(paths) != 2 {
		t.Fatal("viewer must wait until automatic search pauses")
	}
}
