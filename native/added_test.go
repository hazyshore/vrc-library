package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func setMTime(t *testing.T, root, name string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(filepath.Join(root, name), at, at); err != nil {
		t.Fatal(err)
	}
}

func titles(index *Index) []string {
	var out []string
	for _, item := range index.Items {
		out = append(out, item.Title)
	}
	return out
}

func TestAddedIgnoresOwnWritesAndKeepsAcrossMoves(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装 Outfit/Old.zip", "衣装 Outfit/Old.png", "衣装 Outfit/Newer.zip", "衣装 Outfit/Newer.png")
	base := time.Now().Add(-48 * time.Hour)
	setMTime(t, root, "衣装 Outfit/Old.zip", base)
	setMTime(t, root, "衣装 Outfit/Old.png", base)
	setMTime(t, root, "衣装 Outfit/Newer.zip", base.Add(time.Hour))
	setMTime(t, root, "衣装 Outfit/Newer.png", base.Add(time.Hour))

	// 旧版索引（没有入库时间）升级：按压缩包修改时间
	first := scanLibrary([]string{root}, &Index{}, nil)
	if got := titles(first); got[0] != "Newer" || got[1] != "Old" {
		t.Fatalf("升级时应按压缩包时间排序：%v", got)
	}

	// 应用给 Old 补了商品图、写了说明：仍排在后面
	touch(t, root, "衣装 Outfit/Old [BOOTH-02].jpg", "衣装 Outfit/Old-下载说明.txt")
	second := scanLibrary([]string{root}, first, nil)
	if got := titles(second); got[0] != "Newer" {
		t.Fatalf("补图、写说明不应改变入库顺序：%v", got)
	}

	// 新导入的排最前，即使文件修改时间很早（复制时保留了原时间）
	touch(t, root, "衣装 Outfit/Fresh.zip")
	setMTime(t, root, "衣装 Outfit/Fresh.zip", base.Add(-240*time.Hour))
	third := scanLibrary([]string{root}, second, nil)
	if got := titles(third); got[0] != "Fresh" {
		t.Fatalf("新导入的应排最前：%v", got)
	}

	// 移动到别的分类后保留原来的入库时间
	os.MkdirAll(filepath.Join(root, "饰品 Accessories"), 0o755)
	os.Rename(filepath.Join(root, "衣装 Outfit", "Fresh.zip"), filepath.Join(root, "饰品 Accessories", "Fresh.zip"))
	fourth := scanLibrary([]string{root}, third, nil)
	var before, after int64
	for _, item := range third.Items {
		if item.Title == "Fresh" {
			before = item.Added
		}
	}
	for _, item := range fourth.Items {
		if item.Title == "Fresh" {
			after = item.Added
		}
	}
	if before == 0 || before != after {
		t.Fatalf("移动后入库时间应不变：%d → %d", before, after)
	}
}

func TestOwnWriteInProgressIsNotExternalChange(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "FullSet/Loose.zip", "FullSet/Loose.png")
	lib := newTestLibrary(t, root)
	beginOwnWrite()
	os.Chtimes(filepath.Join(root, "FullSet"), time.Now(), time.Now().Add(2*time.Second))
	changed := lib.changedOnDisk()
	endOwnWrite()
	if changed {
		t.Fatal("应用写文件过程中不应判为外部改动")
	}
}
