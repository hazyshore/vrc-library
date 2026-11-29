package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCategoryTemplate(t *testing.T) {
	root := t.TempDir()
	lib := newTestLibrary(t, root)
	lib.settings.CategorySetupPending = true
	t.Cleanup(func() {
		lib.mu.Lock()
		defer lib.mu.Unlock()
		if lib.rescanTimer != nil {
			lib.rescanTimer.Stop()
		}
	})
	call := func(method, body string, user *account) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/category-template", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, user))
		w := httptest.NewRecorder()
		lib.handleCategoryTemplate(w, r)
		return w
	}
	admin := &account{Role: roleAdmin}
	if w := call(http.MethodGet, "", &account{Role: roleMember}); w.Code != http.StatusForbidden {
		t.Fatalf("member received template: %d", w.Code)
	}
	if w := call(http.MethodGet, "", admin); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"kind":"empty"`) {
		t.Fatalf("empty root: %d %s", w.Code, w.Body)
	}
	if w := call(http.MethodPost, `{"root":0,"paths":["../地图 Maps"]}`, admin); w.Code != http.StatusBadRequest {
		t.Fatalf("unexpected path: %d %s", w.Code, w.Body)
	}
	if err := os.WriteFile(filepath.Join(root, "未整理"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := call(http.MethodGet, "", admin); !strings.Contains(w.Body.String(), `"kind":"flat"`) {
		t.Fatalf("root with a file: %s", w.Body)
	}
	if w := call(http.MethodPost, `{"root":0,"paths":["单模型适配 Single","未整理"],"finish":true}`, admin); w.Code != http.StatusConflict || fileExists(root, "单模型适配 Single") {
		t.Fatalf("name collision should prevent writes: %d %s", w.Code, w.Body)
	}
	const child = "多模型适配衣服 FullSet/女仆、围裙"
	const body = `{"root":0,"paths":["` + child + `"],"finish":true}`
	if w := call(http.MethodPost, body, admin); w.Code != http.StatusOK || !fileExists(root, child) {
		t.Fatalf("selected child and its parent: %d %s", w.Code, w.Body)
	}
	if fileExists(root, "多模型适配衣服 FullSet/泳装、比基尼、潜水") || findNode(lib.tree, "0/"+child) == nil {
		t.Fatal("selected folder should be visible without creating the entire template")
	}
	if w := call(http.MethodGet, "", admin); !strings.Contains(w.Body.String(), `"kind":"classified"`) {
		t.Fatalf("root should have a category: %s", w.Body)
	}
	if w := call(http.MethodPost, body, admin); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"created":[]`) {
		t.Fatalf("request should be safe to retry: %d %s", w.Code, w.Body)
	}
	reloaded := &library{dataDir: lib.dataDir}
	reloaded.loadAnalysisState()
	if reloaded.settings.CategorySetupPending || string(mustRead(t, filepath.Join(root, "未整理"))) != "keep" {
		t.Fatal("completion should persist and existing files should be kept")
	}
}
