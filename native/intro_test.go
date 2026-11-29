package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleNote = "【7アバター対応】FlowerHairpin\r\n\r\n正文密码（也可能是压缩包密码）：\r\nFlowerpin\r\nflower2\r\n\r\nBOOTH：\r\nhttps://booth.pm/ja/items/7819894\r\n\r\n压缩包不会自动解压或执行。\r\n----------------------------------------\r\n商品介绍（https://booth.pm/en/items/7819894）：\r\n花のヘアピンです。\r\n\r\n【対応アバター】\r\n愛莉 / しなの\r\n詳しくは https://forum.ripper.store/topic/1 へ\r\n\r\n商品介绍（https://booth.pm/en/items/111）：\r\nセット商品\r\n"

func TestParseNote(t *testing.T) {
	text := strings.ReplaceAll(sampleNote, "\r\n", "\n")
	intros := parseNoteIntros(text)
	if len(intros) != 2 || intros[0].URL != "https://booth.pm/en/items/7819894" || !strings.Contains(intros[0].Text, "【対応アバター】\n愛莉 / しなの") {
		t.Fatalf("intros = %+v", intros)
	}
	if strings.Contains(intros[0].Text, "forum.ripper.store") || intros[1].Text != "セット商品" {
		t.Fatalf("论坛链接应省略、分段应正确：%+v", intros)
	}
	if got := parseNotePasswords(text); strings.Join(got, ",") != "Flowerpin,flower2" {
		t.Fatalf("passwords = %v", got)
	}
	if got := parseNotePasswords("x\n\n正文密码（也可能是压缩包密码）：\n未识别到\n\nBOOTH：\n"); len(got) != 0 {
		t.Fatalf("未识别到 不应算密码：%v", got)
	}
}

func TestParseBoothPage(t *testing.T) {
	page := []byte(`<div class="js-market-item-detail-description description"><p>主说明<br>第二行 &amp; 记号</p></div>
<section class="shop__text"><h2 class="x">対応アバター</h2><p>愛莉<br/>しなの</p></section>
<section class="shop__text"><p>无标题区块</p></section>`)
	got := parseBoothPageIntro(page)
	want := "主说明\n第二行 & 记号\n\n【対応アバター】\n愛莉\nしなの\n\n无标题区块"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestCollectExtrasReadsNotesAndSavedPages(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "下载说明.txt"), []byte("\xef\xbb\xbf"+sampleNote), 0o644)
	os.WriteFile(filepath.Join(dir, "page.htm"), []byte(`<meta property="og:url" content="https://booth.pm/ja/items/5555"><div class="js-market-item-detail-description"><p>保存的网页</p></div>`), 0o644)
	extras := collectExtras(dir, []string{"下载说明.txt", "page.htm"}, "7819894")
	if len(extras.Intros) != 3 || extras.Intros[2].Source != "page" || extras.Intros[2].URL != "https://booth.pm/ja/items/5555" || extras.Intros[0].File != "下载说明.txt" {
		t.Fatalf("extras = %+v", extras)
	}
}
