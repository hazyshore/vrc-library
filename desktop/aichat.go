package main

// AI 改模的对话记录存到桌面版数据目录（ai-chats/<工程路径的摘要>.json），关掉桌面版再打开、换工程再切回来都还在，
// 接着说话时 AI 也记得前面聊过什么。「新对话」保存上一份会话，再清空当前上下文。
// 每一步（工具结果接上之后）和每次结束存一次；存的是给页面看的事件和发给 AI 的历史（含附图，所以可能有几 MB）。

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const aiChatMaxFile = 64 << 20 // 读的时候最多读这么大，再大当坏文件

type aiChatFile struct {
	Version int             `json:"version"`
	Project string          `json:"project"`
	Events  []aiEvent       `json:"events"`
	History []aiMsg         `json:"history"`
	Changed int             `json:"changed"`
	Context *aiContext      `json:"context,omitempty"`
	ID      string          `json:"id,omitempty"`
	Created int64           `json:"created,omitempty"`
	Updated int64           `json:"updated,omitempty"`
	Usage   []aiUsageRecord `json:"usage,omitempty"`
}

type aiSessionInfo struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Updated  int64           `json:"updated"`
	Messages int             `json:"messages"`
	Model    string          `json:"model,omitempty"`
	Usage    []aiUsageRecord `json:"usage,omitempty"`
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
	j.sessionID, j.created = rand.Text(), time.Now().Unix()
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
	j.restoreChat(f)
	if j.updated == 0 {
		j.updated = info.ModTime().Unix()
	}
}

// save：写到临时文件再改名，写到一半关掉也不会坏
func (j *aiJob) save() {
	if j.file == "" {
		return
	}
	j.fileMu.Lock()
	defer j.fileMu.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	j.updated = time.Now().Unix()
	_ = writeAIChat(j.file, j.snapshotChat())
}

// reset：保存当前会话后开始新对话。
func (j *aiJob) reset(hasDraft bool) error {
	j.fileMu.Lock()
	defer j.fileMu.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status != "idle" {
		return errors.New("AI 还在做事，先停止再开始新对话")
	}
	if !hasDraft && len(j.events) == 0 && len(j.history) == 0 {
		return nil
	}
	if err := j.archiveChat(hasDraft); err != nil {
		return err
	}
	f := aiChatFile{Version: 1, ID: rand.Text(), Created: time.Now().Unix(), Updated: time.Now().Unix()}
	if j.file != "" {
		if err := writeAIChat(j.file, f); err != nil {
			return err
		}
	}
	j.restoreChat(f)
	return nil
}

func (j *aiJob) snapshotChat() aiChatFile {
	return aiChatFile{Version: 1, ID: j.sessionID, Created: j.created, Updated: j.updated,
		Events: j.events, History: j.history, Changed: j.changed, Context: j.context, Usage: j.usage}
}

func (j *aiJob) restoreChat(f aiChatFile) {
	if validChatID(f.ID) {
		j.sessionID = f.ID
	}
	if f.Created != 0 {
		j.created = f.Created
	}
	j.updated = f.Updated
	j.events, j.history, j.changed, j.context, j.usage = f.Events, fillMissingResults(f.History), f.Changed, f.Context, f.Usage
	j.last, j.repeats, j.shots, j.refBox = "", 0, nil, nil
	// 升级前已经保存的用量也列入累计，旧记录没有价格和请求时间。
	if j.usage == nil {
		for _, msg := range j.history {
			if msg.Role == "assistant" {
				j.usage = append(j.usage, aiUsageRecord{Tokens: msg.Usage})
			}
		}
	}
}

func writeAIChat(file string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".chat-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

func chatSummary(f aiChatFile) aiSessionInfo {
	info := aiSessionInfo{ID: f.ID, Title: "新对话", Updated: f.Updated, Usage: f.Usage}
	for _, event := range f.Events {
		if event.Kind == "user" {
			if info.Messages == 0 {
				line, _, _ := strings.Cut(strings.TrimSpace(event.Text), "\n")
				info.Title = clip(line, 60)
			}
			info.Messages++
		}
	}
	if f.Context != nil {
		info.Model = f.Context.Model
	} else if len(f.Usage) > 0 {
		info.Model = f.Usage[len(f.Usage)-1].Model
	}
	return info
}

func (j *aiJob) archiveChat(hasDraft bool) error {
	if j.file == "" || !hasDraft && len(j.events) == 0 && len(j.history) == 0 {
		return nil
	}
	f := j.snapshotChat()
	if !validChatID(f.ID) {
		return errors.New("会话编号无效")
	}
	dir := strings.TrimSuffix(j.file, ".json")
	if err := writeAIChat(filepath.Join(dir, f.ID+".json"), f); err != nil {
		return err
	}
	return writeAIChat(filepath.Join(dir, f.ID+".meta.json"), chatSummary(f))
}

func validChatID(id string) bool {
	return len(id) == 26 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func (j *aiJob) sessionsLocked() []aiSessionInfo {
	sessions := []aiSessionInfo{chatSummary(j.snapshotChat())}
	if j.file == "" {
		return sessions
	}
	dir := strings.TrimSuffix(j.file, ".json")
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".meta.json") {
			continue
		}
		id := strings.TrimSuffix(file.Name(), ".meta.json")
		if !validChatID(id) || id == j.sessionID {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		var info aiSessionInfo
		if err == nil && json.Unmarshal(data, &info) == nil && info.ID == id {
			sessions = append(sessions, info)
		}
	}
	sort.SliceStable(sessions, func(a, b int) bool { return sessions[a].Updated > sessions[b].Updated })
	return sessions
}

func (j *aiJob) switchChat(id string, hasDraft bool) error {
	j.fileMu.Lock()
	defer j.fileMu.Unlock()
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status != "idle" {
		return errors.New("AI 还在做事，先停止再切换会话")
	}
	if id == j.sessionID {
		return nil
	}
	if !validChatID(id) || j.file == "" {
		return errors.New("会话不存在")
	}
	path := filepath.Join(strings.TrimSuffix(j.file, ".json"), id+".json")
	info, err := os.Stat(path)
	if err != nil || info.Size() > aiChatMaxFile {
		return errors.New("会话无法读取")
	}
	data, err := os.ReadFile(path)
	var f aiChatFile
	if err != nil || json.Unmarshal(data, &f) != nil || f.Version != 1 || f.ID != id {
		return errors.New("会话无法读取")
	}
	if err := j.archiveChat(hasDraft); err != nil {
		return err
	}
	if err := writeAIChat(j.file, f); err != nil {
		return err
	}
	j.restoreChat(f)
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
