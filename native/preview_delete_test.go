package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestDeleteOrdinaryPreviewAndRestore(t *testing.T) {
	root := t.TempDir()
	const dir, booth = "衣服/1234567 Kit", "1234567"
	const author = "作者展示.png"
	protected := []string{"Model.png", "Booth-1234567-01.jpg", "Model [booth-02].png", "1234567.jpg", "素材原件.png"}
	files := []string{dir + "/Model.zip", dir + "/" + author}
	for _, file := range protected {
		files = append(files, dir+"/"+file)
	}
	touch(t, root, files...)
	lib := newTestLibrary(t, root)
	var item *Item
	for _, candidate := range lib.index.Items {
		if candidate.Base == dir && len(candidate.Files) > 0 {
			item = candidate
			break
		}
	}
	if item == nil {
		t.Fatalf("expected a product folder for %s", dir)
	}
	item.Booth = booth
	item.Cover = author
	item.Files = append(item.Files, FileEntry{Name: "素材原件.png", Ext: "png"})
	id := item.ID
	del := func(name string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]string{"id": id, "name": name})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		lib.handleDeletePreview(w, httptest.NewRequest("POST", "/api/delete-preview", strings.NewReader(string(body))))
		return w
	}
	if w := del(author); w.Code != 403 {
		t.Fatalf("delete disabled: %d %s", w.Code, w.Body)
	}
	lib.settings.AllowDelete = true
	w := httptest.NewRecorder()
	lib.handleItem(w, httptest.NewRequest("GET", "/api/item?passive=1&id="+id, nil))
	var detail struct{ Item itemView }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &detail) != nil ||
		!slices.Equal(detail.Item.DeletableImages, []string{author}) {
		t.Fatalf("detail delete choices: %d %s", w.Code, w.Body)
	}
	for _, name := range append(protected, "../"+author, "") {
		if w := del(name); w.Code != 400 {
			t.Fatalf("should reject %q: %d %s", name, w.Code, w.Body)
		}
	}
	w = del(author)
	var response struct {
		Batch  trashBatch
		Cover  string
		Images []string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil ||
		response.Cover == author || response.Cover == "" || slices.Contains(response.Images, author) {
		t.Fatalf("delete preview: %d %s", w.Code, w.Body)
	}
	if fileExists(root, dir+"/"+author) || len(response.Batch.Items) != 1 ||
		!fileExists(root, response.Batch.Items[0].Cover) {
		t.Fatalf("preview should move to the trash: %+v", response.Batch)
	}
	for _, file := range append(protected, "Model.zip") {
		if !fileExists(root, dir+"/"+file) {
			t.Errorf("%s should stay in place", file)
		}
	}
	waitIdle(lib)
	w = httptest.NewRecorder()
	lib.handleTrash(w, httptest.NewRequest("POST", "/api/trash", strings.NewReader(`{"action":"restore","id":"`+response.Batch.ID+`"}`)))
	waitIdle(lib)
	if w.Code != 200 || !fileExists(root, dir+"/"+author) {
		t.Fatalf("restore preview: %d %s", w.Code, w.Body)
	}
}

func TestDeleteConfirmedPreviewCover(t *testing.T) {
	root := t.TempDir()
	const dir = "衣服/1234567 Kit"
	const cover, remaining, original = "Model.png", "Booth-1234567-02.jpg", "原件.png"
	touch(t, root, dir+"/Model.zip", dir+"/"+cover, dir+"/"+remaining, dir+"/"+original)
	lib := newTestLibrary(t, root)
	lib.settings.AllowDelete = true
	item := findItem(t, lib, "1234567 Kit")
	item.Files = append(item.Files, FileEntry{Name: original, Ext: "png"})
	booth, id := item.Booth, item.ID
	if item.Cover != cover || confirmablePreviewCover(item) != cover {
		t.Fatalf("head image must be offered for explicit confirmation: %+v", item)
	}
	del := func(name string, confirmed bool) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"id": id, "name": name, "confirmCover": confirmed})
		w := httptest.NewRecorder()
		lib.handleDeletePreview(w, httptest.NewRequest("POST", "/api/delete-preview", strings.NewReader(string(body))))
		return w
	}
	for _, w := range []*httptest.ResponseRecorder{del(cover, false), del(remaining, true), del(original, true)} {
		if w.Code != 400 {
			t.Fatalf("override must be explicit and limited to the current preview cover: %d %s", w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	lib.handleItem(w, httptest.NewRequest("GET", "/api/item?passive=1&id="+url.QueryEscape(id), nil))
	var detail struct{ Item itemView }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &detail) != nil || detail.Item.ConfirmableCover != cover {
		t.Fatalf("detail choices: %d %s", w.Code, w.Body)
	}
	w = del(cover, true)
	var result struct {
		Batch trashBatch
		Cover string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Cover != remaining {
		t.Fatalf("delete confirmed cover: %d %s", w.Code, w.Body)
	}
	if fileExists(root, dir+"/"+cover) || !fileExists(root, dir+"/"+remaining) ||
		!fileExists(root, dir+"/"+original) || !fileExists(root, dir+"/Model.zip") {
		t.Fatal("only the confirmed cover should be moved")
	}
	waitIdle(lib)
	var saved settings
	bytes, err := os.ReadFile(lib.dataPath("settings.json"))
	if err != nil || json.Unmarshal(bytes, &saved) != nil || saved.PausedPreviewBooth[id] != booth {
		t.Fatalf("automatic image pause should survive restarts: %v %s", err, bytes)
	}
	lib.mu.Lock()
	lib.boothCache[booth] = &boothInfo{Status: "ok", ImagesVer: 1, Images: []string{"1", "2", "3"}}
	current := lib.item(id)
	paused := current != nil && !lib.galleryNeededLocked(current) && lib.autoPreviewPausedLocked(current)
	lib.mu.Unlock()
	if !paused {
		t.Fatal("confirmed deletion must stop the automatic refill after a scan")
	}
	w = httptest.NewRecorder()
	lib.handleTrash(w, httptest.NewRequest("POST", "/api/trash", strings.NewReader(`{"action":"restore","id":"`+result.Batch.ID+`"}`)))
	waitIdle(lib)
	if w.Code != 200 || !fileExists(root, dir+"/"+cover) {
		t.Fatalf("restore deleted cover: %d %s", w.Code, w.Body)
	}
}
