package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInboxAIUsesPathsAndModelConstraint(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "单模型适配 Single/Salt/贴图 Texture/a.zip",
		"单模型适配 Single/Sio/贴图 Texture/b.zip", "衣服/Coat.zip",
		"未整理/Salt Makeup.zip", "未整理/Unknown.zip")
	lib := newTestLibrary(t, root)
	defer func() {
		aiSuggest.Lock()
		aiSuggest.m = map[string]aiSuggestion{}
		aiSuggest.job = nil
		aiSuggest.Unlock()
	}()
	in := lib.suggestInputs()
	nodes := in.inboxTargets("0/未整理")
	item := findItem(t, lib, "Salt Makeup")
	var targets []aiTarget
	for _, node := range nodes {
		copy := *node
		copy.Name = strings.SplitN(node.Path, "/", 2)[1]
		targets = append(targets, aiTarget{node: &copy})
	}
	wrong := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(data), "单模型适配 Single/Salt/贴图 Texture") {
			t.Error("AI 应收到完整目标路径")
		}
		model := "Salt"
		if wrong {
			model = "Sio"
		}
		reply := `{"results":[{"id":1,"category":"单模型适配 Single/` + model + `/贴图 Texture","confidence":0.95,"reason":"妆容"}]}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": reply}}}})
	}))
	defer server.Close()
	old := assistantBase
	assistantBase = server.URL
	defer func() { assistantBase = old }()
	batch := []aiCandidate{{item: item, allowed: in.inboxAllowed(item, nodes)}}
	got, err := aiClassify(context.Background(), assistantConfig{Key: "test"}, targets, batch)
	if err != nil || len(got) != 0 {
		t.Fatalf("应拒绝把 Salt 分到 Sio：%v %v", got, err)
	}
	wrong = false
	got, err = aiClassify(context.Background(), assistantConfig{Key: "test"}, targets, batch)
	if err != nil || got[item.ID].Path != "0/单模型适配 Single/Salt/贴图 Texture" {
		t.Fatalf("Salt 结果：%v %v", got, err)
	}
	aiSuggest.m[item.ID] = aiSuggestion{dir: "0/未整理", s: got[item.ID]}
	if len(aiSuggestionFor(item)) != 1 {
		t.Fatal("未整理里的 AI 结果必须可见")
	}
	os.WriteFile(lib.dataPath("assistant.json"), []byte(`{"key":"test"}`), 0o600)
	w := httptest.NewRecorder()
	lib.handleSuggestions(w, httptest.NewRequest("GET", "/api/suggestions?dir=0/未整理", nil))
	if !strings.Contains(w.Body.String(), `"ready":true`) {
		t.Fatal("未整理的 AI 按钮应可用", w.Body.String())
	}
	job, err := lib.startAISuggest("0/未整理", "boss", nil)
	if err != nil || job.Total != 2 {
		t.Fatalf("应启动跨目录 AI 整理：%+v %v", job, err)
	}
	for i := 0; i < 200 && aiSuggestStatus().Running; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if aiSuggestStatus().Running || aiSuggestStatus().Error != "" {
		t.Fatal(aiSuggestStatus())
	}
}

// AI 兜底：只问这一层没分、算法也没给建议的；用能看图的模型、要 JSON；把握不够和不存在的子分类不要；
// 结果和算法的建议一起出现在「按建议整理」里，标 AI，素材挪走后就不算了
func TestSuggestAI(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "发型 Hair/双马尾/Twin A.zip", "发型 Hair/双马尾/Twin B.zip", "发型 Hair/单马尾/Pony A.zip", "发型 Hair/单马尾/Pony B.zip",
		"发型 Hair/kururi.zip", "发型 Hair/mystery.zip", "发型 Hair/weird.zip")
	lib := newTestLibrary(t, root)
	defer func() {
		aiSuggest.Lock()
		aiSuggest.m = map[string]aiSuggestion{}
		aiSuggest.job = nil
		aiSuggest.Unlock()
	}()
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		sent = string(data)
		// 第 1 个给单马尾，第 2 个把握不够，第 3 个写了不存在的分类
		reply := `{"results":[{"id":1,"category":"单马尾","confidence":0.9,"reason":"文件名像马尾"},{"id":"2","category":"双马尾","confidence":0.3,"reason":"猜的"},{"id":3,"category":"短发","confidence":0.9,"reason":"x"}]}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "```json\n" + reply + "\n```"}}}})
	}))
	defer server.Close()
	old := assistantBase
	assistantBase = server.URL
	defer func() { assistantBase = old }()

	dir := "0/发型 Hair"
	if _, err := lib.startAISuggest(dir, "boss", nil); err == nil || !strings.Contains(err.Error(), "Key") {
		t.Fatalf("没填 Key 时不能用：%v", err)
	}
	os.WriteFile(lib.dataPath("assistant.json"), []byte(`{"key":"sk-test"}`), 0o600)
	lib.assistant.Lock()
	lib.assistant.loaded = false
	lib.assistant.Unlock()
	job, err := lib.startAISuggest(dir, "boss", nil)
	if err != nil || job.Total != 3 {
		t.Fatalf("三个没分的素材交给 AI：%+v %v", job, err)
	}
	for i := 0; i < 200 && aiSuggestStatus().Running; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if st := aiSuggestStatus(); st.Error != "" || st.Done != 3 || st.Given != 1 {
		t.Fatalf("进度：%+v", st)
	}
	for _, want := range []string{`"model":"deepseek-flash"`, `"json_object"`, "单马尾", "双马尾", "kururi", "Pony A"} {
		if !strings.Contains(sent, want) {
			t.Fatalf("发给 AI 的内容里应有 %s：%s", want, sent)
		}
	}
	if strings.Contains(sent, "Twin A.zip") {
		t.Fatal("已经分好的素材不用再问，只拿来当例子（例子用标题）")
	}
	w := httptest.NewRecorder()
	lib.handleSuggestions(w, httptest.NewRequest("GET", "/api/suggestions?dir="+strings.ReplaceAll(dir, " ", "%20"), nil))
	var out struct {
		Items []struct {
			Title  string
			Target suggestion
		}
		Pending int
		AI      struct{ Ready bool }
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if len(out.Items) != 1 || !out.Items[0].Target.AI || out.Items[0].Target.Name != "单马尾" || !strings.HasPrefix(out.Items[0].Target.Why[0], "AI：") || out.Pending != 2 || !out.AI.Ready {
		t.Fatalf("AI 的建议放进按建议整理：%s", w.Body.String())
	}
	item := findItem(t, lib, out.Items[0].Title)
	moved := *item
	moved.Dir = "发型 Hair/单马尾"
	if aiSuggestionFor(&moved) != nil {
		t.Fatal("素材挪走后 AI 建议不算了")
	}
}

// 导出整理数据：只有管理员能下；导出的文件本地评估工具（suggest_eval_test.go）能直接读回来
func TestSuggestExport(t *testing.T) {
	lib := extensionFixture(t)
	if w := extensionCall(t, lib, roleMember, "/api/suggest-export"); w.Code != 403 {
		t.Fatal("成员不能导出", w.Code)
	}
	w := extensionCall(t, lib, "boss", "/api/suggest-export")
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/gzip" {
		t.Fatal(w.Code, w.Body.String())
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "vrc-suggest-items-x.json.gz"), w.Body.Bytes(), 0o644)
	os.WriteFile(filepath.Join(dir, "vrc-library-backup-x.json.gz"), gzipBytes(t, `{"settings":{},"booth":{}}`), 0o644)
	back := loadEvalLibrary(t, dir)
	if len(back.index.Items) != len(lib.index.Items) || back.tree == nil || len(back.tree.Children) != 1 {
		t.Fatalf("读回来的素材数不对：%d / %d", len(back.index.Items), len(lib.index.Items))
	}
}

func gzipBytes(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write([]byte(s))
	z.Close()
	return b.Bytes()
}
