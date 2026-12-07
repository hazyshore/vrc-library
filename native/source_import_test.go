package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceMigrationReuseCopyAndConflict(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Clothes/Hair.zip")
	original := filepath.Join(root, "Clothes", "Hair.zip")
	if err := os.WriteFile(original, []byte("zip-a"), 0644); err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t, root)
	defer func() {
		lib.mu.Lock()
		if lib.rescanTimer != nil {
			lib.rescanTimer.Stop()
		}
		lib.mu.Unlock()
	}()
	run := func(req sourceImportRequest) (sourceImportResult, error) {
		req.Destination = root
		return lib.importSource(context.Background(), "tester", req)
	}
	source := sourceImportRequest{Title: "Hair", Booth: "123456", Existing: []importLocation{{root, "Clothes/Hair.zip", "file"}, {root, "Clothes/missing.zip", "file"}}}
	before, _ := os.Stat(original)
	out, err := run(source)
	if err != nil || out.Reused != 1 || out.Bound != 1 || out.Copied != 0 || out.Skipped != 1 {
		t.Fatalf("in-place: %+v %v", out, err)
	}
	item := lib.index.Items[0]
	if !lib.importBindingLocked(item) || lib.settings.BoothBinds[bindKey(item)] != "" {
		t.Fatal("binding must be data-only and scoped to this card")
	}
	after, _ := os.Stat(original)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("source changed")
	}
	source.Booth = "234567"
	if _, err := run(source); err == nil || item.Booth != "123456" {
		t.Fatal("conflicting binding replaced")
	}
	stage := func(name, bytes string) importUpload {
		id := newUploadID()
		dir := filepath.Join(root, uploadDirName, id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := writeUploadMeta(dir, &uploadMeta{ID: id, User: "tester", Migration: true, Root: 0, Name: name, Size: int64(len(bytes))}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "data"), []byte(bytes), 0644); err != nil {
			t.Fatal(err)
		}
		return importUpload{id, name}
	}
	source = sourceImportRequest{Title: "New Hair", Uploads: []importUpload{stage("Hair.zip", "zip-a")}}
	if out, err = run(source); err != nil || out.Reused != 1 || out.Copied != 0 {
		t.Fatalf("identical content: %+v %v", out, err)
	}
	source.Uploads = []importUpload{stage("Hair.zip", "zip-b")}
	source.Booth = "234567"
	if out, err = run(source); err != nil || out.Copied != 1 || out.Bound != 1 {
		t.Fatalf("new content: %+v %v", out, err)
	}
	if out, err = run(source); err != nil || out.Reused != 1 || out.Copied != 0 {
		t.Fatalf("repeat: %+v %v", out, err)
	}
	lib.install(scanLibrary(lib.rootPaths(), nil, nil, lib.scanOptions()))
	var imported int
	for _, it := range lib.index.Items {
		if strings.HasPrefix(it.Base, "迁入素材/") {
			imported++
			if it.Booth != "234567" {
				t.Fatal("lost imported binding on rescan")
			}
		}
	}
	if imported != 1 {
		t.Fatalf("after rescan: %d imported cards", imported)
	}
	card := findItem(t, lib, "New Hair")
	if err := os.Mkdir(filepath.Join(root, "Sorted"), 0755); err != nil {
		t.Fatal(err)
	}
	batch, err := lib.moveItemsWith([]string{card.ID}, "0/Sorted", false, false)
	if err != nil {
		t.Fatal(err)
	}
	lib.install(scanLibrary(lib.rootPaths(), nil, nil, lib.scanOptions()))
	if got := findItem(t, lib, "New Hair"); got.Base != "Sorted/New Hair" || !lib.importBindingLocked(got) {
		t.Fatalf("move lost binding: %+v", got)
	}
	if err := lib.undoMoveWith(batch.ID, false); err != nil {
		t.Fatal(err)
	}
	lib.install(scanLibrary(lib.rootPaths(), nil, nil, lib.scanOptions()))
	if got := findItem(t, lib, "New Hair"); !lib.importBindingLocked(got) {
		t.Fatalf("undo lost binding: %+v", got)
	}
	b, _ := os.ReadFile(original)
	if string(b) != "zip-a" {
		t.Fatal("overwrote different same-sized original")
	}
}

func TestSourceImportProofsPartialAndRetry(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "旧库")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "A.zip"), []byte("first"), 0644); err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t, root)
	defer func() {
		lib.mu.Lock()
		if lib.rescanTimer != nil {
			lib.rescanTimer.Stop()
		}
		lib.mu.Unlock()
	}()
	proof := func(p, s string) importProof {
		return importProof{Path: p, Size: int64(len(s)), Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(s)))}
	}
	req := sourceImportRequest{Title: "Hair", Destination: root, Booth: "234567", Proofs: []importProof{proof("A.zip", "first"), proof("B.zip", "second")}}
	run := func() (sourceImportResult, error) { return lib.importSource(context.Background(), "tester", req) }
	r, err := run()
	if err != nil || len(r.Need) != 1 || r.Need[0] != "B.zip" || len(lib.settings.ImportBindings) > 0 || exists(filepath.Join(root, "迁入素材")) {
		t.Fatalf("probe wrote or requested existing data: %+v %v", r, err)
	}
	id := newUploadID()
	tmp := filepath.Join(root, uploadDirName, id)
	if err := os.MkdirAll(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeUploadMeta(tmp, &uploadMeta{ID: id, User: "tester", Migration: true, Name: "B.zip", Size: 6}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "data"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	req.Uploads = []importUpload{{ID: id, Path: "B.zip"}}
	if _, err = run(); err == nil || exists(filepath.Join(root, "迁入素材")) {
		t.Fatal("accepted bytes changed since confirmation")
	}
	if err := os.WriteFile(filepath.Join(tmp, "data"), []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err = run()
	if err != nil || r.Copied != 1 || r.Reused != 1 || r.Bound != 2 {
		t.Fatalf("partial import: %+v %v", r, err)
	}
	req.Uploads = nil
	r, err = run()
	if err != nil || len(r.Need) > 0 || r.Copied != 0 || r.Reused != 2 {
		t.Fatalf("repeat requested bytes: %+v %v", r, err)
	}
	if requiredRole("POST", "/api/source-migration/import") != roleAdmin {
		t.Fatal("admin permission required")
	}
}
