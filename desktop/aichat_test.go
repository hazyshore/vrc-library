package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// 对话记录重开可恢复；新对话保留旧会话；停在半路的工具调用补上结果。
func TestAIChatPersist(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(t.TempDir(), "White Lily")
	a := &desktopApp{dataDir: dir}
	legacy := aiChatFile{
		Version: 1,
		Events:  []aiEvent{{Kind: "user", Text: "把报错修掉"}, {Kind: "text", Text: "修好了"}},
		History: []aiMsg{
			{Role: "user", Text: "把报错修掉"},
			{Role: "assistant", Text: "看看", Calls: []aiCall{{ID: "c1", Name: "read_console"}, {ID: "c2", Name: "read_file"}}, Usage: &aiTokenUsage{Input: 12000, Output: 345}},
			{Role: "tool", CallID: "c1", Text: "{}"},
		},
		Context: &aiContext{Used: 12345, Window: 1_000_000, Model: "deepseek-flash"},
	}
	if err := writeAIChat(a.aiChatPath(project), legacy); err != nil {
		t.Fatal(err)
	}

	b := &desktopApp{dataDir: dir}
	k := b.aiJobFor(strings.ToUpper(project)) // 大小写不同也是同一个工程
	if len(k.events) != 2 || k.events[1].Seq != 2 || k.events[1].Text != "修好了" || k.context == nil || k.context.Used != 12345 {
		t.Fatalf("重开后对话没读回来：%+v %+v", k.events, k.context)
	}
	if len(k.history) != 4 || k.history[3].CallID != "c2" || !strings.Contains(k.history[3].Text, "没有执行") {
		t.Fatalf("没执行的调用要补上结果：%+v", k.history)
	}
	if usage := summarizeAIUsage(k.usage); usage.Input != 12000 || usage.Output != 345 || usage.Unpriced != 1 {
		t.Fatalf("旧记录的 token 应保留，费用未计价：%+v", usage)
	}
	k.status = "running"
	if k.reset(false) == nil {
		t.Fatal("AI 在做事时不能开新对话")
	}
	k.status = "idle"
	oldID := k.sessionID
	if err := k.reset(false); err != nil || len(k.events) != 0 || len(k.history) != 0 || k.context != nil {
		t.Fatalf("新对话没清干净：%v", err)
	}
	if k.sessionID == oldID {
		t.Fatal("新会话需要独立编号")
	}
	if err := k.switchChat(oldID, false); err != nil || len(k.events) != 2 || k.context == nil {
		t.Fatalf("历史会话应可恢复：%v", err)
	}
}

func TestAIChatDraftOnlySessions(t *testing.T) {
	a := &desktopApp{dataDir: t.TempDir()}
	j := a.aiJobFor(t.TempDir())
	first := j.sessionID
	if err := j.reset(true); err != nil || j.sessionID == first {
		t.Fatalf("有草稿时新对话应有独立编号：%v", err)
	}
	second := j.sessionID
	if err := j.switchChat(first, true); err != nil {
		t.Fatal(err)
	}
	if err := j.switchChat(second, false); err != nil || j.sessionID != second {
		t.Fatalf("切换时也要保留只有草稿的会话：%v", err)
	}
}

// 用量：DeepSeek 流的最后一段带 usage（include_usage），GPT 的 response.completed 带 usage
func TestAIUsage(t *testing.T) {
	stream := `data: {"choices":[{"delta":{"content":"好"}}]}` + "\n\n" +
		`data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5000,"completion_tokens":300,"prompt_cache_hit_tokens":4000}}` + "\n\ndata: [DONE]\n\n"
	reply, err := readDeepSeekStream(strings.NewReader(stream))
	if err != nil || reply.Usage == nil || reply.Usage.Input != 5000 || reply.Usage.Output != 300 || reply.Usage.Cached != 4000 {
		t.Fatalf("DeepSeek 用量：%+v %v", reply.Usage, err)
	}
	if strings.Contains(string(reply.Raw), "usage") {
		t.Fatal("用量不能混进发回给服务商的消息")
	}
	_, usage, err := readGPTStreamUsage(strings.NewReader(`data: {"type":"response.completed","response":{"output":[],"usage":{"input_tokens":800,"output_tokens":90,"input_tokens_details":{"cached_tokens":100}}}}` + "\n\n"))
	if err != nil || usage == nil || usage.Input != 800 || usage.Output != 90 || usage.Cached != 100 {
		t.Fatalf("GPT 用量：%+v %v", usage, err)
	}
	if aiContextWindow("deepseek", "deepseek-flash") != 1_000_000 || aiContextWindow("gpt", "gpt-6.1-sol") != 0 {
		t.Fatal("上下文长度")
	}
}
