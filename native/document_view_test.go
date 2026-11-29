package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDocumentPreview(t *testing.T) {
	root := t.TempDir()
	const folder = "8568028 Guide Fixture"
	touch(t, root, folder+"/Fixture.zip", folder+"/下载说明.txt", folder+"/docs/手册.PDF",
		folder+"/docs/README.txt", "Category/Dress.zip", "Category/Dress.pdf", "Category/Unrelated.pdf")
	if err := os.WriteFile(filepath.Join(root, folder, "docs", "手册.PDF"), []byte("%PDF-1.7\nfixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	const text = "日文说明\n<script>literal</script>"
	if err := os.WriteFile(filepath.Join(root, folder, "下载说明.txt"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t, root)
	item := findItem(t, lib, folder)
	if !slices.Equal(item.Documents, []string{"docs/README.txt", "docs/手册.PDF"}) ||
		!slices.Equal(item.Notes, []string{"下载说明.txt"}) {
		t.Fatalf("wrong indexed documents: %+v", item)
	}
	if pair := findItem(t, lib, "Dress"); !slices.Equal(pair.Documents, []string{"Dress.pdf"}) {
		t.Fatalf("paired PDF must be matched by name: %+v", pair)
	}
	pdf := func(method, name string, user *account, requestRange string) *httptest.ResponseRecorder {
		t.Helper()
		query := url.Values{"id": {item.ID}, "n": {name}, "view": {"1"}}
		r := httptest.NewRequest(method, "/raw?"+query.Encode(), nil)
		if user != nil {
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, user))
		}
		r.Header.Set("Range", requestRange)
		w := httptest.NewRecorder()
		lib.handleRaw(w, r)
		return w
	}
	admin := &account{Role: roleAdmin}
	const name = "docs/手册.PDF"
	w := pdf(http.MethodGet, name, admin, "bytes=0-4")
	if w.Code != http.StatusPartialContent || w.Body.String() != "%PDF-" ||
		w.Header().Get("Content-Type") != "application/pdf" || w.Header().Get("Content-Range") == "" {
		t.Fatalf("PDF range: %d %s %v", w.Code, w.Body, w.Header())
	}
	w = pdf(http.MethodGet, "下载说明.txt", admin, "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/plain" || w.Body.String() != text {
		t.Fatalf("TXT: %d %s %v", w.Code, w.Body, w.Header())
	}
	if w := pdf(http.MethodGet, name, &account{Role: roleGuest}, ""); w.Code != 403 {
		t.Fatalf("guest without download permission: %d %s", w.Code, w.Body)
	}
	for _, attempt := range []string{"../Category/Dress.pdf", "docs/unindexed.pdf", "Fixture.zip"} {
		if w := pdf(http.MethodGet, attempt, admin, ""); w.Code != 404 {
			t.Fatalf("should reject %q: %d %s", attempt, w.Code, w.Body)
		}
	}
	if err := os.Truncate(filepath.Join(root, folder, "下载说明.txt"), (4<<20)+1); err != nil {
		t.Fatal(err)
	}
	if w := pdf(http.MethodGet, "下载说明.txt", admin, ""); w.Code != 413 {
		t.Fatalf("oversize TXT: %d", w.Code)
	}
}

func TestDocumentPreviewRejectsOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "Outside.pdf")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(root, "Manual.pdf")
	if _, err := openPreviewDocument(root, outside); err == nil {
		t.Fatal("opening directly outside root succeeded")
	}
	if err := os.Symlink(outside, local); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if f, err := openPreviewDocument(root, local); err == nil {
		f.Close()
		t.Fatal("opening a link outside root succeeded")
	}
}
