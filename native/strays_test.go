package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 测试里移动后的延迟扫描不自己触发（测试结束、临时目录删掉后再扫会出错）；需要时 waitScan 同步扫。
func init() { moveRescanDelay = time.Hour }

// 索引是旧的（扫描之后又补了一张同名图）：移动时现场读原文件夹，同名的图、说明一起带走。
func TestMoveTakesFilesMissingFromIndex(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "未整理/Shirt.zip", "未整理/Shirt.jpg", "未整理/Other.zip", "未整理/Other.png", "衣服/.keep")
	lib := newTestLibrary(t, root)
	shirt := findItem(t, lib, "Shirt")
	touch(t, root, "未整理/Shirt.png", "未整理/shirt_v2.webp", "未整理/Shirt-下载说明.txt")

	if _, err := lib.moveItems([]string{shirt.ID}, "0/衣服"); err != nil {
		t.Fatal(err)
	}
	waitScan(lib)
	for _, rel := range []string{"衣服/Shirt.zip", "衣服/Shirt.jpg", "衣服/Shirt.png", "衣服/shirt_v2.webp", "衣服/Shirt-下载说明.txt"} {
		if !fileExists(root, rel) {
			t.Fatalf("应一起移走 %s", rel)
		}
	}
	if !fileExists(root, "未整理/Other.zip") || !fileExists(root, "未整理/Other.png") {
		t.Fatal("别的素材不应被带走")
	}
}

func TestStraysDetectAndJoin(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"衣服/运动/Fullset Shirt.zip", "衣服/运动/Fullset Shirt.png", "衣服/Fullset Shirt.jpg", // 移动落下的旧图
		"饰品/Ring Set.zip", "未整理/Booth-3329958-01.png", // 按商品号对上
		"贴图/a.png", "饰品/a.zip", // 名字太短，不算
		"未整理/Lonely Picture.png",
	)
	lib := newTestLibrary(t, root)
	ring := findItem(t, lib, "Ring Set")
	lib.mu.Lock()
	ring.Booth = "3329958"
	lib.strays = lib.computeStraysLocked(lib.index.Items)
	lib.mu.Unlock()

	jpg := findItem(t, lib, "Fullset Shirt")
	for _, item := range lib.index.Items {
		if item.Kind == "image" && item.Base == "衣服" {
			jpg = item
		}
	}
	booth, short, lonely := findItem(t, lib, "Booth-3329958-01"), findItem(t, lib, "a"), findItem(t, lib, "Lonely Picture")
	if lib.strays[jpg.ID].Dir != "衣服/运动" || lib.strays[booth.ID].Dir != "饰品" {
		t.Fatalf("应认出残留图片：%+v", lib.strays)
	}
	if _, ok := lib.strays[short.ID]; ok {
		t.Fatal("太短的名字不比")
	}
	if _, ok := lib.strays[lonely.ID]; ok {
		t.Fatal("没有对应压缩包的图片不算")
	}
	if v := lib.view(jpg); v.Stray == nil || v.Stray.Path != "0/衣服/运动" {
		t.Fatalf("卡片应带上对应素材的位置：%+v", v.Stray)
	}

	w := httptest.NewRecorder()
	lib.handleStrays(w, httptest.NewRequest("POST", "/api/strays", strings.NewReader(`{"ids":["`+jpg.ID+`","`+booth.ID+`"]}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"joined":2`) {
		t.Fatalf("并回失败：%d %s", w.Code, w.Body.String())
	}
	waitScan(lib)
	if !fileExists(root, "衣服/运动/Fullset Shirt.jpg") || !fileExists(root, "饰品/Booth-3329958-01.png") {
		t.Fatal("图片应并回压缩包所在的文件夹")
	}
}

// 用户把图片移到了新位置、压缩包落在原处：按移动记录，把压缩包移过去。
func TestStrayJoinFollowsLastMove(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "未整理/Cat Dress.zip", "未整理/Cat Dress.png", "衣服/.keep")
	lib := newTestLibrary(t, root)
	// 模拟落下了压缩包的那次移动：只记着图片被移到「衣服」
	if err := lib.saveMoves([]*moveBatch{{ID: "x", Root: 0, Target: "衣服", Items: []moveItemRecord{{Title: "Cat Dress", Entries: []moveEntry{{From: "未整理/Cat Dress.png", To: "衣服/Cat Dress.png"}}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "未整理", "Cat Dress.png"), filepath.Join(root, "衣服", "Cat Dress.png")); err != nil {
		t.Fatal(err)
	}
	lib.install(scanLibrary([]string{root}, nil, nil))
	var img *Item
	for _, item := range lib.index.Items {
		if item.Kind == "image" {
			img = item
		}
	}
	if img == nil || lib.strays[img.ID].Dir != "衣服" {
		t.Fatalf("应按移动记录放到「衣服」：%+v", lib.strays)
	}
	w := httptest.NewRecorder()
	lib.handleStrays(w, httptest.NewRequest("POST", "/api/strays", strings.NewReader(`{"ids":["`+img.ID+`"]}`)))
	waitScan(lib)
	if w.Code != 200 || !fileExists(root, "衣服/Cat Dress.zip") || fileExists(root, "未整理/Cat Dress.zip") {
		t.Fatalf("压缩包应移到图片那边：%d %s", w.Code, w.Body.String())
	}
}

// 移动后马上改索引（不等扫描），连续移动只在最后扫一次。
func TestMovePatchesIndexAndDefersRescan(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "未整理/Shirt.zip", "未整理/Shirt.png", "未整理/Hat Box/Hat.zip", "未整理/Hat Box/Hat.png", "衣服/.keep", "饰品/.keep")
	lib := newTestLibrary(t, root)
	shirt, hat := findItem(t, lib, "Shirt"), findItem(t, lib, "Hat Box")
	touch(t, root, "未整理/Shirt-下载说明.txt")

	if _, err := lib.moveItems([]string{shirt.ID}, "0/衣服"); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.moveItems([]string{hat.ID}, "0/饰品"); err != nil {
		t.Fatal(err)
	}
	lib.mu.RLock()
	scanning, waiting := lib.scanning, lib.rescanWait
	got := lib.byID[shirt.ID]
	lib.mu.RUnlock()
	if scanning || !waiting {
		t.Fatal("移动后应延迟扫描，而不是马上扫")
	}
	if got.Base != "衣服" || got.Dir != "衣服" || !containsString(got.Notes, "Shirt-下载说明.txt") {
		t.Fatalf("索引应马上改到新位置：%+v", got)
	}
	if hat.Base != "饰品/Hat Box" || hat.Dir != "饰品" {
		t.Fatalf("文件夹素材也要改：%s %s", hat.Base, hat.Dir)
	}
	if node := findNode(lib.tree, "0/衣服"); node == nil || node.Count != 1 {
		t.Fatal("分类树的数量应跟着变")
	}
	// 按改过的索引还能接着移动
	if _, err := lib.moveItems([]string{shirt.ID}, "0/饰品"); err != nil {
		t.Fatal(err)
	}
	if !fileExists(root, "饰品/Shirt.zip") || !fileExists(root, "饰品/Shirt-下载说明.txt") {
		t.Fatal("第二次移动应按新位置搬")
	}
	waitScan(lib)
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.rescanWait || lib.rescanTimer != nil {
		t.Fatal("真正扫描后，等着的延迟扫描应取消")
	}
}

// 扫描刚被要求、还没开始读（scanning 已经是 true，但这一轮还没拿到 fileOpsMu）时移动：照常移动，不报错。
func TestMoveDuringScanStartDoesNotFail(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "未整理/Shirt.zip", "衣服/.keep")
	lib := newTestLibrary(t, root)
	shirt := findItem(t, lib, "Shirt")
	lib.mu.Lock()
	lib.scanning = true
	lib.mu.Unlock()
	if _, err := lib.moveItems([]string{shirt.ID}, "0/衣服"); err != nil {
		t.Fatal(err)
	}
	lib.mu.Lock()
	lib.scanning = false
	lib.mu.Unlock()
	if !fileExists(root, "衣服/Shirt.zip") {
		t.Fatal("应已移动")
	}
}

// 扫描后移动过的素材换了 ID；页面上还拿着旧 ID 的卡片照样能再移动（移了两次也认）。
func TestOldIDStillWorksAfterRescan(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "未整理/Shirt.zip", "未整理/Shirt.png", "未整理/Hat Box/Hat.zip", "未整理/Hat Box/Hat.png", "衣服/.keep", "饰品/.keep", "其他/.keep")
	lib := newTestLibrary(t, root)
	shirt, hat := findItem(t, lib, "Shirt").ID, findItem(t, lib, "Hat Box").ID
	if _, err := lib.moveItems([]string{shirt, hat}, "0/衣服"); err != nil {
		t.Fatal(err)
	}
	waitScan(lib)
	lib.mu.RLock()
	now, gone := lib.item(shirt), lib.byID[shirt]
	lib.mu.RUnlock()
	if gone != nil || now == nil || now.Base != "衣服" || now.ID == shirt {
		t.Fatalf("扫描后应换了新 ID、旧 ID 仍能找到：%v %+v", gone, now)
	}
	if _, err := lib.moveItems([]string{shirt, hat}, "0/饰品"); err != nil {
		t.Fatal(err)
	}
	waitScan(lib)
	if _, err := lib.moveItems([]string{shirt}, "0/其他"); err != nil {
		t.Fatal("移了两次后，最早的旧 ID 也应认得：", err)
	}
	if !fileExists(root, "其他/Shirt.zip") || !fileExists(root, "其他/Shirt.png") || !fileExists(root, "饰品/Hat Box/Hat.zip") {
		t.Fatal("文件位置不对")
	}
}
