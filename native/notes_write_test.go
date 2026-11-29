package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

var sampleInfo = &boothInfo{Status: "ok", Name: "Noir Temptation 【9アバター対応】", Shop: "029 Shop", ShopURL: "https://zrpt.booth.pm/",
	Category: "3D衣装", Price: "¥ 1,000~", Published: "2025-05-10T20:20:03.000+09:00", Adult: true,
	Tags: []string{"しなの", "愛莉", "VRChat"}, Options: []boothOption{{"【Airi】 Noir Temptation", 1000}, {"【Fullpack】 Noir｜Set", 2000}, {"Free", 0}}}

func TestBoothBlockRoundTrip(t *testing.T) {
	block := formatBoothBlock("6904663", sampleInfo, "主说明\n\n【対応アバター】\n愛莉", true)
	if !strings.Contains(block, "\r\n") || strings.Contains(strings.ReplaceAll(block, "\r\n", ""), "\n") {
		t.Fatal("区块应统一使用 CRLF")
	}
	text := "原有说明\n" + strings.ReplaceAll(block, "\r\n", "\n") + "之后的内容\n"
	info, intro, rest := parseBoothBlock(text)
	if info == nil || info.Name != sampleInfo.Name || info.Shop != "029 Shop" || info.ShopURL != "https://zrpt.booth.pm/" || info.Price != "¥ 1,000~" ||
		info.Published != "2025-05-10" || !info.Adult || info.Category != "3D衣装" || !reflect.DeepEqual(info.Tags, sampleInfo.Tags) {
		t.Fatalf("info = %+v", info)
	}
	wantOptions := []boothOption{{"【Airi】 Noir Temptation", 1000}, {"【Fullpack】 Noir|Set", 2000}, {"Free", 0}}
	if !reflect.DeepEqual(info.Options, wantOptions) || len(info.Variations) != 3 {
		t.Fatalf("options = %+v", info.Options)
	}
	if intro != "主说明\n\n【対応アバター】\n愛莉" {
		t.Fatalf("intro = %q", intro)
	}
	if strings.Contains(rest, "BOOTH 资料") || !strings.Contains(rest, "原有说明") || !strings.Contains(rest, "之后的内容") {
		t.Fatalf("rest = %q", rest)
	}
	gone, _, _ := parseBoothBlock(strings.ReplaceAll(formatBoothBlock("1", &boothInfo{Status: "gone"}, "", true), "\r\n", "\n"))
	if gone == nil || gone.Status != "gone" {
		t.Fatalf("gone = %+v", gone)
	}
}

func TestWriteBoothNoteAppendsWithoutDuplicatingIntro(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "下载说明.txt")
	os.WriteFile(note, []byte(sampleNote), 0o644)
	item := &Item{Kind: "folder", Title: "FlowerHairpin", Notes: []string{"下载说明.txt"}}
	name, created, err := writeBoothNote(dir, item, "7819894", sampleInfo, "BOOTH 抓到的介绍")
	if err != nil || created || name != "下载说明.txt" {
		t.Fatalf("name=%s created=%v err=%v", name, created, err)
	}
	data, _ := os.ReadFile(note)
	text := string(data)
	if !strings.HasPrefix(text, strings.TrimRight(sampleNote, "\r\n")) {
		t.Fatal("原有内容必须原样保留")
	}
	if strings.Contains(text, "BOOTH 抓到的介绍") {
		t.Fatal("说明里已有插件写的介绍时不应重复写介绍")
	}
	// 再写一次不重复
	writeBoothNote(dir, item, "7819894", sampleInfo, "x")
	again, _ := os.ReadFile(note)
	if strings.Count(string(again), blockStartPrefix) != 1 {
		t.Fatal("区块不应重复")
	}
	// 读回：插件介绍与区块分开
	extras := collectExtras(dir, []string{"下载说明.txt"}, "7819894")
	if len(extras.Intros) != 2 || strings.Contains(extras.Intros[1].Text, "BOOTH 资料") || strings.Contains(extras.Intros[0].Text, "029 Shop") {
		t.Fatalf("intros = %+v", extras.Intros)
	}
}

func TestWriteBoothNoteCreatesPairNoteThatScannerPairs(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "FullSet/Noir Temptation.zip", "FullSet/Noir Temptation.jpg", "FullSet/Other.zip", "FullSet/Other.jpg")
	index := scanLibrary([]string{root}, nil, nil)
	var item *Item
	for _, it := range index.Items {
		if it.Title == "Noir Temptation" {
			item = it
		}
	}
	name, created, err := writeBoothNote(filepath.Join(root, "FullSet"), item, "6904663", sampleInfo, "介绍正文")
	if err != nil || !created || name != "Noir Temptation-下载说明.txt" {
		t.Fatalf("name=%s created=%v err=%v", name, created, err)
	}
	data, _ := os.ReadFile(filepath.Join(root, "FullSet", name))
	if !strings.Contains(string(data), "商品介绍（https://booth.pm/en/items/6904663）：\r\n介绍正文") || !strings.Contains(string(data), "BOOTH：\r\nhttps://booth.pm/ja/items/6904663") {
		t.Fatalf("新说明内容 = %q", data)
	}
	rescanned := scanLibrary([]string{root}, nil, nil)
	for _, it := range rescanned.Items {
		if it.Title == "Noir Temptation" && (len(it.Notes) != 1 || it.Booth != "6904663") {
			t.Fatalf("重新扫描应配对新说明并读到商品号：%+v", it)
		}
	}
	matches, _ := filepath.Glob(filepath.Join(root, "FullSet", ".vrclib-note-*"))
	if len(matches) != 0 {
		t.Fatal("不应留下临时文件")
	}
}

func TestWriteBoothNoteSkipsShiftJISNotes(t *testing.T) {
	dir := t.TempDir()
	sjis, _ := japanese.ShiftJIS.NewEncoder().String("パスワード：abc\r\n")
	os.WriteFile(filepath.Join(dir, "readme.txt"), []byte(sjis), 0o644)
	item := &Item{Kind: "folder", Title: "X", Notes: []string{"readme.txt"}}
	if _, _, err := writeBoothNote(dir, item, "1", sampleInfo, ""); err != errNoteSkipped {
		t.Fatalf("err = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "readme.txt"))
	if string(data) != sjis {
		t.Fatal("Shift_JIS 说明不应被改动")
	}
}
