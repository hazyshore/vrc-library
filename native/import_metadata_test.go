package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSourceMigrationMetadata(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Old/Hair.zip", "Old/Dress.zip")
	lib := newTestLibrary(t, root)
	item := findItem(t, lib, "Hair")
	other := findItem(t, lib, "Dress")
	var cover bytes.Buffer
	if err := png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	req := sourceImportRequest{Title: "Hair", Destination: root, Existing: []importLocation{{root, "Old/Hair.zip", "file"}},
		Metadata:  importMetadata{Category: "Hair", Creator: "Blue Studio", Note: "Private memo", Tags: []string{"Hair", "Blue", "Blue"}},
		Thumbnail: cover.Bytes()}
	run := func() {
		t.Helper()
		out, err := lib.importSource(context.Background(), "tester", req)
		if err != nil || out.Reused != 1 || out.Copied != 0 || out.Warning != "" {
			t.Fatalf("import: %+v %v", out, err)
		}
	}
	run()
	original := lib.imported(item)
	if len(original.Cover) != 64 || original.Creator != "Blue Studio" || original.Note != "Private memo" || !slices.Equal(original.Tags, []string{"Hair", "Blue"}) {
		t.Fatalf("metadata: %+v", original)
	}
	if !lib.imported(other).empty() || lib.view(item).Imported != nil {
		t.Fatal("private notes exposed outside detail")
	}
	req.Metadata = importMetadata{Creator: "Other", Note: "Another memo", Tags: []string{"Blue", "Second"}}
	req.Thumbnail = nil
	run()
	info := lib.productTagInfo(item)
	if info.Shop != "Blue Studio" || !slices.Equal(info.Tags, []string{"Hair", "Blue", "Second"}) || lib.imported(item).Note != original.Note {
		t.Fatalf("reimport: %+v", info)
	}
	if !migrationIncludes([]string{"settings"}, "import-covers/"+original.Cover+".jpg") || migrationLimit("import-covers/"+original.Cover+".jpg") == 0 {
		t.Fatal("missing backup scope")
	}
	var archive bytes.Buffer
	if err := exportMigration(lib.dataDir, &archive, "", version, []string{"settings"}, nil); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "migration.zip")
	if err := os.WriteFile(backup, archive.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	stage := t.TempDir()
	if _, _, err := stageMigration(backup, stage, "", ""); err != nil || !fileExists(stage, "import-covers/"+original.Cover+".jpg") {
		t.Fatalf("staged cover: %v", err)
	}
	for _, it := range []*Item{item, other} {
		w := httptest.NewRecorder()
		lib.handleThumb(w, httptest.NewRequest("GET", "/thumb?id="+it.ID+"&importCover="+original.Cover, nil))
		if it == item && (w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg") || it != item && w.Code != 404 {
			t.Fatalf("cover %s: %d", it.Title, w.Code)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(root, "Old")); err != nil || len(entries) != 2 {
		t.Fatal("changed source directory")
	}
	moves := []moveItemRecord{{Entries: []moveEntry{{From: "Old", To: "New"}}}}
	if err := lib.moveImportLocationsLocked(root, moves, false); err != nil || lib.settings.ImportMetadata["0/New/Hair.zip"].Cover != original.Cover {
		t.Fatalf("move: %v %+v", err, lib.settings.ImportMetadata)
	}
	if err := lib.moveImportLocationsLocked(root, moves, true); err != nil || lib.imported(item).Cover != original.Cover {
		t.Fatalf("undo: %v", err)
	}
	req.Metadata.Cover = "../outside"
	if _, err := lib.importSource(context.Background(), "tester", req); err == nil {
		t.Fatal("accepted caller-selected cover path")
	}
	if _, err := lib.saveImportCover([]byte("not an image")); err == nil {
		t.Fatal("accepted non-image")
	}
}
