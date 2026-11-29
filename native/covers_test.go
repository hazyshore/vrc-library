package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCoverNames(t *testing.T) {
	one := &Item{Kind: "folder", Files: []FileEntry{{Name: "TouchSpots_v1.rar"}}}
	if got := coverNames(one, "123", 5); len(got) != 1 || got[0] != "TouchSpots_v1" {
		t.Fatalf("单包：%v", got)
	}
	multi := &Item{Kind: "folder", Files: []FileEntry{{Name: "a.zip"}, {Name: "b.zip"}}}
	if got := coverNames(multi, "123", 5); len(got) != 3 || got[2] != "Booth-123-03" {
		t.Fatalf("多包：%v", got)
	}
	pair := &Item{Kind: "pair", Files: []FileEntry{{Name: "X.part1.rar"}, {Name: "X.part2.rar"}}}
	if got := coverNames(pair, "123", 5); len(got) != 1 || got[0] != "X" {
		t.Fatalf("同名配对只存一张同名图：%v", got)
	}
}

func TestDownloadCoversSavesAndScannerPairs(t *testing.T) {
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	png := []byte("\x89PNG\r\n\x1a\nfake")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://booth.pm/" {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	}))
	defer server.Close()
	root := t.TempDir()
	touch(t, root, "动画/TouchSpots/TouchSpots_v1.rar", "动画/TouchSpots/下载说明.txt")
	index := scanLibrary([]string{root}, nil, nil)
	item := index.Items[0]
	if item.Cover != "" || item.Kind != "folder" {
		t.Fatalf("前提：没有封面的素材文件夹，得到 %+v", item)
	}
	saved, err := downloadCovers(filepath.Join(root, "动画/TouchSpots"), item, "4321987", []string{server.URL + "/a.png", server.URL + "/b.png"})
	if err != nil || len(saved) != 1 || saved[0] != "TouchSpots_v1.png" {
		t.Fatalf("saved=%v err=%v", saved, err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "动画/TouchSpots/TouchSpots_v1.png"))
	if string(data) != string(png) {
		t.Fatal("图片内容不对")
	}
	// 再补一次：直接用已有的图，不重新下载、不覆盖
	requests := 0
	counting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; w.WriteHeader(500) }))
	defer counting.Close()
	if again, _ := downloadCovers(filepath.Join(root, "动画/TouchSpots"), item, "4321987", []string{counting.URL + "/a.png"}); len(again) != 1 || again[0] != "TouchSpots_v1.png" || requests != 0 {
		t.Fatalf("已有同名图时应直接使用：%v，请求 %d 次", again, requests)
	}
	rescanned := scanLibrary([]string{root}, nil, nil)
	if c := rescanned.Items[0].Cover; c != "TouchSpots_v1.png" {
		t.Fatalf("重新扫描应把补的图作为封面：%q", c)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(root, "动画/TouchSpots/.vrclib-cover-*")); len(leftovers) != 0 {
		t.Fatal("不应留下临时文件")
	}
}
