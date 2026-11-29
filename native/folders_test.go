package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func folderCall(t *testing.T, h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	return w
}

// 新建的分类马上出现在分类树里；只能删一个文件都没有的分类（连同空的子文件夹），有文件的、授权目录本身都不删
func TestCreateAndRemoveEmptyCategory(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip", "A/x.png")
	lib := newTestLibrary(t, root)

	if w := folderCall(t, lib.handleMkdir, `{"parent":"0/A","name":"羽绒服"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := folderCall(t, lib.handleMkdir, `{"parent":"0/A/羽绒服","name":"长款"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	lib.mu.RLock()
	node := lib.tree.childMap["0"].childMap["A"].childMap["羽绒服"]
	lib.mu.RUnlock()
	if node == nil || node.Count != 0 || node.childMap["长款"] == nil {
		t.Fatal("新建的分类应马上出现在分类树里（素材数 0）")
	}

	if w := folderCall(t, lib.handleRmdir, `{"path":"0/A"}`); w.Code != 409 || !strings.Contains(w.Body.String(), "x.") {
		t.Fatal("有文件的分类不能删", w.Code, w.Body.String())
	}
	if !fileExists(root, "A/x.zip") {
		t.Fatal("文件不能被删")
	}
	for _, bad := range []string{`{"path":"0"}`, `{"path":"0/../A"}`, `{"path":"9/A"}`} {
		if w := folderCall(t, lib.handleRmdir, bad); w.Code != 400 {
			t.Fatal(bad, w.Code)
		}
	}
	if w := folderCall(t, lib.handleRmdir, `{"path":"0/A/没有这个"}`); w.Code != 404 {
		t.Fatal("不存在的文件夹", w.Code)
	}

	w := folderCall(t, lib.handleRmdir, `{"path":"0/A/羽绒服"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"parent":"0/A"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "A", "羽绒服")); !os.IsNotExist(err) {
		t.Fatal("空分类（连同空子文件夹）应删掉", err)
	}
	lib.mu.RLock()
	gone := lib.tree.childMap["0"].childMap["A"].childMap["羽绒服"] == nil
	lib.mu.RUnlock()
	if !gone {
		t.Fatal("删掉后分类树里不应再有")
	}

	// 只有空子文件夹、没有文件的也算空
	if err := os.MkdirAll(filepath.Join(root, "B", "C", "D"), 0o755); err != nil {
		t.Fatal(err)
	}
	if w := folderCall(t, lib.handleRmdir, `{"path":"0/B"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}
