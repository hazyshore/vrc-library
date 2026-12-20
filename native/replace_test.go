package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 走真实的上传接口传一个新版本，返回完成时的状态码和内容。
func uploadReplace(t *testing.T, lib *library, item, file, name, content string) (int, map[string]any) {
	t.Helper()
	h := lib.routes()
	call := func(method, url, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	req, _ := json.Marshal(map[string]any{"item": item, "file": file, "name": name, "size": len(content)})
	code, begin := call("POST", "/api/upload/start", string(req))
	if code != 200 {
		return code, begin
	}
	id, _ := begin["id"].(string)
	if code, out := call("PUT", "/api/upload/chunk?id="+id+"&offset=0", content); code != 200 {
		t.Fatalf("传不上去：%d %v", code, out)
	}
	return call("POST", "/api/upload/finish", fmt.Sprintf(`{"id":%q}`, id))
}

func TestReplaceKeepsCompanionsAndKeys(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Clothes/Dress v1.1.zip", "Clothes/Dress v1.1.jpg", "Clothes/Dress v1.1 [BOOTH-02].jpg", "Clothes/Dress v1.1-下载说明.txt", "Clothes/Booth-1234567-01.jpg", "Clothes/Other.zip")
	lib := newTestLibrary(t, root)
	lib.settings.AllowDelete = true
	item := findItem(t, lib, "Dress v1.1")
	oldKey, oldID := bindKey(item), item.ID
	lib.settings.BoothBinds = map[string]string{oldKey: "1234567"}
	lib.settings.AdultMarks = map[string]string{oldKey: "adult"}
	item.Booth = "1234567"

	code, out := uploadReplace(t, lib, item.ID, "Dress v1.1.zip", "Dress v1.2.zip", "new version")
	if code != 200 || out["name"] != "Dress v1.2.zip" {
		t.Fatalf("替换失败：%d %v", code, out)
	}
	for _, name := range []string{"Dress v1.2.zip", "Dress v1.2.jpg", "Dress v1.2 [BOOTH-02].jpg", "Dress v1.2-下载说明.txt", "Booth-1234567-01.jpg", "Other.zip"} {
		if _, err := os.Stat(filepath.Join(root, "Clothes", name)); err != nil {
			t.Errorf("应该有 %s：%v", name, err)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Clothes", "Dress v1.2.zip")); string(data) != "new version" {
		t.Fatalf("新文件内容不对：%q", data)
	}
	if exists(filepath.Join(root, "Clothes", "Dress v1.1.zip")) || exists(filepath.Join(root, "Clothes", "Dress v1.1.jpg")) {
		t.Fatal("旧文件和旧配对不应留在原位")
	}
	batches := lib.listTrash()
	if len(batches) != 1 || !strings.Contains(batches[0].Items[0].Title, "旧版本") || len(batches[0].Items[0].Entries) != 1 {
		t.Fatalf("只有旧压缩包进回收站：%+v", batches)
	}
	newKey := "dress v1.2.zip\x00" + fmt.Sprint(len("new version"))
	if lib.settings.BoothBinds[newKey] != "1234567" || lib.settings.AdultMarks[newKey] != "adult" {
		t.Fatalf("绑定和成人标记要跟到新文件：%v %v", lib.settings.BoothBinds, lib.settings.AdultMarks)
	}
	lib.install(scanLibrary([]string{root}, nil, nil))
	next := findItem(t, lib, "Dress v1.2")
	if next.Cover != "Dress v1.2.jpg" || len(next.Files) != 1 || bindKey(next) != newKey {
		t.Fatalf("重新扫描后配对要完整：%+v", next)
	}
	lib.mu.RLock()
	found := lib.item(oldID)
	lib.mu.RUnlock()
	if found == nil || found.ID != next.ID {
		t.Fatal("旧 ID 要能找到新素材")
	}
}

func TestReplaceSameNameAndFolderItem(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装/Pack Folder/A.zip", "衣装/Pack Folder/B.zip", "衣装/Pack Folder/cover.png", "衣装/Pack Folder/下载说明.txt")
	lib := newTestLibrary(t, root)
	lib.settings.AllowDelete = true
	item := findItem(t, lib, "Pack Folder")
	if item.Kind != "folder" {
		t.Fatalf("应识别成文件夹型素材：%+v", item)
	}
	if code, out := uploadReplace(t, lib, item.ID, "B.zip", "B.zip", "bigger file"); code != 200 || out["renamed"] == true {
		t.Fatalf("同名的新版本不用改名：%d %v", code, out)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "衣装", "Pack Folder", "B.zip")); string(data) != "bigger file" {
		t.Fatalf("新文件没放到原位：%q", data)
	}
	if !exists(filepath.Join(root, "衣装", "Pack Folder", "A.zip")) || len(lib.listTrash()) != 1 {
		t.Fatal("只换选中的文件，旧文件进回收站")
	}
}

func TestReplaceVolumesGoTogether(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/X.part1.rar", "A/X.part2.rar", "A/X.jpg")
	lib := newTestLibrary(t, root)
	lib.settings.AllowDelete = true
	item := findItem(t, lib, "X")
	if code, out := uploadReplace(t, lib, item.ID, "X.part2.rar", "X.zip", "whole"); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if exists(filepath.Join(root, "A", "X.part1.rar")) || exists(filepath.Join(root, "A", "X.part2.rar")) || !exists(filepath.Join(root, "A", "X.jpg")) {
		t.Fatal("同一组分卷要一起换，配对的图不动")
	}
}

func TestReplaceRefusals(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/X.zip", "B/Only.png")
	lib := newTestLibrary(t, root)
	item := findItem(t, lib, "X")
	if code, out := uploadReplace(t, lib, item.ID, "X.zip", "X2.zip", "new"); code != 403 || !strings.Contains(fmt.Sprint(out["error"]), "回收站") {
		t.Fatalf("回收站关着时不能替换：%d %v", code, out)
	}
	lib.settings.AllowDelete = true
	cases := []struct{ name, item, file, upload, content string }{
		{"不是压缩包", item.ID, "X.zip", "X.png", "new"},
		{"分卷", item.ID, "X.zip", "X.part1.rar", "new"},
		{"一模一样", item.ID, "X.zip", "X.zip", "x"},
		{"不属于这个素材", item.ID, "Y.zip", "X2.zip", "new"},
		{"没有压缩包", findItem(t, lib, "Only").ID, "Only.png", "X2.zip", "new"},
	}
	for _, c := range cases {
		if code, out := uploadReplace(t, lib, c.item, c.file, c.upload, c.content); code != 400 {
			t.Errorf("%s：应该拒绝：%d %v", c.name, code, out)
		}
	}
	if code, _ := uploadReplace(t, lib, "nope", "X.zip", "X2.zip", "new"); code != 404 {
		t.Errorf("素材不存在：%d", code)
	}
	if !exists(filepath.Join(root, "A", "X.zip")) {
		t.Fatal("拒绝时不能动旧文件")
	}
}

func TestReplaceAllowsDifferentBytesWithSameNameAndSize(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/X.zip")
	lib := newTestLibrary(t, root)
	lib.settings.AllowDelete = true
	item := findItem(t, lib, "X")
	if code, out := uploadReplace(t, lib, item.ID, "X.zip", "X.zip", "y"); code != 200 {
		t.Fatalf("同名同大小的新内容应能替换：%d %v", code, out)
	}
	if data, err := os.ReadFile(filepath.Join(root, "A", "X.zip")); err != nil || string(data) != "y" {
		t.Fatalf("未保存新内容：%q %v", data, err)
	}
}

// 新文件放不进去：旧文件要回到原位，回收站里不留东西。
func TestReplaceRollsBack(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/X.zip", "A/X.jpg")
	lib := newTestLibrary(t, root)
	lib.settings.AllowDelete = true
	item := findItem(t, lib, "X")
	m := &uploadMeta{Item: item.ID, File: "X.zip", Name: "X2.zip", Size: 3}
	r := httptest.NewRequest("POST", "/api/upload/finish", nil)
	if _, code, err := lib.replaceFile(r, m, filepath.Join(root, "没有这个文件")); err == nil || code != 500 {
		t.Fatalf("应该失败：%d %v", code, err)
	}
	if !exists(filepath.Join(root, "A", "X.zip")) || !exists(filepath.Join(root, "A", "X.jpg")) || len(lib.listTrash()) != 0 {
		t.Fatalf("要退回原样：%+v", lib.listTrash())
	}
}
