package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// 假的 DeepSeek：按 script 一轮轮用流式回。
type fakeDeepSeek struct {
	mu     sync.Mutex
	bodies []string
	auth   string
	script []string
}

func (f *fakeDeepSeek) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.bodies = append(f.bodies, string(body))
	f.auth = r.Header.Get("Authorization")
	n := len(f.bodies) - 1
	f.mu.Unlock()
	delta := `{"content":"结束了"}`
	if n < len(f.script) {
		delta = f.script[n]
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":%s}]}\n\n", delta)
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
}

func assistantSetup(t *testing.T, script ...string) (*botTest, *fakeDeepSeek) {
	t.Helper()
	b := newBotTest(t)
	model := &fakeDeepSeek{script: script}
	server := httptest.NewServer(model)
	t.Cleanup(server.Close)
	old := assistantBase
	assistantBase = server.URL
	t.Cleanup(func() { assistantBase = old })
	return b, model
}

// call：以某个账号访问。
func (b *botTest) as(user, method, path, body string) *httptest.ResponseRecorder {
	b.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, b.lib.accounts.userByName(user)))
	w := httptest.NewRecorder()
	if strings.HasPrefix(path, "/api/assistant/") {
		b.lib.handleAssistant(w, r)
	} else {
		b.lib.handleAssistantAdmin(w, r)
	}
	return w
}

func (b *botTest) waitAssistant(user string) string {
	b.t.Helper()
	for i := 0; i < 300; i++ {
		w := b.as(user, "GET", "/api/assistant/job?after=0", "")
		if strings.Contains(w.Body.String(), `"status":"idle"`) {
			return w.Body.String()
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatal("一直没答完")
	return ""
}

func TestAssistantKeyStaysOnServer(t *testing.T) {
	b, _ := assistantSetup(t)
	w := b.as("boss", "POST", "/api/assistant-admin", `{"key":"sk-secret-value-123456","model":"deepseek-x","daily":5}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "sk-secret") || !strings.Contains(w.Body.String(), `"hasKey":true`) {
		t.Fatalf("保存：%d %s", w.Code, w.Body.String())
	}
	if w := b.as("boss", "GET", "/api/assistant-admin", ""); strings.Contains(w.Body.String(), "sk-secret") {
		t.Fatalf("接口不能返回 Key：%s", w.Body.String())
	}
	if info, err := os.Stat(b.lib.dataPath("assistant.json")); err != nil || info.Size() == 0 {
		t.Fatalf("Key 要存在单独的文件里：%v", err)
	}
	if data, _ := os.ReadFile(b.lib.dataPath("settings.json")); strings.Contains(string(data), "sk-secret") {
		t.Fatal("Key 不能进 settings.json")
	}
	if w := b.as("boss", "POST", "/api/assistant-admin", `{"model":"deepseek-x","daily":5}`); !strings.Contains(w.Body.String(), `"hasKey":true`) {
		t.Fatalf("不填 Key 时保留原来的：%s", w.Body.String())
	}
	if w := b.as("boss", "POST", "/api/assistant-admin", `{"clear":true,"daily":5}`); !strings.Contains(w.Body.String(), `"hasKey":false`) {
		t.Fatalf("清除：%s", w.Body.String())
	}
	if w := b.as("boss", "POST", "/api/assistant-admin", `{"key":"short","daily":5}`); w.Code != 400 {
		t.Fatalf("坏 Key：%d", w.Code)
	}
	if requiredRole(http.MethodGet, "/api/assistant-admin") != roleAdmin || requiredRole(http.MethodPost, "/api/assistant-admin") != roleAdmin {
		t.Fatal("设置只有管理员能看能改")
	}
}

func TestAssistantAccess(t *testing.T) {
	b, _ := assistantSetup(t)
	if w := b.as("kid", "GET", "/api/assistant/status", ""); !strings.Contains(w.Body.String(), `"ready":false`) {
		t.Fatalf("没填 Key：%s", w.Body.String())
	}
	if w := b.as("kid", "POST", "/api/assistant/chat", `{"text":"你好"}`); w.Code != 409 {
		t.Fatalf("没填 Key 不能聊：%d", w.Code)
	}
	b.as("boss", "POST", "/api/assistant-admin", `{"key":"sk-secret-value-123456","daily":1}`)
	if w := b.as("peek", "POST", "/api/assistant/chat", `{"text":"你好"}`); w.Code != 409 || !strings.Contains(w.Body.String(), "访客") {
		t.Fatalf("访客默认不能用：%d %s", w.Code, w.Body.String())
	}
	if w := b.as("kid", "POST", "/api/assistant/chat", `{"text":"你好"}`); w.Code != 200 {
		t.Fatalf("成员能用：%d %s", w.Code, w.Body.String())
	}
	b.waitAssistant("kid")
	if w := b.as("kid", "POST", "/api/assistant/chat", `{"text":"再来"}`); w.Code != 429 {
		t.Fatalf("超过每天次数：%d", w.Code)
	}
	if w := b.as("kid", "GET", "/api/assistant/status", ""); !strings.Contains(w.Body.String(), `"left":0`) {
		t.Fatalf("剩余次数：%s", w.Body.String())
	}
	for i := 0; i < 2; i++ {
		if w := b.as("boss", "POST", "/api/assistant/chat", `{"text":"管理员不限"}`); w.Code != 200 {
			t.Fatalf("管理员不限次数：%d", w.Code)
		}
		b.waitAssistant("boss")
	}
	if !guestAllowed(http.MethodPost, "/api/assistant/chat") || guestAllowed(http.MethodPost, "/api/assistant-admin") {
		t.Fatal("访客能走到聊天接口（由设置决定），走不到管理接口")
	}
}

func TestAssistantChat(t *testing.T) {
	b, model := assistantSetup(t,
		`{"tool_calls":[{"index":0,"id":"1","function":{"name":"react","arguments":"{\"face\":\"开心\",\"hand\":\"放烟花\"}"}},{"index":1,"id":"2","function":{"name":"search_assets","arguments":"{\"query\":\"maya\"}"}}]}`,
		`{"reasoning_content":"想一想","content":"找到啦！"}`)
	b.as("boss", "POST", "/api/assistant-admin", `{"key":"sk-secret-value-123456","daily":5}`)
	if w := b.as("kid", "POST", "/api/assistant/chat", `{"text":"有裙子吗","context":"搜索「水着」"}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	job := b.waitAssistant("kid")
	if !strings.Contains(job, `"kind":"react"`) || !strings.Contains(job, "开心") || strings.Contains(job, "放烟花") {
		t.Fatalf("表情只认固定选项：%s", job)
	}
	if !strings.Contains(job, `"kind":"assets"`) || !strings.Contains(job, "Maya Dress") || !strings.Contains(job, "找到啦！") {
		t.Fatalf("搜到的素材和回答：%s", job)
	}
	if model.auth != "Bearer sk-secret-value-123456" || strings.Contains(job, "sk-secret") {
		t.Fatalf("Key 只发给模型：%s", model.auth)
	}
	first := model.bodies[0]
	if !strings.Contains(first, "搜索「水着」") || !strings.Contains(first, "Live2D 看板娘") || !strings.Contains(first, `"search_assets"`) {
		t.Fatalf("要带上最近操作、设定和工具：%s", first)
	}
	if !strings.Contains(model.bodies[1], "Maya Dress") {
		t.Fatal("搜索结果要交回给模型")
	}
	if strings.Contains(strings.Join(model.bodies, ""), b.root) {
		t.Fatal("不能把 NAS 路径发给模型")
	}
	b.as("kid", "POST", "/api/assistant/chat", `{"text":"第二句"}`)
	b.waitAssistant("kid")
	if !strings.Contains(model.bodies[2], "reasoning_content") {
		t.Fatal("DeepSeek 的思考内容要原样带回")
	}
	if w := b.as("kid", "POST", "/api/assistant/reset", ""); w.Code != 200 {
		t.Fatalf("清空：%d", w.Code)
	}
	if job := b.as("kid", "GET", "/api/assistant/job?after=0", ""); strings.Contains(job.Body.String(), "找到啦") {
		t.Fatalf("清空后没有内容：%s", job.Body.String())
	}
}

// 访客的屏蔽分类和成人内容，AI 也查不到
func TestAssistantVisibility(t *testing.T) {
	b, model := assistantSetup(t,
		`{"tool_calls":[{"index":0,"id":"1","function":{"name":"search_assets","arguments":"{\"query\":\"Hidden\"}"}}]}`,
		`{"tool_calls":[{"index":0,"id":"2","function":{"name":"search_assets","arguments":"{\"query\":\"Hot\"}"}}]}`,
		`{"content":"没有"}`)
	b.as("boss", "POST", "/api/assistant-admin", `{"key":"sk-secret-value-123456","daily":5,"guests":true}`)
	if w := b.as("peek", "POST", "/api/assistant/chat", `{"text":"找找"}`); w.Code != 200 {
		t.Fatalf("开了访客后能用：%d %s", w.Code, w.Body.String())
	}
	job := b.waitAssistant("peek")
	if strings.Contains(job, `"kind":"assets"`) || !strings.Contains(job, "没有") {
		t.Fatalf("不该搜到：%s", job)
	}
	if body := strings.Join(model.bodies, ""); strings.Contains(body, "Hidden.zip") || strings.Contains(body, "Hot.zip") {
		t.Fatal("看不到的素材不能发给模型")
	}
}

func TestAssistantBadKey(t *testing.T) {
	b, _ := assistantSetup(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer server.Close()
	assistantBase = server.URL
	b.as("boss", "POST", "/api/assistant-admin", `{"key":"sk-secret-value-123456","daily":5}`)
	b.as("kid", "POST", "/api/assistant/chat", `{"text":"你好"}`)
	if job := b.waitAssistant("kid"); !strings.Contains(job, "Key 不对") || strings.Contains(job, "sk-secret") {
		t.Fatalf("Key 错了要说清楚，但不能带上 Key：%s", job)
	}
}
