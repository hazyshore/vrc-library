package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMigrationPreviewOnlyChecksAuthorizedPaths(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Manuka.zip"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	lib := &library{roots: []string{root}}
	request := func(selected string, paths []string) *httptest.ResponseRecorder {
		data, err := json.Marshal(map[string]any{"root": selected, "paths": paths})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		lib.handleMigrationPaths(w, httptest.NewRequest("POST", "/api/migration-preview/paths", bytes.NewReader(data)))
		return w
	}
	if requiredRole("POST", "/api/migration-preview/paths") != roleAdmin {
		t.Fatal("path checks require an administrator")
	}
	if w := request(t.TempDir(), []string{"."}); w.Code != 400 {
		t.Fatalf("unregistered root: %d", w.Code)
	}
	w := request(root, []string{".", "Manuka.zip", "Shinra.zip", "../outside", "/outside", "C:/outside", "a\\b"})
	var kinds []string
	want := []string{"dir", "file", "missing", "unknown", "unknown", "unknown", "unknown"}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &kinds) != nil || !slices.Equal(kinds, want) {
		t.Fatalf("path results: %d %s", w.Code, w.Body.String())
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 1 {
		t.Fatalf("preview changed the directory: %v %v", files, err)
	}
}
