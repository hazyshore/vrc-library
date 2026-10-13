package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOwnWritesAreNotExternalChanges(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "FullSet/Loose.zip", "FullSet/Loose.png")
	lib := newTestLibrary(t, root)
	time.Sleep(20 * time.Millisecond)
	os.WriteFile(filepath.Join(root, "FullSet", "Loose-下载说明.txt"), []byte("x"), 0o644)
	os.Chtimes(filepath.Join(root, "FullSet"), time.Now(), time.Now().Add(2*time.Second))
	lib.touchWatch(0, "FullSet")
	if lib.changedOnDisk() {
		t.Fatal("应用自己写的说明不应触发重新扫描")
	}
}
