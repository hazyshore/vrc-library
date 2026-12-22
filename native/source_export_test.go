package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPortableExportContents(t *testing.T) {
	root := t.TempDir()
	originals := map[string]string{
		"Hair.zip": "archive", "Hair.jpg": "cover", "Hair.pdf": "guide", "Other.zip": "not selected",
		"Item/Sub/Blue.mat": "material", "Item/Sub/Blue.mat.meta": "meta", "Item/.private/session": "secret", "Item/unfinished.crdownload": "partial",
		"Loose/Base.prefab": "project", "Loose/Textures/T.png": "texture", "Loose/Unrelated/Other.zip": "unrelated",
	}
	for name, data := range originals {
		target := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lib := newTestLibrary(t, root)
	hair := &Item{ID: "a", Title: "=Hair", Kind: "pair", Files: []FileEntry{{"Hair.zip", 7, "zip"}}, Images: []string{"Hair.jpg"}, Cover: "Hair.jpg", Documents: []string{"Hair.pdf"}, Booth: "123456"}
	folder := &Item{ID: "b", Title: "=Hair", Kind: "folder", Base: "Item"}
	loose := &Item{ID: "c", Title: "Loose", Kind: "extracted", Base: "Loose", Parts: []string{"", "Textures"}}
	lib.install(&Index{Roots: []string{root}, Items: []*Item{hair, folder, loose}})
	lib.settings.ImportMetadata = map[string]importMetadata{importBindingKey(hair): {Creator: "Studio", Tags: []string{"Blue"}, Note: "private memo"}}
	user := &account{Name: "tester", Role: roleAdmin, Favorites: []string{bindKey(hair)}}
	r := httptest.NewRequest("POST", "/api/source-migration/export", nil)
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, user))
	sel := exportSelection{IDs: []string{"a", "b", "c"}}
	p, err := lib.preparePortable(r, sel)
	if err != nil {
		t.Fatal(err)
	}
	if p.count != 7 || p.covers != 1 || len(p.Assets) != 3 || p.Assets[0].Folder == p.Assets[1].Folder {
		t.Fatalf("selection: %+v", p)
	}
	var out bytes.Buffer
	if err := lib.streamPortable(r.Context(), &out, p); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		file, err := z.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		b, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	manifest := read("manifest.json")
	if strings.Contains(manifest, "private memo") || strings.Contains(manifest, "Other.zip") || strings.Contains(manifest, "session") || strings.Contains(manifest, ".crdownload") || strings.Contains(manifest, t.Name()) {
		t.Fatal(manifest)
	}
	var saved portablePlan
	if err := json.Unmarshal([]byte(manifest), &saved); err != nil {
		t.Fatal(err)
	}
	a := saved.Assets[0]
	if a.Creator != "Studio" || !a.Favorite || a.Booth != "https://booth.pm/ja/items/123456" || read(a.Cover) != "cover" {
		t.Fatalf("missing metadata: %+v", a)
	}
	for i, asset := range saved.Assets {
		for _, f := range asset.Files {
			content := read(asset.Folder + "/files/" + f.Name)
			if content != originals[[]string{"", "Item/", "Loose/"}[i]+f.Name] || f.Hash != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) {
				t.Fatalf("original: %+v", f)
			}
		}
	}
	records, err := csv.NewReader(strings.NewReader(read("素材清单.csv"))).ReadAll()
	if err != nil || len(records) != 4 || records[1][0] != "'=Hair" || records[1][7] != a.Booth {
		t.Fatalf("CSV: %v %v", records, err)
	}
	sel.Notes = true
	if p, err = lib.preparePortable(r, sel); err != nil || p.Assets[0].Note != "private memo" {
		t.Fatalf("notes: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "Hair.zip"), []byte("changed!"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := lib.streamPortable(r.Context(), io.Discard, p); err == nil {
		t.Fatal("changed file accepted")
	}
}

func TestPortableExportAccess(t *testing.T) {
	const endpoint = "/api/source-migration/export"
	for _, method := range []string{"GET", "POST", "HEAD"} {
		if requiredRole(method, endpoint) != roleAdmin {
			t.Fatal("export must require admin")
		}
	}
	root := t.TempDir()
	touch(t, root, "Suit.zip")
	lib := newTestLibrary(t, root)
	it := lib.index.Items[0]
	call := func(method, user, query string, ids ...string) *httptest.ResponseRecorder {
		b, _ := json.Marshal(exportSelection{IDs: ids})
		r := httptest.NewRequest(method, endpoint+query, bytes.NewReader(b))
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, &account{Name: user, Role: roleAdmin}))
		w := httptest.NewRecorder()
		lib.handleSourceExport(w, r)
		return w
	}
	for _, ids := range [][]string{{"../Suit.zip"}, {it.ID, it.ID}, {}} {
		if w := call("POST", "tester", "", ids...); w.Code != 409 {
			t.Fatal("bad selection accepted")
		}
	}
	w := call("POST", "tester", "", it.ID)
	var result struct{ Token string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Token == "" {
		t.Fatal(w.Body.String())
	}
	query := "?token=" + result.Token
	if w = call("GET", "other", query); w.Code != 410 {
		t.Fatal("download allowed across accounts")
	}
	if w = call("GET", "tester", query); w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatal("download failed")
	}
	if w = call("GET", "tester", query); w.Code != 410 {
		t.Fatal("replayed export")
	}
	it.Files[0].Name = "../outside.zip"
	if w = call("POST", "tester", "", it.ID); w.Code != 409 {
		t.Fatal("unsafe path allowed")
	}
}
