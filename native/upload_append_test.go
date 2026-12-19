package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAppendUploadKeepsLooseItemTogether(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Loose/Original.zip", "Loose/Original.png", "Loose/Original.pdf", "Loose/Unrelated.zip")
	lib := newTestLibrary(t, root)
	item := findItem(t, lib, "Original")
	if item.Kind != "pair" {
		t.Fatalf("expected loose pair, got %s", item.Kind)
	}
	lib.settings.ItemNames = map[string]string{bindKey(item): "My material"}
	r := httptest.NewRequest("POST", "/api/upload/finish", nil)
	staged := filepath.Join(t.TempDir(), "data")
	add := func(name string) (string, string, int, error) {
		return lib.appendUploadedFile(r, &uploadMeta{Item: item.ID, Root: 0, Name: name, Size: 5}, staged)
	}
	// A failed publish must restore every original file and leave the item in place.
	if _, _, _, err := add("Addon.zip"); err == nil || !fileExists(root, "Loose/Original.zip") || !fileExists(root, "Loose/Original.png") || fileExists(root, "Loose/Original") {
		t.Fatalf("failed append did not roll back: %v", err)
	}
	for _, file := range []struct{ name, saved string }{
		{"Addon.zip", "Addon.zip"}, {"Original.zip", "Original (2).zip"}, {"Extra Preview.png", "Extra Preview.png"},
	} {
		if err := os.WriteFile(staged, []byte("added"), 0o600); err != nil {
			t.Fatal(err)
		}
		name, target, code, err := add(file.name)
		if err != nil || name != file.saved || target != "Loose/Original" || code != 200 {
			t.Fatalf("append %q: %q %q %d %v", file.name, name, target, code, err)
		}
	}
	if got := string(mustRead(t, filepath.Join(root, "Loose/Original/Original.zip"))); got == "added" {
		t.Fatal("same-name upload overwrote the original")
	}
	lib.install(scanLibrary([]string{root}, lib.index, nil))
	got := lib.item(item.ID)
	if got == nil || got.Kind != "folder" || len(got.Files) != 3 || !containsString(got.Images, "Extra Preview.png") || !containsString(got.Documents, "Original.pdf") {
		t.Fatalf("rescan lost the group, attachments or old detail link: %+v", got)
	}
	if lib.settings.ItemNames[bindKey(got)] != "My material" || !fileExists(root, "Loose/Unrelated.zip") || len(lib.index.Items) != 2 {
		t.Fatal("append changed the display name or regrouped an unrelated item")
	}
}

func TestAppendUploadKeepsExistingFolderID(t *testing.T) {
	root := t.TempDir()
	base := "Uploads/Existing product"
	touch(t, root, base+"/Existing product.zip", base+"/Existing product.jpg")
	lib := newTestLibrary(t, root)
	item := findItem(t, lib, "Existing product")
	if item.Kind != "folder" {
		t.Fatalf("expected a product folder, got %s", item.Kind)
	}
	r := httptest.NewRequest("POST", "/api/upload/finish", nil)
	for _, name := range []string{"Alternate.zip", "Alternate.png"} {
		data := filepath.Join(t.TempDir(), "data")
		if err := os.WriteFile(data, []byte("added"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, target, _, err := lib.appendUploadedFile(r, &uploadMeta{Item: item.ID, Name: name, Size: 5}, data); err != nil || target != base {
			t.Fatalf("add %s to the original folder: %q %v", name, target, err)
		}
	}
	index := scanLibrary([]string{root}, nil, nil)
	if len(index.Items) != 1 || index.Items[0].ID != item.ID || len(index.Items[0].Files) != 2 || len(index.Items[0].Images) != 2 {
		t.Fatalf("new scan split the two filename pairs: %+v", index.Items)
	}
}
