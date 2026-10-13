package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHealthCheck(t *testing.T) {
	root := t.TempDir()
	write := func(name string, data []byte) {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, data, 0o644)
	}
	empty := []byte("PK\x05\x06" + string(make([]byte, 18))) // 合法的空 zip
	write("衣装/Good.zip", empty)
	write("衣装/Good.png", []byte("x"))
	write("衣装/Broken.zip", []byte("PK\x03\x04 这不是完整的 zip"))
	write("衣装/Broken.png", []byte("x"))
	write("衣装/Zero.zip", nil)
	write("衣装/Zero.png", []byte("x"))
	write("衣装/Vol/Big.part1.rar", []byte("x"))
	write("衣装/Vol/Big.part3.rar", []byte("x"))
	write("衣装/Vol/Big.png", []byte("x"))
	write("衣装/Half.zip.crdownload", []byte("xx"))
	lib := newTestLibrary(t, root)
	lib.analyzeOnce()

	kinds := map[string][]string{}
	for _, item := range lib.index.Items {
		for _, h := range lib.health[item.ID] {
			kinds[item.Title] = append(kinds[item.Title], h.Kind)
		}
	}
	if len(kinds["Good"]) != 0 {
		t.Fatalf("正常的包不应有问题：%v", kinds)
	}
	if !containsString(kinds["Broken"], "broken") || !containsString(kinds["Zero"], "empty") {
		t.Fatalf("损坏与空文件应被标出：%v", kinds)
	}
	found := false
	for title, k := range kinds {
		if containsString(k, "volumes") && title != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("分卷缺第 2 卷应被标出：%v", kinds)
	}
	if len(lib.index.TempFiles) != 1 || lib.index.TempFiles[0].Path != "0/衣装/Half.zip.crdownload" {
		t.Fatalf("应列出未下载完的临时文件：%v", lib.index.TempFiles)
	}
}
