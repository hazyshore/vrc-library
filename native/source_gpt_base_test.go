package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Base URL：只收 https（本机、局域网可以 http），去掉结尾的 /responses；换服务商要重填密钥；OpenRouter 自动用它自己的联网工具名
func TestSourceGPTBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.openai.com/v1/":             "https://api.openai.com/v1",
		"https://openrouter.ai/api/v1/responses": "https://openrouter.ai/api/v1",
		"http://192.168.1.20:3000/v1":            "http://192.168.1.20:3000/v1",
		"http://localhost:8080/v1":               "http://localhost:8080/v1",
	} {
		if got, err := cleanSourceGPTBase(in); err != nil || got != want {
			t.Fatalf("%s → %q %v，应该是 %s", in, got, err, want)
		}
	}
	for _, bad := range []string{"http://api.example.com/v1", "ftp://x/v1", "https://user:pw@x.com/v1", "https://x.com/v1?key=1", "api.openai.com/v1"} {
		if _, err := cleanSourceGPTBase(bad); err == nil {
			t.Fatal("不该接受", bad)
		}
	}
	if c := (sourceGPTConfig{Base: "https://openrouter.ai/api/v1"}); c.provider() != "openrouter.ai" || c.tool() != "openrouter:web_search" {
		t.Fatalf("OpenRouter 自动换工具名：%s %s", c.provider(), c.tool())
	}
	if c := (sourceGPTConfig{Base: "https://openrouter.ai/api/v1", Tool: "web_search"}); c.tool() != "web_search" {
		t.Fatal("手动指定的工具名优先")
	}

	lib := extensionFixture(t)
	const key = "sk-private-test-key-do-not-return"
	fresh := extensionCall(t, lib, "boss", "/api/source-gpt").Body.String()
	if !strings.Contains(fresh, `"baseURL":""`) || !strings.Contains(fresh, `"model":""`) || !strings.Contains(fresh, `"ready":false`) {
		t.Fatalf("新配置不应预填服务商或模型：%s", fresh)
	}
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"key":"`+key+`","model":"vision-model"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "Base URL") {
		t.Fatalf("没有地址时不能保存：%d %s", w.Code, w.Body.String())
	}
	// 老版本空地址代表隐式供应商，升级后不再用其密钥请求，换地址须重新填写。
	if err := writeJSONAtomic(lib.dataPath("source-gpt.json"), sourceGPTConfig{Key: key, Model: "vision-model"}); err != nil {
		t.Fatal(err)
	}
	legacy := extensionCall(t, lib, "boss", "/api/source-gpt").Body.String()
	if strings.Contains(legacy, key) || !strings.Contains(legacy, `"ready":false`) || !strings.Contains(legacy, `"baseURL":""`) {
		t.Fatalf("旧默认配置应等待用户填写：%s", legacy)
	}
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"base":"https://api.example.com/v1"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "API Key") || lib.loadSourceGPT().Base != "" {
		t.Fatalf("换服务商不填新密钥要拒绝：%d %s", w.Code, w.Body.String())
	}
	w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"base":"https://openrouter.ai/api/v1/","key":"sk-or-another-key-1234567890","proxy":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"provider":"openrouter.ai"`) || !strings.Contains(w.Body.String(), `"toolUsed":"openrouter:web_search"`) || strings.Contains(w.Body.String(), "sk-or-another") {
		t.Fatalf("保存 OpenRouter：%s", w.Body.String())
	}
	if c := lib.loadSourceGPT(); c.Base != "https://openrouter.ai/api/v1" || !c.Proxy || c.Key != "sk-or-another-key-1234567890" {
		t.Fatalf("配置没存对：%+v", c)
	}
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"tool":"bogus"}`); w.Code != 400 {
		t.Fatal("不认识的工具名要拒绝")
	}
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"base":""}`); w.Code != 400 || lib.loadSourceGPT().Base != "https://openrouter.ai/api/v1" {
		t.Fatal("清空地址后保存应提示填写，已保存配置应保留")
	}
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"base":"https://other.example.com/v1","key":"sk-another-key-1234567890"}`); w.Code != 200 || lib.loadSourceGPT().Base != "https://other.example.com/v1" {
		t.Fatal("填写新地址及密钥后应保存")
	}
}

// OpenRouter 的写法：工具名 openrouter:web_search、不发 include；回答里只有引用链接（没有 web_search_call）也算搜索证据；流最后的 [DONE] 不报错
func TestSourceGPTOpenRouterWire(t *testing.T) {
	var sent map[string]any
	gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &sent)
		w.Header().Set("Content-Type", "text/event-stream")
		text := `{"clues":"x","candidates":[{"url":"https://booth.pm/ja/items/1234567","reason":"同款"}]}`
		msg := map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": text, "annotations": []any{map[string]string{"type": "url_citation", "url": "https://booth.pm/ja/items/1234567"}}}}}
		done, _ := json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{"status": "completed", "output": []any{msg}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", done)
	})
	c := sourceGPTConfig{Key: "sk-or-test-key-123456", Model: "openai/gpt-5", Base: "https://openrouter.ai/api/v1"}
	out, err := callSourceGPT(context.Background(), c, sourceGPTInput("hint"), sourceGPTSchema(map[string]any{}), true)
	if err != nil {
		t.Fatal(err)
	}
	tools, _ := sent["tools"].([]any)
	if len(tools) != 1 || tools[0].(map[string]any)["type"] != "openrouter:web_search" || sent["include"] != nil {
		t.Fatalf("OpenRouter 用自己的工具名、不发 include：%v", sent)
	}
	picks, err := sourceGPTCandidates(out)
	if err != nil || len(picks) != 1 || picks[0].URL != "https://booth.pm/ja/items/1234567" {
		t.Fatalf("引用链接也算证据：%v %v", picks, err)
	}
}

// 连不上时说清楚原因和服务商；错误里带服务商名字
func TestSourceGPTConnectError(t *testing.T) {
	old := sourceGPTEndpoint
	sourceGPTEndpoint = "http://127.0.0.1:1/responses"
	defer func() { sourceGPTEndpoint = old }()
	_, err := callSourceGPT(context.Background(), sourceGPTConfig{Key: "sk-x-1234567890abcdef", Model: "m", Base: "https://api.openai.com/v1"}, nil, nil, false)
	if err == nil || !strings.Contains(err.Error(), "api.openai.com") || !strings.Contains(err.Error(), "代理") {
		t.Fatalf("连接失败的提示：%v", err)
	}
}
