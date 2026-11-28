package main

import (
	"bufio"
	"encoding/json"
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

const testShot = "data:image/jpeg;base64,/9j/AAAA"

// 假 Unity 的 vrc_face：list 返回两个形态键，set 记下数值，capture 返回一张图
func fakeFaceUnity(t *testing.T, project string) (*[]map[string]any, func()) {
	return fakeFaceUnityWithList(t, project, `{"status":"success","result":{"success":true,"data":{"avatar":"Manuka","mesh":"Manuka/Body","total":2,"adjustable":2,"matched":2,"returned":2,"hasMore":false,"blendShapes":[{"name":"eye_big","weight":0},{"name":"chin","weight":20}]}}}`)
}

func fakeFaceUnityWithList(t *testing.T, project, list string) (*[]map[string]any, func()) {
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
	calls := &[]map[string]any{}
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
					Params map[string]any
				}
				_ = json.Unmarshal(payload, &c)
				mu.Lock()
				*calls = append(*calls, c.Params)
				mu.Unlock()
				reply := `{"status":"success","result":{"success":true}}`
				switch c.Params["action"] {
				case "list":
					reply = list
				case "set":
					reply = `{"status":"success","result":{"success":true,"data":{"applied":1,"unknown":[]}}}`
				case "capture":
					reply = `{"status":"success","result":{"success":true,"data":{"image":"` + testShot + `","angle":"front"}}}`
				}
				_ = writeFrame(conn, []byte(reply))
			}
			conn.Close()
		}
	}()
	return calls, func() { listener.Close() }
}

func TestFaceListCompleteness(t *testing.T) {
	for _, tc := range []struct{ name, list, want string }{
		{"legacy", `{"data":{"avatar":"Fixture","blendShapes":[]}}`, faceUpdateMessage},
		{"oversize", `{"data":{"hasMore":true,"blendShapes":["` + strings.Repeat("x", aiFaceResult) + `"]}}`, "更小的 limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			calls, stop := fakeFaceUnityWithList(t, project, tc.list)
			defer stop()
			result, err := execFaceTool(project, map[string]any{"action": "list", "offset": 500})
			if result != "" || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("不完整清单应说明如何补查：%v %s", err, result)
			}
			if tc.name == "legacy" {
				_, err = execFaceTool(project, map[string]any{"action": "set", "weights": map[string]int{"chin": 0}})
				if err == nil || len(*calls) != 2 || (*calls)[1]["action"] != "list" || (*calls)[1]["all_weights"] != true {
					t.Fatal("不能用旧工具的不完整清单做撤销快照或写入模型")
				}
			}
		})
	}
}

// 一轮捏脸：参考图跟着用户消息发、自动换成能看图的模型；拍的截图从工具结果里拿出来作为下一条用户消息；
// 「退回捏脸前」把第一次读到的数值写回去
func TestAIFaceLoop(t *testing.T) {
	project := aiProject(t, map[string]string{"Assets/A.cs": "x"})
	calls, stop := fakeFaceUnity(t, project)
	defer stop()
	var mu sync.Mutex
	var sent []string
	step := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(data))
		step++
		n := step
		mu.Unlock()
		tool := func(args string) string {
			return fmt.Sprintf(`{"choices":[{"message":{"content":"","tool_calls":[{"id":"c%d","type":"function","function":{"name":"vrc_face","arguments":%q}}]}}]}`, n, args)
		}
		switch n {
		case 1:
			_, _ = io.WriteString(w, tool(`{"action":"list"}`))
		case 2:
			_, _ = io.WriteString(w, tool(`{"action":"set","weights":{"eye_big":60}}`))
		case 3:
			_, _ = io.WriteString(w, tool(`{"action":"capture"}`))
		default:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"眼睛调大了"}}]}`)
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
	ref := "data:image/png;base64,iVBORw0KGgo="
	if err := a.startChat(project, "deepseek", "照这张图捏脸", ref); err != nil {
		t.Fatal(err)
	}
	j := a.aiJobFor(project)
	for i := 0; i < 500; i++ {
		j.mu.Lock()
		idle := j.status == "idle" && len(j.events) > 1
		j.mu.Unlock()
		if idle {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	first, last := sent[0], sent[len(sent)-1]
	mu.Unlock()
	if !strings.Contains(first, `"model":"deepseek-flash"`) || !strings.Contains(first, `"image_url":{"url":"`+ref+`"}`) {
		t.Fatalf("参考图要放进用户消息并换成能看图的模型：%s", first)
	}
	if !strings.Contains(last, testShot) || strings.Contains(last, `"content":"{\"status\":\"success\",\"result\":{\"success\":true,\"data\":{\"image\"`) {
		t.Fatalf("截图要作为用户消息发回，不留在工具结果里：%s", last)
	}
	j.mu.Lock()
	events := append([]aiEvent(nil), j.events...)
	j.mu.Unlock()
	face := faceSessionFor(project)
	shots := 0
	for _, e := range events {
		if e.Kind == "shot" && e.Image == testShot {
			shots++
		}
		if e.Kind == "tool" && strings.Contains(e.Detail, "base64") {
			t.Fatalf("步骤详情里不要有整张图：%+v", e)
		}
	}
	if events[0].Kind != "user" || events[0].Image != ref || shots != 1 {
		t.Fatalf("页面要能显示参考图和截图：%+v", events)
	}
	if face.avatar != "Manuka" || face.before["chin"] != 20 || !face.changed() || len(face.rounds) != 1 || face.rounds[0].By != "ai" || face.rounds[0].Weights["chin"] != 20 {
		t.Fatalf("要记下捏脸前的数值和 AI 拍的这一轮：%+v", face)
	}
	if err := a.restoreFace(project); err != nil {
		t.Fatal(err)
	}
	restore := (*calls)[len(*calls)-1]
	weights, _ := restore["weights"].(map[string]any)
	if restore["action"] != "set" || restore["target"] != "Manuka" || weights["eye_big"] != float64(0) || weights["chin"] != float64(20) {
		t.Fatalf("退回时写回原来的数值：%+v", restore)
	}
	if a.restoreFace(project) == nil {
		t.Fatal("退回过以后没有可退的了")
	}
}

func TestAIImagesKeptAndChecked(t *testing.T) {
	history := []aiMsg{{Role: "user", Images: []string{"ref"}}, {Role: "user", Images: []string{"s1"}, Shot: true}, {Role: "assistant"}, {Role: "user", Images: []string{"s2"}, Shot: true}, {Role: "user", Images: []string{"s3"}, Shot: true}}
	kept := aiImagesKept(history)
	if !kept[0] || kept[1] || kept[2] || !kept[3] || !kept[4] {
		t.Fatalf("参考图都留，截图只留最近两张：%v", kept)
	}
	if checkImages([]string{"data:image/png;base64,AAAA"}) != nil || checkImages([]string{"http://x/a.png"}) == nil || checkImages([]string{"data:image/svg+xml;base64,AAAA"}) == nil || checkImages([]string{"a", "b", "c"}) == nil {
		t.Fatal("只收 data URL 形式的常见图片，最多 2 张")
	}
	if r, shot := faceShot("vrc_face", map[string]any{"action": "list"}, `{"data":{"image":"`+testShot+`"}}`); shot != "" || !strings.Contains(r, "image") {
		t.Fatal("只有 capture 才取图")
	}
}

// 工程里装的 AI 工具是旧版（白名单不一样）时提示更新，重新安装后就不提示了
func TestMCPOutdated(t *testing.T) {
	project := aiProject(t, map[string]string{"Packages/vpm-manifest.json": "{}"})
	if mcpOutdated(project) {
		t.Fatal("没装时不算旧版")
	}
	if err := installMCP(project); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(project, "Packages", mcpName, filepath.FromSlash(mcpMarker))
	if mcpOutdated(project) {
		t.Fatal("刚装的不是旧版")
	}
	_ = os.WriteFile(marker, []byte("old"), 0o644)
	if !mcpOutdated(project) {
		t.Fatal("白名单不一样时是旧版")
	}
	if err := installMCP(project); err != nil || mcpOutdated(project) {
		t.Fatal("更新后不再提示", err)
	}
}
