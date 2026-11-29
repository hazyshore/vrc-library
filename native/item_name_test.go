package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestItemNamePersistsAndCanBeCleared(t *testing.T) {
	root := t.TempDir()
	const file = "Incoming/91427818 Phantom Demon.zip"
	touch(t, root, file)
	lib := newTestLibrary(t, root)
	item := lib.index.Items[0]
	item.Booth = "91427818"
	lib.gone = map[string]bool{item.ID: true}

	setName := func(want int, name string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"id": item.ID, "name": name})
		w := httptest.NewRecorder()
		lib.handleItemName(w, httptest.NewRequest("POST", "/api/item-name", bytes.NewReader(body)))
		if w.Code != want {
			t.Fatalf("set name: %d %s", w.Code, w.Body)
		}
	}
	search := func(query string) []itemView {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/items?kind=gone&q="+url.QueryEscape(query), nil)
		lib.handleItems(w, r)
		var result struct{ Items []itemView }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("search: %d %s", w.Code, w.Body)
		}
		return result.Items
	}

	setName(400, strings.Repeat("魔", 201))
	setName(400, "幻影\n恶魔")
	const name = "幻影恶魔（存档）"
	setName(200, " "+name+" ")
	lib.settings = settings{}
	lib.loadAnalysisState()
	for _, query := range []string{name, "Phantom Demon", item.Booth} {
		results := search(query)
		if len(results) != 1 || results[0].CustomName != name || results[0].Title != item.Title ||
			results[0].Booth != item.Booth || !fileExists(root, file) {
			t.Fatalf("search %q after renaming: %+v", query, results)
		}
	}
	setName(200, "")
	if results := search(name); len(results) != 0 {
		t.Fatalf("custom name should no longer match: %+v", results)
	}
	if results := search("Phantom Demon"); len(results) != 1 || results[0].CustomName != "" {
		t.Fatalf("automatic name should be restored: %+v", results)
	}
}

func TestItemNameRequiresOrganizePermission(t *testing.T) {
	lib := &library{accounts: &accountStore{}}
	if requiredRole(http.MethodPost, "/api/item-name") != "perm:"+permOrganize {
		t.Fatal("route must require organize permission")
	}
	r := httptest.NewRequest("POST", "/api/item-name", nil)
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, &account{Role: roleMember, Perms: map[string]bool{permOrganize: false}}))
	w := httptest.NewRecorder()
	lib.handleItemName(w, r)
	if w.Code != 403 {
		t.Fatalf("member without organize was not denied: %d %s", w.Code, w.Body)
	}
}
