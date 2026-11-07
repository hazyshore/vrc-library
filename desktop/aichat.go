package main

// AI 改模的对话记录存到桌面版数据目录（ai-chats/<工程路径的摘要>.json），关掉桌面版再打开、换工程再切回来都还在，
// 接着说话时 AI 也记得前面聊过什么。「新对话」清掉。
// 每一步（工具结果接上之后）和每次结束存一次；存的是给页面看的事件和发给 AI 的历史（含附图，所以可能有几 MB）。

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const aiChatMaxFile = 64 << 20 // 读的时候最多读这么大，再大当坏文件

type aiChatFile struct {
	Version int        `json:"version"`
	Project string     `json:"project"`
	Events  []aiEvent  `json:"events"`
	History []aiMsg    `json:"history"`
	Changed int        `json:"changed"`
	Context *aiContext `json:"context,omitempty"`
}

func (a *desktopApp) aiChatPath(project string) string {
	if a.dataDir == "" {
		return ""
	}
	sum := sha1.Sum([]byte(strings.ToLower(filepath.Clean(project))))
	return filepath.Join(a.dataDir, "ai-chats", hex.EncodeToString(sum[:10])+".json")
}

// load：读存下来的对话（没有、读不懂就当新对话）
func (j *aiJob) load() {
	if j.file == "" {
		return
	}
	info, err := os.Stat(j.file)
	if err != nil || info.Size() > aiChatMaxFile {
		return
	}
	data, err := os.ReadFile(j.file)
	if err != nil {
		return
	}
	var f aiChatFile
	if json.Unmarshal(data, &f) != nil || f.Version != 1 {
		return
	}
	for i := range f.Events {
		f.Events[i].Seq = i + 1
	}
	j.events, j.history, j.changed, j.context = f.Events, fillMissingResults(f.History), f.Changed, f.Context
}

// save：写到临时文件再改名，写到一半关掉也不会坏
func (j *aiJob) save() {
	if j.file == "" {
		return
	}
	j.mu.Lock()
	f := aiChatFile{Version: 1, Events: j.events, History: j.history, Changed: j.changed, Context: j.context}
	data, err := json.Marshal(f)
	j.mu.Unlock()
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(j.file), 0o700) != nil {
		return
	}
	tmp := j.file + ".tmp"
	if os.WriteFile(tmp, data, 0o600) != nil {
		return
	}
	_ = os.Rename(tmp, j.file)
}

// reset：开始新对话。AI 正在做事时不行
func (j *aiJob) reset() error {
	j.mu.Lock()
	if j.status != "idle" {
		j.mu.Unlock()
		return errors.New("AI 还在做事，先停止再开始新对话")
	}
	j.events, j.history, j.changed, j.context = nil, nil, 0, nil
	j.last, j.repeats, j.shots, j.refBox = "", 0, nil, nil
	j.mu.Unlock()
	if j.file != "" {
		_ = os.Remove(j.file)
	}
	return nil
}

// fillMissingResults：AI 一次要调几个工具、做到一半被停止（或桌面版被关掉）时，后面没执行的调用没有结果，
// 服务商会因为「调用没有对应结果」拒绝整段历史。给缺的补一条「没执行」的结果。
func fillMissingResults(history []aiMsg) []aiMsg {
	out := make([]aiMsg, 0, len(history))
	for i := 0; i < len(history); i++ {
		m := history[i]
		out = append(out, m)
		if m.Role != "assistant" || len(m.Calls) == 0 {
			continue
		}
		have := map[string]bool{}
		for k := i + 1; k < len(history) && history[k].Role == "tool"; k++ {
			have[history[k].CallID] = true
			out = append(out, history[k])
			i = k
		}
		for _, c := range m.Calls {
			if !have[c.ID] {
				out = append(out, aiMsg{Role: "tool", CallID: c.ID, Text: `{"error":"上次停止了，这一步没有执行"}`})
			}
		}
	}
	return out
}
