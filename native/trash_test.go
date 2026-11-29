package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeleteRestorePurge(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"衣服/Bikini.zip", "衣服/Bikini.png", "衣服/Bikini-下载说明.txt",
		"衣服/Topic/A.zip", "衣服/Topic/B.zip", "衣服/Topic/cover.png",
		"空的/Thumbs.db",
	)
	if err := os.MkdirAll(filepath.Join(root, "真空"), 0o755); err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t, root)
	bikini, topic := findItem(t, lib, "Bikini"), findItem(t, lib, "Topic")

	call := func(handler func(*library, *httptest.ResponseRecorder, string), body string) *httptest.ResponseRecorder {
		waitIdle(lib)
		w := httptest.NewRecorder()
		handler(lib, w, body)
		waitIdle(lib)
		return w
	}
	del := func(l *library, w *httptest.ResponseRecorder, body string) {
		l.handleDelete(w, httptest.NewRequest("POST", "/api/delete", strings.NewReader(body)))
	}
	trash := func(l *library, w *httptest.ResponseRecorder, body string) {
		l.handleTrash(w, httptest.NewRequest("POST", "/api/trash", strings.NewReader(body)))
	}

	// 默认关闭
	if w := call(del, `{"ids":["`+bikini.ID+`"]}`); w.Code != 403 {
		t.Fatalf("删除默认应关闭，得到 %d", w.Code)
	}
	lib.settings.AllowDelete = true

	// 删除同名配对：压缩包、图片、说明一起进回收站
	if w := call(del, `{"ids":["`+bikini.ID+`"]}`); w.Code != 200 {
		t.Fatalf("删除失败：%s", w.Body)
	}
	for _, rel := range []string{"衣服/Bikini.zip", "衣服/Bikini.png", "衣服/Bikini-下载说明.txt"} {
		if fileExists(root, rel) {
			t.Fatalf("%s 应该已移进回收站", rel)
		}
	}
	// 只删素材文件夹里的一个压缩包
	if w := call(del, `{"id":"`+topic.ID+`","file":"B.zip"}`); w.Code != 200 {
		t.Fatalf("删除单个压缩包失败：%s", w.Body)
	}
	if fileExists(root, "衣服/Topic/B.zip") || !fileExists(root, "衣服/Topic/A.zip") {
		t.Fatal("只应删除 B.zip")
	}
	// 空文件夹：真空的直接删，只有 Thumbs.db 的进回收站，有内容的不动
	if w := call(del, `{"emptyDirs":["0/真空","0/空的","0/衣服"]}`); w.Code != 409 || !strings.Contains(w.Body.String(), "衣服") {
		t.Fatalf("有内容的文件夹应报告没动：%d %s", w.Code, w.Body)
	}
	if fileExists(root, "真空") || fileExists(root, "空的") || !fileExists(root, "衣服/Topic/A.zip") {
		t.Fatal("空文件夹处理不对")
	}

	waitIdle(lib)
	batches := lib.listTrash()
	if len(batches) != 3 {
		t.Fatalf("回收站应有 3 批，得到 %d", len(batches))
	}
	var bikiniBatch string
	for _, b := range batches {
		if b.Items[0].Title == "Bikini" {
			bikiniBatch = b.ID
			if b.Items[0].Cover == "" || !fileExists(root, b.Items[0].Cover) {
				t.Fatalf("回收站里应能找到预览图：%+v", b.Items[0])
			}
		}
	}

	// 恢复：原位置被占用的不恢复
	touch(t, root, "衣服/Bikini.png")
	w := call(trash, `{"action":"restore","id":"`+bikiniBatch+`"}`)
	if w.Code != 409 || !fileExists(root, "衣服/Bikini.zip") || !fileExists(root, "衣服/Bikini-下载说明.txt") {
		t.Fatalf("恢复不对：%d %s", w.Code, w.Body)
	}
	os.Remove(filepath.Join(root, "衣服", "Bikini.png"))
	if w := call(trash, `{"action":"restore","id":"`+bikiniBatch+`"}`); w.Code != 200 || !fileExists(root, "衣服/Bikini.png") {
		t.Fatalf("第二次恢复应成功：%d %s", w.Code, w.Body)
	}
	if len(lib.listTrash()) != 2 {
		t.Fatal("恢复完的批次应从回收站消失")
	}

	// 彻底删除全部
	if w := call(trash, `{"action":"purgeAll"}`); w.Code != 200 {
		t.Fatalf("清空失败：%s", w.Body)
	}
	if len(lib.listTrash()) != 0 || fileExists(root, "衣服/Topic/B.zip") {
		t.Fatal("清空后回收站应为空")
	}
}

// waitIdle 等后台重新扫描结束（删除、恢复后会触发）。
func waitIdle(lib *library) {
	for i := 0; i < 200; i++ {
		time.Sleep(10 * time.Millisecond)
		lib.mu.RLock()
		busy := lib.scanning
		lib.mu.RUnlock()
		if !busy {
			return
		}
	}
}
