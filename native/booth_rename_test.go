package main

import (
	"strings"
	"testing"
)

func TestBoothFileStem(t *testing.T) {
	if got := boothFileStem("7739386", "Holy Vice The Moth【13アバター対応/3D衣装】"); got != "7739386 Holy Vice The Moth【13アバター対応／3D衣装】" {
		t.Fatalf("斜杠应换成全角：%q", got)
	}
	if got := boothFileStem("1", "a:b*c?d\"e<f>g|h\\i\tj"); strings.ContainsAny(got, ":*?\"<>|\\\t") {
		t.Fatalf("不能用的字符应换掉：%q", got)
	}
	long := boothFileStem("123", strings.Repeat("長い名前", 40))
	if len(long) > maxStemBytes || !strings.HasPrefix(long, "123 ") {
		t.Fatalf("太长应截短（%d 字节）：%q", len(long), long)
	}
	if got := boothFileStem("9", "..."); got != "9" {
		t.Fatalf("名字去掉后为空时用商品号：%q", got)
	}
}

func TestRenameForBooth(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"衣装/Holy.zip", "衣装/Holy.png", "衣装/Holy [BOOTH-02].jpg", "衣装/Holy-下载说明.txt",
		"衣装/Pack Folder/a.zip", "衣装/Pack Folder/b.zip", "衣装/Pack Folder/cover.png", "衣装/Pack Folder/下载说明.txt",
	)
	lib := newTestLibrary(t, root)
	holy := findItem(t, lib, "Holy")
	holy.Added = 1700000000
	lib.index.AddedTracked = true
	done, skipped, err := lib.renameForBooth([]boothRenameReq{{item: holy, booth: "7739386", name: "Holy Vice The Moth"}})
	if err != nil || len(done) != 1 || len(skipped) != 0 {
		t.Fatalf("改名：%v %v %v", done, skipped, err)
	}
	for _, rel := range []string{"衣装/7739386 Holy Vice The Moth.zip", "衣装/7739386 Holy Vice The Moth.png",
		"衣装/7739386 Holy Vice The Moth [BOOTH-02].jpg", "衣装/7739386 Holy Vice The Moth-下载说明.txt"} {
		if !fileExists(root, rel) {
			t.Fatalf("改名后缺少 %s", rel)
		}
	}
	if fileExists(root, "衣装/Holy.zip") {
		t.Fatal("旧名字不应还在")
	}
	// 重新扫描：仍是同一个素材，入库时间沿用（不会被当成新入库）
	index := scanLibrary([]string{root}, lib.index, nil)
	var found *Item
	for _, it := range index.Items {
		if it.Title == "7739386 Holy Vice The Moth" {
			found = it
		}
	}
	if found == nil || found.Booth != "7739386" || found.Added != 1700000000 {
		t.Fatalf("改名后应认得是原来的素材：%+v", found)
	}
	// 撤销
	moves := lib.loadMoves()
	if len(moves) != 1 || moves[0].Kind != "rename" {
		t.Fatalf("应记一批「统一文件名」：%+v", moves)
	}
	if err := lib.undoMoveWith(moves[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if !fileExists(root, "衣装/Holy.zip") || !fileExists(root, "衣装/Holy [BOOTH-02].jpg") {
		t.Fatal("撤销后应改回原名")
	}
	// 素材文件夹：改文件夹名
	lib.install(scanLibrary([]string{root}, nil, nil))
	pack := findItem(t, lib, "Pack Folder")
	if pack.Kind != "folder" {
		t.Fatalf("测试前提：应是素材文件夹，得到 %s", pack.Kind)
	}
	if _, _, err := lib.renameForBooth([]boothRenameReq{{item: pack, booth: "555", name: "Pack/Name"}}); err != nil {
		t.Fatal(err)
	}
	if !fileExists(root, "衣装/555 Pack／Name/a.zip") {
		t.Fatal("素材文件夹应改文件夹名")
	}
}
