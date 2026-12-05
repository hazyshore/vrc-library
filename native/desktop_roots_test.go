package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAdditionalDesktopRoots(t *testing.T) {
	primary := t.TempDir()
	extra := filepath.Join(t.TempDir(), "second;drive")
	touch(t, primary, "first.zip")
	touch(t, extra, "second.zip")
	lib := newTestLibrary(t, primary)
	old := findItem(t, lib, "first")
	if err := writeJSONAtomic(lib.indexPath(), lib.index); err != nil {
		t.Fatal(err)
	}
	snapshot := lib.rootPaths()
	roots, err := lib.appendDesktopRoot(extra)
	if err != nil || len(roots) != 2 || len(snapshot) != 1 {
		t.Fatal(roots, err)
	}
	for _, bad := range []string{primary, extra, filepath.Dir(extra), filepath.Join(extra, "nested")} {
		if bad == filepath.Join(extra, "nested") {
			if err := os.Mkdir(bad, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := lib.appendDesktopRoot(bad); err == nil {
			t.Fatalf("accepted overlapping root %q", bad)
		}
	}
	reopened := &library{roots: []string{primary}, dataDir: lib.dataDir}
	if err := reopened.loadDesktopRoots(); err != nil || !slices.Equal(reopened.rootPaths(), roots) {
		t.Fatal("lost root order", err)
	}
	reopened.loadIndex()
	if reopened.index == nil {
		t.Fatal("lost previous index before the first expanded scan")
	}
	lib.install(scanLibrary(roots, reopened.index, nil))
	if got := findItem(t, lib, "first"); got.ID != old.ID || got.Added != old.Added || got.Root != 0 {
		t.Fatal("original asset changed")
	}
	if item := findItem(t, lib, "second"); item.Root != 1 || len(lib.tree.Children) != 2 {
		t.Fatal("second root missing from library")
	}
	if err := os.Rename(extra, extra+"-offline"); err != nil {
		t.Fatal(err)
	}
	if err := reopened.loadDesktopRoots(); err != nil || !slices.Equal(reopened.rootPaths(), roots) {
		t.Fatal("offline drive lost its slot", err)
	}
	other := &library{roots: []string{t.TempDir()}, dataDir: lib.dataDir}
	if err := other.loadDesktopRoots(); err != nil || len(other.rootPaths()) != 1 {
		t.Fatal("new primary inherited unrelated folders", err)
	}
}

func TestDesktopRootRequiresPicker(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.rootPickerKey = "test-key"
	if requiredRole("POST", "/api/desktop-roots") != roleAdmin {
		t.Fatal("directory selection must require an administrator")
	}
	r := httptest.NewRequest("POST", "/api/desktop-roots", strings.NewReader(`{"path":"arbitrary","proof":"00"}`))
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, &account{Role: roleAdmin}))
	w := httptest.NewRecorder()
	lib.handleDesktopRoots(w, r)
	if w.Code != 403 || len(lib.rootPaths()) != 1 {
		t.Fatal("unauthorized folder change")
	}
}
