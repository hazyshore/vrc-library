package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 换绑 Booth 号：删掉按旧商品号下载的商品图和下载说明里的旧资料；自己放的图和自己写的说明不动
func TestPurgeOldBoothData(t *testing.T) {
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		if strings.HasSuffix(r.URL.Path, "/same.jpg") {
			w.Write([]byte("x")) // 和 touch 写的内容一样：是当初从 BOOTH 补的
			return
		}
		w.Write([]byte("other"))
	}))
	defer server.Close()

	root := t.TempDir()
	touch(t, root, "A/Socks.zip", "A/Socks.png", "A/Socks [BOOTH-02].jpg", "A/Hat.zip", "A/Hat.png",
		"动画/Kit/Kit_v1.zip", "动画/Kit/Booth-111-01.jpg", "动画/Kit/Booth-999-01.jpg", "动画/Kit/mine.png")
	write := func(rel, text string) {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	block := formatBoothBlock("111", &boothInfo{Status: "ok", Name: "Wrong Socks", Shop: "店"}, "", false)
	// 应用新建的说明（开头的标题是改名前的）、自己写了内容又被追加了资料的说明
	write("A/Socks-下载说明.txt", "Old Socks\r\n\r\nBOOTH：\r\nhttps://booth.pm/ja/items/111\r\n\r\n"+block)
	write("动画/Kit/下载说明.txt", "解压密码：abc\r\n\r\n"+block)
	lib := newTestLibrary(t, root)
	lib.boothCache["111"] = &boothInfo{Status: "ok", Images: []string{server.URL + "/same.jpg"}}
	lib.boothCache["222"] = &boothInfo{Status: "ok", Images: []string{server.URL + "/other.jpg"}}

	socks := findItem(t, lib, "Socks")
	p := lib.purgeBoothData(socks, "111")
	if p.Images != 2 || !p.Note || fileExists(root, "A/Socks.png") || fileExists(root, "A/Socks [BOOTH-02].jpg") || fileExists(root, "A/Socks-下载说明.txt") {
		t.Fatalf("应删掉补的预览图、商品图和应用新建的说明：%+v", p)
	}
	if len(socks.Images) != 0 || socks.Cover != "" || len(socks.Notes) != 0 {
		t.Fatalf("内存里的素材也应去掉：%v %q %v", socks.Images, socks.Cover, socks.Notes)
	}

	hat := findItem(t, lib, "Hat")
	if p := lib.purgeBoothData(hat, "222"); p.Images != 0 || !fileExists(root, "A/Hat.png") {
		t.Fatalf("和旧商品图不一样的预览图是自己放的，不删：%+v", p)
	}

	kit := findItem(t, lib, "Kit")
	p = lib.purgeBoothData(kit, "111")
	if p.Images != 1 || fileExists(root, "动画/Kit/Booth-111-01.jpg") || !fileExists(root, "动画/Kit/Booth-999-01.jpg") || !fileExists(root, "动画/Kit/mine.png") {
		t.Fatalf("只删旧商品号的商品图：%+v", p)
	}
	data, _ := os.ReadFile(filepath.Join(root, "动画", "Kit", "下载说明.txt"))
	if text := string(data); !p.Note || !strings.Contains(text, "解压密码：abc") || strings.Contains(text, "Wrong Socks") || strings.Contains(text, blockStartPrefix) {
		t.Fatalf("自己写的保留，应用追加的资料删掉：%q", text)
	}
}
