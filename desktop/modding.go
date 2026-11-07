package main

// 改模：把素材库和 Unity 工程连起来（用户的工序：选模型 → 建工程 → 装依赖 → 打开工程 → 边改边找素材导入）。
//   素材库页面（在桌面窗口里，desktop.js）的详情页有「用它开始改模」「导入到当前工程」，点了在页面上盖一层 flow.html
//   （这里提供，wails.localhost）。页面用自己的登录向素材库换一张下载票据（native/desktopdl.go），postMessage 交给 flow.html，
//   之后都由桌面程序做：
//     1. 下载：只取要导入的那一个 unitypackage（在压缩包里时服务器单独取出来），存在数据目录 cache\，下过的不重下；
//     2. 检查：读这个包引用了哪些着色器 / 脚本（unitypackage.go），工程里没有的对上 GUID 表（guids.go），列出缺的包；
//        缺的包由 flow.html 调 /api/project/op 用 vrc-get 装（仓库没加的先问用户再加）；
//     3. 导入：Unity 没开这个工程 → Unity.exe -projectPath 工程 -importPackage 包（打开工程并直接导入全部内容）；
//              已经开着 → Unity.exe -openfile 包（和双击 unitypackage 一样，在开着的 Unity 里弹出导入窗口，可以挑）。
//   「当前改模工程」记在 desktop.json，素材库页面顶栏显示「正在改：…」；每次导入记在 imports.json（工程 → 导入过的素材）。
// 导入默认不备份（用户定的）；flow.html 里有「导入前备份」开关，开了先走 backup.go 的备份。

import (
	"context"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed flow.html
var flowPage []byte

// modProject：当前改模工程。
type modProject struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"` // 素体（素材库里的模型名；没有时用素材标题）
	Item   string `json:"item,omitempty"`   // 素体在素材库里的 ID
}

type importRecord struct {
	Item   string `json:"item"`
	Title  string `json:"title"`
	File   string `json:"file"`
	Entry  string `json:"entry,omitempty"`
	Server string `json:"server"`
	Time   int64  `json:"time"`
	How    string `json:"how"` // launch：打开工程时直接导入 | dialog：交给开着的 Unity 弹导入窗口
}

type modJob struct {
	ID    string       `json:"id"`
	Phase string       `json:"phase"` // download | scan | ready | error | canceled
	Done  int64        `json:"done"`
	Total int64        `json:"total"`
	Error string       `json:"error,omitempty"`
	Scan  *packageScan `json:"-"`
	File  string       `json:"-"`
	Rec   importRecord `json:"-"`
	stop  context.CancelFunc
}

var (
	modMu      sync.Mutex
	modCurrent *modJob
	historyMu  sync.Mutex

	ticketFormat = regexp.MustCompile(`^vd_[A-Za-z0-9_-]{20,80}$`)
)

// libraryOrigins：窗口里打开的素材库的来源（协议://主机:端口）。flow.html 只接受这些来源的页面发来的指令，
// 桌面程序也只去这些地址下载。
func (a *desktopApp) libraryOrigins() map[string]bool {
	out := map[string]bool{}
	add := func(u string) {
		if p, err := url.Parse(u); err == nil && p.Host != "" && (p.Scheme == "http" || p.Scheme == "https") {
			out[p.Scheme+"://"+p.Host] = true
		}
	}
	a.mu.Lock()
	if a.cfg.Mode == "server" {
		add(a.cfg.Server)
	}
	add(a.current)
	a.mu.Unlock()
	a.local.mu.Lock()
	if a.local.cmd != nil {
		add(localURL(a.local.port))
	}
	a.local.mu.Unlock()
	return out
}

// checkBase：页面给的素材库地址（页面所在目录，以 / 结尾）要是窗口里打开的那个素材库。
func (a *desktopApp) checkBase(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || !a.libraryOrigins()[u.Scheme+"://"+u.Host] {
		return "", errors.New("只能从桌面版窗口里打开的素材库导入")
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u.String(), nil
}

func (a *desktopApp) cacheDir() string { return filepath.Join(a.dataDir, "cache") }

func (a *desktopApp) historyPath() string { return filepath.Join(a.dataDir, "imports.json") }

// recentImports：AI 改模的 recent_imports 工具：这个工程最近导入的 10 个（最近的在前）
func (a *desktopApp) recentImports(project string) string {
	historyMu.Lock()
	list := a.readHistory()[strings.ToLower(project)]
	historyMu.Unlock()
	type row struct {
		Title string `json:"title"`
		File  string `json:"file"`
		Entry string `json:"entry,omitempty"`
		Item  string `json:"item"`
		Time  string `json:"time"`
		How   string `json:"how"`
	}
	out := []row{}
	for _, r := range list { // 记录里本来就是最新的在前（addHistory）
		if len(out) >= 10 {
			break
		}
		how := "打开工程时直接导入了全部内容"
		if r.How == "dialog" {
			how = "在开着的 Unity 里弹了导入窗口（用户可能只勾了一部分，或者还没点 Import）"
		}
		out = append(out, row{Title: r.Title, File: r.File, Entry: r.Entry, Item: r.Item, Time: time.Unix(r.Time, 0).Format("2006-01-02 15:04"), How: how})
	}
	data, _ := json.Marshal(map[string]any{"imports": out, "note": "包里的东西导入到工程的 Assets 下；用 manage_asset search 按包名或素材名找 .prefab"})
	return string(data)
}

func (a *desktopApp) readHistory() map[string][]importRecord {
	out := map[string][]importRecord{}
	if data, err := os.ReadFile(a.historyPath()); err == nil {
		_ = json.Unmarshal(data, &out)
	}
	return out
}

func (a *desktopApp) addHistory(project string, rec importRecord) {
	historyMu.Lock()
	defer historyMu.Unlock()
	h := a.readHistory()
	key := strings.ToLower(project)
	list := h[key]
	for i := 0; i < len(list); i++ { // 同一个包再导入一次：只留最新的
		if list[i].Item == rec.Item && list[i].File == rec.File && list[i].Entry == rec.Entry {
			list = append(list[:i], list[i+1:]...)
			i--
		}
	}
	h[key] = append([]importRecord{rec}, list...)
	data, _ := json.MarshalIndent(h, "", "  ")
	tmp := a.historyPath() + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, a.historyPath())
	}
}

// pruneCache：两周没用过的下载缓存删掉（每次用到会更新修改时间）。
func (a *desktopApp) pruneCache() {
	entries, _ := os.ReadDir(a.cacheDir())
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 14*24*time.Hour {
			_ = os.Remove(filepath.Join(a.cacheDir(), e.Name()))
		}
	}
}

// fetchPackage：下载（或用缓存）并读一遍包。在后台跑。
func (a *desktopApp) fetchPackage(ctx context.Context, job *modJob, base, ticket string, size int64) {
	set := func(fn func(j *modJob)) {
		modMu.Lock()
		fn(job)
		modMu.Unlock()
	}
	fail := func(err error) {
		set(func(j *modJob) {
			if ctx.Err() != nil {
				j.Phase, j.Error = "canceled", "已取消"
			} else {
				j.Phase, j.Error = "error", err.Error()
			}
		})
	}
	sum := sha1.Sum([]byte(job.Rec.Server + "\x00" + job.Rec.Item + "\x00" + job.Rec.File + "\x00" + job.Rec.Entry))
	file := filepath.Join(a.cacheDir(), hex.EncodeToString(sum[:10])+".unitypackage")
	if err := os.MkdirAll(a.cacheDir(), 0o700); err != nil {
		fail(err)
		return
	}
	a.pruneCache()
	if info, err := os.Stat(file); err != nil || size <= 0 || info.Size() != size {
		q := url.Values{"t": {ticket}, "n": {job.Rec.File}}
		if job.Rec.Entry != "" {
			q.Set("entry", job.Rec.Entry)
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"desktop-dl/file?"+q.Encode(), nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			fail(errors.New("连不上素材库：" + err.Error()))
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			fail(errors.New(serverError(res)))
			return
		}
		total := res.ContentLength
		if total <= 0 {
			total = size
		}
		set(func(j *modJob) { j.Total = total })
		tmp, err := os.CreateTemp(a.cacheDir(), ".part-*")
		if err != nil {
			fail(err)
			return
		}
		_, err = io.Copy(tmp, &countingReader{r: res.Body, tick: func(n int64) { set(func(j *modJob) { j.Done = n }) }})
		tmp.Close()
		if err == nil && total > 0 {
			if info, e := os.Stat(tmp.Name()); e != nil || info.Size() != total {
				err = errors.New("下载不完整，请重试")
			}
		}
		if err == nil {
			err = os.Rename(tmp.Name(), file)
		}
		if err != nil {
			_ = os.Remove(tmp.Name())
			fail(err)
			return
		}
	} else {
		now := time.Now()
		_ = os.Chtimes(file, now, now)
	}
	info, err := os.Stat(file)
	if err != nil {
		fail(err)
		return
	}
	set(func(j *modJob) { j.Phase, j.Done, j.Total, j.File = "scan", 0, info.Size(), file })
	scan, err := scanUnityPackage(file, func(n int64) {
		if ctx.Err() == nil {
			set(func(j *modJob) { j.Done = n })
		}
	})
	if ctx.Err() != nil {
		fail(ctx.Err())
		return
	}
	if err != nil {
		fail(err)
		return
	}
	set(func(j *modJob) { j.Phase, j.Scan, j.Done = "ready", scan, info.Size() })
}

// serverError：素材库返回的错误信息（JSON 的 error 或纯文字）。
func serverError(res *http.Response) string {
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	var e struct{ Error string }
	if json.Unmarshal(data, &e) == nil && e.Error != "" {
		return e.Error
	}
	if s := strings.TrimSpace(string(data)); s != "" {
		return firstLine(s)
	}
	return "素材库返回 " + res.Status
}

type missingPackage struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Repo      string   `json:"repo,omitempty"`
	Available bool     `json:"available"` // 已加的仓库里有，可以直接装
	From      []string `json:"from"`      // 素材里哪些资源要它
}

type inspectResult struct {
	Assets      int              `json:"assets"`
	Existing    int              `json:"existing"` // 工程里已经有同路径的文件
	Missing     []missingPackage `json:"missing"`
	Uses        []string         `json:"uses"`    // 用到、工程里已经有的包
	Unknown     int              `json:"unknown"` // 工程里找不到、也认不出是哪个包的引用
	UnknownFrom []string         `json:"unknownFrom"`
}

// inspect：这个包导入 project 还缺什么。
func inspect(project string, scan *packageScan) inspectResult {
	have := projectGUIDs(project)
	known := knownGUIDs()
	res := inspectResult{Assets: len(scan.Assets), Existing: existingPaths(project, scan), Missing: []missingPackage{}, Uses: []string{}, UnknownFrom: []string{}}
	missing := map[string]*missingPackage{}
	uses := map[string]bool{}
	from := map[string]bool{}
	for g, refs := range scan.Refs {
		k, isKnown := known[g]
		switch {
		case have[g]:
			if isKnown {
				uses[displayKnown(k)] = true
			}
		case isKnown:
			m := missing[k.ID]
			if m == nil {
				m = &missingPackage{ID: k.ID, Name: displayKnown(k), Repo: k.Repo, From: []string{}}
				missing[k.ID] = m
			}
			for _, r := range refs {
				if len(m.From) < 3 && !contains(m.From, r) {
					m.From = append(m.From, r)
				}
			}
		default:
			res.Unknown++
			for _, r := range refs {
				if len(res.UnknownFrom) < 5 && !from[r] {
					from[r] = true
					res.UnknownFrom = append(res.UnknownFrom, r)
				}
			}
		}
	}
	if len(missing) > 0 {
		avail := map[string]bool{}
		if pkgs, err := availablePackages(false); err == nil {
			for _, p := range pkgs {
				avail[p.Name] = true
			}
		}
		for _, m := range missing {
			m.Available = avail[m.ID]
			res.Missing = append(res.Missing, *m)
		}
		sort.Slice(res.Missing, func(i, j int) bool { return res.Missing[i].Name < res.Missing[j].Name })
	}
	for u := range uses {
		res.Uses = append(res.Uses, u)
	}
	sort.Strings(res.Uses)
	sort.Strings(res.UnknownFrom)
	return res
}

func displayKnown(k knownPackage) string {
	if k.Name != "" {
		return k.Name
	}
	return k.ID
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// findUnity：工程要的那个版本的 Unity.exe。找不到时 msg 是给页面看的说明。
func findUnity(project string) (exe, version, msg string) {
	version, err := projectUnityVersion(project)
	if err != nil {
		return "", "", "读不出这个工程要的 Unity 版本：" + err.Error()
	}
	editors := unityEditors()
	if exe = editors[version]; exe == "" {
		msg = "这台电脑上没有 Unity " + version + "，请先在 Unity Hub 里安装这个版本"
		if have := sortedVersions(editors); len(have) > 0 {
			msg += "（已安装：" + strings.Join(have, "、") + "）"
		}
	}
	return exe, version, msg
}

// importIntoUnity：交给 Unity 导入，返回 launch | dialog。
func importIntoUnity(project, pkg string) (string, error) {
	exe, _, msg := findUnity(project)
	if exe == "" {
		return "", errors.New(msg)
	}
	how := "launch"
	cmd := exec.Command(exe, "-projectPath", project, "-importPackage", pkg)
	if unityHasProjectOpen(project) {
		how = "dialog"
		cmd = exec.Command(exe, "-openfile", pkg)
	}
	cmd.Dir = project
	if err := cmd.Start(); err != nil {
		return "", errors.New("启动 Unity 失败：" + err.Error())
	}
	go func() { _ = cmd.Wait() }()
	return how, nil
}

// handleModAPI：
//
//	GET  /flow                  改模的步骤页（盖在素材库页面上的 iframe；#bridge 时只把当前工程告诉素材库页面）
//	GET  /api/mod/state         {current, exists, unityOpen, origins}
//	GET  /api/mod/projects      工程清单（只读 settings.json，不问 vrc-get，快）
//	GET  /api/mod/history?path= 这个工程导入过的素材
//	POST /api/mod/current       {path, avatar, item}：设为当前改模工程；path 为空时清掉
//	POST /api/mod/contents      {base, ticket}：问素材库这个素材有哪些 unitypackage
//	POST /api/mod/fetch         {base, ticket, item, title, file, entry, size}：开始下载并读包，返回 {job}
//	GET  /api/mod/job           下载 / 读包进度
//	POST /api/mod/cancel
//	POST /api/mod/inspect       {path}：这个包导入这个工程还缺什么
//	POST /api/mod/import        {path}：交给 Unity 导入，记进导入记录
func (a *desktopApp) handleModAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/flow" && !strings.HasPrefix(r.URL.Path, "/api/mod/") {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/api/mod/companion/") {
		a.handleCompanionAPI(w, r)
		return true
	}
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/flow":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(flowPage)
		case "/api/mod/state":
			a.mu.Lock()
			var cur *modProject
			if a.cfg.Current != nil {
				c := *a.cfg.Current
				cur = &c
			}
			a.mu.Unlock()
			res := map[string]any{"current": cur, "origins": keys(a.libraryOrigins())}
			if cur != nil {
				res["exists"] = isUnityProject(cur.Path)
				res["unityOpen"] = unityHasProjectOpen(cur.Path)
			}
			writeJSON(w, 200, res)
		case "/api/mod/projects":
			s, _, err := readVccSettings()
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": "读不了 VCC / ALCOM 的设置：" + err.Error()})
				return true
			}
			type row struct {
				Name, Path, Unity string
				Open              bool
			}
			out := []row{}
			for _, p := range s.UserProjects {
				if !isUnityProject(p) {
					continue
				}
				v, _ := projectUnityVersion(p)
				out = append(out, row{Name: filepath.Base(p), Path: p, Unity: v, Open: unityHasProjectOpen(p)})
			}
			writeJSON(w, 200, map[string]any{"projects": out})
		case "/api/mod/history":
			historyMu.Lock()
			list := a.readHistory()[strings.ToLower(r.URL.Query().Get("path"))]
			historyMu.Unlock()
			if list == nil {
				list = []importRecord{}
			}
			writeJSON(w, 200, map[string]any{"imports": list})
		case "/api/mod/job":
			modMu.Lock()
			var job *modJob
			if modCurrent != nil {
				j := *modCurrent
				job = &j
			}
			modMu.Unlock()
			writeJSON(w, 200, map[string]any{"job": job})
		default:
			http.NotFound(w, r)
		}
		return true
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return true
	}
	var body struct {
		Path, Avatar, Item, Title string
		Base, Ticket, File, Entry string
		Size                      int64
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil && r.URL.Path != "/api/mod/cancel" {
		writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
		return true
	}
	switch r.URL.Path {
	case "/api/mod/current":
		if body.Path == "" {
			_ = a.saveConfig(func(c *config) { c.Current = nil })
			writeJSON(w, 200, map[string]any{"current": nil})
			return true
		}
		if !knownProject(body.Path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		cur := &modProject{Path: body.Path, Name: filepath.Base(body.Path), Avatar: clip(body.Avatar, 80), Item: clip(body.Item, 80)}
		a.mu.Lock()
		if old := a.cfg.Current; old != nil && strings.EqualFold(old.Path, body.Path) && cur.Avatar == "" {
			cur.Avatar, cur.Item = old.Avatar, old.Item // 只换工程不换素体时（工程页「设为当前」）保留原来的素体
		}
		a.mu.Unlock()
		if err := a.saveConfig(func(c *config) { c.Current = cur }); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"current": cur})
	case "/api/mod/contents":
		base, err := a.checkBase(body.Base)
		if err != nil || !ticketFormat.MatchString(body.Ticket) {
			writeJSON(w, 400, map[string]string{"error": "只能从桌面版窗口里打开的素材库导入"})
			return true
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute) // 大的 7z 读文件表要一会儿
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"desktop-dl/contents?t="+url.QueryEscape(body.Ticket), nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": "连不上素材库：" + err.Error()})
			return true
		}
		defer res.Body.Close()
		if res.StatusCode == 404 && res.Header.Get("Content-Type") != "application/json; charset=utf-8" {
			writeJSON(w, 502, map[string]string{"error": "素材库版本太旧，还不能给桌面版导入，请先升级素材库"})
			return true
		}
		if res.StatusCode != 200 {
			writeJSON(w, 502, map[string]string{"error": serverError(res)})
			return true
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = io.Copy(w, io.LimitReader(res.Body, 4<<20))
	case "/api/mod/fetch":
		base, err := a.checkBase(body.Base)
		if err != nil || !ticketFormat.MatchString(body.Ticket) {
			writeJSON(w, 400, map[string]string{"error": "只能从桌面版窗口里打开的素材库导入"})
			return true
		}
		if body.File == "" || (body.Entry == "" && !strings.EqualFold(filepath.Ext(body.File), ".unitypackage")) {
			writeJSON(w, 400, map[string]string{"error": "请选一个 unitypackage"})
			return true
		}
		ctx, cancel := context.WithCancel(context.Background())
		job := &modJob{ID: strconv.FormatInt(time.Now().UnixNano(), 36), Phase: "download", stop: cancel,
			Rec: importRecord{Item: clip(body.Item, 80), Title: clip(body.Title, 300), File: body.File, Entry: body.Entry, Server: base}}
		modMu.Lock()
		if modCurrent != nil && modCurrent.stop != nil && (modCurrent.Phase == "download" || modCurrent.Phase == "scan") {
			modCurrent.stop() // 一次只做一个：新的顶掉旧的
		}
		modCurrent = job
		modMu.Unlock()
		go a.fetchPackage(ctx, job, base, body.Ticket, body.Size)
		writeJSON(w, 200, map[string]string{"job": job.ID})
	case "/api/mod/cancel":
		modMu.Lock()
		if modCurrent != nil && modCurrent.stop != nil {
			modCurrent.stop()
		}
		modMu.Unlock()
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "/api/mod/inspect", "/api/mod/import":
		if !knownProject(body.Path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		modMu.Lock()
		job := modCurrent
		var scan *packageScan
		var file string
		var rec importRecord
		if job != nil && job.Phase == "ready" {
			scan, file, rec = job.Scan, job.File, job.Rec
		}
		modMu.Unlock()
		if scan == nil {
			writeJSON(w, 409, map[string]string{"error": "包还没准备好"})
			return true
		}
		if r.URL.Path == "/api/mod/inspect" {
			writeJSON(w, 200, inspect(body.Path, scan))
			return true
		}
		how, err := importIntoUnity(body.Path, file)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		rec.Time, rec.How = time.Now().Unix(), how
		a.addHistory(body.Path, rec)
		writeJSON(w, 200, map[string]string{"how": how})
	default:
		http.NotFound(w, r)
	}
	return true
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
