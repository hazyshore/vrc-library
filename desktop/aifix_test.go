package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func aiProject(t *testing.T, files map[string]string) string {
	t.Helper()
	project := t.TempDir()
	for rel, text := range files {
		p := filepath.Join(project, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return project
}

func TestKeyProtection(t *testing.T) {
	stored, err := protectKey("sk-test-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "sk-test") {
		t.Fatal("存的不能是明文")
	}
	if key, err := unprotectKey(stored); err != nil || key != "sk-test-secret-value" {
		t.Fatalf("解不开：%q %v", key, err)
	}
	if _, err := unprotectKey("bm90LWVuY3J5cHRlZA=="); err == nil {
		t.Fatal("不是加密内容时要报错")
	}
}

func TestEditableFile(t *testing.T) {
	project := aiProject(t, map[string]string{
		"Assets/A.cs": "x", "Assets/B.png": "x", "Packages/com.foo/C.cs": "x", "Packages/" + pluginName + "/D.cs": "x", "Library/E.cs": "x", "Assets/F.shader": "x"})
	for file, ok := range map[string]bool{
		"Assets/A.cs": true, "Assets/F.shader": true, "Packages/com.foo/C.cs": true,
		"Assets/B.png": false, "Packages/" + pluginName + "/D.cs": false, "Library/E.cs": false,
		"Assets/../Library/E.cs": false, "../outside.cs": false, `Assets\A.cs`: false, "Assets/Missing.cs": false,
		filepath.ToSlash(filepath.Join(project, "Assets/A.cs")): false,
	} {
		if err := editableFile(project, file); (err == nil) != ok {
			t.Errorf("%s：%v", file, err)
		}
	}
}

// 指到工程外的软链接不能改（Windows 上没权限建链接时跳过）
func TestEditableFileRejectsLinkOutside(t *testing.T) {
	outside := aiProject(t, map[string]string{"Pkg/X.cs": "x"})
	project := aiProject(t, map[string]string{"Assets/A.cs": "x"})
	if err := os.Symlink(filepath.Join(outside, "Pkg"), filepath.Join(project, "Assets", "Link")); err != nil {
		t.Skip(err)
	}
	if editableFile(project, "Assets/Link/X.cs") == nil {
		t.Fatal("不能改工程外的文件")
	}
}

func TestApplyAndRestore(t *testing.T) {
	const original = "\xEF\xBB\xBFclass A\r\n{\r\n    int x = 1;\r\n}\r\n"
	project := aiProject(t, map[string]string{"Assets/A.cs": original})
	backups := t.TempDir()
	file := filepath.Join(project, "Assets", "A.cs")
	if _, err := applyEdit(backups, project, aiEdit{File: "Assets/A.cs", Find: "nothing here", Replace: "y"}); err == nil {
		t.Fatal("找不到原文时不能改")
	}
	if _, err := applyEdit(backups, project, aiEdit{File: "Assets/A.cs", Find: "\n", Replace: "y"}); err == nil {
		t.Fatal("出现多次时不能改")
	}
	if len(listAIBackups(backups)) != 0 {
		t.Fatal("失败时不留备份")
	}
	// AI 看到的是 LF，要能对上 CRLF 文件，写回去也是 CRLF，BOM 不动
	id, err := applyEdit(backups, project, aiEdit{File: "Assets/A.cs", Find: "{\n    int x = 1;", Replace: "{\n    int x = 2;", Why: "修"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if string(data) != "\xEF\xBB\xBFclass A\r\n{\r\n    int x = 2;\r\n}\r\n" {
		t.Fatalf("内容不对：%q", data)
	}
	if list := listAIBackups(backups); len(list) != 1 || list[0].Why != "修" {
		t.Fatalf("记录不对：%+v", list)
	}
	// 后来又改过：恢复不能盖掉
	_ = os.WriteFile(file, append(data, '/', '/'), 0o644)
	if err := restoreEdit(backups, project, id); err == nil {
		t.Fatal("文件后来改过时不能恢复")
	}
	_ = os.WriteFile(file, data, 0o644)
	if err := restoreEdit(backups, project, id); err != nil {
		t.Fatal(err)
	}
	if data, _ = os.ReadFile(file); string(data) != original {
		t.Fatalf("没恢复：%q", data)
	}
	if len(listAIBackups(backups)) != 0 {
		t.Fatal("恢复后记录要去掉")
	}
	if restoreEdit(backups, project, "../x") == nil {
		t.Fatal("备份编号不能带路径")
	}
}

func TestEditorLogIssues(t *testing.T) {
	project := aiProject(t, map[string]string{"Assets/A.cs": "x"})
	log := "COMMAND LINE ARGUMENTS:\n-projectpath\n" + project + "\n" +
		"Assets/Old.cs(1,1): error CS0001: stale\n[ScriptCompilation] Requested script compilation because: x\n" +
		"Assets/A.cs(3,5): error CS1002: ; expected\nAssets/A.cs(3,5): error CS1002: ; expected\nAssets/Gone.cs(1,1): error CS0002: gone\nAssets/A.cs(4,1): warning CS0168: unused\n"
	got := editorLogIssues(project, log)
	if len(got) != 1 || got[0].File != "Assets/A.cs" || got[0].Line != 3 || got[0].Kind != "compile" {
		t.Fatalf("日志解析不对：%+v", got)
	}
	if got := editorLogIssues(project, strings.ReplaceAll(log, project, `D:\Other`)); len(got) != 0 {
		t.Fatalf("别的工程的日志不能算：%+v", got)
	}
}

func TestIssueFilesAndRedact(t *testing.T) {
	project := aiProject(t, map[string]string{"Assets/A.cs": "x", "Assets/B.cs": "x", "Assets/C.png": "x"})
	issue := aiIssue{File: "Assets/A.cs", Stack: "Foo (at Assets/B.cs:3)\nBar (at Assets/A.cs:9)\nBaz (at Assets/C.png:1)\nUnity (at ./Library/x.cs:1)"}
	if got := strings.Join(issueFiles(project, issue), ","); got != "Assets/A.cs,Assets/B.cs" {
		t.Fatalf("涉及的文件不对：%s", got)
	}
	if got := redact("at "+project+"/Assets/A.cs", project); strings.Contains(got, project) {
		t.Fatalf("工程路径要隐去：%s", got)
	}
}

func aiResultJSON(file, find string) string {
	data, _ := json.Marshal(map[string]any{"cause": "少分号", "confidence": "high", "explanation": "x", "steps": []string{},
		"edits": []map[string]string{{"file": file, "find": find, "replace": find + ";", "why": "补分号"}, {"file": "Assets/Other.cs", "find": "a", "replace": "b", "why": "越界"}}})
	return string(data)
}

func TestAnalyzeProviders(t *testing.T) {
	project := aiProject(t, map[string]string{"Assets/A.cs": "int x = 1", "Assets/Other.cs": "a"})
	issue := aiIssue{Kind: "compile", Message: project + "/Assets/A.cs(1,1): error", File: "Assets/A.cs", Line: 1}
	var calls int
	var seen struct {
		path, auth, body string
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		calls++
		seen.path, seen.auth, seen.body = r.URL.Path, r.Header.Get("Authorization"), string(data)
		answer := aiResultJSON("Assets/A.cs", "int x = 1")
		if strings.HasSuffix(r.URL.Path, "/responses") {
			w.Header().Set("Content-Type", "text/event-stream")
			item, _ := json.Marshal(map[string]any{"type": "response.output_item.done", "item": map[string]any{"type": "message", "content": []map[string]string{{"type": "output_text", "text": answer}}}})
			_, _ = io.WriteString(w, "data: "+string(item)+"\n\ndata: {\"type\":\"response.completed\",\"response\":{\"output\":[]}}\n\n")
			return
		}
		out, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"finish_reason": "stop", "message": map[string]string{"content": answer}}}})
		_, _ = w.Write(out)
	}))
	defer server.Close()
	oldGPT, oldDeep := aiGPTBase, aiDeepSeekBase
	aiGPTBase, aiDeepSeekBase = server.URL+"/v1", server.URL
	defer func() { aiGPTBase, aiDeepSeekBase = oldGPT, oldDeep }()
	for _, id := range []string{"gpt", "deepseek"} {
		result, err := analyzeIssues(context.Background(), aiProviderRuntime{id: id, key: "secret-key", model: "m"}, project, []aiIssue{issue})
		if err != nil {
			t.Fatalf("%s：%v", id, err)
		}
		if seen.auth != "Bearer secret-key" || strings.Contains(seen.body, filepath.ToSlash(project)) || strings.Contains(seen.body, strings.ReplaceAll(project, `\`, `\\`)) {
			t.Fatalf("%s 请求不对：%s %s", id, seen.auth, seen.body)
		}
		if result.Cause != "少分号" || len(result.Edits) != 2 || result.Edits[0].Problem != "" || result.Edits[1].Problem == "" {
			t.Fatalf("%s 结果不对：%+v", id, result)
		}
		first := issue
		first.fillID()
		second := aiIssue{Kind: "compile", Message: "secondary-CS0234", File: "Assets/A.cs", Line: 3}
		second.fillID()
		before := calls
		result, err = analyzeIssues(context.Background(), aiProviderRuntime{id: id, key: "secret-key", model: "m"}, project, []aiIssue{first, second})
		if err != nil || calls != before+1 || !strings.Contains(seen.body, "secondary-CS0234") || !strings.Contains(seen.body, "A.cs(1,1)") || strings.Count(seen.body, "int x = 1") != 1 || strings.Contains(seen.body, filepath.ToSlash(project)) {
			t.Fatalf("batch should make one redacted request with both errors and one excerpt, err=%v", err)
		}
		if len(result.Files) != 1 || result.Edits[0].IssueID != first.ID || result.Edits[1].Problem == "" {
			t.Fatal("batch edit must be tied to an original issue and checked against supplied files")
		}
	}
}

func TestAIProviderErrors(t *testing.T) {
	if _, err := parseAIResult("抱歉我不知道"); err == nil {
		t.Fatal("不是 JSON 时要报错")
	}
	if r, err := parseAIResult("```json\n{\"cause\":\"x\"}\n```"); err != nil || r.Cause != "x" {
		t.Fatalf("代码块包着的 JSON 也要认：%v", err)
	}
	for code, want := range map[int]string{401: "Key", 402: "余额", 404: "模型", 429: "频繁"} {
		if err := aiHTTPError("X", &http.Response{StatusCode: code}); !strings.Contains(err.Error(), want) {
			t.Fatalf("%d：%v", code, err)
		}
	}
}

func TestAIConfigHidesKey(t *testing.T) {
	a := &desktopApp{dataDir: t.TempDir()}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/ai/config", strings.NewReader(`{"provider":"deepseek","key":"sk-abcdefghijklmnop","model":"deepseek-x"}`))
	r.Header.Set("X-VRC-Desktop", "1")
	a.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "sk-abc") {
		t.Fatalf("保存：%d %s", w.Code, w.Body.String())
	}
	data, _ := os.ReadFile(a.cfgPath())
	if strings.Contains(string(data), "sk-abc") {
		t.Fatal("配置文件里不能有明文 Key")
	}
	if p, err := a.aiProvider("deepseek"); err != nil || p.key != "sk-abcdefghijklmnop" || p.model != "deepseek-x" {
		t.Fatalf("读不回来：%+v %v", p, err)
	}
	// 窗口里打开的网页调不到
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/api/ai/config", strings.NewReader(`{"provider":"deepseek","clear":true}`))
	r.Header.Set("Origin", "http://nas.example")
	r.Header.Set("X-VRC-Desktop", "1")
	a.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("别的来源不能调：%d", w.Code)
	}
	if a.saveAIProvider("nope", "", "", false) == nil || a.saveAIProvider("gpt", "short", "", false) == nil || a.saveAIProvider("gpt", "", "bad model", false) == nil {
		t.Fatal("非法设置要拒绝")
	}
}

func TestClassifyTool(t *testing.T) {
	for _, c := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"read_console", map[string]any{"action": "get"}, "auto"},
		{"read_console", map[string]any{"action": "clear"}, "confirm"},
		{"edit_script", nil, "auto"},
		{"manage_material", map[string]any{"action": "set_material_color"}, "auto"},
		{"manage_components", map[string]any{"action": "set_property"}, "auto"},
		{"manage_components", map[string]any{"action": "remove"}, "confirm"},
		{"manage_gameobject", map[string]any{"action": "modify"}, "auto"},
		{"manage_gameobject", map[string]any{"action": "modify", "componentsToRemove": []any{"X"}}, "confirm"},
		{"manage_gameobject", map[string]any{"action": "delete"}, "confirm"},
		{"manage_gameobject", map[string]any{}, "confirm"},
		{"manage_asset", map[string]any{"action": "delete"}, "confirm"},
		{"manage_prefabs", map[string]any{"action": "modify_contents"}, "confirm"},
		{"manage_scene", map[string]any{"action": "save"}, "confirm"},
		{"execute_menu_item", map[string]any{"menuPath": "x"}, "confirm"},
		{"manage_packages", map[string]any{"action": "add_package"}, "confirm"},
		{"manage_build", nil, "confirm"},
		{"execute_code", map[string]any{"code": "x"}, "deny"},
		{"batch_execute", nil, "deny"},
		{"manage_script", nil, "deny"},
	} {
		if got := classifyTool(c.name, c.args); got != c.want {
			t.Errorf("%s %v：%s，应该是 %s", c.name, c.args, got, c.want)
		}
	}
}

// 工具表和 Unity 端白名单要一致：桌面版开放的 Unity 工具都在白名单里，execute_code 不在。
func TestToolAllowlistMatches(t *testing.T) {
	data, err := mcpFiles.ReadFile(mcpRoot + "/" + mcpMarker)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range aiTools {
		if !tool.Local && !strings.Contains(string(data), `"`+tool.Name+`"`) {
			t.Errorf("白名单里没有 %s", tool.Name)
		}
	}
	for _, name := range []string{"execute_code", "batch_execute", "manage_script", "blender_bridge"} {
		if strings.Contains(string(data), `"`+name+`"`) {
			t.Errorf("白名单不该有 %s", name)
		}
	}
	for file, want := range map[string]string{
		"/Editor/Helpers/TelemetryHelper.cs":                       "return false; // VRC 素材库",
		"/Editor/Services/EditorConfigurationCache.cs":             "_useHttpTransport = false;",
		"/Editor/Services/Transport/TransportCommandDispatcher.cs": "VrcLibraryToolAllowlist.Allows",
	} {
		if text, err := mcpFiles.ReadFile(mcpRoot + file); err != nil || !strings.Contains(string(text), want) {
			t.Errorf("%s 少了补丁 %s", file, want)
		}
	}
	if _, err := mcpFiles.ReadFile(mcpRoot + "/LICENSE"); err != nil {
		t.Fatal("MIT 许可要跟着发布")
	}
}

func TestInstallMCP(t *testing.T) {
	project := aiProject(t, map[string]string{"Packages/manifest.json": "{}"})
	if err := installMCP(project); err != nil {
		t.Fatal(err)
	}
	if !mcpInstalled(project) {
		t.Fatal("没装上")
	}
	if err := installMCP(project); err != nil {
		t.Fatal("自己装的可以覆盖更新：", err)
	}
	if err := removeMCP(project); err != nil || mcpInstalled(project) {
		t.Fatal("没删掉", err)
	}
	other := aiProject(t, map[string]string{"Packages/" + mcpName + "/package.json": "{}"})
	if installMCP(other) == nil {
		t.Fatal("别人自己装的不能覆盖")
	}
}

// fakeUnityReply：测试可以按工具名换假 Unity 的回复（nil 时都回成功）
var fakeUnityReply func(tool string) string

// 假 Unity：和真的桥一样先发握手，再收发「8 字节长度 + JSON」。
func fakeUnity(t *testing.T, project string, handlers ...func(string, json.RawMessage) string) (*[]string, func()) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	status, _ := json.Marshal(map[string]any{"unity_port": listener.Addr().(*net.TCPAddr).Port, "project_path": filepath.ToSlash(filepath.Join(project, "Assets"))})
	_ = os.MkdirAll(filepath.Join(home, ".unity-mcp"), 0o755)
	_ = os.WriteFile(filepath.Join(home, ".unity-mcp", "unity-mcp-status-x.json"), status, 0o644)
	var mu sync.Mutex
	calls := &[]string{}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte(mcpHandshake + "\n"))
			payload, err := readFrame(bufio.NewReader(conn))
			if err == nil {
				var c struct {
					Type   string
					Params json.RawMessage
				}
				_ = json.Unmarshal(payload, &c)
				mu.Lock()
				*calls = append(*calls, c.Type)
				mu.Unlock()
				reply := `{"status":"success","result":{"ok":true}}`
				if len(handlers) > 0 {
					reply = handlers[0](c.Type, c.Params)
				} else if fakeUnityReply != nil {
					reply = fakeUnityReply(c.Type)
				}
				_ = writeFrame(conn, []byte(reply))
			}
			conn.Close()
		}
	}()
	return calls, func() { listener.Close() }
}

func TestAgentLoop(t *testing.T) {
	project := aiProject(t, map[string]string{"Assets/A.cs": "int x = 1"})
	calls, stop := fakeUnity(t, project)
	defer stop()
	step := 0
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		sent = append(sent, string(data))
		tool := func(name, args string) string {
			return fmt.Sprintf(`{"choices":[{"message":{"content":"","reasoning_content":"想一想","tool_calls":[{"id":"c%d","type":"function","function":{"name":%q,"arguments":%q}}]}}]}`, step, name, args)
		}
		step++
		switch step {
		case 1:
			_, _ = io.WriteString(w, tool("read_console", `{"action":"get"}`))
		case 2:
			_, _ = io.WriteString(w, tool("edit_script", `{"file":"Assets/A.cs","find":"int x = 1","replace":"int x = 1;","why":"补分号"}`))
		case 3:
			_, _ = io.WriteString(w, tool("manage_gameobject", `{"action":"delete","target":"Old"}`))
		case 4:
			_, _ = io.WriteString(w, tool("execute_code", `{"code":"x"}`))
		default:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"修好了"}}]}`)
		}
	}))
	defer server.Close()
	old := aiDeepSeekBase
	aiDeepSeekBase = server.URL
	defer func() { aiDeepSeekBase = old }()
	a := &desktopApp{dataDir: t.TempDir()}
	if err := a.saveAIProvider("deepseek", "sk-abcdefghijklmnop", "", false); err != nil {
		t.Fatal(err)
	}
	if err := a.startChat(project, "deepseek", "修报错"); err != nil {
		t.Fatal(err)
	}
	if a.startChat(project, "deepseek", "再来") == nil {
		t.Fatal("上一件事没做完时不能开新的")
	}
	j := a.aiJobFor(project)
	wait := func(status string) {
		t.Helper()
		for i := 0; i < 500; i++ {
			j.mu.Lock()
			now := j.status
			j.mu.Unlock()
			if now == status {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("等不到状态 %s", status)
	}
	wait("waiting")
	if len(*calls) != 1 || (*calls)[0] != "read_console" {
		t.Fatalf("删除在确认前不能执行：%v", *calls)
	}
	j.decide <- false
	wait("idle")
	if len(*calls) != 2 || (*calls)[1] != "vrc_avatar" {
		t.Fatalf("拒绝的和不开放的都不能到 Unity；改过东西，做完后自动检查一次：%v", *calls)
	}
	if data, _ := os.ReadFile(filepath.Join(project, "Assets", "A.cs")); string(data) != "int x = 1;" {
		t.Fatalf("脚本没改：%s", data)
	}
	if list := listAIBackups(a.aiBackupDir(project)); len(list) != 1 {
		t.Fatalf("改脚本要有备份：%+v", list)
	}
	if !strings.Contains(sent[1], "reasoning_content") {
		t.Fatal("DeepSeek 的思考内容要原样带回")
	}
	if !strings.Contains(sent[4], "这个工具不开放") {
		t.Fatal("不开放的工具要告诉 AI")
	}
	changed, last := 0, ""
	for _, e := range j.events {
		if e.Change {
			changed++
		}
		last = e.Text
	}
	if changed != 1 || last != "自动检查：没发现问题" || j.events[len(j.events)-2].Text != "修好了" {
		t.Fatalf("事件不对：%+v", j.events)
	}
}

func TestAgentStopAndGPTCalls(t *testing.T) {
	items, err := readGPTStream(strings.NewReader("data: {\"type\":\"response.output_item.done\",\"item\":{\"type\":\"function_call\",\"call_id\":\"a\",\"name\":\"read_console\",\"arguments\":\"{}\"}}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"output\":[]}}\n\n"))
	if err != nil || len(items) != 1 || items[0].CallID != "a" {
		t.Fatalf("GPT 的工具调用读不出来：%+v %v", items, err)
	}
	if _, err := readGPTStream(strings.NewReader("data: {\"type\":\"response.failed\"}\n\n")); err == nil {
		t.Fatal("失败事件要报错")
	}
}

func TestAIModelList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer sk-abcdefghijklmnop" {
			w.WriteHeader(401)
			return
		}
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"deepseek-v5-pro"},{"id":"deepseek-flash"},{"id":"claude-x"},{"id":"bad model deepseek"}]}`)
	}))
	defer server.Close()
	old := aiDeepSeekBase
	aiDeepSeekBase = server.URL
	defer func() { aiDeepSeekBase = old }()
	a := &desktopApp{dataDir: t.TempDir()}
	if list, current, err := a.aiModelList(context.Background(), "deepseek"); err != nil || current != "deepseek-v4-pro" || strings.Join(list, ",") != "deepseek-flash,deepseek-v4-pro" {
		t.Fatalf("没填 Key 时用内置列表：%v %s %v", list, current, err)
	}
	if err := a.saveAIProvider("deepseek", "sk-abcdefghijklmnop", "custom-model", false); err != nil {
		t.Fatal(err)
	}
	list, current, err := a.aiModelList(context.Background(), "deepseek")
	if err != nil || current != "custom-model" || strings.Join(list, ",") != "custom-model,deepseek-flash,deepseek-v4-pro,deepseek-v5-pro" {
		t.Fatalf("要合并服务商的列表、只留这家的模型、保留当前选的：%v %s %v", list, current, err)
	}
	if _, _, err := a.aiModelList(context.Background(), "nope"); err == nil {
		t.Fatal("没有这个服务商时要报错")
	}
}

func TestToolTitle(t *testing.T) {
	for _, c := range []struct {
		name  string
		args  map[string]any
		title string
		verb  string
	}{
		{"read_packages", nil, "查看工程装了哪些包", "read"},
		{"edit_script", map[string]any{"file": "Assets/Scripts/A.cs"}, "修改脚本 A.cs", "write"},
		{"manage_asset", map[string]any{"action": "search", "searchPattern": "Hair"}, "搜索资源 Hair", "read"},
		{"manage_gameobject", map[string]any{"action": "delete", "target": "Old"}, "删除物体 Old", "danger"},
		{"manage_components", map[string]any{"action": "add", "componentType": "BoxCollider"}, "添加组件 BoxCollider", "write"},
		{"manage_material", map[string]any{"action": "set_material_color", "materialPath": "Assets/M.mat"}, "修改材质颜色 M.mat", "write"},
	} {
		if title, verb := toolTitle(c.name, c.args); title != c.title || verb != c.verb {
			t.Errorf("%s：%s %s", c.name, title, verb)
		}
	}
}

func TestReadPackages(t *testing.T) {
	project := aiProject(t, map[string]string{"Packages/vpm-manifest.json": `{"locked":{"a.b":{"version":"1.2.3"}}}`, "ProjectSettings/ProjectVersion.txt": "m_EditorVersion: 2022.3.22f1\n"})
	out, err := readPackages(project)
	if err != nil || !strings.Contains(out, `"a.b":"1.2.3"`) || !strings.Contains(out, "2022.3.22f1") {
		t.Fatalf("读不到包：%s %v", out, err)
	}
}

// AI 反复做同一个调用时要让它停下，不能空转到步数上限。
func TestAgentStopsRepeatedCalls(t *testing.T) {
	project := aiProject(t, map[string]string{"Packages/vpm-manifest.json": `{"locked":{}}`})
	j := &aiJob{status: "running", decide: make(chan bool, 1)}
	a := &desktopApp{dataDir: t.TempDir()}
	last := ""
	for i := 0; i < 6; i++ {
		last = a.runCall(context.Background(), j, project, aiCall{Name: "read_packages", Args: "{}"})
	}
	if !strings.Contains(last, "重复多次") {
		t.Fatalf("没有拦下重复调用：%s", last)
	}
	if other := a.runCall(context.Background(), j, project, aiCall{Name: "read_compile_errors", Args: "{}"}); strings.Contains(other, "重复多次") {
		t.Fatalf("换别的调用要放行：%s", other)
	}
}

func TestDeepSeekStream(t *testing.T) {
	stream := strings.Join([]string{
		`: keep-alive`,
		`data: {"choices":[{"delta":{"reasoning_content":"想"}}]}`,
		`data: {"choices":[{"delta":{"reasoning_content":"一想"}}]}`,
		`data: {"choices":[{"delta":{"content":"我看看"}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"read_console","arguments":"{\"act"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"ion\":\"get\"}"}}]}}]}`,
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`, ``}, "\n")
	reply, err := readDeepSeekStream(strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	if reply.Text != "我看看" || len(reply.Calls) != 1 || reply.Calls[0].ID != "c1" || reply.Calls[0].Name != "read_console" || reply.Calls[0].Args != `{"action":"get"}` {
		t.Fatalf("拼回来不对：%+v", reply)
	}
	if !strings.Contains(string(reply.Raw), `"reasoning_content":"想一想"`) || !strings.Contains(string(reply.Raw), `"tool_calls"`) {
		t.Fatalf("下一轮要原样带回：%s", reply.Raw)
	}
	var netErr *aiNetError
	if _, err := readDeepSeekStream(strings.NewReader(`data: {"choices":[{"delta":{"content":"半"}}]}` + "\n")); !errors.As(err, &netErr) {
		t.Fatalf("没收到结束就断了，要算网络问题：%v", err)
	}
}

func TestAITurnRetriesNetworkErrors(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		if calls < 3 {
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"半"}}]}`+"\n")
			return
		}
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"好了"},"finish_reason":"stop"}]}`+"\n")
	}))
	defer server.Close()
	oldBase, oldDelay := aiDeepSeekBase, aiRetryDelay
	aiDeepSeekBase, aiRetryDelay = server.URL, time.Millisecond
	defer func() { aiDeepSeekBase, aiRetryDelay = oldBase, oldDelay }()
	reply, err := aiTurn(context.Background(), aiProviderRuntime{id: "deepseek", key: "k", model: "m"}, []aiMsg{{Role: "user", Text: "x"}})
	if err != nil || reply.Text != "好了" || calls != 3 {
		t.Fatalf("断线要重试：%v %+v %d 次", err, reply, calls)
	}
	calls = -100
	if _, err := aiTurn(context.Background(), aiProviderRuntime{id: "deepseek", key: "k", model: "m"}, nil); err == nil || !strings.Contains(err.Error(), "中途断开") {
		t.Fatalf("重试完还不行要说清原因：%v", err)
	}
	if calls != -97 {
		t.Fatalf("最多试 3 次：%d", calls)
	}
}

func TestStatusIsNotAChange(t *testing.T) {
	if !readOnlyCall("manage_packages", map[string]any{"action": "status"}) {
		t.Fatal("查询结果不算改动")
	}
	if readOnlyCall("manage_packages", map[string]any{"action": "add_package"}) {
		t.Fatal("装包算改动")
	}
}

// 自动检查发现问题：交回给 AI 一次（写明是程序发的），AI 再处理一轮；只检查一次，不来回打转
func TestAgentAutoCheck(t *testing.T) {
	project := aiProject(t, map[string]string{})
	calls, stop := fakeUnity(t, project)
	defer stop()
	fakeUnityReply = func(tool string) string {
		if tool == "vrc_avatar" {
			return `{"status":"success","result":{"success":true,"message":"发现 1 个问题","data":{"issues":[{"level":"error","kind":"pink_material","path":"Hair","text":"材质会显示粉色"}]}}}`
		}
		return `{"status":"success","result":{"ok":true}}`
	}
	defer func() { fakeUnityReply = nil }()
	step := 0
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		sent = append(sent, string(data))
		step++
		switch step {
		case 1:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"manage_gameobject","arguments":"{\"action\":\"modify\",\"target\":\"Hair\",\"setActive\":false}"}}]}}]}`)
		case 2:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"换好了"}}]}`)
		default:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"粉材质是原来就有的，不是这次改的"}}]}`)
		}
	}))
	defer server.Close()
	old := aiDeepSeekBase
	aiDeepSeekBase = server.URL
	defer func() { aiDeepSeekBase = old }()
	a := &desktopApp{dataDir: t.TempDir()}
	if err := a.saveAIProvider("deepseek", "sk-abcdefghijklmnop", "", false); err != nil {
		t.Fatal(err)
	}
	if err := a.startChat(project, "deepseek", "把头发停用"); err != nil {
		t.Fatal(err)
	}
	j := a.aiJobFor(project)
	for i := 0; i < 500; i++ {
		j.mu.Lock()
		done := j.status == "idle"
		j.mu.Unlock()
		if done {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Join(*calls, ",") != "manage_gameobject,vrc_avatar" {
		t.Fatalf("改完自动检查一次，AI 回完不再检查：%v", *calls)
	}
	if len(sent) != 3 || !strings.Contains(sent[2], "程序自动发的") || !strings.Contains(sent[2], "pink_material") {
		t.Fatalf("检查结果交回给 AI：%d", len(sent))
	}
	var checkEvent *aiEvent
	for i := range j.events {
		if strings.HasPrefix(j.events[i].Text, "自动检查") {
			checkEvent = &j.events[i]
		}
	}
	if checkEvent == nil || checkEvent.Text != "自动检查：1 个要解决的问题，0 个提醒" || !checkEvent.Failed || j.events[len(j.events)-1].Text != "粉材质是原来就有的，不是这次改的" {
		t.Fatalf("页面上显示检查结果：%+v", j.events)
	}
}
