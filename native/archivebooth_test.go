package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveBooth(t *testing.T) {
	for _, c := range []struct {
		texts map[string][]byte
		want  string
	}{
		{map[string][]byte{"readme.txt": []byte("販売ページ https://booth.pm/ja/items/1234567")}, "1234567"},
		{map[string][]byte{"readme.txt": []byte("https://shop.booth.pm/items/1234567 と https://booth.pm/ja/items/7654321")}, ""},
		// .url 快捷方式优先：说明里另外写了对应模型的链接也不影响
		{map[string][]byte{"商品ページ.url": []byte("[InternetShortcut]\r\nURL=https://booth.pm/ja/items/1111111\r\n"),
			"readme.txt": []byte("対応：https://booth.pm/ja/items/2222222 https://booth.pm/ja/items/3333333")}, "1111111"},
		{map[string][]byte{"readme.txt": []byte("no links")}, ""},
	} {
		if got := archiveBooth(c.texts); got != c.want {
			t.Errorf("archiveBooth(%v) = %q, want %q", c.texts, got, c.want)
		}
	}
}

func TestNoteEntry(t *testing.T) {
	for name, want := range map[string]bool{"readme.txt": true, "A/利用規約.TXT": true, "A/B/C/readme.txt": false, "x.url": true, "a.png": false} {
		if noteEntry(name, 100) != want {
			t.Errorf("noteEntry(%q) != %v", name, want)
		}
	}
	if noteEntry("readme.txt", maxNoteEntry+1) {
		t.Error("太大的不读")
	}
}

func TestListArchiveBooth(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.zip")
	handle, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(handle)
	for name, body := range map[string]string{"pkg/readme.txt": "BOOTH: https://booth.pm/ja/items/9876543", "pkg/x.unitypackage": "x"} {
		w, _ := writer.Create(name)
		w.Write([]byte(body))
	}
	writer.Close()
	handle.Close()
	_, booth, err := listArchive(file)
	if err != nil || booth != "9876543" {
		t.Fatalf("booth = %q, err = %v", booth, err)
	}
}

func TestApplyArchiveBooth(t *testing.T) {
	root := t.TempDir()
	lib := &library{roots: []string{root}, singleRoot: 0, singleDir: "Single", listings: map[string]*listing{}}
	mk := func(id, dir, title, file, booth string) *Item {
		item := &Item{ID: id, Dir: dir, Base: dir, Title: title, Kind: "pair", Files: []FileEntry{{Name: file}}}
		lib.listings[filepath.Join(displayPath(root, dir), file)] = &listing{Booth: booth}
		return item
	}
	body := &Item{ID: "body", Dir: "Single/Kikyo", Base: "Single/Kikyo", Title: "Kikyo", Booth: "1000000"}
	items := []*Item{
		body,
		mk("a", "衣装", "Dress A", "a.zip", "2000000"),
		mk("b", "衣装", "Dress B", "b.zip", "1000000"), // 模型本体的号
		mk("c", "衣装", "Coat C", "c.zip", "3000000"),
		mk("d", "衣装", "Coat D", "d.zip", "3000000"),
		mk("e", "衣装", "Coat E", "e.zip", "3000000"), // 3 个不同标题共用 → 不认
		mk("f", "衣装", "Hat", "f.zip", "4000000"),
		mk("g", "衣装", "Hat (1)", "g.zip", "4000000"), // 同一个商品下了两次 → 认
	}
	lib.applyArchiveBooth(items)
	want := map[string]string{"a": "2000000", "b": "", "c": "", "d": "", "e": "", "f": "4000000", "g": "4000000"}
	for _, item := range items[1:] {
		if item.Booth != want[item.ID] {
			t.Errorf("%s: Booth = %q, want %q", item.ID, item.Booth, want[item.ID])
		}
	}
}

func TestNeedsBooth(t *testing.T) {
	if !needsBooth(&Item{Kind: "pair"}) || needsBooth(&Item{Kind: "image"}) || needsBooth(&Item{Kind: "pair", Booth: "1"}) {
		t.Error("needsBooth")
	}
}
