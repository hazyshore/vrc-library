package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func touch(t *testing.T, root, rel string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(rel), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 和 ALCOM 一样不打包 Logs / obj / Temp、Library 里的东西（LastSceneManagerSetup.txt 除外）、.git
func TestBackupFiles(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"Assets/a.prefab", "Assets/Sub/library/keep.txt", "Packages/manifest.json", "ProjectSettings/ProjectVersion.txt",
		"Library/LastSceneManagerSetup.txt", "Library/ScriptAssemblies/x.dll", "Library-Android/LastSceneManagerSetup.txt", "Library-Android/big.bin",
		"Logs/a.log", "obj/x", "Temp/UnityLockFile", ".git/HEAD", "Assets/.git/config"} {
		touch(t, root, rel)
	}
	if err := os.MkdirAll(filepath.Join(root, "Assets", "Empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := backupFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	want := []string{"Assets/", "Assets/Empty/", "Assets/Sub/", "Assets/Sub/library/", "Assets/Sub/library/keep.txt", "Assets/a.prefab",
		"Library-Android/", "Library-Android/LastSceneManagerSetup.txt", "Library/", "Library/LastSceneManagerSetup.txt",
		"Packages/", "Packages/manifest.json", "ProjectSettings/", "ProjectSettings/ProjectVersion.txt"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("得到：\n%s\n期望：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// 打出来的 zip 能读，内容对
	dest := filepath.Join(t.TempDir(), "p-2026-10-27T20-15-03.zip")
	if err := runBackup(context.Background(), &backupJob{}, root, dest); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != len(want) {
		t.Fatalf("zip 里 %d 项，期望 %d", len(zr.File), len(want))
	}
}

// 取消时删掉写了一半的 zip
func TestBackupCancel(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Assets/a.txt")
	dest := filepath.Join(t.TempDir(), "p.zip")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := runBackup(ctx, &backupJob{}, root, dest); err == nil {
		t.Fatal("取消后应报错")
	}
	if _, err := os.Stat(dest); err == nil {
		t.Fatal("取消后不应留下 zip")
	}
}

// 只认「工程名-时间.zip」：名字是别的工程前缀的不算
func TestListBackups(t *testing.T) {
	dir := t.TempDir()
	fakeSettings(t, `{"userProjects": [], "projectBackupPath": `+jsonQuote(dir)+`}`)
	for _, n := range []string{"lulu-2026-10-01T10-00-00.zip", "lulu-2026-10-02T10-00-00.zip", "lulu-old-2026-10-01T10-00-00.zip", "lulu.zip", "other-2026-10-01T10-00-00.zip"} {
		touch(t, dir, n)
	}
	got := listBackups(`D:\Unity\lulu`)
	if len(got) != 2 || got[0].Name != "lulu-2026-10-02T10-00-00.zip" {
		t.Fatalf("得到 %+v", got)
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
