package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRescanStableIsOneRound(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装 Outfit/Coat.zip", "衣装 Outfit/Coat.png")
	lib := newTestLibrary(t, root)
	lib.rescan()
	if lib.lastScan == nil || lib.lastScan.Rounds != 1 || lib.lastScan.Added != 0 {
		t.Fatalf("没有改动时应只扫一轮：%+v", lib.lastScan)
	}
}

func TestRescanKeepsGoingWhileImporting(t *testing.T) {
	old := settleFirst
	settleFirst = 300 * time.Millisecond
	defer func() { settleFirst = old }()
	root := t.TempDir()
	touch(t, root, "衣装 Outfit/Coat.zip", "衣装 Outfit/Coat.png")
	lib := newTestLibrary(t, root)

	// 模拟导入：先放进一个包，扫描开始后又陆续写入
	touch(t, root, "衣装 Outfit/Dress.zip", "衣装 Outfit/Dress.png")
	done := make(chan struct{})
	go func() { lib.rescan(); close(done) }()
	for i := 0; i < 200 && !lib.scanBusy(); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	// 等进入两轮之间的等待，再写入更多
	for i := 0; i < 400; i++ {
		lib.mu.RLock()
		settling := lib.settling
		lib.mu.RUnlock()
		if settling {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	touch(t, root, "衣装 Outfit/Skirt.zip", "衣装 Outfit/Skirt.png")
	os.Chtimes(filepath.Join(root, "衣装 Outfit"), time.Now(), time.Now().Add(3*time.Second))
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("扫描没有结束")
	}
	s := lib.lastScan
	if s == nil || s.Rounds < 2 || s.Added != 2 {
		t.Fatalf("应多扫几轮直到不再变化，并统计新增 2 个：%+v", s)
	}
	if len(lib.order) < 2 || !lib.fresh[lib.order[0].ID] || !lib.fresh[lib.order[1].ID] {
		t.Fatal("后台任务应先处理新增的素材")
	}
	if lib.scanBusy() {
		t.Fatal("扫描结束后应恢复后台任务")
	}
}

func TestRescanRequestDuringScanIsQueued(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装 Outfit/Coat.zip", "衣装 Outfit/Coat.png")
	lib := newTestLibrary(t, root)
	lib.mu.Lock()
	lib.scanning = true
	lib.mu.Unlock()
	lib.rescan() // 扫描中再请求：记下来，不另起一次
	lib.mu.Lock()
	queued := lib.rescanQueued
	lib.scanning = false
	lib.mu.Unlock()
	if !queued {
		t.Fatal("扫描中的请求应排队")
	}
}

func TestIncrementalScanReusesUnchangedFolders(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装 Outfit/Coat.zip", "衣装 Outfit/Coat.png", "饰品/Ring.zip", "饰品/Ring.png")
	old := time.Now().Add(-2 * time.Hour)
	for _, d := range []string{"", "衣装 Outfit", "饰品"} {
		os.Chtimes(filepath.Join(root, d), old, old)
	}
	cache := &dirCache{entries: map[string]*dirCacheEntry{}}
	first := scanLibrary([]string{root}, nil, nil, scanOptions{Cache: cache})
	cache.entries = cache.next
	if cache.Read != 3 || cache.Reused != 0 {
		t.Fatalf("第一次应全部读取：读 %d 复用 %d", cache.Read, cache.Reused)
	}
	// 只在「饰品」里新增：其余文件夹复用
	touch(t, root, "饰品/Necklace.zip")
	second := scanLibrary([]string{root}, first, nil, scanOptions{Cache: cache})
	cache.entries = cache.next
	if cache.Reused != 2 || cache.Read != 1 {
		t.Fatalf("应只重读变化的文件夹：读 %d 复用 %d", cache.Read, cache.Reused)
	}
	if len(second.Items) != 3 {
		t.Fatalf("新增的素材应被发现：%d 项", len(second.Items))
	}
	// 手动重新扫描：全部重读
	cache.full = true
	scanLibrary([]string{root}, second, nil, scanOptions{Cache: cache})
	if cache.Reused != 0 {
		t.Fatalf("完整扫描不应复用：%d", cache.Reused)
	}
}
