package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBoothWriteCauseDistinguishesPermissionAndReadOnly(t *testing.T) {
	denied := &os.LinkError{Op: "rename", Old: "/nas/tmp", New: "/nas/item.txt", Err: fs.ErrPermission}
	got := boothWriteCause(denied)
	if !strings.Contains(got, "替换文件时系统拒绝") || strings.Contains(got, "只读") || strings.Contains(got, "/nas") {
		t.Fatalf("文件权限错误：%q", got)
	}
	readOnly := &os.PathError{Op: "open", Path: "/nas/tmp", Err: syscall.EROFS}
	if got := boothWriteCause(readOnly); !strings.Contains(got, "文件系统为只读") || strings.Contains(got, "/nas") {
		t.Fatalf("文件系统只读：%q", got)
	}
}

func TestBoothNoteFailureLeavesOtherAssetsRunning(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "broken") // 该位置是文件，无法在下面写说明。
	for _, name := range []string{"same", "other"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	broken := &Item{ID: "broken", Base: "broken", Kind: "folder", Booth: "12345"}
	same := &Item{ID: "same", Base: "same", Kind: "folder", Booth: "12345"}
	other := &Item{ID: "other", Base: "other", Kind: "folder", Booth: "23456"}
	items := []*Item{broken, same, other}
	lib := &library{
		dataDir: t.TempDir(),
		roots:   []string{root},
		index:   &Index{Items: items},
		order:   items,
		boothCache: map[string]*boothInfo{
			"12345": {Status: "ok", IntroVer: boothIntroVer, ImagesVer: 1, NoteDone: true},
			"23456": {Status: "ok", IntroVer: boothIntroVer, ImagesVer: 1},
		},
	}
	if lib.writeNotesFor("12345") || lib.boothCache["12345"].NoteDone {
		t.Fatal("失败的说明应继续待处理")
	}
	if _, err := os.Stat(filepath.Join(root, "same", "下载说明.txt")); err != nil {
		t.Fatalf("同商品的另一个素材没有写入：%v", err)
	}
	if got := lib.nextNoteBackfill(); got != "23456" {
		t.Fatalf("写入失败后应选择另一个商品：%q", got)
	}
	if !lib.writeNotesFor("23456") || !lib.boothCache["23456"].NoteDone {
		t.Fatal("另一个商品应能写入")
	}
	if lib.nextCoverItem() != broken {
		t.Fatal("说明写入失败不应阻塞封面")
	}
	if got, counts := lib.boothWriteStatusLocked(); counts[boothWriteNote] != 1 || !strings.Contains(got, "broken/下载说明.txt") {
		t.Fatalf("失败详情：%q %+v", got, counts)
	}
	if err := os.Remove(filepath.Join(root, "broken")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	key := boothWriteKey(boothWriteNote, broken)
	issue := lib.boothWriteIssues[key]
	issue.retryAt = time.Now().Add(-time.Second)
	lib.boothWriteIssues[key] = issue
	if !lib.writeNotesFor("12345") || len(lib.boothWriteIssues) != 0 || !lib.boothCache["12345"].NoteDone {
		t.Fatal("成功重试后应清除待重试和错误状态")
	}
}
