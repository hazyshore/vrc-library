package main

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAIUsageCostAndCurrency(t *testing.T) {
	total := summarizeAIUsage([]aiUsageRecord{
		{At: time.Now().Unix(), Tokens: &aiTokenUsage{Input: 1000000, Cached: 800000, Output: 100000}, Price: &aiUnitPrice{Currency: "CNY", Input: 2, Cached: 0.2, Output: 8}},
		{Tokens: &aiTokenUsage{Input: 1000000}, Price: &aiUnitPrice{Currency: "USD", Input: 1}},
		{Failed: true},
		{Tokens: &aiTokenUsage{Input: 5000, Output: 300}},
	})
	if total.Calls != 4 || total.Failed != 1 || total.Missing != 1 || total.Unpriced != 2 || total.Input != 2005000 || total.Output != 100300 || total.Cached != 800000 {
		t.Fatalf("用量不对：%+v", total)
	}
	if math.Abs(total.Costs["CNY"]-1.36) > 1e-9 || total.Costs["USD"] != 1 || total.Days[6].Tokens != 1100000 {
		t.Fatalf("币种和缓存费用不对：%+v", total)
	}
}

func TestAIChatSessionsRestoreAndPersistPrices(t *testing.T) {
	project := filepath.Join(t.TempDir(), "White Lily")
	app := &desktopApp{dataDir: t.TempDir()}
	j := app.aiJobFor(project)
	j.add(aiEvent{Kind: "user", Text: "拼双马尾"})
	j.history = []aiMsg{{Role: "user", Text: "拼双马尾"}}
	price := &aiUnitPrice{Currency: "CNY", Input: 2, Cached: 0.2, Output: 8}
	j.recordUsage(time.Now(), "deepseek-flash", price, &aiTokenUsage{Input: 5000, Cached: 4000, Output: 200}, false)
	j.save()
	first := j.sessionID
	if err := j.reset(false); err != nil {
		t.Fatal(err)
	}
	j.add(aiEvent{Kind: "user", Text: "调整裙子颜色"})
	j.save()
	second := j.sessionID
	j.mu.Lock()
	list := j.sessionsLocked()
	j.mu.Unlock()
	if len(list) != 2 || list[0].Title == list[1].Title {
		t.Fatalf("会话目录不对：%+v", list)
	}
	if err := j.switchChat(first, false); err != nil {
		t.Fatal(err)
	}
	if j.events[0].Text != "拼双马尾" || len(j.usage) != 1 || j.sessionID != first {
		t.Fatal("恢复了错误的会话")
	}
	restarted := (&desktopApp{dataDir: app.dataDir}).aiJobFor(project)
	if restarted.sessionID != first || len(restarted.usage) != 1 {
		t.Fatal("重开没有恢复当前会话")
	}
	if err := restarted.switchChat(second, false); err != nil || restarted.events[0].Text != "调整裙子颜色" {
		t.Fatal(err)
	}
	restarted.status = "running"
	if restarted.switchChat(first, false) == nil {
		t.Fatal("执行中不应切换会话")
	}
	restarted.status = "idle"
	if restarted.switchChat("../bad", false) == nil {
		t.Fatal("无效路径不应读取文件")
	}
	price.Input = 999
	if j.usage[0].Price.Input != 2 {
		t.Fatal("历史请求应保留当时的单价")
	}
}

func TestAIUsageAndSessionsAPI(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(vccSettingsPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	settings, _ := json.Marshal(map[string]any{"userProjects": []string{project}})
	if err := os.WriteFile(vccSettingsPath(), settings, 0o600); err != nil {
		t.Fatal(err)
	}
	app := &desktopApp{dataDir: t.TempDir()}
	j := app.aiJobFor(project)
	j.add(aiEvent{Kind: "user", Text: "一个旧会话"})
	j.save()
	oldID := j.sessionID
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		r.Header.Set("X-VRC-Desktop", "1")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	if w := call("POST", "/api/ai/new", map[string]string{"path": project}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := call("POST", "/api/ai/sessions/switch", map[string]string{"path": project, "id": oldID}); w.Code != 200 || j.sessionID != oldID {
		t.Fatal(w.Body.String())
	}
}
