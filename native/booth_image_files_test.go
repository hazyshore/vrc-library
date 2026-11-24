package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOwnedImagesFromLegacyList(t *testing.T) {
	root := t.TempDir()
	const booth = "9203728"
	const dir = "Incoming/SimpleMake"
	touch(t, root, dir+"/Nokua.zip", dir+"/Face.png", dir+"/Mask.png", dir+"/Booth-9203728-01.jpg",
		"Incoming/8888888 Other/Face.png", "Incoming/8888888 Other/Other.zip")
	writeOwnedNote(filepath.Join(root, dir), "SimpleMake", booth)
	lib := newTestLibrary(t, root)
	wantKey := contentKey(findItem(t, lib, "SimpleMake"))
	p := boothOwned{ID: booth, Files: []boothOwnedFile{{ID: "11", Name: "Face.png"}, {ID: "12", Name: "Mask.png"}, {ID: "13", Name: "Absent.png"}}}
	if err := os.MkdirAll(lib.dataPath("booth-owned"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(lib.ownedPath("member"), boothOwnedSaved{Items: []boothOwned{p}}); err != nil {
		t.Fatal(err)
	}
	for _, merge := range []bool{false, true} {
		lib.install(scanLibrary(lib.roots, lib.index, nil, scanOptions{MergeFolders: merge, BoothImages: lib.boothImageCatalog()}))
		it := findItem(t, lib, "SimpleMake")
		if it.Booth != booth || contentKey(it) != wantKey || !reflect.DeepEqual(fileNames(it), []string{"Nokua.zip", "Face.png", "Mask.png"}) ||
			!reflect.DeepEqual(it.Images, []string{"Booth-9203728-01.jpg"}) || it.Cover != it.Images[0] {
			t.Fatalf("wrong mixed product: %+v", it)
		}
		if other := findItem(t, lib, "8888888 Other"); len(other.Files) != 1 || other.Cover != "Face.png" {
			t.Fatalf("different product matched: %+v", other)
		}
		files := lib.boothOwnedViews([]boothOwned{p}, nil, nil)[0].Files
		if !files[0].Have || !files[1].Have || files[2].Have {
			t.Fatalf("wrong owned status: %+v", files)
		}
	}
}

func TestDownloadOwnedImageActualName(t *testing.T) {
	lib, d := ownedTransferFixture(t)
	d.Booth, d.Name = "9203728", "Makeup.png"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", "attachment; filename=Face.png")
		w.Header().Set("Content-Type", "image/png")
		io.WriteString(w, "original bytes")
	}))
	defer srv.Close()
	ownedDownloadBase = srv.URL
	dir := filepath.Join(lib.roots[0], "Incoming", d.Title)
	touch(t, lib.roots[0], "Incoming/"+d.Title+"/Face.png")
	if _, _, _, err := lib.downloadOwnedFile(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	for _, merge := range []bool{false, true} {
		lib.install(scanLibrary(lib.roots, nil, nil, scanOptions{MergeFolders: merge, BoothImages: lib.boothImageCatalog()}))
		it := findItem(t, lib, d.Title)
		if it.Kind != "pack" || len(it.Files) != 1 || it.Files[0].Name != "Face (2).png" || it.Cover != "Face.png" ||
			!reflect.DeepEqual(it.BoothImageIDs, []string{d.File}) {
			t.Fatalf("wrong image-only product: %+v", it)
		}
		q := url.Values{"id": {it.ID}, "n": {it.Files[0].Name}, "dl": {"1"}}
		w := httptest.NewRecorder()
		lib.handleRaw(w, httptest.NewRequest("GET", "/raw?"+q.Encode(), nil))
		if w.Code != 200 || w.Body.String() != "original bytes" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") {
			t.Fatalf("wrong attachment: %v %s", w.Result().Header, w.Body)
		}
		w = httptest.NewRecorder()
		lib.handleThumb(w, httptest.NewRequest("GET", "/thumb?"+q.Encode(), nil))
		if w.Code != 404 {
			t.Fatalf("payload available via thumb: %d", w.Code)
		}
	}
	if got := string(mustRead(t, filepath.Join(dir, "Face.png"))); got != "x" {
		t.Fatal("overwrote existing preview")
	}
}

func TestSkippedOwnedImageIsStillDownloadable(t *testing.T) {
	lib, d := ownedTransferFixture(t)
	d.Booth, d.Name = "9203728", "Booth-9203728-01.png"
	touch(t, lib.roots[0], "Incoming/"+d.Title+"/"+d.Name)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		io.WriteString(w, "x")
	}))
	defer srv.Close()
	ownedDownloadBase = srv.URL
	if _, _, skipped, err := lib.downloadOwnedFile(context.Background(), d); !skipped || err != nil {
		t.Fatalf("existing original should be reused: %v %v", skipped, err)
	}
	lib.install(scanLibrary(lib.roots, nil, nil, scanOptions{BoothImages: lib.boothImageCatalog()}))
	it := findItem(t, lib, d.Title)
	if it.Booth != d.Booth || !it.isDownloadImage(d.Name) || it.Cover != "" ||
		previewStem(it, galleryStem(it, d.Booth, 0))+".png" == d.Name {
		t.Fatalf("original confused with the generated cover: %+v", it)
	}
}
