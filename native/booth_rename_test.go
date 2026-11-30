package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBoothRenamePreservesLocalVersion(t *testing.T) {
	for _, tc := range []struct{ local, product, want string }{
		{"Dress_Ver1.90", "Weekend", "Weekend Ver1.90"},
		{"DressV1.2", "Weekend", "Weekend V1.2"},
		{"Dress_1.2.3", "Weekend", "Weekend 1.2.3"},
		{"Dress [v1.2-beta.2]", "Weekend (v3.0)", "Weekend (v1.2-beta.2)"},
		{"Dress v1.2 PC", "Weekend v1.2", "Weekend v1.2"},
		{"1234567 Dress [7アバター対応]", "Weekend", "Weekend"},
	} {
		if got := boothFileStem("1234", tc.product, tc.local); got != "1234 "+tc.want {
			t.Errorf("%q: %q, want %q", tc.local, got, tc.want)
		}
	}
	long := boothFileStem("1234", strings.Repeat("长标题", 100), "Old_Ver1.23")
	if len(long) > maxStemBytes || !strings.HasSuffix(long, " Ver1.23") {
		t.Fatalf("version lost at byte limit: %s", long)
	}
}

func TestRebindAndSyncBoothFileNames(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装/Yoru Sanpo_v1.02.zip", "衣装/Yoru Sanpo_v1.02.png", "衣装/Yoru Sanpo_v1.02 [BOOTH-02].jpg",
		"衣装/Folder Ver2.3/first.zip", "衣装/Folder Ver2.3/second.zip", "衣装/Folder Ver2.3/cover.png")
	lib := newTestLibrary(t, root)
	lib.boothCache["9189444"] = &boothInfo{Status: "ok", Name: "Weekend, No Plans"}
	t.Cleanup(func() {
		uploadBinds.Lock()
		defer uploadBinds.Unlock()
		if uploadBinds.timer != nil {
			uploadBinds.timer.Stop()
		}
		for k, v := range uploadBinds.keys {
			if v == "9189444" {
				delete(uploadBinds.keys, k)
			}
		}
	})
	bind := func(item *Item, syncOnly bool) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		body, _ := json.Marshal(map[string]any{"id": item.ID, "booth": "9189444", "rename": true, "syncName": syncOnly})
		lib.handleBoothBind(w, httptest.NewRequest("POST", "/api/booth-bind", strings.NewReader(string(body))))
		var result map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return result
	}
	archive := findItem(t, lib, "Yoru Sanpo_v1.02")
	archive.Booth = "1111111"
	want := "9189444 Weekend, No Plans v1.02"
	if result := bind(archive, false); result["renamed"] != want || !fileExists(root, "衣装/"+want+".zip") || !fileExists(root, "衣装/"+want+".png") {
		t.Fatalf("rebind archive: %+v", result)
	}
	folder := findItem(t, lib, "Folder Ver2.3")
	folder.Booth = "9189444" // 旧版已更正绑定，但磁盘上仍是旧名。
	wantFolder := "9189444 Weekend, No Plans Ver2.3"
	if result := bind(folder, true); result["renamed"] != wantFolder || !fileExists(root, "衣装/"+wantFolder+"/second.zip") {
		t.Fatalf("sync folder: %+v", result)
	}
	lib.install(scanLibrary([]string{root}, lib.index, nil))
	if result := bind(findItem(t, lib, want), true); result["nameInSync"] != true {
		t.Fatalf("repeat sync: %+v", result)
	}
}

func TestBoothFileStem(t *testing.T) {
	if got := boothFileStem("7739386", "Holy Vice The Moth【13アバター対応/3D衣装】", ""); got != "7739386 Holy Vice The Moth【13アバター対応／3D衣装】" {
		t.Fatalf("斜杠应换成全角：%q", got)
	}
	if got := boothFileStem("1", "a:b*c?d\"e<f>g|h\\i\tj", ""); strings.ContainsAny(got, ":*?\"<>|\\\t") {
		t.Fatalf("不能用的字符应换掉：%q", got)
	}
	long := boothFileStem("123", strings.Repeat("長い名前", 40), "")
	if len(long) > maxStemBytes || !strings.HasPrefix(long, "123 ") {
		t.Fatalf("太长应截短（%d 字节）：%q", len(long), long)
	}
	if got := boothFileStem("9", "...", ""); got != "9" {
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
