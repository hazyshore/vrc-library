package main

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManualFolderKeepsDownloadableVariants(t *testing.T) {
	root := t.TempDir()
	const folder = "饰品/Liquid (All Package)"
	const key = "0/" + folder
	touch(t, root, folder+"/下载说明.txt", folder+"/Shinano/face.zip.001", folder+"/ALL/Liquid.unitypackage")
	for i := 0; i < 65; i++ {
		touch(t, root, fmt.Sprintf("%s/版本 %d/包.zip", folder, i))
	}
	lib := newTestLibrary(t, root)
	for _, merge := range []bool{false, true} {
		idx := scanLibrary([]string{root}, nil, nil, scanOptions{FolderModes: map[string]string{key: "item"}, MergeFolders: merge})
		if len(idx.Items) != 1 || idx.Items[0].Kind != "folder" || len(idx.Items[0].Files) != 67 || idx.Watch[key+"/ALL"] == 0 {
			t.Fatalf("手动合并后未完整索引: %+v", idx.Items)
		}
		lib.install(idx)
		for _, name := range []string{"版本 3/包.zip", "ALL/Liquid.unitypackage", "Shinano/face.zip.001", "版本 64/包.zip", "../other.zip"} {
			w := httptest.NewRecorder()
			lib.handleRaw(w, httptest.NewRequest("GET", "/raw?id="+idx.Items[0].ID+"&dl=1&n="+url.QueryEscape(name), nil))
			if name == "../other.zip" {
				if w.Code != 404 {
					t.Fatalf("越界下载 %d", w.Code)
				}
			} else if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
				t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
			}
		}
	}
}

func TestManualFolderMergeAndRestoreNotes(t *testing.T) {
	root := t.TempDir()
	const folder = "饰品/Liquid"
	const key = "0/" + folder
	base := filepath.Join(root, folder)
	data := map[string]string{
		folderNote:               "\ufeff手写备注\r\nBOOTH：\r\nhttps://booth.pm/ja/items/7819894\r\n",
		"ALL/ALL-下载说明.txt":       sampleNote,
		"ichigo/ichigo-下载说明.txt": sampleNote,
		"Rurune/下载说明.txt":        "作者补充\n正文密码（也可能是压缩包密码）：\nRurune\n\n商品介绍（https://booth.pm/en/items/7819894）：\nRurune 介绍\n",
		"Shinano/下载说明.txt":       "Shinano 备注\n",
		"ALL/README.txt":         "普通文档",
	}
	for name, text := range data {
		touch(t, root, folder+"/"+name)
		if err := os.WriteFile(filepath.Join(base, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	touch(t, root, folder+"/ALL/a.zip", folder+"/Rurune/b.zip", folder+"/ichigo/c.zip", folder+"/Shinano/d.zip")
	lib := newTestLibrary(t, root)
	lib.settings.FolderModes = map[string]string{key: "item"}
	reload := func() *Item {
		idx := scanLibrary([]string{root}, nil, nil, lib.scanOptions())
		if len(idx.Items) != 1 || len(idx.Items[0].Files) != 4 {
			t.Fatal(idx.Items)
		}
		lib.install(idx)
		return idx.Items[0]
	}
	if n := len(folderNoteNames(reload())); n != 5 {
		t.Fatal(n)
	}
	if _, err := lib.changeFolderNotes(key, "merge"); err != nil {
		t.Fatal(err)
	}
	item := reload()
	if len(item.Notes) != 1 || item.Notes[0] != folderNote || len(item.Documents) != 1 || item.Documents[0] != "ALL/README.txt" || item.Booth != "7819894" {
		t.Fatalf("%+v", item)
	}
	merged := readNoteText(filepath.Join(base, folderNote))
	if !strings.Contains(merged, "手写备注") || !strings.Contains(merged, "Shinano 备注") || strings.Count(merged, "Flowerpin") != 1 || !exists(filepath.Join(base, folderNoteBackup)) {
		t.Fatal(merged)
	}
	extras := collectExtras(base, item.Notes, item.Booth)
	if strings.Join(extras.Passwords, ",") != "Flowerpin,flower2,Rurune" || len(extras.Intros) != 3 || strings.Contains(extras.Intros[1].Text, "作者补充") || extras.Intros[2].Text != "Rurune 介绍" {
		t.Fatalf("%+v", extras)
	}
	if _, err := lib.changeFolderNotes(key, "restore"); err != nil {
		t.Fatal(err)
	}
	if len(folderNoteNames(reload())) != 5 || exists(filepath.Join(base, folderNoteBackup)) {
		t.Fatal("还原后重新合并了说明")
	}
	for name, text := range data {
		b, err := os.ReadFile(filepath.Join(base, name))
		if err != nil || !bytes.Equal(b, []byte(text)) {
			t.Fatalf("原件 %s 未还原 %v", name, err)
		}
	}
}

func TestFolderNoteMergeProtectsEdits(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	const a = "A-下载说明.txt"
	const b = "B-下载说明.txt"
	names := []string{a, b}
	write(a, "https://booth.pm/ja/items/111111")
	write(b, "https://booth.pm/ja/items/222222")
	if mergeFolderNotes(dir, names) == nil || exists(filepath.Join(dir, folderNoteBackup)) {
		t.Fatal("冲突来源被合并")
	}
	write(b, "\xff\xff")
	if mergeFolderNotes(dir, names) == nil {
		t.Fatal("不支持的编码被覆盖")
	}
	write(b, "B")
	write(folderNoteBackup, "已有文件")
	if mergeFolderNotes(dir, names) == nil || readNoteText(filepath.Join(dir, folderNoteBackup)) != "已有文件" {
		t.Fatal("覆盖了非本应用备份")
	}
	if err := os.Remove(filepath.Join(dir, folderNoteBackup)); err != nil {
		t.Fatal(err)
	}
	if err := mergeFolderNotes(dir, names); err != nil {
		t.Fatal(err)
	}
	write(folderNote, "新增的手写备注")
	if restoreFolderNotes(dir) == nil || exists(filepath.Join(dir, a)) || readNoteText(filepath.Join(dir, folderNote)) != "新增的手写备注" {
		t.Fatal("还原覆盖手写备注")
	}
	if err := os.Remove(filepath.Join(dir, folderNote)); err != nil {
		t.Fatal(err)
	}
	write(b, "后来添加的")
	if restoreFolderNotes(dir) == nil || exists(filepath.Join(dir, a)) {
		t.Fatal("有冲突时不得部分还原")
	}
	if err := os.Remove(filepath.Join(dir, b)); err != nil {
		t.Fatal(err)
	}
	if err := restoreFolderNotes(dir); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(dir, folderNote)) || !exists(filepath.Join(dir, a)) || !exists(filepath.Join(dir, b)) {
		t.Fatal("原本没有根说明")
	}
	for _, n := range []string{"../下载说明.txt", "a/../下载说明.txt", "@隐藏/下载说明.txt", "a\\下载说明.txt", "readme.txt"} {
		if _, err := folderNotePath(dir, n); err == nil {
			t.Fatal(n)
		}
	}
}

func TestFolderNotesGeneratedBlocksAndMove(t *testing.T) {
	root := t.TempDir()
	const key = "0/饰品/Liquid"
	base := filepath.Join(root, "饰品", "Liquid")
	for _, variant := range []string{"A", "B"} {
		touch(t, root, "饰品/Liquid/"+variant+"/"+variant+".zip")
		item := &Item{Kind: "pair", Title: variant}
		if _, _, err := writeBoothNote(filepath.Join(base, variant), item, "123456", sampleInfo, "共用商品介绍"); err != nil {
			t.Fatal(err)
		}
	}
	lib := newTestLibrary(t, root)
	lib.settings.FolderModes = map[string]string{key: "item"}
	if _, err := lib.changeFolderNotes(key, "merge"); err != nil {
		t.Fatal(err)
	}
	text := readNoteText(filepath.Join(base, folderNote))
	if strings.Count(text, blockStartPrefix) != 1 || strings.Count(text, "BOOTH：") != 1 || strings.Count(text, "共用商品介绍") != 1 {
		t.Fatal(text)
	}
	if _, created, err := writeBoothNote(base, &Item{Kind: "folder", Notes: []string{folderNote}}, "123456", sampleInfo, "介绍"); err != nil || created {
		t.Fatal(created, err)
	}
	records := []moveItemRecord{{Entries: []moveEntry{{From: "饰品/Liquid", To: "其他/Liquid"}}}}
	lib.migrateListings(root, records, false)
	if lib.settings.FolderModes["0/其他/Liquid"] != "item" || lib.settings.FolderModes[key] != "" {
		t.Fatal(lib.settings.FolderModes)
	}
	lib.migrateListings(root, records, true)
	if lib.settings.FolderModes[key] != "item" {
		t.Fatal(lib.settings.FolderModes)
	}
	if _, err := lib.changeFolderNotes(key, "reset"); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(base, folderNote)) || !exists(filepath.Join(base, "B", "B-下载说明.txt")) {
		t.Fatal("未还原两份原始说明")
	}
}
