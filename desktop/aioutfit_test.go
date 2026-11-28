package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 穿衣服流程：全身照也当截图发给 AI；add_prefab / setup_outfit 算改动、capture 不算；recent_imports 列最近导入的（最近的在前）
func TestOutfitFlow(t *testing.T) {
	result := `{"status":"success","result":{"success":true,"data":{"image":"` + testShot + `","angle":"back","body":true}}}`
	if r, shot := faceShot("vrc_avatar", map[string]any{"action": "capture"}, result); shot != testShot || strings.Contains(r, "base64") {
		t.Fatalf("全身照要取出来单独发：%s %s", r, shot)
	}
	if _, shot := faceShot("vrc_avatar", map[string]any{"action": "info"}, result); shot != "" {
		t.Fatal("别的动作不算截图")
	}
	for action, ro := range map[string]bool{"capture": true, "menu": true, "add_prefab": false, "setup_outfit": false, "add_toggle": false} {
		if readOnlyCall("vrc_avatar", map[string]any{"action": action}) != ro {
			t.Fatalf("%s 只读应是 %v", action, ro)
		}
	}
	if classifyTool("vrc_avatar", map[string]any{"action": "setup_outfit"}) != "auto" || classifyTool("vrc_avatar", map[string]any{"action": "set_wd"}) != "confirm" {
		t.Fatal("setup_outfit 自动、set_wd 要确认")
	}
	if bodyAngleName("back") != "背面" || bodyAngleName("") != "正面" {
		t.Fatal("角度名")
	}

	a := &desktopApp{dataDir: t.TempDir()}
	project := filepath.Join(t.TempDir(), "White Lily")
	a.addHistory(project, importRecord{Item: "old", Title: "旧裙子", File: "Skirt.unitypackage", Time: time.Now().Add(-time.Hour).Unix(), How: "launch"})
	a.addHistory(project, importRecord{Item: "new", Title: "女仆装", File: "Maid.unitypackage", Time: time.Now().Unix(), How: "dialog"})
	var got struct {
		Imports []struct{ Title, Item, How string }
	}
	if json.Unmarshal([]byte(a.recentImports(project)), &got) != nil || len(got.Imports) != 2 || got.Imports[0].Title != "女仆装" || !strings.Contains(got.Imports[0].How, "导入窗口") {
		t.Fatalf("最近导入：%s", a.recentImports(project))
	}

	// AI 回复里的素材链接：只问素材库地址
	nas := httptest.NewServer(http.NotFoundHandler())
	defer nas.Close()
	base := nas.URL + "/lib/"
	a.cfg = config{Mode: "server", Server: base, MatchTokens: map[string]*matchCred{base: {Token: "vm_x", Expires: time.Now().Add(time.Hour).Unix()}}}
	a.current = base
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/api/ai/booth-items?ids=", nil))
	if !strings.Contains(w.Body.String(), `"server":"`+base+`"`) {
		t.Fatalf("要回素材库地址：%s", w.Body.String())
	}
}

func TestAssemblyInAIConversation(t *testing.T) {
	project := aiProject(t, map[string]string{"Packages/manifest.json": "{}"})
	a := &desktopApp{dataDir: t.TempDir()}
	if _, err := a.execTool(project, "vrc_assembly", map[string]any{"action": "catalog"}); err == nil || !strings.Contains(err.Error(), "安装或更新") {
		t.Fatalf("必须提示旧工程安装或更新 AI 工具：%v", err)
	}
	if err := installMCP(project); err != nil {
		t.Fatal(err)
	}
	const stamp = "37f7283ad8a7afb2748b3a0d281c42a0"
	const plan = `"avatar":-421,"items":[{"path":"Assets/Orion/Skirt.prefab","kind":"outfit"},{"path":"Assets/Orion/Bag.prefab","kind":"accessory","mount":"RightHand"}],"menu":true`
	actions := make(chan string, 8)
	_, stop := fakeUnity(t, project, func(name string, params json.RawMessage) string {
		var args struct {
			Action, Stamp string
			Avatar        int
			Items         []struct{ Path, Kind, Mount string }
			Menu          bool
		}
		if err := json.Unmarshal(params, &args); err != nil || name != "vrc_assembly" {
			t.Errorf("传给 Unity 的装配请求有误：%s %s", name, params)
		}
		actions <- args.Action
		if args.Action == "catalog" {
			return `{"status":"success","result":{"success":true,"data":{"avatars":[{"id":-421,"name":"Orion"}],"prefabs":[{"path":"Assets/Orion/Skirt.prefab"},{"path":"Assets/Orion/Bag.prefab"}]}}}`
		}
		if args.Avatar != -421 || !args.Menu || len(args.Items) != 2 || args.Items[0].Path != "Assets/Orion/Skirt.prefab" || args.Items[1].Mount != "RightHand" {
			t.Errorf("预检和执行要带同一个模型、两件素材、挂点和开关：%s", params)
		}
		switch args.Action {
		case "preview":
			return `{"status":"success","result":{"success":true,"data":{"stamp":"` + stamp + `","entries":[{"name":"Skirt","status":"skipped"},{"name":"Bag","status":"ready"}]}}}`
		case "apply":
			if args.Stamp != stamp {
				t.Errorf("没有把预检 stamp 原样带回 Unity：%s", params)
			}
			return `{"status":"success","result":{"success":true,"data":{"applied":1,"entries":[{"name":"Skirt","status":"skipped"},{"name":"Bag","status":"done"}],"report":{"summary":"Orion 检查无异常"}}}}`
		default:
			return `{"status":"error"}`
		}
	})
	defer stop()
	const request = "给 Orion 装上裙子和包，包挂右手，分别加开关"
	const answer = "已装上右手的包，裙子已存在。Orion 检查无异常。"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
			Tools    []struct {
				Function struct {
					Name       string
					Parameters json.RawMessage
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) < 2 {
			t.Errorf("会话请求无效：%v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		tool := func(action, args string) {
			fmt.Fprintf(w, `{"choices":[{"message":{"tool_calls":[{"id":%q,"type":"function","function":{"name":"vrc_assembly","arguments":%q}}]}}]}`, action, args)
		}
		msg := body.Messages[len(body.Messages)-1]
		switch {
		case msg.Role == "user" && msg.Content == request:
			found := false
			for _, entry := range body.Tools {
				f := entry.Function
				if f.Name == "vrc_assembly" && strings.Contains(string(f.Parameters), `"type":"integer"`) && strings.Contains(string(f.Parameters), `"required":["path","kind"]`) {
					found = true
				}
			}
			if !found || !strings.Contains(body.Messages[0].Content, "catalog → preview → apply") {
				t.Error("会话没有收到装配工具定义和调用说明")
			}
			tool("catalog", `{"action":"catalog","query":"Orion"}`)
		case msg.Role == "tool" && strings.Contains(msg.Content, `"id":-421`):
			tool("preview", `{"action":"preview",`+plan+`}`)
		case msg.Role == "tool" && strings.Contains(msg.Content, stamp):
			tool("apply", `{"action":"apply",`+plan+`,"stamp":"`+stamp+`"}`)
		case msg.Role == "tool" && strings.Contains(msg.Content, `"status":"skipped"`) && strings.Contains(msg.Content, "Orion 检查无异常"):
			fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, answer)
		default:
			t.Errorf("AI 没收到预期的会话或 Unity 结果：%+v", msg)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"unexpected"}}]}`)
		}
	}))
	defer server.Close()
	old := aiDeepSeekBase
	aiDeepSeekBase = server.URL
	defer func() { aiDeepSeekBase = old }()
	j := &aiJob{history: []aiMsg{{Role: "user", Text: request}}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.runAgent(ctx, j, aiProviderRuntime{id: "deepseek", key: "test", model: "mock"}, project); err != nil {
		t.Fatal(err)
	}
	var got []string
	for len(actions) != 0 {
		got = append(got, <-actions)
	}
	if strings.Join(got, ",") != "catalog,preview,apply" {
		t.Fatalf("应通过会话执行三步并只检查选定模型：%v", got)
	}
	if len(j.events) != 4 || j.events[0].Verb != "read" || j.events[1].Verb != "read" || j.events[2].Verb != "write" || !j.events[2].Change || j.events[2].Failed || j.events[3].Text != answer {
		t.Fatalf("装配工具步骤和回复未正确回到会话：%+v", j.events)
	}
}
