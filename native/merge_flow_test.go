package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMergeComplement(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"衣服/6320235 Angelic Melody Airi Manuka.zip", "衣服/6320235 Angelic Melody Airi Manuka.jpg",
		"其他/Angelic Melody 2/6320235_Mizuki_Sio.zip", "其他/Angelic Melody 2/cover.jpg",
		"其他/Angelic Melody 2/6320235 Angelic Melody Airi Manuka.jpg",
		"其他/Angelic Melody 2/6320235_Airi.zip",
		"其他/Angelic Melody 2/下载说明.txt",
	)
	if err := os.WriteFile(filepath.Join(root, "其他", "Angelic Melody 2", "下载说明.txt"), []byte("https://booth.pm/ja/items/6320235"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 新的那份里的同名图片大小不同 → 冲突
	if err := os.WriteFile(filepath.Join(root, "其他", "Angelic Melody 2", "6320235 Angelic Melody Airi Manuka.jpg"), []byte("different"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	for _, rel := range []string{"衣服/6320235 Angelic Melody Airi Manuka.zip", "衣服/6320235 Angelic Melody Airi Manuka.jpg"} {
		os.Chtimes(filepath.Join(root, filepath.FromSlash(rel)), old, old)
	}
	lib := newTestLibrary(t, root)
	lib.rematch()
	a, b := findItem(t, lib, "6320235 Angelic Melody Airi Manuka"), findItem(t, lib, "Angelic Melody 2")
	if d := lib.dups[a.ID]; d == nil || d.Kind != "merge" || lib.dups[b.ID] == nil {
		t.Fatalf("应标为可补全：%+v", lib.dups[a.ID])
	}

	plan, err := lib.buildMergePlan(b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Target != "衣服/6320235 Angelic Melody Airi Manuka" || plan.TargetExists {
		t.Fatalf("目标不对：%s %v", plan.Target, plan.TargetExists)
	}
	if len(plan.Conflicts) != 1 || plan.Conflicts[0].Same {
		t.Fatalf("应有一个不同大小的同名冲突：%+v", plan.Conflicts)
	}
	w := httptest.NewRecorder()
	lib.handleMerge(w, httptest.NewRequest("GET", "/api/merge?id="+b.ID, nil))
	var display mergePlan
	if err := json.Unmarshal(w.Body.Bytes(), &display); err != nil || w.Code != 200 {
		t.Fatalf("合并预览：%v %s", err, w.Body.String())
	}
	files := 0
	for _, member := range display.Members {
		for _, file := range member.Files {
			files++
			if file.Kind != "archive" {
				t.Fatalf("素材对照列表中出现附属文件：%+v", file)
			}
		}
	}
	if files != 3 || len(display.Conflicts) != 1 {
		t.Fatalf("应保留三个素材包及同名处理选项：%+v", display)
	}
	// 6320235_Airi.zip 只有 Airi，旧包里有 → 多余
	if len(plan.Redundant) != 1 || plan.Redundant[0].Name != "6320235_Airi.zip" {
		t.Fatalf("多余压缩包不对：%+v", plan.Redundant)
	}
	waitIdle(lib)
	result, err := lib.applyMerge(b.ID, map[string]string{plan.Conflicts[0].Key: "rename"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := "衣服/6320235 Angelic Melody Airi Manuka/"
	for _, rel := range []string{"6320235 Angelic Melody Airi Manuka.zip", "6320235 Angelic Melody Airi Manuka.jpg", "6320235_Mizuki_Sio.zip", "cover.jpg", "6320235_Airi.zip", "下载说明.txt", plan.Conflicts[0].Renamed} {
		if !fileExists(root, target+rel) {
			t.Fatalf("合并后缺少 %s", rel)
		}
	}
	if fileExists(root, "其他/Angelic Melody 2") {
		t.Fatal("移空的旧素材文件夹应删除")
	}
	waitIdle(lib)
	if err := lib.undoMoveWith(result["batch"].(string), false); err != nil {
		t.Fatal(err)
	}
	if !fileExists(root, "衣服/6320235 Angelic Melody Airi Manuka.zip") || !fileExists(root, "其他/Angelic Melody 2/6320235_Mizuki_Sio.zip") ||
		!fileExists(root, "其他/Angelic Melody 2/6320235 Angelic Melody Airi Manuka.jpg") || fileExists(root, "衣服/6320235 Angelic Melody Airi Manuka") {
		t.Fatal("撤销后应完全复原，新建的文件夹删掉")
	}
}

func TestDatedName(t *testing.T) {
	added := time.Date(2026, 10, 27, 12, 0, 0, 0, time.Local).Unix()
	none := func(string) bool { return false }
	for in, want := range map[string]string{
		"Angelic Melody.zip":               "Angelic Melody (2026-10-27).zip",
		"X.part1.rar":                      "X (2026-10-27).part1.rar",
		"X.tar.gz":                         "X (2026-10-27).tar.gz",
		"Angelic Melody v1.2.unitypackage": "Angelic Melody v1.2 (2026-10-27).unitypackage",
	} {
		if got := datedName(in, added, none); got != want {
			t.Errorf("%s → %s，期望 %s", in, got, want)
		}
	}
}
