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
	j.data.Engine = "lens"
	j.data.Queue = nil
	for i := 0; i < n; i++ {
		key := sourceAttemptKey("lens", bindKey(item)) + strings.Repeat("x", i)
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
	lib.runSourceSearch(context.Background(), sourceWorkerConfig{}, func(context.Context, sourceWorkerConfig, string, sourceAttempt) (sourceSearchResult, error) {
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
	lib.runSourceSearch(ctx, sourceWorkerConfig{}, func(context.Context, sourceWorkerConfig, string, sourceAttempt) (sourceSearchResult, error) {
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
	lib.runSourceSearch(context.Background(), sourceWorkerConfig{}, func(context.Context, sourceWorkerConfig, string, sourceAttempt) (sourceSearchResult, error) {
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
	lib.runSourceSearch(context.Background(), sourceWorkerConfig{}, func(context.Context, sourceWorkerConfig, string, sourceAttempt) (sourceSearchResult, error) {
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
	lib.runSourceSearch(context.Background(), sourceWorkerConfig{}, func(context.Context, sourceWorkerConfig, string, sourceAttempt) (sourceSearchResult, error) {
		return sourceSearchResult{Complete: true, Candidates: []sourceSearchCandidate{{sourceCandidate: sourceCandidate{URL: "https://booth.pm/ja/items/5070785"}}}}, nil
	}, 0)
	if len(lib.settings.SourceReviews) != 0 || lib.sourceSearch.data.Attempts[lib.sourceSearch.data.Queue[0]].Status != "failed" {
		t.Fatal("候选写盘失败不能声称成功")
	}
}
func TestAutoSourceWorkerAuthAndRedirect(t *testing.T) {
	lib, _ := sourceFixture(t)
	token := strings.Repeat("s", 40)
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer other.Close()
	redirect := false
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("缺少组件鉴权")
		}
		if redirect {
			http.Redirect(w, r, other.URL, 302)
			return
		}
		writeJSON(w, 200, map[string]any{"service": "vrc-source-worker", "version": 1})
	}))
	defer worker.Close()
	w := sourceRequest(t, lib.handleSourceWorker, sourceWorkerConfig{URL: worker.URL, Token: token})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	w = httptest.NewRecorder()
	lib.handleSourceWorker(w, httptest.NewRequest("GET", "/api/source-worker", nil))
	if strings.Contains(w.Body.String(), token) {
		t.Fatal("GET 不能返回组件密钥")
	}
	backup, err := lib.makeBackup()
	if err != nil {
		t.Fatal(err)
	}
	b, err := parseBackup(backup)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(b)
	if bytes.Contains(raw, []byte(token)) {
		t.Fatal("密钥不能进普通备份")
	}
	redirect = true
	var out map[string]any
	if callSourceWorker(context.Background(), sourceWorkerConfig{URL: worker.URL, Token: token}, "/health", nil, &out) == nil || leaked {
		t.Fatal("不能向重定向地址发送密钥")
	}
	for _, ref := range []string{"http://192.168.1.2:18892", "http://example.com", "https://user:pass@example.com", "https://example.com/path", "https://example.com?token=x"} {
		if validWorkerConfig(sourceWorkerConfig{URL: ref, Token: token}) == nil {
			t.Fatal("不应接受配置", ref)
		}
	}
	if requiredRole("POST", "/api/source-search") != roleAdmin || requiredRole("GET", "/api/source-worker") != roleAdmin {
		t.Fatal("批量搜图和密钥配置仅管理员")
	}
}
func TestAutoSourceScopeAndNoOverwrite(t *testing.T) {
	lib, item := sourceFixture(t)
	lib.initSourceSearch()
	lib.sourceSearch.config = sourceWorkerConfig{URL: "http://127.0.0.1:18892", Token: strings.Repeat("t", 40)}
	setSourceTestQueue(lib, item, 1)
	lib.sourceSearch.running = false
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]any{"action": "start", "engine": "bing", "consent": true}); w.Code != 400 {
		t.Fatal("新任务不能覆盖未完成断点")
	}
	lib.sourceSearch.data.Queue = nil
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]any{"action": "start", "engine": "lens", "consent": true, "dir": "not-present"}); w.Code != 400 {
		t.Fatal("不能超范围搜索")
	}
	lib.sourceSearch.data.Attempts[sourceAttemptKey("lens", bindKey(item))] = sourceAttempt{Key: bindKey(item), Status: "failed", Updated: time.Now().UnixMilli()}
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

// 用截图搜：粘贴的图代替封面发给搜图组件，只用一次，搜完删掉；没选素材时不能用，不是图片的拒绝
func TestAutoSourcePastedImage(t *testing.T) {
	lib, item := sourceFixture(t)
	var got []byte
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Image string }
		json.NewDecoder(r.Body).Decode(&body)
		got, _ = base64.StdEncoding.DecodeString(body.Image)
		writeJSON(w, 200, sourceSearchResult{Complete: true})
	}))
	defer worker.Close()
	lib.initSourceSearch()
	lib.sourceSearch.mu.Lock()
	lib.sourceSearch.config = sourceWorkerConfig{URL: worker.URL, Token: strings.Repeat("s", 40)}
	lib.sourceSearch.mu.Unlock()

	var pasted bytes.Buffer
	png.Encode(&pasted, image.NewRGBA(image.Rect(0, 0, 30, 20)))
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pasted.Bytes())
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]string{"action": "start", "engine": "lens", "image": dataURL}); w.Code != 400 || !strings.Contains(w.Body.String(), "选中") {
		t.Fatalf("没选素材时不能用截图搜：%d %s", w.Code, w.Body)
	}
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]string{"action": "start", "engine": "lens", "id": item.ID, "image": "data:image/png;base64,bm90IGFuIGltYWdl"}); w.Code != 400 {
		t.Fatalf("不是图片要拒绝：%d", w.Code)
	}
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]string{"action": "start", "engine": "lens", "id": item.ID, "image": dataURL}); w.Code != 200 {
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
		t.Fatalf("搜图组件收到的应该是粘贴的图（30×20），不是封面：%v %+v", err, cfg)
	}
	if left, _ := os.ReadDir(lib.dataPath("source-upload")); len(left) != 0 {
		t.Fatalf("粘贴的图搜完要删掉：%d 个", len(left))
	}
}

// 批量：只给识图 API / GPT 搜源；没有封面的不排进队列，状态里写跳过了几个
func TestAutoSourceBatchVisionSkipsNoCover(t *testing.T) {
	lib, item := sourceFixture(t) // Unknown 有封面，Other 没有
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

	if w := sourceRequest(t, lib.handleSourceSearch, map[string]string{"action": "start", "engine": "lens"}); w.Code != 400 || !strings.Contains(w.Body.String(), "逐个") {
		t.Fatalf("Lens 不能批量：%d %s", w.Code, w.Body)
	}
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
