package main

// 工程素材清单（改模信息 modinfo.html 的「素材清单」）：桌面版读工程里所有 .meta 的 GUID，凭素材库发的只读凭证
// 交给素材库比对（native/guidindex.go、desktopmatch.go），对上的就是工程里用到的素材。
// 凭证由素材库页面在桌面版窗口里打开时自动领、交过来（js/desktop.js 的 deskMatchToken）。

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// usedGUIDs：工程 Assets、Packages 里每个 .meta 的 GUID（和 unitypackage.go 的 projectGUIDs 不同：
// 不看 Library/PackageCache——那是 VCC 下载的包，不是素材库里的素材；也跳过我们自己的插件）。
type projectAssets struct {
	paths map[string]string
	files int
}

func usedGUIDs(project string) projectAssets {
	assets := projectAssets{paths: map[string]string{}}
	for _, top := range []string{"Assets", "Packages"} {
		_ = filepath.WalkDir(filepath.Join(project, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") || top == "Packages" && strings.EqualFold(d.Name(), pluginName) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".meta") {
				return nil
			}
			file := strings.TrimSuffix(p, ".meta")
			switch strings.ToLower(filepath.Ext(file)) {
			case ".vrca", ".vrcw":
				return nil
			}
			info, err := os.Stat(file)
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			assets.files++
			if g := metaGUID(p); g != "" {
				rel, _ := filepath.Rel(project, file)
				assets.paths[g] = filepath.ToSlash(rel)
			}
			return nil
		})
	}
	return assets
}

var badFileChars = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

// matchCred：素材库发的素材清单凭证（native/desktopmatch.go），按素材库地址（页面所在目录）存在 desktop.json。
type matchCred struct {
	Token   string `json:"token"`
	Expires int64  `json:"expires"`
	Saved   int64  `json:"saved"`
}

// pickCred：只用当前素材库的凭证。自动打开服务器时 current 可能还没有设置。
func (a *desktopApp) pickCred() (string, *matchCred) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now().Unix()
	base := a.current
	if base == "" && a.cfg.Mode == "server" {
		base = a.cfg.Server
	}
	if base != "" {
		cred := a.cfg.MatchTokens[base]
		if cred == nil || cred.Expires <= now {
			return base, nil
		}
		return base, cred
	}
	if a.cfg.Mode != "" {
		return "", nil
	}
	// 尚未选过连接方式时，沿用最近保存的有效凭证。
	var best *matchCred
	for b, c := range a.cfg.MatchTokens {
		if c != nil && c.Expires > now && (best == nil || c.Saved > best.Saved) {
			base, best = b, c
		}
	}
	return base, best
}

// usedCache：工程的 GUID 读一次缓存 20 秒（清单对照表没建完时页面每 3 秒问一次）。
var usedCache = struct {
	sync.Mutex
	path   string
	at     time.Time
	assets projectAssets
}{}

func cachedUsedGUIDs(project string) projectAssets {
	usedCache.Lock()
	defer usedCache.Unlock()
	if usedCache.path != project || time.Since(usedCache.at) > 20*time.Second {
		usedCache.assets = usedGUIDs(project)
		usedCache.path, usedCache.at = project, time.Now()
	}
	return usedCache.assets
}

var nasClient = &http.Client{Timeout: 60 * time.Second}

// postMatch：把工程的 GUID 和导入记录交给素材库比对。
func (a *desktopApp) postMatch(ctx context.Context, project, base string, cred *matchCred) (*http.Response, []importRecord, projectAssets, error) {
	assets := cachedUsedGUIDs(project)
	historyMu.Lock()
	hist := a.readHistory()[strings.ToLower(project)]
	historyMu.Unlock()
	imports, ids := []importRecord{}, []string{}
	for _, rec := range hist {
		if rec.Server == base {
			imports = append(imports, rec)
			ids = append(ids, rec.Item)
		}
	}
	guids := make([]string, 0, len(assets.paths))
	for guid := range assets.paths {
		guids = append(guids, guid)
	}
	payload, _ := json.Marshal(map[string]any{"guids": guids, "ids": ids, "links": true})
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"desktop-dl/match", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cred.Token)
	res, err := nasClient.Do(req)
	return res, imports, assets, err
}

// handleAssetsAPI：
//
//	GET  /api/mod/match-token?base=           素材库页面问：这个素材库的凭证有没有、哪天过期 {has, expires}
//	POST /api/mod/match-token {base, token, expires}   素材库页面交来新凭证
//	（这两个经 /api/mod/ 的 CORS，只给窗口里打开的素材库，base 也要是请求来源那个素材库的地址）
//	GET  /api/modinfo/assets?path=            改模信息的素材清单：{items, building, done, total, files, server, imports}；
//	                                         没有凭证或凭证失效时 {needToken: true}
//	GET  /api/modinfo/assets/thumb?id=&n=     清单里的封面（经桌面程序带上凭证去取）
//	GET  /api/ai/booth-items?ids=1,2          AI 改模回复里的 BOOTH 商品号对应库里哪些素材 {items:[{booth,id,title,cover,avatars}], server}
//	POST /api/modinfo/assets/save {name, text, path}   弹「另存为」（默认在工程文件夹里）存署名文本 / CSV；取消时 {saved: ""}
func (a *desktopApp) handleAssetsAPI(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/project/library-plugins":
		a.libraryPlugins(w, r)
	case r.URL.Path == "/api/mod/match-token":
		origin := r.Header.Get("Origin")
		base := r.URL.Query().Get("base")
		var body struct {
			Base, Token string
			Expires     int64
		}
		if r.Method == http.MethodPost {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
				writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
				return true
			}
			base = body.Base
		}
		u, err := url.Parse(base)
		if err != nil || origin == "" || u.Scheme+"://"+u.Host != origin || !strings.HasSuffix(u.Path, "/") || u.RawQuery != "" {
			writeJSON(w, 403, map[string]string{"error": "只收窗口里打开的素材库自己的凭证"})
			return true
		}
		switch r.Method {
		case http.MethodGet:
			a.mu.Lock()
			c := a.cfg.MatchTokens[base]
			a.mu.Unlock()
			if c == nil {
				writeJSON(w, 200, map[string]any{"has": false})
			} else {
				writeJSON(w, 200, map[string]any{"has": true, "expires": c.Expires})
			}
		case http.MethodPost:
			if !strings.HasPrefix(body.Token, "vm_") || len(body.Token) > 200 || body.Expires <= time.Now().Unix() {
				writeJSON(w, 400, map[string]string{"error": "凭证格式不对"})
				return true
			}
			err := a.saveConfig(func(c *config) {
				if c.MatchTokens == nil {
					c.MatchTokens = map[string]*matchCred{}
				}
				c.MatchTokens[base] = &matchCred{Token: body.Token, Expires: body.Expires, Saved: time.Now().Unix()}
			})
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
				return true
			}
			writeJSON(w, 200, map[string]any{"ok": true})
		default:
			http.NotFound(w, r)
		}
	case r.Method == http.MethodGet && r.URL.Path == "/api/modinfo/assets":
		project := r.URL.Query().Get("path")
		if !isUnityProject(project) {
			writeJSON(w, 404, map[string]string{"error": "找不到这个 Unity 工程"})
			return true
		}
		base, cred := a.pickCred()
		if cred == nil {
			writeJSON(w, 200, map[string]any{"needToken": true, "server": base})
			return true
		}
		res, imports, assets, err := a.postMatch(r.Context(), project, base, cred)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": "连不上素材库（" + base + "）"})
			return true
		}
		defer res.Body.Close()
		if res.StatusCode == 401 {
			writeJSON(w, 200, map[string]any{"needToken": true, "expired": true, "server": base})
			return true
		}
		if res.StatusCode == 404 {
			writeJSON(w, 200, map[string]any{"oldServer": true, "server": base})
			return true
		}
		if res.StatusCode != 200 {
			writeJSON(w, 502, map[string]string{"error": serverError(res)})
			return true
		}
		var out map[string]any
		if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&out); err != nil {
			writeJSON(w, 502, map[string]string{"error": "素材库返回的内容看不懂"})
			return true
		}
		filterProjectMatches(out, assets, imports)
		writeSources(project, base, out) // 顺便更新 Unity 里的素材来源标记
		delete(out, "links")
		out["server"], out["files"], out["imports"] = base, assets.files, imports
		writeJSON(w, 200, out)
	case r.Method == http.MethodGet && r.URL.Path == "/api/modinfo/assets/thumb":
		base, cred := a.pickCred()
		if cred == nil {
			http.NotFound(w, r)
			return true
		}
		q := url.Values{"id": {r.URL.Query().Get("id")}, "n": {r.URL.Query().Get("n")}, "w": {"240"}}
		req, _ := http.NewRequestWithContext(r.Context(), "GET", base+"desktop-dl/thumb?"+q.Encode(), nil)
		req.Header.Set("Authorization", "Bearer "+cred.Token)
		res, err := nasClient.Do(req)
		if err != nil {
			http.Error(w, "连不上素材库", 502)
			return true
		}
		defer res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
			http.NotFound(w, r)
			return true
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		_, _ = io.Copy(w, io.LimitReader(res.Body, 8<<20))
	case r.Method == http.MethodGet && r.URL.Path == "/api/ai/booth-items":
		// AI 改模回复里提到的 BOOTH 商品号 → 库里的素材（素材库的 desktop-dl/booth，0.148.21 起有）。
		// 查不到、没有凭证、素材库太旧时回空列表，页面上就不显示卡片
		empty := map[string]any{"items": []any{}}
		base, cred := a.pickCred()
		ids := strings.Split(r.URL.Query().Get("ids"), ",")
		if cred == nil || len(ids) > 60 {
			writeJSON(w, 200, empty)
			return true
		}
		if len(ids) == 1 && ids[0] == "" { // 只问素材库地址（AI 回复里的 vrclib:item 链接用）
			writeJSON(w, 200, map[string]any{"items": []any{}, "server": base})
			return true
		}
		payload, _ := json.Marshal(map[string]any{"ids": ids})
		req, _ := http.NewRequestWithContext(r.Context(), "POST", base+"desktop-dl/booth", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+cred.Token)
		res, err := nasClient.Do(req)
		if err != nil {
			writeJSON(w, 200, empty)
			return true
		}
		defer res.Body.Close()
		var out struct {
			Items []json.RawMessage `json:"items"`
		}
		if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out) != nil {
			writeJSON(w, 200, empty)
			return true
		}
		writeJSON(w, 200, map[string]any{"items": out.Items, "server": base})
	case r.Method == http.MethodPost && r.URL.Path == "/api/modinfo/assets/save":
		var body struct{ Name, Text, Path string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return true
		}
		name := strings.TrimSpace(badFileChars.ReplaceAllString(body.Name, "_"))
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".txt" && ext != ".csv" {
			writeJSON(w, 400, map[string]string{"error": "只能存成 .txt 或 .csv"})
			return true
		}
		opts := wailsruntime.SaveDialogOptions{Title: a.text("保存素材清单"), DefaultFilename: name,
			Filters: []wailsruntime.FileFilter{{DisplayName: strings.ToUpper(ext[1:]), Pattern: "*" + ext}}}
		if isUnityProject(body.Path) {
			opts.DefaultDirectory = body.Path
		}
		file, err := wailsruntime.SaveFileDialog(a.ctx, opts)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		if file == "" {
			writeJSON(w, 200, map[string]any{"saved": ""})
			return true
		}
		data := []byte(body.Text)
		if ext == ".csv" {
			data = append([]byte("\xEF\xBB\xBF"), data...) // Excel 认 UTF-8 要带 BOM
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"saved": file})
	default:
		return false
	}
	return true
}

func (a *desktopApp) libraryPlugins(w http.ResponseWriter, r *http.Request) {
	u := a.clipboardLibrary()
	if u == nil {
		writeJSON(w, 200, map[string]string{"message": "先在桌面版打开要使用的素材库。"})
		return
	}
	base := strings.TrimRight(u.String(), "/") + "/"
	a.mu.Lock()
	cred := a.cfg.MatchTokens[base]
	a.mu.Unlock()
	if cred == nil || cred.Expires <= time.Now().Unix() {
		writeJSON(w, 200, map[string]string{"server": base, "message": "在桌面版登录这个素材库后，再打开工程管理。"})
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"desktop-dl/plugins", nil)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "素材库地址无效"})
		return
	}
	req.Header.Set("Authorization", "Bearer "+cred.Token)
	res, err := nasClient.Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "连不上素材库，请检查连接后重试。"})
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var problem struct{ Code string }
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&problem)
		message := "读取插件失败，请检查素材库连接。"
		if res.StatusCode == http.StatusUnauthorized && problem.Code == "token" {
			message = "素材库凭证已失效，请重新打开素材库并登录。"
			// 让素材库页面下次能重新签发被撤销的凭证。
			_ = a.saveConfig(func(c *config) {
				if saved := c.MatchTokens[base]; saved != nil && saved.Token == cred.Token {
					delete(c.MatchTokens, base)
				}
			})
		} else if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusUnauthorized {
			message = "请更新素材库服务端以读取插件分类。"
		}
		writeJSON(w, 200, map[string]string{"server": base, "message": message})
		return
	}
	var catalog struct{ Items json.RawMessage }
	if json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&catalog) != nil || len(catalog.Items) == 0 || catalog.Items[0] != '[' {
		writeJSON(w, 502, map[string]string{"error": "素材库返回的插件列表无效。"})
		return
	}
	writeJSON(w, 200, map[string]any{"server": base, "items": catalog.Items})
}
