package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newTestLibrary 建一个装好索引的 library（不启动后台循环）。
func newTestLibrary(t *testing.T, root string) *library {
	t.Helper()
	lib := &library{roots: []string{root}, dataDir: t.TempDir(), listings: map[string]*listing{}, boothCache: map[string]*boothInfo{},
		analyzeWake: make(chan struct{}, 1), boothWake: make(chan struct{}, 1), settleWake: make(chan struct{}, 1), coverTried: map[string]bool{}, galleryTried: map[string]bool{}}
	lib.install(scanLibrary([]string{root}, nil, nil))
	return lib
}

func findItem(t *testing.T, lib *library, title string) *Item {
	t.Helper()
	for _, item := range lib.index.Items {
		if item.Title == title {
			return item
		}
	}
	t.Fatalf("找不到 %s", title)
	return nil
}

func fileExists(root, rel string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}

func TestMoveAndUndo(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"未整理/Bikini.zip", "未整理/Bikini.png", "未整理/Bikini-下载说明.txt",
		"未整理/Hairpin Topic/Hairpin.zip", "未整理/Hairpin Topic/Hairpin.png", "未整理/Hairpin Topic/下载说明.txt",
		"多模型适配衣服 FullSet/泳装/Other.zip", "多模型适配衣服 FullSet/泳装/Other.png",
		"饰品 Accessories/Ring.zip", "饰品 Accessories/Ring.png",
	)
	lib := newTestLibrary(t, root)
	bikini, topic := findItem(t, lib, "Bikini"), findItem(t, lib, "Hairpin Topic")
	archive := filepath.Join(root, "未整理", "Bikini.zip")
	lib.listings[archive] = &listing{Size: 1, Paths: []string{"Bikini/Bikini_Airi.unitypackage"}}

	batch, err := lib.moveItems([]string{bikini.ID, topic.ID}, "0/多模型适配衣服 FullSet/泳装")
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"多模型适配衣服 FullSet/泳装/Bikini.zip", "多模型适配衣服 FullSet/泳装/Bikini.png", "多模型适配衣服 FullSet/泳装/Bikini-下载说明.txt",
		"多模型适配衣服 FullSet/泳装/Hairpin Topic/Hairpin.zip"} {
		if !fileExists(root, rel) {
			t.Fatalf("移动后缺少 %s", rel)
		}
	}
	if fileExists(root, "未整理/Bikini.zip") || fileExists(root, "未整理/Hairpin Topic") {
		t.Fatal("原位置不应再有文件")
	}
	if lib.listings[archive] != nil || lib.listings[filepath.Join(root, "多模型适配衣服 FullSet", "泳装", "Bikini.zip")] == nil {
		t.Fatal("压缩包目录缓存应跟着改路径")
	}
	if len(lib.loadMoves()) != 1 {
		t.Fatal("应记录一批移动")
	}

	// 撤销（moveItems 会在后台触发重新扫描，这里等扫描结束）
	waitScan(lib)
	if err := lib.undoMove(batch.ID); err != nil {
		t.Fatal(err)
	}
	if !fileExists(root, "未整理/Bikini.zip") || !fileExists(root, "未整理/Hairpin Topic/Hairpin.zip") || fileExists(root, "多模型适配衣服 FullSet/泳装/Bikini.zip") {
		t.Fatal("撤销后应回到原位置")
	}
	if err := lib.undoMove(batch.ID); err == nil {
		t.Fatal("同一批不能撤销两次")
	}
}

func waitScan(lib *library) {
	for i := 0; i < 200; i++ {
		lib.mu.RLock()
		scanning := lib.scanning
		lib.mu.RUnlock()
		if !scanning {
			lib.rescan() // 同步再扫一次，保证索引是最新的
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestMoveRefusesConflictsAndSelfNesting(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"未整理/Ring.zip", "未整理/Ring.png",
		"未整理/Coat.zip", "未整理/Coat.png",
		"饰品 Accessories/Ring.png", // 目标已有同名图
		"未整理/Topic/Topic.zip", "未整理/Topic/Topic.png", "未整理/Topic/下载说明.txt",
	)
	lib := newTestLibrary(t, root)
	ring, coat, topic := findItem(t, lib, "Ring"), findItem(t, lib, "Coat"), findItem(t, lib, "Topic")
	_, err := lib.moveItems([]string{coat.ID, ring.ID}, "0/饰品 Accessories")
	if err == nil || !strings.Contains(err.Error(), "Ring.png") {
		t.Fatalf("应因同名冲突拒绝：%v", err)
	}
	if !fileExists(root, "未整理/Coat.zip") {
		t.Fatal("冲突时整批都不应移动（Coat 也不动）")
	}
	if _, err := lib.moveItems([]string{topic.ID}, "0/未整理/Topic"); err == nil {
		t.Fatal("不能移进自己里面")
	}
	if _, err := lib.moveItems([]string{coat.ID}, "0/../etc"); err == nil {
		t.Fatal("非法目标应拒绝")
	}
	if _, err := lib.moveItems([]string{coat.ID}, "0/未整理"); err == nil {
		t.Fatal("已在目标文件夹时应提示")
	}
	lib.mu.Lock()
	lib.scanning = true
	lib.mu.Unlock()
	if _, err := lib.moveItems([]string{coat.ID}, "0/饰品 Accessories"); err == nil {
		t.Fatal("扫描中应拒绝移动")
	}
}

func TestFolderNameValidation(t *testing.T) {
	for _, bad := range []string{"", "..", "a/b", `a\b`, "a:b", ".hidden", "@eaDir", " lead", "trail.", "x?"} {
		if validFolderName(bad) == nil {
			t.Errorf("%q 应被拒绝", bad)
		}
	}
	for _, good := range []string{"连衣裙", "泳装 Swimwear", "Airi (2024)", "【GIFT】素材"} {
		if err := validFolderName(good); err != nil {
			t.Errorf("%q 应允许：%v", good, err)
		}
	}
}

func TestDirsOnlyCategories(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		// 子分类：散放的同名配对带着各自的下载说明，仍是分类
		"衣装 Outfit/女仆服/Maid.zip", "衣装 Outfit/女仆服/Maid.png", "衣装 Outfit/女仆服/Maid-下载说明.txt",
		"衣装 Outfit/女仆服/Maid2.zip", "衣装 Outfit/女仆服/Maid2.png", "衣装 Outfit/女仆服/Maid2-下载说明.txt",
		"衣装 Outfit/泳装/Bikini.zip", "衣装 Outfit/泳装/Bikini.png",
		// 素材文件夹（不在分类树里）
		"衣装 Outfit/Kipfel/Kipfel.unitypackage", "衣装 Outfit/Kipfel/Kipfel.png", "衣装 Outfit/Kipfel/Kipfel-下载说明.txt",
		// 名字带 Booth 商品号、被拆成多个素材的帖子文件夹
		"衣装 Outfit/[1234567] Topic/A.zip", "衣装 Outfit/[1234567] Topic/A.png",
		"衣装 Outfit/[1234567] Topic/B.zip", "衣装 Outfit/[1234567] Topic/B.png")
	lib := newTestLibrary(t, root)
	list := func(only bool) []string {
		r := httptest.NewRequest("GET", "/api/dirs", nil)
		q := r.URL.Query()
		q.Set("path", "0/衣装 Outfit")
		if only {
			q.Set("only", "category")
		}
		r.URL.RawQuery = q.Encode()
		w := httptest.NewRecorder()
		lib.handleDirs(w, r)
		var body struct{ Dirs []struct{ Name string } }
		json.Unmarshal(w.Body.Bytes(), &body)
		var names []string
		for _, d := range body.Dirs {
			names = append(names, d.Name)
		}
		return names
	}
	if got := list(false); len(got) != 4 {
		t.Fatalf("全部文件夹应有 4 个：%v", got)
	}
	if got := list(true); len(got) != 2 || got[0] != "女仆服" || got[1] != "泳装" {
		t.Fatalf("只看分类应为「女仆服」「泳装」：%v", got)
	}
}

func TestMoveGroupsThenUndoAll(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装/A.zip", "衣装/A.png", "衣装/B.zip", "衣装/B.png", "衣装/女仆/x.zip", "衣装/女仆/x.png", "衣装/泳装/y.zip", "衣装/泳装/y.png")
	lib := newTestLibrary(t, root)
	a, b := findItem(t, lib, "A"), findItem(t, lib, "B")
	body := `{"groups":[{"ids":["` + a.ID + `"],"target":"0/衣装/女仆"},{"ids":["` + b.ID + `"],"target":"0/衣装/泳装"}]}`
	w := httptest.NewRecorder()
	lib.handleMove(w, httptest.NewRequest("POST", "/api/move", strings.NewReader(body)))
	var res struct {
		Batches []struct{ ID string }
		Errors  []string
	}
	json.Unmarshal(w.Body.Bytes(), &res)
	if len(res.Batches) != 2 || len(res.Errors) != 0 {
		t.Fatalf("两组都应移动：%s", w.Body.String())
	}
	for _, f := range []string{"衣装/女仆/A.zip", "衣装/泳装/B.zip"} {
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Fatalf("缺少 %s", f)
		}
	}
	waitScan(lib)
	undo := `{"ids":["` + res.Batches[1].ID + `","` + res.Batches[0].ID + `"]}`
	w = httptest.NewRecorder()
	lib.handleUndo(w, httptest.NewRequest("POST", "/api/undo", strings.NewReader(undo)))
	if w.Code != 200 {
		t.Fatalf("撤销失败：%s", w.Body.String())
	}
	for _, f := range []string{"衣装/A.zip", "衣装/B.zip"} {
		if _, err := os.Stat(filepath.Join(root, f)); err != nil {
			t.Fatalf("撤销后缺少 %s", f)
		}
	}
	waitScan(lib)
}
