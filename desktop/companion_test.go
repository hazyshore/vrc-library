package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// 假的 DeepSeek：第一轮调工具，第二轮回答。记下每轮收到的内容。
type fakeModel struct {
	mu       sync.Mutex
	requests []map[string]any
	script   []string // 每轮返回的 message
}

func (f *fakeModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	f.mu.Lock()
	f.requests = append(f.requests, req)
	n := len(f.requests) - 1
	f.mu.Unlock()
	message := `{"role":"assistant","content":"结束了"}`
	if n < len(f.script) {
		message = f.script[n]
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"choices":[{"message":%s}]}`, message)
}

func (f *fakeModel) request(i int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, _ := json.Marshal(f.requests[i])
	return string(data)
}

func companionTest(t *testing.T, script ...string) (*desktopApp, *fakeModel, aiProviderRuntime) {
	t.Helper()
	model := &fakeModel{script: script}
	server := httptest.NewServer(model)
	t.Cleanup(server.Close)
	old := aiDeepSeekBase
	aiDeepSeekBase = server.URL
	t.Cleanup(func() { aiDeepSeekBase = old })
	return &desktopApp{}, model, aiProviderRuntime{id: "deepseek", key: "k", model: "m"}
}

func companionWait(t *testing.T, a *desktopApp) []aiEvent {
	t.Helper()
	for i := 0; i < 200; i++ {
		a.chat.mu.Lock()
		status := a.chat.status
		events := append([]aiEvent(nil), a.chat.events...)
		a.chat.mu.Unlock()
		if status == "idle" {
			return events
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("一直没答完")
	return nil
}

func TestCompanionChat(t *testing.T) {
	a, model, p := companionTest(t,
		`{"role":"assistant","content":"","tool_calls":[{"id":"1","type":"function","function":{"name":"react","arguments":"{\"face\":\"开心\",\"gesture\":\"点头\",\"hand\":\"放烟花\"}"}}]}`,
		`{"role":"assistant","content":"你好呀！"}`)
	if err := a.startCompanion(p, "你好", "搜索「水着」"); err != nil {
		t.Fatal(err)
	}
	events := companionWait(t, a)
	if len(events) != 2 || events[0].Kind != "react" || events[1].Text != "你好呀！" {
		t.Fatalf("事件：%+v", events)
	}
	var move map[string]string
	_ = json.Unmarshal([]byte(events[0].Detail), &move)
	if move["face"] != "开心" || move["gesture"] != "点头" || move["hand"] != "" {
		t.Fatalf("只认固定选项：%+v", move)
	}
	first := model.request(0)
	if !strings.Contains(first, "搜索「水着」") || !strings.Contains(first, "大肥鱼") || strings.Contains(first, "改模助手") {
		t.Fatalf("要带上最近操作和看板娘的设定：%s", first)
	}
	if !strings.Contains(first, `"name":"react"`) || strings.Contains(first, "edit_script") {
		t.Fatalf("工具只有表情和素材库，不能碰 Unity：%s", first)
	}
	if err := a.startCompanion(p, "再说一句", ""); err != nil {
		t.Fatal(err)
	}
	companionWait(t, a)
	if !strings.Contains(model.request(2), "你好呀！") {
		t.Fatal("要记得上一句")
	}
}

func TestCompanionLibrary(t *testing.T) {
	a, model, p := companionTest(t,
		`{"role":"assistant","content":"","tool_calls":[{"id":"1","type":"function","function":{"name":"search_assets","arguments":"{\"query\":\"水着\"}"}}]}`,
		`{"role":"assistant","content":"找到啦！"}`)
	nas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "tools/list") {
			_, _ = w.Write([]byte(`{"result":{"tools":[{"name":"search_assets","title":"搜索素材","description":"搜","inputSchema":{"type":"object"},"annotations":{"readOnlyHint":true}}]}}`))
			return
		}
		text, _ := json.Marshal(`{"items":[{"id":"a1","title":"<b>水着</b>"}],"total":1}`)
		fmt.Fprintf(w, `{"result":{"content":[{"type":"text","text":%s}]}}`, text)
	}))
	defer nas.Close()
	a.cfg.MatchTokens = map[string]*matchCred{nas.URL + "/": {Token: "vm_x", Expires: time.Now().Add(time.Hour).Unix()}}
	if err := a.startCompanion(p, "有水着吗", ""); err != nil {
		t.Fatal(err)
	}
	events := companionWait(t, a)
	if len(events) != 2 || events[0].Kind != "assets" || !strings.Contains(events[0].Detail, `"id":"a1"`) || events[1].Text != "找到啦！" {
		t.Fatalf("搜到的素材要给页面列出来：%+v", events)
	}
	if !strings.Contains(model.request(1), "total") {
		t.Fatal("结果要交回给 AI")
	}
}

func TestCompanionLimits(t *testing.T) {
	call := `{"role":"assistant","content":"","tool_calls":[{"id":"1","type":"function","function":{"name":"edit_script","arguments":"{}"}}]}`
	a, model, p := companionTest(t, call, call, call, call, call, call, call, call)
	if err := a.startCompanion(p, "帮我改脚本", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.startCompanion(p, "抢着说", ""); err == nil {
		t.Log("上一句已经答完")
	}
	events := companionWait(t, a)
	if last := events[len(events)-1]; last.Kind != "error" || !strings.Contains(last.Text, "6 轮") {
		t.Fatalf("工具调用要有上限：%+v", events)
	}
	if !strings.Contains(model.request(1), "不开放") {
		t.Fatal("没给的工具不能用")
	}
	if got := keepTurns([]aiMsg{{Role: "user"}, {Role: "assistant"}, {Role: "tool"}, {Role: "user"}, {Role: "assistant"}}, 1); len(got) != 2 || got[0].Role != "user" {
		t.Fatalf("从用户的话切开：%+v", got)
	}
}

func TestCompanionAPI(t *testing.T) {
	a := &desktopApp{dataDir: t.TempDir()}
	do := func(method, path, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if method == "POST" {
			r.Header.Set("X-VRC-Desktop", "1")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	if w := do("GET", "/api/mod/companion/status", "http://evil.example", ""); w.Code != 403 {
		t.Fatalf("别的网页不能调：%d", w.Code)
	}
	w := do("GET", "/api/mod/companion/status", "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ready":false`) {
		t.Fatalf("没填 Key：%d %s", w.Code, w.Body.String())
	}
	if w := do("POST", "/api/mod/companion/chat", "", `{"text":"你好"}`); w.Code != 409 || !strings.Contains(w.Body.String(), "AI 改模") {
		t.Fatalf("没填 Key 要说去哪填：%d %s", w.Code, w.Body.String())
	}
	if w := do("POST", "/api/mod/companion/chat", "", `{"text":""}`); w.Code != 400 {
		t.Fatalf("空消息：%d", w.Code)
	}
	if w := do("POST", "/api/mod/companion/chat", "", fmt.Sprintf(`{"text":%q}`, strings.Repeat("字", companionMaxText+1))); w.Code != 400 {
		t.Fatalf("太长：%d", w.Code)
	}
	a.chat.events = []aiEvent{{Seq: 1, Kind: "text", Text: "嗨"}}
	if w := do("GET", "/api/mod/companion/job?after=0", "", ""); !strings.Contains(w.Body.String(), "嗨") || !strings.Contains(w.Body.String(), `"status":"idle"`) {
		t.Fatalf("进度：%s", w.Body.String())
	}
	if w := do("POST", "/api/mod/companion/reset", "", ""); w.Code != 200 || len(a.chat.events) != 0 {
		t.Fatalf("清空：%d", w.Code)
	}
	if w := do("GET", "/api/mod/companion/nope", "", ""); w.Code != 404 {
		t.Fatalf("没有的接口：%d", w.Code)
	}
}

func TestServeLive2D(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "live2d")
	_ = os.MkdirAll(filepath.Join(dir, "m"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "renderer-v1.js"), []byte("export {}"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "m", "a.moc3"), []byte("MOC3"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "secret.json"), []byte("{}"), 0o644)
	old := live2dDir
	live2dDir = func() string { return dir }
	defer func() { live2dDir = old }()
	a := &desktopApp{dataDir: t.TempDir()}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if w := get("/live2d/renderer-v1.js"); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("模块要有正确的类型：%d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if w := get("/live2d/m/a.moc3"); w.Code != 200 || w.Body.String() != "MOC3" {
		t.Fatalf("模型：%d", w.Code)
	}
	for _, bad := range []string{"/live2d/nope.js", "/live2d/m", "/live2d/../secret.json", "/live2d/%2e%2e/secret.json", "/live2d/x.exe"} {
		if w := get(bad); w.Code != 404 {
			t.Fatalf("%s 要 404：%d", bad, w.Code)
		}
	}
	live2dDir = func() string { return filepath.Join(root, "nope") }
	if w := get("/live2d/renderer-v1.js"); w.Code != 404 {
		t.Fatalf("没有文件时 404：%d", w.Code)
	}
}
