package main

import (
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPurgeAllKeepsLockedBatchAndClearsTheRest(t *testing.T) {
	root := t.TempDir()
	lib := &library{roots: []string{root}}
	lib.settings.AllowDelete = true
	locked := putTrashTestBatch(t, root, 2, time.Now())
	other := putTrashTestBatch(t, root, 1, time.Now().Add(-time.Minute))
	file := locked.Items[0].Entries[0].To
	name, err := syscall.UTF16PtrFromString(displayPath(root, file))
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if h != syscall.InvalidHandle {
			_ = syscall.CloseHandle(h)
		}
	})
	purge := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		lib.handleTrash(w, httptest.NewRequest("POST", "/api/trash", strings.NewReader(`{"action":"purgeAll"}`)))
		return w
	}
	if w := purge(); w.Code != 500 || !strings.Contains(w.Body.String(), `"purged":1`) {
		t.Fatalf("first clear should report the busy batch after processing the others: %d %s", w.Code, w.Body)
	}
	if batches := lib.listTrash(); len(batches) != 1 || batches[0].ID != locked.ID || len(batches[0].Items) != 1 || !fileExists(root, file) || fileExists(root, trashBatchDir(other.ID)) {
		t.Fatalf("busy batch must remain listed and the other one must be gone: %+v", batches)
	}
	if err := syscall.CloseHandle(h); err != nil {
		t.Fatal(err)
	}
	h = syscall.InvalidHandle
	if w := purge(); w.Code != 200 || len(lib.listTrash()) != 0 || fileExists(root, file) {
		t.Fatalf("retry should clear the released batch: %d %s", w.Code, w.Body)
	}
}
