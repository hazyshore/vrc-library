package main

// 改模：把素材库和 Unity 工程连起来（用户的工序：选模型 → 建工程 → 装依赖 → 打开工程 → 边改边找素材导入）。
//   素材库页面（在桌面窗口里，desktop.js）的详情页有「用它开始改模」「导入到当前工程」，点了在页面上盖一层 flow.html
//   （这里提供，wails.localhost）。页面用自己的登录向素材库换一张下载票据（native/desktopdl.go），postMessage 交给 flow.html，
//   之后都由桌面程序做：
//     1. 下载：只取要导入的那一个 unitypackage（在压缩包里时服务器单独取出来），存在数据目录 cache\，下过的不重下；
//     2. 检查：读这个包引用了哪些着色器 / 脚本（unitypackage.go），工程里没有的对上 GUID 表（guids.go），列出缺的包；
//        普通依赖由用户选择是否安装；SDK 引用仅作提示；
//     3. 导入：Unity 没开这个工程 → Unity.exe -projectPath 工程 -importPackage 包（打开工程并直接导入全部内容）；
//              已经开着 → 由目标工程的插件接收请求并弹出导入窗口。
//   「当前改模工程」记在 desktop.json，素材库页面顶栏显示「正在改：…」；每次导入记在 imports.json（工程 → 导入过的素材）。
// 导入默认不备份（用户定的）；flow.html 里有「导入前备份」开关，开了先走 backup.go 的备份。

import (
	"context"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	Item     string   `json:"item"`
	Title    string   `json:"title"`
	File     string   `json:"file"`
	Entry    string   `json:"entry,omitempty"`
	Archives []string `json:"archives,omitempty"`
	Server   string   `json:"server"`
	Time     int64    `json:"time"`
	How      string   `json:"how"` // launch：打开工程时直接导入 | dialog：交给开着的 Unity 弹导入窗口
}

type modJob struct {
	ID      string         `json:"id"`
	Phase   string         `json:"phase"` // download | scan | ready | error | canceled
	Done    int64          `json:"done"`
	Total   int64          `json:"total"`
	Error   string         `json:"error,omitempty"`
	Scan    *packageScan   `json:"-"`
	Files   []string       `json:"-"`
	Records []importRecord `json:"-"`
	Index   int            `json:"index"`

	ctx          context.Context
	stop         context.CancelFunc
	project      string
	importing    bool
	importResult unityImportResult
	flow         *importFlow
}

type modPackage struct {
	File, Entry string
	Archives    []string
	Size        int64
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

func (a *desktopApp) addHistory(project string, records ...importRecord) {
	historyMu.Lock()
	defer historyMu.Unlock()
	h := a.readHistory()
	key := strings.ToLower(project)
	list := h[key]
	list = slices.DeleteFunc(list, func(old importRecord) bool {
		return slices.ContainsFunc(records, func(rec importRecord) bool {
			return old.Item == rec.Item && old.File == rec.File && old.Entry == rec.Entry && slices.Equal(old.Archives, rec.Archives)
		})
	})
	h[key] = append(slices.Clone(records), list...)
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

// fetchPackages：依次下载选中的包，并合并依赖检查。全部准备好之后才会交给 Unity。
func (a *desktopApp) fetchPackages(ctx context.Context, job *modJob, base, ticket string, packages []modPackage) {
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
	if err := os.MkdirAll(a.cacheDir(), 0o700); err != nil {
		fail(err)
		return
	}
	a.pruneCache()
	var files []string
	scan := &packageScan{Assets: map[string]string{}, Refs: map[string][]string{}}
	for i, rec := range job.Records {
		set(func(j *modJob) { j.Index, j.Phase, j.Done, j.Total = i, "download", 0, packages[i].Size })
		file, err := a.downloadModPackage(ctx, base, ticket, rec, packages[i].Size, set)
		if err != nil {
			fail(fmt.Errorf("%s：%w", modPackageLabel(rec), err))
			return
		}
		info, err := os.Stat(file)
		if err != nil {
			fail(err)
			return
		}
		set(func(j *modJob) { j.Phase, j.Done, j.Total = "scan", 0, info.Size() })
		one, err := scanUnityPackage(file, func(n int64) {
			if ctx.Err() == nil {
				set(func(j *modJob) { j.Done = n })
			}
		})
		if ctx.Err() != nil {
			fail(ctx.Err())
			return
		}
		if err != nil {
			fail(fmt.Errorf("%s：%w", modPackageLabel(rec), err))
			return
		}
		files = append(files, file)
		for guid, path := range one.Assets {
			scan.Assets[guid] = path
		}
		for guid, refs := range one.Refs {
			for _, ref := range refs {
				if len(scan.Refs[guid]) < 3 && !contains(scan.Refs[guid], ref) {
					scan.Refs[guid] = append(scan.Refs[guid], ref)
				}
			}
		}
	}
	for guid := range scan.Assets {
		delete(scan.Refs, guid)
	}
	set(func(j *modJob) { j.Phase, j.Scan, j.Files, j.Done = "ready", scan, files, j.Total })
}

func modPackageLabel(rec importRecord) string {
	if rec.Entry != "" {
		return filepath.Base(rec.Entry)
	}
	return filepath.Base(rec.File)
}

func (a *desktopApp) downloadModPackage(ctx context.Context, base, ticket string, rec importRecord, size int64, set func(func(*modJob))) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	key := rec.Server + "\x00" + rec.Item + "\x00" + rec.File + "\x00"
	if len(rec.Archives) > 0 {
		key += strings.Join(rec.Archives, "\x00") + "\x00"
	}
	sum := sha1.Sum([]byte(key + rec.Entry))
	file := filepath.Join(a.cacheDir(), hex.EncodeToString(sum[:10])+".unitypackage")
	if info, err := os.Stat(file); err != nil || size <= 0 || info.Size() != size {
		q := url.Values{"t": {ticket}, "n": {rec.File}}
		if rec.Entry != "" {
			q.Set("entry", rec.Entry)
			q["archive"] = rec.Archives
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"desktop-dl/file?"+q.Encode(), nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", errors.New("连不上素材库：" + err.Error())
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return "", errors.New(serverError(res))
		}
		total := res.ContentLength
		if total <= 0 {
			total = size
		}
		set(func(j *modJob) { j.Total = total })
		tmp, err := os.CreateTemp(a.cacheDir(), ".part-*")
		if err != nil {
			return "", err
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
			return "", err
		}
	} else {
		now := time.Now()
		_ = os.Chtimes(file, now, now)
	}
	return file, nil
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
	SDKHints    []string         `json:"sdkHints,omitempty"`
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
		case isKnown && isProjectSDK(k.ID):
			name := displayKnown(k)
			if !contains(res.SDKHints, name) {
				res.SDKHints = append(res.SDKHints, name)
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
	sort.Strings(res.SDKHints)
	sort.Strings(res.Uses)
	sort.Strings(res.UnknownFrom)
	return res
}

func isProjectSDK(id string) bool {
	return id == "com.vrchat.base" || id == "com.vrchat.avatars" || id == "com.vrchat.worlds"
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

// handleModAPI：
//
//	GET  /flow                  改模的步骤页（盖在素材库页面上的 iframe；#bridge 时只把当前工程告诉素材库页面）
//	GET  /api/mod/state         {current, exists, unityOpen, origins}
//	GET  /api/mod/projects      工程清单（只读 settings.json，不问 vrc-get，快）
//	GET  /api/mod/history?path= 这个工程导入过的素材
//	POST /api/mod/current       {path, avatar, item}：设为当前改模工程；path 为空时清掉
//	POST /api/mod/contents      {base, ticket}：问素材库这个素材有哪些 unitypackage
//	POST /api/mod/fetch         {base, ticket, item, title, packages}：开始下载并读包，返回 {job}
//	GET  /api/mod/job           下载 / 读包进度
//	POST /api/mod/cancel
//	POST /api/mod/inspect       {path, job}：为这个下载任务锁定工程并检查依赖
//	POST /api/mod/import        {path, job}：交给锁定的工程导入，收到回执后记进导入记录
func (a *desktopApp) handleModAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/flow" && !strings.HasPrefix(r.URL.Path, "/api/mod/") {
		return false
	}
	if r.URL.Path == "/api/mod/download-list" {
		a.handleDownloadList(w, r)
		return true
	}
	if r.URL.Path == importFlowAPI {
		a.handleImportFlow(w, r)
		return true
	}
	if r.URL.Path == saveDownloadAPI {
		a.handleSaveDownload(w, r)
		return true
	}
	if strings.HasPrefix(r.URL.Path, "/api/mod/companion/") {
		a.handleCompanionAPI(w, r)
		return true
	}
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/api/mod/cache-usage":
			// The import cache is flat. Return totals only, including partial downloads.
			entries, err := os.ReadDir(a.cacheDir())
			if err != nil && !os.IsNotExist(err) {
				writeJSON(w, 500, map[string]string{"error": "无法读取本机导入缓存"})
				return true
			}
			var bytes int64
			var files, skipped int
			for _, entry := range entries {
				if r.Context().Err() != nil {
					return true
				}
				if !entry.Type().IsRegular() {
					continue
				}
				info, err := entry.Info()
				if err != nil {
					skipped++
					continue
				}
				files++
				bytes += info.Size()
			}
			writeJSON(w, 200, map[string]any{"bytes": bytes, "files": files, "skipped": skipped})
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
			res := map[string]any{"current": cur, "origins": keys(a.libraryOrigins()), "version": version}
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
		Path, Avatar, Item, Title, Job string
		Base, Ticket, File, Entry      string
		Size                           int64
		Packages                       []modPackage
	}
	limit := int64(16 << 10)
	if r.URL.Path == "/api/mod/fetch" {
		limit = 512 << 10
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(&body); err != nil && r.URL.Path != "/api/mod/cancel" {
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
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"desktop-dl/contents?nested=1&t="+url.QueryEscape(body.Ticket), nil)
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
		packages := body.Packages
		if len(packages) == 0 && body.File != "" {
			packages = []modPackage{{File: body.File, Entry: body.Entry, Size: body.Size}}
		}
		job, err := newModJob(base, body.Item, body.Title, packages)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return true
		}
		modMu.Lock()
		if modCurrent != nil && modCurrent.flow != nil && !modCurrent.flow.terminal() {
			modMu.Unlock()
			job.stop()
			writeJSON(w, 409, map[string]string{"error": "已有导入任务，请先处理当前导入"})
			return true
		}
		if modCurrent != nil && modCurrent.stop != nil && (modCurrent.Phase == "download" || modCurrent.Phase == "scan") {
			modCurrent.stop() // 一次只做一个：新的顶掉旧的
		}
		modCurrent = job
		modMu.Unlock()
		go a.fetchPackages(job.ctx, job, base, body.Ticket, packages)
		writeJSON(w, 200, map[string]string{"job": job.ID})
	case "/api/mod/cancel":
		modMu.Lock()
		if modCurrent != nil && modCurrent.flow == nil && modCurrent.ID == body.Job && modCurrent.stop != nil {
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
		if job == nil || job.flow != nil || job.ID != body.Job || job.Phase != "ready" || job.ctx.Err() != nil {
			modMu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "下载任务已取消或被替换，请重新开始导入"})
			return true
		}
		project := body.Path
		if r.URL.Path == "/api/mod/inspect" && job.project == "" {
			job.project = project
		}
		if !strings.EqualFold(job.project, project) {
			modMu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "这个下载任务的目标工程不一致，请重新开始导入"})
			return true
		}
		if r.URL.Path == "/api/mod/inspect" {
			scan := job.Scan
			modMu.Unlock()
			writeJSON(w, 200, inspect(project, scan))
			return true
		}
		if job.importing {
			modMu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "正在向目标工程提交导入，请等待 Unity 响应"})
			return true
		}
		if result := job.importResult; result.How != "" {
			modMu.Unlock()
			writeJSON(w, 200, result)
			return true
		}
		job.importing = true
		project, files := job.project, job.Files
		modMu.Unlock()
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(job.ctx, cancel)
		defer stop()
		result, err := a.handoffModJob(ctx, job, project, files)
		modMu.Lock()
		job.importing = false
		if result.How != "manual" {
			job.importResult = result
		}
		modMu.Unlock()
		if err != nil {
			if errors.Is(err, errUnityImportNotReceived) {
				// 作为步骤结果返回，兼容旧素材库页面只转发成功响应的数据。
				writeJSON(w, 200, map[string]string{"how": "retry", "error": err.Error()})
			} else {
				writeJSON(w, 500, map[string]string{"error": err.Error()})
			}
			return true
		}
		writeJSON(w, 200, result)
	default:
		http.NotFound(w, r)
	}
	return true
}

func newModJob(base, item, title string, packages []modPackage) (*modJob, error) {
	if len(packages) == 0 || len(packages) > 64 {
		return nil, errors.New("请选择 1 到 64 个 unitypackage")
	}
	records := make([]importRecord, 0, len(packages))
	seen := map[string]bool{}
	for _, p := range packages {
		key := p.File + "\x00" + strings.Join(p.Archives, "\x00") + "\x00" + p.Entry
		if !validModPackage(p) || seen[key] {
			return nil, errors.New("选中的 unitypackage 路径无效或重复")
		}
		seen[key] = true
		records = append(records, importRecord{Item: clip(item, 80), Title: clip(title, 300), File: p.File, Entry: p.Entry, Archives: p.Archives, Server: base})
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &modJob{ID: strconv.FormatInt(time.Now().UnixNano(), 36), Phase: "download", ctx: ctx, stop: cancel, Records: records}, nil
}

func (a *desktopApp) handoffModJob(ctx context.Context, job *modJob, project string, files []string) (unityImportResult, error) {
	result, err := importIntoUnity(ctx, project, files)
	if err == nil && result.How != "manual" {
		records := slices.Clone(job.Records)
		now := time.Now().Unix()
		for i := range records {
			records[i].Time, records[i].How = now, result.How
		}
		a.addHistory(project, records...)
	}
	return result, err
}

func validModPackage(p modPackage) bool {
	validName := func(name string) bool { return name != "" && len(name) <= 4096 && !strings.ContainsRune(name, 0) }
	if !validName(p.File) || p.Size < 0 || len(p.Archives) > 3 {
		return false
	}
	if p.Entry == "" {
		return len(p.Archives) == 0 && strings.EqualFold(filepath.Ext(p.File), ".unitypackage")
	}
	if !validName(p.Entry) || !strings.EqualFold(filepath.Ext(p.Entry), ".unitypackage") {
		return false
	}
	for _, name := range p.Archives {
		if !validName(name) {
			return false
		}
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
