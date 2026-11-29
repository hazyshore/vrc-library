package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSourceGPTSafeDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name, response, want string
		stream               bool
	}{
		{"unsupported-output", `{"error":{"code":"unsupported_parameter","param":"max_output_tokens","message":"secret sk-private-key /volume1/private data:image/jpeg;base64,PRIVATE"}}`, "不支持请求参数 max_output_tokens", false},
		{"message-only", `{"error":{"message":"Unsupported parameter: 'max_tool_calls' sk-private-key"}}`, "不支持请求参数 max_tool_calls", false},
		{"invalid-format", `{"error":{"code":"invalid_value","param":"text.format","message":"sk-private-key"}}`, "拒绝参数 text.format 的取值", false},
		{"schema", `{"error":{"message":"Invalid schema for response_format sk-private-key"}}`, "结构化输出格式 text.format", false},
		{"image", `{"error":{"message":"This model does not support image input sk-private-key"}}`, "不支持图片输入", false},
		{"web-tool", `{"error":{"message":"web_search is not supported sk-private-key"}}`, "不支持 web_search", false},
		{"quota-in-400", `{"error":{"code":"insufficient_quota","message":"sk-private-key"}}`, "额度不足", false},
		{"unknown-code-param", `{"error":{"code":"sk-private-key","param":"/volume1/private","message":"sk-private-key"}}`, "服务商拒绝了请求", false},
		{"html", `<html>sk-private-key</html>`, "服务商拒绝了请求", false},
		{"null-error", `{"error":null}`, "服务商拒绝了请求", false},
		{"oversize", strings.Repeat(" ", 64<<10) + `{"error":{"code":"unsupported_image"}}`, "服务商拒绝了请求", false},
		// 0.148.20：服务商的错误码、类型和原话保留下来给排查用（去掉密钥、图片、路径）
		{"raw-code", `{"error":{"code":"model_overloaded","type":"server_error","message":"The model gpt-x is overloaded at /srv/app/x.py, key sk-private-key, retry later"}}`, "code=model_overloaded，type=server_error", false},
		{"numeric-code", `{"error":{"code":1234,"message":"余额不足 data:image/jpeg;base64,PRIVATE"}}`, "code=1234", false},
		{"sse-flat", "data: {\"type\":\"error\",\"code\":\"unsupported_parameter\",\"param\":\"include\",\"message\":\"sk-private-key\"}\n\n", "不支持请求参数 include", true},
		{"sse-failed", "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"unsupported_image\",\"message\":\"sk-private-key\"}}}\n\n", "不支持图片输入", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
				} else {
					w.WriteHeader(400)
				}
				fmt.Fprint(w, tc.response)
			})
			_, err := callSourceGPT(context.Background(), sourceGPTConfig{Base: "https://api.example.com/v1", Key: "sk-private-key", Model: "gpt-6.1-sol"}, nil, nil, true)
			if err == nil || !strings.Contains(err.Error(), tc.want) || (!tc.stream && !strings.Contains(err.Error(), "HTTP 400")) {
				t.Fatalf("诊断未保留安全分类：%v", err)
			}
			for _, secret := range []string{"sk-private-key", "/volume1/private", "data:image", "PRIVATE", "<html>"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatal("错误泄露原始响应", secret)
				}
			}
			if calls.Load() != 1 {
				t.Fatal("不能偷偷重发付费请求")
			}
		})
	}
	// 包装阶段说明后仍可识别 API 错误，暂停信息不丢失阶段。
	lib, _ := sourceFixture(t)
	writeJSONAtomic(lib.dataPath("source-gpt.json"), sourceGPTConfig{Base: "https://api.example.com/v1", Key: "sk-private-key", Model: "gpt-6.1-sol"})
	gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"error":{"code":"unsupported_parameter","param":"max_output_tokens"}}`)
	})
	res, err := lib.searchSourceGPT(context.Background(), "hint", []byte("jpeg"))
	if err != nil || !res.Blocked || !strings.Contains(res.Error, "封面识别与联网搜索") || !strings.Contains(res.Error, "max_output_tokens") {
		t.Fatalf("任务状态丢失诊断：%+v %v", res, err)
	}
	_, err = searchSourceGPT(context.Background(), lib.loadSourceGPT(), "hint", nil)
	var apiErr *sourceGPTError
	if !errors.As(err, &apiErr) || !apiErr.fatal() {
		t.Fatal("阶段包装不能破坏暂停分类", err)
	}
}

func gptFixtureServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	oldURL, oldClient, oldProduct := sourceGPTEndpoint, sourceGPTClient, sourceGPTReadProduct
	sourceGPTEndpoint, sourceGPTClient = srv.URL, &http.Client{Transport: newDirectTransport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(func() {
		sourceGPTClient.CloseIdleConnections()
		srv.Close()
		sourceGPTEndpoint, sourceGPTClient, sourceGPTReadProduct = oldURL, oldClient, oldProduct
	})
}

func gptTestOutput(text string, links ...string) map[string]any {
	output := []any{}
	if links != nil {
		sources := []any{}
		for _, u := range links {
			sources = append(sources, map[string]string{"type": "url", "url": u})
		}
		output = append(output, map[string]any{"type": "web_search_call", "status": "completed", "action": map[string]any{"type": "search", "sources": sources}})
	}
	output = append(output, map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": text}}})
	return map[string]any{"status": "completed", "output": output}
}

func TestSourceGPTConfigAndPermissions(t *testing.T) {
	lib := extensionFixture(t)
	const key = "sk-private-test-key-do-not-return"
	for _, user := range []string{roleMember, roleGuest} {
		if w := extensionPost(t, lib, user, "/api/source-gpt", `{"key":"`+key+`"}`); w.Code != 403 {
			t.Fatal("非管理员不能配密钥", w.Code)
		}
		if w := extensionCall(t, lib, user, "/api/source-gpt"); w.Code != 403 {
			t.Fatal("非管理员不能读配置", w.Code)
		}
	}
	w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"base":"https://api.example.com/v1","key":"`+key+`","model":"gpt-6.1-sol"}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), key) || !strings.Contains(w.Body.String(), `"hasKey":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	data, err := os.ReadFile(lib.dataPath("source-gpt.json"))
	if err != nil || !strings.Contains(string(data), key) {
		t.Fatal("应保存在应用私有配置", err)
	}
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"key":"","model":"gpt-6.1-sol-custom"}`); w.Code != 200 || lib.loadSourceGPT().Key != key || lib.loadSourceGPT().Model != "gpt-6.1-sol-custom" {
		t.Fatal("留空保留密钥，模型不能被悄悄替换", w.Body.String())
	}
	if lib.loadSourceGPT().Mode != "standard" {
		t.Fatal("已有配置默认保持标准请求")
	}
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"mode":"codex"}`); w.Code != 200 || lib.loadSourceGPT().Mode != "codex" || lib.loadSourceGPT().Key != key {
		t.Fatal("兼容模式应可单独修改，保留原密钥", w.Body.String())
	}
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"mode":"unknown","clear":true}`); w.Code != 400 || lib.loadSourceGPT().Key != key || lib.loadSourceGPT().Mode != "codex" {
		t.Fatal("无效模式不能修改任何配置", w.Body.String())
	}
	backup, err := lib.makeBackup()
	if err != nil || strings.Contains(string(backup), key) {
		t.Fatal("普通备份不能带密钥", err)
	}
	if w := extensionCall(t, lib, "boss", "/api/source-gpt"); strings.Contains(w.Body.String(), key) {
		t.Fatal("GET 不能回显密钥")
	}
	lib.initSourceSearch()
	lib.sourceSearch.running = true
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"clear":true}`); w.Code != 409 || lib.loadSourceGPT().Key != key {
		t.Fatal("运行中不能换配置")
	}
	lib.sourceSearch.running = false
	if w := extensionPost(t, lib, "boss", "/api/source-gpt", `{"clear":true}`); w.Code != 200 || lib.loadSourceGPT().Key != "" {
		t.Fatal("清除失败")
	}
}

func TestSourceGPTCodexCompatibilityWire(t *testing.T) {
	for _, mode := range []string{"standard", "codex"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var req map[string]any
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatal("请求必须是合法 JSON", err)
				}
				if mode == "codex" && (req["max_output_tokens"] != nil || req["max_tool_calls"] != nil) {
					t.Error("兼容请求仍携带可选限制字段")
				}
				if req["max_tool_calls"] != nil || (mode == "standard" && req["max_output_tokens"] != float64(6000)) {
					t.Error("任何模式都不能发送已实测拒绝的 max_tool_calls；标准模式保留输出限制")
				}
				input, _ := json.Marshal(req["input"])
				if req["model"] != "gpt-6.1-sol" || req["stream"] != true || req["store"] != false || req["tools"] == nil || req["include"] == nil || req["text"] == nil || !strings.Contains(string(input), "input_image") {
					t.Error("不能偷偷换模型或移除图片/联网证据/结构化输出")
				}
				json.NewEncoder(w).Encode(gptTestOutput(`{"clues":"","candidates":[]}`, "https://booth.pm/ja/items/1234567"))
			})
			_, err := callSourceGPT(context.Background(), sourceGPTConfig{Base: "https://api.example.com/v1", Key: "local-test", Model: "gpt-6.1-sol", Mode: mode}, sourceGPTInput("test", "jpeg"), sourceGPTSchema(map[string]any{}), true)
			if err != nil || calls.Load() != 1 {
				t.Fatal("每次只发一个请求，不自动回退重试", err, calls.Load())
			}
		})
	}
}

func TestSourceGPTStreamedCompletedItems(t *testing.T) {
	for _, mode := range []string{"empty-final", "full-final", "cut-after-item", "refusal-item", "failed-after-item"} {
		t.Run(mode, func(t *testing.T) {
			gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				// 实际服务可能只在 item.done 给完整 message 和搜索记录。
				out := gptTestOutput(`{"clues":"hair","candidates":[{"url":"https://booth.pm/ja/items/1234567","reason":"found"}]}`, "https://booth.pm/ja/items/1234567")
				if mode == "refusal-item" {
					out = map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "refusal", "refusal": "no"}}}}}
				}
				for _, item := range out["output"].([]any) {
					data, _ := json.Marshal(map[string]any{"type": "response.output_item.done", "item": item})
					fmt.Fprintf(w, "data: %s\n\n", data)
				}
				if mode == "cut-after-item" {
					return
				}
				if mode == "failed-after-item" {
					fmt.Fprint(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"rate_limit_exceeded\"}}}\n\n")
					return
				}
				final := map[string]any{"status": "completed", "output": []any{}}
				if mode == "full-final" {
					// 完整结束包优先，不能把两个版本拼在一起形成无效 JSON。
					final = gptTestOutput(`{"clues":"","candidates":[]}`, "https://booth.pm/ja/items/1234567")
				}
				data, _ := json.Marshal(map[string]any{"type": "response.completed", "response": final})
				fmt.Fprintf(w, "data: %s\n\n", data)
			})
			out, err := callSourceGPT(context.Background(), sourceGPTConfig{Base: "https://api.example.com/v1", Key: "local-test", Model: "gpt-6.1-sol"}, nil, nil, true)
			if mode == "cut-after-item" || mode == "failed-after-item" || mode == "refusal-item" {
				if err == nil {
					t.Fatal("只有 done 项不能绕过完整结束/拒答/失败判定")
				}
				return
			}
			picks, parseErr := sourceGPTCandidates(out)
			if err != nil || parseErr != nil || (mode == "empty-final" && len(picks) != 1) || (mode == "full-final" && len(picks) != 0) {
				t.Fatalf("流式完整项/结束包优先或来源证据丢失：%v %v %+v", err, parseErr, picks)
			}
		})
	}
}

func TestSourceGPTPipelineEvidenceAndComparison(t *testing.T) {
	lib, item := sourceFixture(t)
	key := "sk-local-only-test-key"
	writeJSONAtomic(lib.dataPath("source-gpt.json"), sourceGPTConfig{Base: "https://api.example.com/v1", Key: key, Model: "gpt-6.1-sol"})
	links := []string{"https://booth.pm/ja/items/1234567", "https://artist.gumroad.com/l/hair", "https://payhip.com/b/abc"}
	var calls atomic.Int32
	gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" {
			t.Error("密钥只放请求头，不能携带其他登录信息")
		}
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if req["model"] != "gpt-6.1-sol" || req["stream"] != true || req["store"] != false {
			t.Error("模型和原生 Responses 参数", req["model"])
		}
		input, _ := json.Marshal(req["input"])
		if !strings.Contains(string(input), "input_image") || !strings.Contains(string(input), "data:image/jpeg;base64,") {
			t.Error("缺少图片输入")
		}
		var result map[string]any
		if calls.Add(1) == 1 {
			if req["tools"] == nil || req["include"] == nil || req["max_tool_calls"] != nil {
				t.Error("保留联网证据，不能发送不兼容字段")
			}
			result = gptTestOutput(`{"clues":"hair","candidates":[{"url":"`+links[0]+`","reason":"candidate"},{"url":"`+links[1]+`","reason":"candidate"},{"url":"`+links[2]+`","reason":"candidate"},{"url":"https://booth.pm/ja/items/9999999","reason":"fabricated"}]}`, links...)
		} else {
			if req["tools"] != nil {
				t.Error("核对图片不应再启动联网搜索")
			}
			result = gptTestOutput(`{"verdicts":[{"index":0,"match":"different","reason":"商品设计不同"},{"index":1,"match":"same","reason":"同一发饰和封面文字"},{"index":2,"match":"uncertain","reason":"无法判断版本"}]}`)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": PING\n\nevent: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n")
		data, _ := json.Marshal(map[string]any{"type": "response.completed", "response": result})
		fmt.Fprintf(w, "event: response.completed\ndata: %s\n\n", data)
	})
	image := base64.StdEncoding.EncodeToString(tinySourcePNG(t))
	var fetched []string
	var fetchedMu sync.Mutex
	sourceGPTReadProduct = func(_ context.Context, p sourceGPTPick) (sourceSearchCandidate, error) {
		fetchedMu.Lock()
		fetched = append(fetched, p.URL)
		fetchedMu.Unlock()
		return sourceSearchCandidate{sourceCandidate: sourceCandidate{URL: p.URL, Name: "Real product", Shop: "Real shop"}, Image: image}, nil
	}
	res, err := lib.searchSourceGPT(context.Background(), "Unknown / Hair", []byte("local-jpeg"))
	if err != nil || !res.Complete || len(res.Candidates) != 2 || res.Candidates[0].URL != links[1] || calls.Load() != 2 || len(fetched) != 3 {
		t.Fatalf("应拒绝未检索链接、过滤不同商品并保留核对理由：%+v %v calls=%d fetched=%v", res, err, calls.Load(), fetched)
	}
	if !strings.Contains(res.Candidates[0].Evidence, "同一发饰") || !strings.Contains(res.Candidates[1].Evidence, "无法判断") {
		t.Fatal("不能把不确定判断写成确认")
	}
	if _, err := lib.storeAutoCandidates(sourceAttempt{Key: bindKey(item), ID: item.ID}, res.Candidates); err != nil {
		t.Fatal(err)
	}
	rev := lib.settings.SourceReviews[bindKey(item)]
	if len(rev.Candidates) != 2 || rev.Confirmed != "" || item.Booth != "" || item.Source != nil {
		t.Fatal("模型搜索不能自动确认/绑定")
	}
	if _, err := os.Stat(filepath.Join(lib.dataPath("source-previews"), rev.Candidates[0].Preview)); err != nil {
		t.Fatal("应缓存真正拿去核对的图片", err)
	}
}

func TestSourceGPTFailureAndStreamHandling(t *testing.T) {
	for _, mode := range []string{"quota", "unauthorized", "rate", "bad-model", "stream-cut", "stream-error", "incomplete", "refusal", "invalid-json", "redirect", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch mode {
				case "quota":
					w.WriteHeader(402)
					return
				case "unauthorized":
					w.WriteHeader(401)
					return
				case "rate":
					w.WriteHeader(429)
					return
				case "bad-model":
					w.WriteHeader(404)
					return
				case "redirect":
					http.Redirect(w, r, "https://other.example/secret", 307)
					return
				case "cancel":
					io.Copy(io.Discard, r.Body)
					<-r.Context().Done()
					return
				case "stream-cut":
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"{}\"}\n\n")
					return
				case "stream-error":
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"insufficient_quota\"}}}\n\n")
					return
				case "incomplete":
					fmt.Fprint(w, `{"status":"incomplete","output":[]}`)
					return
				case "refusal":
					fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"refusal","refusal":"no"}]}]}`)
					return
				case "invalid-json":
					fmt.Fprint(w, "<html>error sk-private-key</html>")
					return
				}
			})
			ctx := context.Background()
			if mode == "cancel" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 30*time.Millisecond)
				defer cancel()
			}
			_, err := callSourceGPT(ctx, sourceGPTConfig{Base: "https://api.example.com/v1", Key: "private-key", Model: "gpt-6.1-sol"}, nil, nil, true)
			if err == nil || strings.Contains(err.Error(), "sk-private-key") || strings.Contains(err.Error(), "other.example") {
				t.Fatal("失败不得伪装完成或回显敏感原始响应", err)
			}
		})
	}
}

func TestSourceGPTRejectsUnverifiedAndMalformedEvidence(t *testing.T) {
	for _, tc := range []struct {
		text    string
		links   []string
		wantErr bool
	}{
		{`{"clues":"x","candidates":[]}`, []string{}, false},
		{`{"clues":"x","candidates":[]}`, nil, true},
		{`{"clues":"x","candidates":[{"url":"https://booth.pm/ja/items/1234567","reason":"guess"}]}`, []string{"https://example.com/blog"}, true},
		{`not-json`, []string{}, true},
		{`{"clues":"x"}`, []string{}, true},
	} {
		var out sourceGPTResponse
		data, _ := json.Marshal(gptTestOutput(tc.text, tc.links...))
		json.Unmarshal(data, &out)
		_, err := sourceGPTCandidates(out)
		if (err != nil) != tc.wantErr {
			t.Fatalf("搜索完成和链接证据必须分开核验：%s %v", tc.text, err)
		}
	}
}

func TestSourceGPTOpenedProductEvidence(t *testing.T) {
	for _, status := range []string{"completed", "failed"} {
		out := gptTestOutput(`{"clues":"Kikyo","candidates":[{"url":"https://ponderogen.booth.pm/items/3681787","reason":"opened"}]}`)
		out["output"] = append([]any{map[string]any{"type": "web_search_call", "status": status, "action": map[string]any{"type": "open_page", "url": "https://booth.pm/en/items/3681787"}}}, out["output"].([]any)...)
		var parsed sourceGPTResponse
		data, _ := json.Marshal(out)
		json.Unmarshal(data, &parsed)
		picks, err := sourceGPTCandidates(parsed)
		if status == "completed" && (err != nil || len(picks) != 1 || picks[0].URL != "https://booth.pm/ja/items/3681787") {
			t.Fatal("完整打开记录应支持不同语言/店铺域名的同一商品", err, picks)
		}
		if status == "failed" && err == nil {
			t.Fatal("失败的打开记录不能充当来源证据")
		}
	}
}

func TestSourceGPTStartsWithoutBrowserAndKeepsReviewState(t *testing.T) {
	lib, item := sourceFixture(t)
	img := tinySourcePNG(t)
	if err := os.WriteFile(filepath.Join(lib.roots[0], "Assets", "Unknown.png"), img, 0600); err != nil {
		t.Fatal(err)
	}
	if w := sourceRequest(t, lib.handleSourceSearch, map[string]any{"action": "start", "engine": "gpt", "id": item.ID}); w.Code != 400 {
		t.Fatal("未配置不能启动")
	}
	writeJSONAtomic(lib.dataPath("source-gpt.json"), sourceGPTConfig{Base: "https://api.example.com/v1", Key: "local-test-key", Model: "gpt-6.1-sol"})
	gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(gptTestOutput(`{"clues":"nothing","candidates":[]}`, []string{}...))
	})
	w := sourceRequest(t, lib.handleSourceSearch, map[string]any{"action": "start", "engine": "gpt", "id": item.ID})
	if w.Code != 200 {
		t.Fatal("GPT 不应要求 Docker 组件", w.Code, w.Body.String())
	}
	deadline := time.Now().Add(2 * time.Second) // 最后一项完成后不再多等 5 秒。
	for time.Now().Before(deadline) {
		lib.sourceSearch.mu.Lock()
		running := lib.sourceSearch.running
		lib.sourceSearch.mu.Unlock()
		if !running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	snap := lib.sourceJobSnapshot()
	if snap["running"] != false || snap["counts"].(map[string]int)["empty"] != 1 {
		t.Fatal(snap)
	}
	old := addSourceForTest(t, lib, item, "https://booth.pm/ja/items/1234567")
	old.Rejected = true
	rev := lib.settings.SourceReviews[bindKey(item)]
	rev.Candidates[0] = old
	lib.settings.SourceReviews[bindKey(item)] = rev
	candidates := []sourceSearchCandidate{
		{sourceCandidate: sourceCandidate{URL: "https://booth.pm/ja/items/1234567", Evidence: "GPT 新核对理由"}, AI: true},
		{sourceCandidate: sourceCandidate{URL: "https://artist.gumroad.com/l/new", Evidence: "GPT 同款线索"}, AI: true},
	}
	if _, err := lib.storeAutoCandidates(sourceAttempt{Key: bindKey(item), ID: item.ID}, candidates); err != nil {
		t.Fatal(err)
	}
	rev = lib.settings.SourceReviews[bindKey(item)]
	if len(rev.Candidates) != 2 || rev.Candidates[0].Platform != "gumroad" || !rev.Candidates[1].Rejected || rev.Candidates[1].Evidence != "GPT 新核对理由" || rev.Confirmed != "" {
		t.Fatalf("GPT 线索前置但不能撤销用户排除/自动确认：%+v", rev)
	}
}

func TestSourceGPTProgressAndNoFinalDelay(t *testing.T) {
	lib, item := sourceFixture(t)
	setSourceTestQueue(lib, item, 1)
	lib.sourceSearch.data.Engine = "gpt"
	lib.sourceSearch.started = time.Now()
	writeJSONAtomic(lib.dataPath("source-gpt.json"), sourceGPTConfig{Base: "https://api.example.com/v1", Key: "local-only-test-key", Model: "gpt-6.1-sol"})
	observed := make(chan map[string]any, 1)
	gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		observed <- lib.sourceJobSnapshot()
		json.NewEncoder(w).Encode(gptTestOutput(`{"clues":"","candidates":[]}`, []string{}...))
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		lib.runSourceSearch(ctx, func(ctx context.Context, _ string, _ sourceAttempt) (sourceSearchResult, error) {
			return lib.searchSourceGPT(ctx, "test", nil)
		}, time.Hour)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		cancel()
		<-done
		t.Fatal("最后一项完成后不应等待队列间隔")
	}
	stage := <-observed
	if stage["running"] != true || stage["stage"] != "识图并联网搜索" || stage["elapsedMs"].(int64) < 0 {
		t.Fatal("正在等待模型时应显示真实阶段和用时", stage)
	}
	final := lib.sourceJobSnapshot()
	if final["running"] != false || final["stage"] != "" || final["elapsedMs"].(int64) < 0 || !strings.Contains(final["message"].(string), "本轮结束") {
		t.Fatal("完成时应清理阶段并保留最终用时", final)
	}
}

func TestSourceGPTNoImageDoesNotPretendCompared(t *testing.T) {
	var calls atomic.Int32
	gptFixtureServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.Copy(io.Discard, r.Body)
		json.NewEncoder(w).Encode(gptTestOutput(`{"clues":"x","candidates":[{"url":"https://artist.gumroad.com/l/test","reason":"found"}]}`, "https://artist.gumroad.com/l/test"))
	})
	sourceGPTReadProduct = func(_ context.Context, p sourceGPTPick) (sourceSearchCandidate, error) {
		return sourceSearchCandidate{sourceCandidate: sourceCandidate{URL: p.URL, Evidence: "GPT 联网找到商品页；尚未完成图片核对"}}, nil
	}
	res, err := searchSourceGPT(context.Background(), sourceGPTConfig{Base: "https://api.example.com/v1", Key: "test", Model: "gpt-6.1-sol"}, "hint", nil)
	if err != nil || len(res.Candidates) != 1 || calls.Load() != 1 || !strings.Contains(res.Candidates[0].Evidence, "尚未完成") {
		t.Fatal("无图时只保留弱证据，不发第二次付费请求", res, err)
	}
}
