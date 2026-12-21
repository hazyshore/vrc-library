package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestStorageAccess(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "private-name.zip")
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	if _, err := lib.accounts.bootstrap("boss", "demo-password", nil); err != nil {
		t.Fatal(err)
	}
	h := lib.routes()
	for _, name := range []string{"", "boss", roleMember, roleGuest} {
		r := httptest.NewRequest("GET", "/api/storage", nil)
		want := http.StatusUnauthorized
		if name != "" {
			if name != "boss" {
				if err := lib.accounts.adminAction("boss", "create", name, "demo-password", name); err != nil {
					t.Fatal(err)
				}
			}
			token, _, err := lib.accounts.login(name, "demo-password", "127.0.0.1")
			if err != nil {
				t.Fatal(err)
			}
			r.AddCookie(&http.Cookie{Name: instanceCookieName(sessionCookie), Value: token})
			want = http.StatusOK
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || bytes.Contains(w.Body.Bytes(), []byte("private-name")) || bytes.Contains(w.Body.Bytes(), []byte(t.Name())) {
			t.Fatalf("unexpected storage response for %q: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestStorageOnDemand(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "appdata")
	other := filepath.Join(root, "second")
	lib := &library{dataDir: data, roots: []string{root, other, root, filepath.Join(root, "offline")}}
	put := func(path string, size int) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(root, "hair.ZIP"), 100)
	put(filepath.Join(root, ".hidden", "ignore.zip"), 777)
	put(filepath.Join(root, "@其他资料", archiveNote), 777)
	put(filepath.Join(root, "发型", "@商品资料", archiveNote), 21)
	put(filepath.Join(root, "发型", "@商品资料", archiveMarker), 22)
	put(filepath.Join(root, "发型", "@商品资料", "images", "cover.jpg"), 23)
	put(filepath.Join(root, "发型", "@商品资料", "images", ".partial.png"), 777)
	put(filepath.Join(root, "发型", "@商品资料", "临时文件", "ignore.jpg"), 777)
	put(filepath.Join(other, "@帽子-商品资料", archiveNote), 24)
	put(filepath.Join(other, "@帽子-商品资料", "images", "detail.gif"), 25)
	put(filepath.Join(other, "cover.jpg"), 26)
	put(filepath.Join(root, trashDirName, "batch", "@商品资料", archiveNote), 27)
	put(filepath.Join(other, "base.UNITYPACKAGE"), 202)
	put(filepath.Join(other, "sample.7z.001"), 40)
	put(filepath.Join(root, trashDirName, "batch", "hat.zip"), 33)
	put(filepath.Join(root, backupDirName, "backup.zip"), 44)
	put(filepath.Join(other, uploadDirName, "part"), 5)
	put(filepath.Join(data, "thumbs", "00", "small.jpg"), 22)
	put(filepath.Join(data, "package-previews", "small.png"), 15)
	put(lib.productCacheFile("https://example.org/product.gif"), 30)
	put(filepath.Join(data, "index.json"), 17)
	put(filepath.Join(data, "settings.json"), 11)
	want := map[string]storageAmount{
		"archives": {140, 2}, "unity": {202, 1}, "trash": {60, 2}, "backups": {44, 1},
		"productOffline": {115, 5}, "images": {26, 1},
		"transfers": {5, 1}, "thumbnails": {22, 1}, "previews": {45, 2}, "indexes": {17, 1}, "app": {11, 1},
	}
	if report := lib.measureStorage(t.Context()); report.Skipped != 1 || !reflect.DeepEqual(report.Parts, want) {
		t.Fatalf("incorrect totals or skipped entries: %+v", report)
	}
	lib.cleanProductCache(true)
	want["previews"] = storageAmount{Bytes: 15, Files: 1}
	if got := lib.measureStorage(t.Context()).Parts; !reflect.DeepEqual(got, want) {
		t.Fatalf("清空临时商品图不应影响素材包预览或商品离线资料：%+v", got)
	}
	put(filepath.Join(root, "hair.ZIP"), 80)
	if lib.measureStorage(t.Context()).Parts["archives"].Bytes != 120 {
		t.Fatal("analysis did not reflect the changed file")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if report := lib.measureStorage(ctx); len(report.Parts) != 0 {
		t.Fatal("canceled request should stop walking")
	}
}

func TestStorageLibraryScope(t *testing.T) {
	root := t.TempDir()
	lib := &library{dataDir: filepath.Join(root, "local"), roots: []string{root}, rootPickerKey: "fixture", listen: "127.0.0.1:18893"}
	lib.https = newHTTPSManager(lib.dataDir)
	lib.https.desktopHTTP = &desktopHTTPListener{port: 18891}
	for _, dir := range []string{"local", "cache", "assets"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	touch(t, root, "cache/shared.unitypackage", "assets/outfit.unitypackage")
	for _, host := range []string{lib.listen, "server.example:18891"} {
		r := httptest.NewRequest("GET", "http://"+host+"/api/storage", nil)
		w := httptest.NewRecorder()
		lib.handleStorage(w, r)
		var report storageReport
		if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Local != (host == lib.listen) || report.Parts["unity"].Files != 1 {
			t.Fatalf("unexpected library scope for %s: %+v", host, report)
		}
	}
}
