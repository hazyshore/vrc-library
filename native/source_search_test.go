package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setSourceTestQueue(lib *library, item *Item, n int) {
	lib.initSourceSearch()
	j := &lib.sourceSearch
	j.data.Engine = "vision"
	j.data.Queue = nil
	for i := 0; i < n; i++ {
		key := sourceAttemptKey("vision", bindKey(item)) + strings.Repeat("x", i)
		j.data.Queue = append(j.data.Queue, key)
		j.data.Attempts[key] = sourceAttempt{Key: bindKey(item), ID: item.ID, Title: item.Title, Status: "pending"}
	}
	j.running = true
}
func tinySourcePNG(t *testing.T) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 4, 4))
	im.Set(1, 1, color.RGBA{R: 255, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestAutoSourceCandidatesPersistWithoutBinding(t *testing.T) {
	lib, item := sourceFixture(t)
	setSourceTestQueue(lib, item, 1)
	original, _ := os.ReadFile(filepath.Join(lib.roots[0], "Assets", "Unknown.zip"))
	img := tinySourcePNG(t)
	result := sourceSearchResult{Complete: true, Candidates: []sourceSearchCandidate{
		{sourceCandidate: sourceCandidate{URL: "https://artist.gumroad.com/l/hair", Name: "Test Hair", Rejected: true, Preview: "forged"}, Image: base64.StdEncoding.EncodeToString(img)},
		{sourceCandidate: sourceCandidate{URL: "https://artist.gumroad.com/l/hair?utm_source=test"}},
		{sourceCandidate: sourceCandidate{URL: "https://evil.example/products/fake"}},
	}}
	lib.runSourceSearch(context.Background(), func(context.Context, string, sourceAttempt) (sourceSearchResult, error) {
		return result, nil
	}, 0)
	rev := lib.settings.SourceReviews[bindKey(item)]
	if len(rev.Candidates) != 1 || rev.Confirmed != "" || item.Source != nil || item.Booth != "" || rev.Candidates[0].Rejected {
		t.Fatalf("自动搜索不能绑定或复制信任状态: %+v", rev)
	}
	c := rev.Candidates[0]
	if len(c.Preview) != 64 {
		t.Fatal("应保存真实缩略图")
	}
	w := httptest.NewRecorder()
	lib.handleSourceImage(w, httptest.NewRequest("GET", "/api/source-image?id="+item.ID+"&candidate="+c.ID, nil))
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), img) {
		t.Fatal("缓存缩略图不可读")
	}
	current, _ := os.ReadFile(filepath.Join(lib.roots[0], "Assets", "Unknown.zip"))
	if !bytes.Equal(original, current) {
		t.Fatal("原素材不能修改")
	}
	fresh := &library{dataDir: lib.dataDir}
	fresh.initSourceSearch()
	if fresh.sourceSearch.running || fresh.sourceSearch.data.Attempts[fresh.sourceSearch.data.Queue[0]].Status != "candidates" {
		t.Fatal("搜索结果必须跨重启保存且不自动运行")
	}
}
func TestAutoSourcePauseRestartAndBlock(t *testing.T) {
	lib, item := sourceFixture(t)
	setSourceTestQueue(lib, item, 2)
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	lib.runSourceSearch(ctx, func(context.Context, string, sourceAttempt) (sourceSearchResult, error) {
		calls++
		cancel()
		return sourceSearchResult{}, ctx.Err()
	}, 0)
	if calls != 1 || lib.sourceSearch.data.Attempts[lib.sourceSearch.data.Queue[0]].Status != "pending" {
		t.Fatal("暂停不能消耗当前项")
	}
	j := &lib.sourceSearch
	a := j.data.Attempts[j.data.Queue[0]]
	a.Status = "running"
	j.data.Attempts[j.data.Queue[0]] = a
	if err := lib.saveSourceJobLocked(); err != nil {
		t.Fatal(err)
	}
	fresh := &library{dataDir: lib.dataDir}
	fresh.initSourceSearch()
	if fresh.sourceSearch.data.Attempts[j.data.Queue[0]].Status != "pending" {
		t.Fatal("崩溃后应恢复断点")
	}
	setSourceTestQueue(lib, item, 2)
	calls = 0
	lib.runSourceSearch(context.Background(), func(context.Context, string, sourceAttempt) (sourceSearchResult, error) {
		calls++
		return sourceSearchResult{Blocked: true, Error: "需要人工验证"}, nil
	}, 0)
	if calls != 1 || j.data.Attempts[j.data.Queue[0]].Status != "failed" || j.data.Attempts[j.data.Queue[1]].Status != "pending" || !strings.Contains(j.data.Message, "暂停") {
		t.Fatal("验证应立即暂停，不能当无结果")
	}
}
func TestAutoSourceThreeFailuresAndSaveFailure(t *testing.T) {
	lib, item := sourceFixture(t)
	setSourceTestQueue(lib, item, 4)
	calls := 0
	lib.runSourceSearch(context.Background(), func(context.Context, string, sourceAttempt) (sourceSearchResult, error) {
		calls++
		return sourceSearchResult{}, errors.New("网络失败")
	}, 0)
	if calls != 3 || lib.sourceSearch.data.Attempts[lib.sourceSearch.data.Queue[3]].Status != "pending" {
		t.Fatal("连续失败应暂停并保留余下队列")
	}
	setSourceTestQueue(lib, item, 1)
	if err := os.Mkdir(lib.dataPath("settings.json"), 0700); err != nil {
		t.Fatal(err)
	}
	lib.runSourceSearch(context.Background(), func(context.Context, string, sourceAttempt) (sourceSearchResult, error) {
		return sourceSearchResult{Complete: true, Candidates: []sourceSearchCandidate{{sourceCandidate: sourceCandidate{URL: "https://booth.pm/ja/items/5070785"}}}}, nil
	}, 0)
	if len(lib.settings.SourceReviews) != 0 || lib.sourceSearch.data.Attempts[lib.sourceSearch.data.Queue[0]].Status != "failed" {
		t.Fatal("候选写盘失败不能声称成功")
	}
}
func TestAutoSourceScopeAndNoOverwrite(t *testing.T) {
	lib, item := sourceFixture(t)
	lib.initSourceSearch()
	writeJSONAtomic(lib.dataPath("source-vision.json"), map[string]string{"key": "test-key"})
	t.Cleanup(func() {
		visionMu.Lock()
		visionKey = ""
		visionMu.Unlock()
	})
	setSourceTestQueue(lib, item, 1)
	lib.sourceSearch.running = false
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]any{"action": "start", "engine": "vision"}); w.Code != 400 || !strings.Contains(w.Body.String(), "断点队列") {
		t.Fatal("新任务不能覆盖未完成断点")
	}
	lib.sourceSearch.data.Queue = nil
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]any{"action": "start", "engine": "vision", "dir": "not-present"}); w.Code != 400 || !strings.Contains(w.Body.String(), "没有待搜索项") {
		t.Fatal("不能超范围搜索")
	}
	lib.sourceSearch.data.Attempts[sourceAttemptKey("vision", bindKey(item))] = sourceAttempt{Key: bindKey(item), Status: "failed", Updated: time.Now().UnixMilli()}
	if sourceQueueCount(t, lib, "failed") != 1 {
		t.Fatal("失败筛选不正确")
	}
}

func TestAutoBoothImageHostBoundary(t *testing.T) {
	for _, ref := range []string{"https://booth.pximg.net.evil.example/image.jpg", "https://booth.pximg.net@127.0.0.1/image.jpg", "https://booth.pximg.net:443/image.jpg", "http://booth.pximg.net/image.jpg", "https://localhost/image.jpg", "https://evilgstatic.com/a.jpg", "https://127.0.0.1/a"} {
		if proxiedImageURL(ref) {
			t.Fatal("走代理的图床名单不能接受其他主机或端口", ref)
		}
	}
	for _, ref := range []string{"https://booth.pximg.net/author/product.jpg", "https://encrypted-tbn0.gstatic.com/images?q=tbn:x", "https://jinxxy-c.jinxxy-cdn.com/a.webp"} {
		if !proxiedImageURL(ref) {
			t.Fatal("图床地址应可用", ref)
		}
	}
	for _, ref := range []string{"https://127.0.0.1/a", "https://evil.example/a"} {
		r := httptest.NewRequest("GET", ref, nil)
		if sourceImageHTTP.CheckRedirect(r, []*http.Request{r}) == nil {
			t.Fatal("不能跳转到其他主机")
		}
	}
}

// 用截图搜：粘贴的图代替封面发给识图 API，搜完删除。
func TestAutoSourcePastedImage(t *testing.T) {
	lib, item := sourceFixture(t)
	var got []byte
	vision := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Requests []struct {
				Image struct{ Content string }
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) == nil && len(body.Requests) == 1 {
			got, _ = base64.StdEncoding.DecodeString(body.Requests[0].Image.Content)
		}
		w.Write([]byte(`{"responses":[{"webDetection":{}}]}`))
	}))
	defer vision.Close()
	oldURL := visionURL
	visionURL = vision.URL
	writeJSONAtomic(lib.dataPath("source-vision.json"), map[string]string{"key": "test-key"})
	t.Cleanup(func() {
		visionMu.Lock()
		visionURL, visionKey = oldURL, ""
		visionMu.Unlock()
	})
	lib.initSourceSearch()

	var pasted bytes.Buffer
	png.Encode(&pasted, image.NewRGBA(image.Rect(0, 0, 30, 20)))
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pasted.Bytes())
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]string{"action": "start", "engine": "vision", "image": dataURL}); w.Code != 400 || !strings.Contains(w.Body.String(), "选中") {
		t.Fatalf("没选素材时不能用截图搜：%d %s", w.Code, w.Body)
	}
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]string{"action": "start", "engine": "vision", "id": item.ID, "image": "data:image/png;base64,bm90IGFuIGltYWdl"}); w.Code != 400 {
		t.Fatalf("不是图片要拒绝：%d", w.Code)
	}
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]string{"action": "start", "engine": "vision", "id": item.ID, "image": dataURL}); w.Code != 200 {
		t.Fatalf("开始：%d %s", w.Code, w.Body)
	}
	for i := 0; i < 500; i++ {
		lib.sourceSearch.mu.Lock()
		running := lib.sourceSearch.running
		lib.sourceSearch.mu.Unlock()
		if !running && got != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(got))
	if err != nil || cfg.Width != 30 || cfg.Height != 20 {
		t.Fatalf("识图 API 收到的应该是粘贴的图（30×20），不是封面：%v %+v", err, cfg)
	}
	if left, _ := os.ReadDir(lib.dataPath("source-upload")); len(left) != 0 {
		t.Fatalf("粘贴的图搜完要删掉：%d 个", len(left))
	}
}

// 批量跳过没有封面的素材，并显示跳过数量。
func TestAutoSourceBatchVisionSkipsNoCover(t *testing.T) {
	lib, item := sourceFixture(t)                                                               // Unknown 有封面，Other 没有
	os.WriteFile(filepath.Join(lib.roots[0], "Assets", "Unknown.png"), tinySourcePNG(t), 0o644) // 能解码的封面
	var calls int
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(`{"responses":[{"webDetection":{}}]}`))
	}))
	defer fake.Close()
	oldURL, oldKey := visionURL, visionKey
	visionURL = fake.URL
	visionMu.Lock()
	visionKey = "test-key"
	visionMu.Unlock()
	defer func() { visionURL = oldURL; visionMu.Lock(); visionKey = oldKey; visionMu.Unlock() }()

	w := sourceRequest(t, lib.handleSourceSearch, map[string]string{"action": "start", "engine": "vision"})
	if w.Code != 200 {
		t.Fatalf("识图 API 批量：%d %s", w.Code, w.Body)
	}
	lib.sourceSearch.mu.Lock()
	queue, msg := append([]string(nil), lib.sourceSearch.data.Queue...), lib.sourceSearch.data.Message
	lib.sourceSearch.mu.Unlock()
	if len(queue) != 1 || !strings.Contains(queue[0], bindKey(item)) || !strings.Contains(msg, "1 个没有封面的已跳过") {
		t.Fatalf("只排有封面的，写明跳过了几个：%v %q", queue, msg)
	}
	for i := 0; i < 500; i++ {
		lib.sourceSearch.mu.Lock()
		running := lib.sourceSearch.running
		lib.sourceSearch.mu.Unlock()
		if !running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if calls != 1 {
		t.Fatalf("只调了有封面的那一个：%d 次", calls)
	}
}

func TestAutoSourceRetiredEngines(t *testing.T) {
	for _, engine := range []string{"lens", "bing"} {
		t.Run(engine, func(t *testing.T) {
			lib, item := sourceFixture(t)
			key := sourceAttemptKey(engine, bindKey(item))
			completed := sourceAttemptKey(engine, "completed")
			old := sourceJobData{Engine: engine, Queue: []string{key, completed}, Attempts: map[string]sourceAttempt{
				key: {Status: "running"}, completed: {Status: "candidates"},
			}}
			if err := writeJSONAtomic(lib.dataPath("source-search.json"), old); err != nil {
				t.Fatal(err)
			}
			lib.initSourceSearch()
			if job := lib.sourceSearch.data; job.Engine != "" || len(job.Queue) != 0 || len(job.Attempts) != 1 || job.Attempts[completed].Status != "candidates" {
				t.Fatalf("清除已移除的任务队列，保留完成记录：%+v", job)
			}
			for _, body := range []map[string]string{
				{"action": "start", "engine": engine, "id": item.ID},
				{"action": "resume"},
				{"action": "retry"},
			} {
				w := sourceRequest(t, lib.handleSourceSearch, body)
				if w.Code != 400 || !strings.Contains(w.Body.String(), "AI 搜源或 Google 识图 API") {
					t.Fatalf("已移除的引擎不能再启动：%d %s", w.Code, w.Body)
				}
			}
		})
	}
}
