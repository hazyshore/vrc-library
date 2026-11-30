package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLibraryPluginsUseConnectedLibrary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/collection/desktop-dl/plugins" || r.Header.Get("Authorization") != "Bearer vm_current" {
			t.Errorf("unexpected catalog request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"id":"fixture","kind":"avatars","canImport":true}]}`))
	}))
	defer server.Close()
	base := server.URL + "/collection/"
	app := &desktopApp{current: base}
	expires := time.Now().Add(time.Hour).Unix()
	app.cfg.MatchTokens = map[string]*matchCred{
		base:                   {Token: "vm_current", Expires: expires},
		server.URL + "/other/": {Token: "vm_other", Expires: expires, Saved: time.Now().Unix()},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/project/library-plugins", nil)
	w := httptest.NewRecorder()
	if !app.handleAssetsAPI(w, req) || w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	var catalog struct {
		Server string
		Items  []struct {
			ID        string
			CanImport bool
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &catalog); err != nil || catalog.Server != base || len(catalog.Items) != 1 || !catalog.Items[0].CanImport {
		t.Fatalf("catalog: %s", w.Body.String())
	}
	delete(app.cfg.MatchTokens, base)
	w = httptest.NewRecorder()
	app.handleAssetsAPI(w, req)
	var unavailable struct{ Message string }
	if err := json.Unmarshal(w.Body.Bytes(), &unavailable); err != nil || unavailable.Message == "" {
		t.Fatal("missing login prompt for the connected library")
	}
}
