package main

// AI 改模 · 报错检查（轮盘「AI改模」→ /ai，页面 ai.html）：
// Unity 插件收集报错（AiDiagnostics.cs，写 Library/VrcLibrary/ai-issues.json），桌面版带上相关脚本直接问 GPT / DeepSeek，
// 改动由用户逐项确认后由桌面版备份并写入。全程不经过 NAS。
//
// 改文件放在桌面版而不是插件里：工程有编译错误时 Unity 可能进安全模式，插件不运行，这正是最需要修的时候。
// 同样的原因，插件没响应时从 Unity 的 Editor.log 读编译错误。
//
//	GET  /ai                                  页面
//	GET  /api/ai/config                       {providers: {gpt: {hasKey, model}, deepseek: {...}}}（不返回 Key）
//	POST /api/ai/config {provider, key, model, clear}
//	GET  /api/ai/models?provider=             {models, current}（向服务商查，查不到用内置列表）
//	POST /api/ai/scan {path}                  请插件重新收集；返回 {scan, plugin}
//	GET  /api/ai/state?path=&scan=            {issues, source, done, unityOpen, plugin}
//	POST /api/ai/analyze {path, issue, provider}   {cause, confidence, explanation, steps, edits}
//	POST /api/ai/apply {path, issue, file, find, replace, why}   备份后写入一处改动
//	GET  /api/ai/backups?path=                改动记录
//	POST /api/ai/restore {path, id}           恢复一处改动
//	GET  /api/ai/tools?path=                  {installed, connected, library}；POST /api/ai/tools {path, remove}：安装 / 移除 AI 工具
//	POST /api/ai/chat {path, provider, text}  让 AI 动手（aifix_agent.go）
//	GET  /api/ai/job?path=&after=             {status, pending, events}
//	POST /api/ai/decide {path, allow}         回答需要确认的一步；POST /api/ai/stop {path}：停止
//	POST /api/ai/chat 可带 images（data URL，最多 2 张）：AI 捏脸的参考图（aiface.go）
//	POST /api/ai/face/restore {path}          退回这次对话捏脸前的形态键
//	POST /api/ai/new {path}                   开始新对话（清掉这个工程的对话记录，aichat.go）
//	job 里另有 context {used, window, model, cached}：最近一轮的上下文用量

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const aiPluginMin = "0.22.0"

type aiIssue struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // compile | console | scene
	Message string `json:"message"`
	Stack   string `json:"stack,omitempty"`
	File    string `json:"file,omitempty"` // 工程相对路径
	Line    int    `json:"line,omitempty"`
	Object  string `json:"object,omitempty"` // 场景问题所在的物体
}

type aiIssueFile struct {
	Scan   string    `json:"scan"`
	Issues []aiIssue `json:"issues"`
}

func aiIssuesPath(project string) string {
	return filepath.Join(filepath.Dir(modinfoPath(project)), "ai-issues.json")
}

func (i *aiIssue) fillID() {
	sum := sha1.Sum([]byte(i.Kind + "\x00" + i.Message + "\x00" + i.File + "\x00" + strconv.Itoa(i.Line) + "\x00" + i.Object))
	i.ID = hex.EncodeToString(sum[:6])
}

var (
	aiCompileLine = regexp.MustCompile(`(?m)^((?:Assets|Packages)/[^\r\n(]+)\((\d+),\d+\): error (CS\d+: [^\r\n]*)`)
	aiStackFile   = regexp.MustCompile(`\(at ((?:Assets|Packages)/[^:\r\n]+):(\d+)\)`)
)

// editorLogIssues：从 Unity 日志读最后一次编译的错误。日志是这台电脑上最后打开的工程写的，所以要核对工程路径。
func editorLogIssues(project, log string) []aiIssue {
	head := log
	if len(head) > 16<<10 {
		head = head[:16<<10]
	}
	norm := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, `\`, "/")) }
	if !strings.Contains(norm(head), norm(project)) {
		return nil
	}
	if at := strings.LastIndex(log, "[ScriptCompilation] Requested script compilation"); at >= 0 {
		log = log[at:]
	}
	seen, out := map[string]bool{}, []aiIssue{}
	for _, m := range aiCompileLine.FindAllStringSubmatch(log, -1) {
		if seen[m[0]] {
			continue
		}
		seen[m[0]] = true
		if _, err := os.Stat(filepath.Join(project, filepath.FromSlash(m[1]))); err != nil {
			continue
		}
		line, _ := strconv.Atoi(m[2])
		out = append(out, aiIssue{Kind: "compile", Message: m[0], File: m[1], Line: line})
	}
	return out
}

func readEditorLog() string {
	dir, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		return ""
	}
	file, err := os.Open(filepath.Join(dir, "Unity", "Editor", "Editor.log"))
	if err != nil {
		return ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return ""
	}
	head := make([]byte, min(info.Size(), 16<<10))
	_, _ = file.ReadAt(head, 0)
	const tailSize = 8 << 20
	start := max(info.Size()-tailSize, int64(len(head)))
	tail := make([]byte, max(info.Size()-start, 0))
	_, _ = file.ReadAt(tail, start)
	return string(head) + "\n" + string(tail)
}

// currentIssues：优先用插件这次扫描的结果；scan 为空或插件没回应时退回 Unity 日志。
func currentIssues(project, scan string) ([]aiIssue, string, bool) {
	if data, err := readShared(aiIssuesPath(project)); err == nil {
		var file aiIssueFile
		if json.Unmarshal(data, &file) == nil && (scan == "" || file.Scan == scan) {
			for i := range file.Issues {
				file.Issues[i].fillID()
			}
			return file.Issues, "unity", true
		}
	}
	issues := editorLogIssues(project, readEditorLog())
	for i := range issues {
		issues[i].fillID()
	}
	return issues, "log", false
}

func aiReady(w http.ResponseWriter, project string) bool {
	if !knownProject(project) {
		writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
		return false
	}
	return true
}

func (a *desktopApp) handleAIAPI(w http.ResponseWriter, r *http.Request) bool {
	if a.handleFaceAPI(w, r) { // 捏脸工作台（faceboard.go）
		return true
	}
	if r.Method == http.MethodGet && r.URL.Path == "/ai" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(aiPage)
		return true
	}
	if !strings.HasPrefix(r.URL.Path, "/api/ai/") {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	var body struct {
		Path, Issue, Provider, Key, Model, ID, Text, Session string
		Issues                                               []string
		Source                                               string
		Clear, Remove, Allow, HasDraft                       bool
		Images                                               []string
		aiEdit
	}
	if r.Method == http.MethodPost {
		limit := int64(1 << 20)
		if r.URL.Path == "/api/ai/chat" {
			limit = aiMaxImages*aiMaxImageBytes + 1<<20 // 参考图
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return true
		}
	}
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/ai/") {
	case "GET exchange-rates":
		rates := a.aiExchange.rates(r.Context())
		if rates == nil {
			writeJSON(w, 503, map[string]string{"error": "暂时无法获取汇率"})
			return true
		}
		writeJSON(w, 200, rates)
	case "GET pricing":
		provider, model := r.URL.Query().Get("provider"), r.URL.Query().Get("model")
		p := aiProviderRuntime{id: provider}
		if provider == "deepseek" {
			if configured, err := a.aiProvider(provider); err == nil {
				p = configured
			}
		}
		writeJSON(w, 200, map[string]any{"price": a.aiPrice(r.Context(), p, model, time.Time{})})
	case "GET sessions", "GET usage":
		project := r.URL.Query().Get("path")
		if !aiReady(w, project) {
			return true
		}
		j := a.aiJobFor(project)
		j.fileMu.Lock()
		j.mu.Lock()
		sessions := j.sessionsLocked()
		current := j.sessionID
		records := j.usage
		if r.URL.Query().Get("scope") == "project" {
			records = nil
			for _, session := range sessions {
				records = append(records, session.Usage...)
			}
		}
		usage := summarizeAIUsage(records)
		for i := range sessions {
			sessions[i].Usage = nil
		}
		j.mu.Unlock()
		j.fileMu.Unlock()
		writeJSON(w, 200, map[string]any{"current": current, "sessions": sessions, "usage": usage})
	case "POST sessions/switch":
		if !aiReady(w, body.Path) {
			return true
		}
		if err := a.aiJobFor(body.Path).switchChat(body.ID, body.HasDraft); err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "GET skills": // AI 设置里列出技能
		writeJSON(w, 200, map[string]any{"skills": loadSkills(), "dir": aiSkillsDir})
	case "POST skills/open":
		if err := openSkillsDir(); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "GET models":
		list, current, err := a.aiModelList(r.Context(), r.URL.Query().Get("provider"))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"models": list, "current": current})
	case "GET config":
		writeJSON(w, 200, map[string]any{"providers": a.aiProviders()})
	case "POST config":
		if err := a.saveAIProvider(body.Provider, body.Key, body.Model, body.Clear); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"providers": a.aiProviders()})
	case "POST scan":
		if !aiReady(w, body.Path) {
			return true
		}
		scan := strconv.FormatInt(time.Now().UnixNano(), 36)
		plugin := installedPluginVersion(body.Path)
		live := unityHasProjectOpen(body.Path) && plugin != "" && !newerVersion(aiPluginMin, plugin)
		if live {
			data, _ := json.Marshal(map[string]string{"action": "aiScan", "id": scan})
			if err := writeUnityRequest(body.Path, data); err != nil {
				live = false
			}
		}
		if !live {
			scan = ""
		}
		writeJSON(w, 200, map[string]any{"scan": scan, "plugin": plugin, "pluginMin": aiPluginMin, "unityOpen": unityHasProjectOpen(body.Path)})
	case "GET state":
		project := r.URL.Query().Get("path")
		if !aiReady(w, project) {
			return true
		}
		issues, source, done := currentIssues(project, r.URL.Query().Get("scan"))
		if issues == nil {
			issues = []aiIssue{}
		}
		writeJSON(w, 200, map[string]any{"issues": issues, "source": source, "done": done, "unityOpen": unityHasProjectOpen(project), "plugin": installedPluginVersion(project), "pluginMin": aiPluginMin})
	case "POST analyze", "POST issue-draft":
		if !aiReady(w, body.Path) {
			return true
		}
		ids := body.Issues
		if len(ids) == 0 {
			ids = []string{body.Issue}
		}
		issues, ok := resolveIssues(body.Path, body.Source, ids)
		if !ok {
			writeJSON(w, 409, map[string]string{"error": "报错清单已变化，请重新检查后再发送"})
			return true
		}
		if r.URL.Path == "/api/ai/issue-draft" {
			writeJSON(w, 200, map[string]string{"text": "请核对以下报错的共同原因，优先处理根因，修复后重新检查。\n" + issueSummary(body.Path, issues)})
			return true
		}
		provider, err := a.aiProvider(body.Provider)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return true
		}
		result, err := analyzeIssues(r.Context(), provider, body.Path, issues)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, result)
	case "POST apply":
		if !aiReady(w, body.Path) {
			return true
		}
		issue, ok := findIssue(body.Path, body.Issue)
		if !ok {
			writeJSON(w, 404, map[string]string{"error": "这条报错已经不在了，重新检查一次"})
			return true
		}
		allowed := false
		for _, f := range issueFiles(body.Path, issue) {
			allowed = allowed || f == body.File
		}
		if !allowed {
			writeJSON(w, 400, map[string]string{"error": "只能改这条报错涉及的文件"})
			return true
		}
		id, err := applyEdit(a.aiBackupDir(body.Path), body.Path, body.aiEdit)
		if err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return true
		}
		a.reloadUnity(body.Path)
		writeJSON(w, 200, map[string]any{"backup": id})
	case "GET tools":
		project := r.URL.Query().Get("path")
		if !aiReady(w, project) {
			return true
		}
		_, online := mcpPort(project)
		writeJSON(w, 200, map[string]any{"installed": mcpInstalled(project), "outdated": mcpOutdated(project), "connected": online && unityHasProjectOpen(project), "library": a.libraryConnect(r.Context()) != nil})
	case "POST tools":
		if !aiReady(w, body.Path) {
			return true
		}
		var err error
		if body.Remove {
			err = removeMCP(body.Path)
		} else {
			err = installMCP(body.Path)
		}
		if err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return true
		}
		a.reloadUnity(body.Path)
		writeJSON(w, 200, map[string]any{"ok": true})
	case "POST chat":
		if !aiReady(w, body.Path) {
			return true
		}
		if strings.TrimSpace(body.Text) == "" {
			writeJSON(w, 400, map[string]string{"error": "先说要做什么"})
			return true
		}
		if err := checkImages(body.Images); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return true
		}
		if err := a.startChat(body.Path, body.Provider, body.Text, body.Images...); err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	case "POST face/restore":
		if !aiReady(w, body.Path) {
			return true
		}
		if err := a.restoreFace(body.Path); err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	case "GET job":
		project := r.URL.Query().Get("path")
		if !aiReady(w, project) {
			return true
		}
		after, _ := strconv.Atoi(r.URL.Query().Get("after"))
		j := a.aiJobFor(project)
		j.mu.Lock()
		events := []aiEvent{}
		if after >= 0 && after < len(j.events) {
			events = append(events, j.events[after:]...)
		}
		out := map[string]any{"status": j.status, "pending": j.pending, "events": events, "faceChanged": faceSessionFor(project).changed(), "context": j.context,
			"session": j.sessionID, "title": chatSummary(j.snapshotChat()).Title, "usage": summarizeAIUsage(j.usage)}
		if j.status == "running" {
			out["doing"], out["seconds"] = j.doing, int(time.Since(j.since).Seconds())
		}
		writeJSON(w, 200, out)
		j.mu.Unlock()
	case "POST new":
		if !aiReady(w, body.Path) {
			return true
		}
		if err := a.aiJobFor(body.Path).reset(body.HasDraft); err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	case "POST decide":
		if !aiReady(w, body.Path) {
			return true
		}
		j := a.aiJobFor(body.Path)
		j.mu.Lock()
		waiting := j.status == "waiting"
		j.mu.Unlock()
		if !waiting {
			writeJSON(w, 409, map[string]string{"error": "现在没有要确认的操作"})
			return true
		}
		select {
		case j.decide <- body.Allow:
		default:
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	case "POST stop":
		if !aiReady(w, body.Path) {
			return true
		}
		j := a.aiJobFor(body.Path)
		j.mu.Lock()
		if j.cancel != nil {
			j.cancel()
		}
		j.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true})
	case "GET backups":
		project := r.URL.Query().Get("path")
		if !aiReady(w, project) {
			return true
		}
		writeJSON(w, 200, map[string]any{"backups": listAIBackups(a.aiBackupDir(project))})
	case "POST restore":
		if !aiReady(w, body.Path) {
			return true
		}
		if err := restoreEdit(a.aiBackupDir(body.Path), body.Path, body.ID); err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return true
		}
		a.reloadUnity(body.Path)
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeJSON(w, 404, map[string]string{"error": "没有这个接口"})
	}
	return true
}

// reloadUnity：让 Unity 重新编译。安全模式下插件不运行，所以同时把 Unity 提到前面，它拿到焦点就会自动刷新。
func (a *desktopApp) reloadUnity(project string) {
	if !unityHasProjectOpen(project) {
		return
	}
	_ = writeUnityRequest(project, []byte(`{"action":"aiRefresh"}`))
	focusUnity(project)
}

// findIssue：报错由桌面版自己重新读，不信页面传来的内容；id 由内容算出，同一条报错 id 不变。
func findIssue(project, id string) (aiIssue, bool) {
	issues, ok := resolveIssues(project, "", []string{id})
	if !ok {
		return aiIssue{}, false
	}
	return issues[0], true
}

// 按界面上那轮检查的 ID 和来源读取。清单对不上时整次重查，避免只发一部分。
func resolveIssues(project, source string, ids []string) ([]aiIssue, bool) {
	var available []aiIssue
	alreadyReadLog := false
	if source != "log" {
		issues, origin, _ := currentIssues(project, "")
		if source != "" && source != origin {
			return nil, false
		}
		available = issues
		alreadyReadLog = origin == "log"
	}
	if source == "log" || (source == "" && !alreadyReadLog) {
		log := editorLogIssues(project, readEditorLog())
		for i := range log {
			log[i].fillID()
		}
		available = append(available, log...)
	}
	byID := make(map[string]aiIssue, len(available))
	for _, issue := range available {
		byID[issue.ID] = issue
	}
	var selected []aiIssue
	seen := map[string]bool{}
	for _, id := range ids {
		issue, ok := byID[id]
		if !ok {
			return nil, false
		}
		if !seen[id] {
			selected = append(selected, issue)
			seen[id] = true
		}
	}
	return selected, len(selected) > 0
}

// issueFiles：这条报错涉及的工程文件：报错所在的文件，加上调用栈里的前几个。
func issueFiles(project string, issue aiIssue) []string {
	out, seen := []string{}, map[string]bool{}
	add := func(file string) {
		file = path.Clean(strings.ReplaceAll(file, `\`, "/"))
		if !seen[file] && len(out) < 4 && editableFile(project, file) == nil {
			seen[file] = true
			out = append(out, file)
		}
	}
	if issue.File != "" {
		add(issue.File)
	}
	for _, m := range aiStackFile.FindAllStringSubmatch(issue.Stack, -1) {
		add(m[1])
	}
	return out
}

func listAIBackups(dir string) []aiBackup {
	out := []aiBackup{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		var b aiBackup
		if data, err := os.ReadFile(filepath.Join(dir, e.Name(), "manifest.json")); err == nil && json.Unmarshal(data, &b) == nil {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out
}

func (a *desktopApp) aiBackupDir(project string) string {
	sum := sha1.Sum([]byte(strings.ToLower(filepath.Clean(project))))
	return filepath.Join(a.dataDir, "ai-backups", fmt.Sprintf("%x", sum[:6]))
}
