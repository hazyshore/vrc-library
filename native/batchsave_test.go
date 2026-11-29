package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 批量找 Booth 号的结果存在应用数据目录，重启后还在；已经不在或已有商品号的结果不再列出
func TestBatchFindPersists(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip", "A/x.png", "A/y.zip", "A/y.png")
	lib := newTestLibrary(t, root)
	x, y := findItem(t, lib, "x"), findItem(t, lib, "y")
	lib.batch.hits = []batchHit{{ID: x.ID, Title: "x", Cand: boothCandidate{ID: "111", Name: "X"}}, {ID: y.ID, Title: "y", Cand: boothCandidate{ID: "222"}}}
	lib.batch.done = map[string]bool{x.ID: true, y.ID: true, "other": true}
	lib.batch.queue, lib.batch.pos, lib.batch.misses = make([]string, 409), 120, 7
	lib.saveBatch()

	// 「重启」：新的 library 读回
	again := &library{dataDir: lib.dataDir, byID: lib.byID}
	again.batch.alive = again.batchAlive
	again.loadBatch()
	snap := again.batch.snapshot()
	if hits := snap["hits"].([]batchHit); len(hits) != 2 || snap["done"].(int) != 120 || snap["total"].(int) != 409 || snap["misses"].(int) != 7 {
		t.Fatalf("重启后应读回结果和进度：%v", snap)
	}
	if !strings.Contains(snap["message"].(string), "继续") {
		t.Fatalf("没找完时应提示点「继续」：%v", snap["message"])
	}
	if !again.batch.done["other"] {
		t.Fatal("找过的素材应记着，「继续」时跳过")
	}
	y.Booth = "999" // 之后有了商品号
	if hits := again.batch.snapshot()["hits"].([]batchHit); len(hits) != 1 || hits[0].ID != x.ID {
		t.Fatalf("已有商品号的不应再列出：%v", hits)
	}
}

// 找法改进后（旧存档没有 rules 或版本旧）：之前找过没找到的重新找，找到待确认的保留、不重复找
func TestBatchFindRulesUpgrade(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip", "A/x.png")
	lib := newTestLibrary(t, root)
	x := findItem(t, lib, "x")
	old := `{"hits":[{"id":"` + x.ID + `","title":"x","cand":{"id":"111"}}],"done":{"` + x.ID + `":true,"missed":true},"misses":40,"total":50,"pos":50}`
	if err := writeBytesAtomic(lib.dataPath("batchfind.json"), []byte(old)); err != nil {
		t.Fatal(err)
	}
	again := &library{dataDir: lib.dataDir, byID: lib.byID}
	again.batch.alive = again.batchAlive
	again.loadBatch()
	b := &again.batch
	if b.done["missed"] || !b.done[x.ID] || len(b.hits) != 1 || b.misses != 0 || !strings.Contains(b.message, "重新找") {
		t.Fatalf("旧找法的「没找到」应清掉、待确认的保留：done=%v hits=%d misses=%d %q", b.done, len(b.hits), b.misses, b.message)
	}
	// 新版存过之后就不再清：用新找法找过的照常记着
	b.done["searched-new"] = true
	again.saveBatch()
	third := &library{dataDir: lib.dataDir, byID: lib.byID}
	third.batch.alive = third.batchAlive
	third.loadBatch()
	if !third.batch.done["searched-new"] || !third.batch.done[x.ID] {
		t.Fatalf("同一版找法不应再清：%v", third.batch.done)
	}
}

// BOOTH 暂停访问时批量找不停下，等暂停结束自动接着找
func TestBatchFindWaitsWhilePaused(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip")
	lib := newTestLibrary(t, root)
	lib.boothPausedUntil = time.Now().Add(3 * time.Minute)
	lib.boothError = "BOOTH 暂时拒绝请求（429）"
	b := &lib.batch
	b.done = map[string]bool{}
	b.queue, b.running = []string{"x"}, true
	stop := make(chan struct{})
	go lib.runBatchFind(b, stop)
	time.Sleep(200 * time.Millisecond)
	snap := b.snapshot()
	if snap["running"] != true || !strings.Contains(snap["message"].(string), "自动接着找") {
		t.Fatalf("暂停时应等待并说明原因：%v", snap)
	}
	close(stop)
	time.Sleep(100 * time.Millisecond)
	if b.snapshot()["running"] == true {
		t.Fatal("停止后应结束")
	}
}

// 单张商品图失效（403 / 404）只跳过这一张，不暂停任何 BOOTH 访问
func TestBrokenGalleryImageDoesNotPause(t *testing.T) {
	imageGap = 0
	defer func() { imageGap = imageInterval }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/2.jpg") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("\xff\xd8x"))
	}))
	defer server.Close()
	root := t.TempDir()
	touch(t, root, "FullSet/Socks.zip", "FullSet/Socks.png")
	lib := newTestLibrary(t, root)
	item := lib.index.Items[0]
	item.Booth = "6569241"
	lib.boothCache["6569241"] = &boothInfo{Status: "ok", ImagesVer: 1, Images: []string{server.URL + "/1.jpg", server.URL + "/2.jpg", server.URL + "/3.jpg"}}
	if err := lib.fillGallery(item); err != nil {
		t.Fatalf("失效的一张不应算失败：%v", err)
	}
	if !lib.boothPausedUntil.IsZero() || !lib.imagePausedUntil.IsZero() {
		t.Fatal("单张图失效不应暂停")
	}
	if !fileExists(root, "FullSet/Socks [BOOTH-03].jpg") {
		t.Fatal("后面的图应照常下载")
	}
}

// 以前找过的素材「开始」时跳过并报出个数；「全部重找」把找过没找到的也重新找，待确认的结果不重复找
func TestBatchFindRestartSearchesPriorMisses(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip", "A/y.zip", "A/z.zip") // 没有预览图：找的时候直接跳过，不联网
	lib := newTestLibrary(t, root)
	x, y, z := findItem(t, lib, "x"), findItem(t, lib, "y"), findItem(t, lib, "z")
	b := &lib.batch
	b.hits = []batchHit{{ID: y.ID, Title: "y", Cand: boothCandidate{ID: "222"}}}
	b.done = map[string]bool{x.ID: true, y.ID: true}
	run := func(action string) map[string]any {
		req := httptest.NewRequest(http.MethodPost, "/api/booth-batch", strings.NewReader(`{"action":"`+action+`"}`))
		lib.handleBoothBatch(httptest.NewRecorder(), req)
		for i := 0; i < 100 && b.snapshot()["running"] == true; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		return b.snapshot()
	}
	if snap := run("start"); snap["total"].(int) != 1 || snap["prior"].(int) != 2 {
		t.Fatalf("开始只找没找过的 z，并报出以前找过的 2 个：%v", snap)
	}
	if !b.done[z.ID] {
		t.Fatal("找过的 z 应记下")
	}
	snap := run("restart")
	if snap["total"].(int) != 2 || snap["prior"].(int) != 1 || snap["skipped"].(int) != 2 {
		t.Fatalf("全部重找应重新找 x、z（待确认的 y 不重复找）：%v", snap)
	}
}
