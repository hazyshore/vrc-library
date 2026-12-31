package main

// 桌面版「改模信息 → 素材清单」用的只读凭证（js/desktop.js 的 deskMatchToken、desktop/assetlist.go）。
//
// 改模信息是桌面版自己的页面，没有素材库的登录。所以在桌面版窗口里打开素材库时，页面用自己的登录换一张凭证
// （POST /api/desktop-match-token），交给桌面程序保存；桌面程序凭它（Authorization: Bearer vm_…）来问：
//   POST /desktop-dl/match {guids, ids}   工程用了哪些素材（guidindex.go 的 projectMatch）
//   GET  /desktop-dl/thumb?id=&n=&w=      清单里的封面缩略图
//   POST /desktop-dl/booth {ids}          BOOTH 商品号对应库里哪些素材（AI 改模回复里的商品号变成可点的素材卡片）
//   POST /mcp                             桌面版 AI 查素材（mcp.go，只读）
// 凭证只能做这几件事（下载不了文件、改不了东西），按账号发，30 天过期，只存摘要；
// 账号停用、变成访客、改了密码都会失效。设置 → 账号里能看到并撤销（GET / POST /api/desktop-match-token）。

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	matchTokenTTL     = 30 * 24 * time.Hour
	matchTokenPerUser = 5
)

type matchToken struct {
	Hash     string `json:"hash"` // 凭证的 sha256
	User     string `json:"user"`
	Pass     string `json:"pass"` // 发凭证时账号密码摘要的前 16 位：改了密码就对不上
	Created  int64  `json:"created"`
	Expires  int64  `json:"expires"`
	LastUsed int64  `json:"lastUsed,omitempty"`
}

var matchTokens = struct {
	sync.Mutex
	loaded bool
	list   []*matchToken
	saved  time.Time
}{}

// 调用方持有 matchTokens 锁。
func (lib *library) matchLoad() {
	if matchTokens.loaded {
		return
	}
	matchTokens.loaded = true
	if data, err := os.ReadFile(lib.dataPath("desktop-match.json")); err == nil {
		_ = json.Unmarshal(data, &matchTokens.list)
	}
}

// 调用方持有 matchTokens 锁。顺手去掉过期的。
func (lib *library) matchSave() {
	now := time.Now().Unix()
	kept := matchTokens.list[:0]
	for _, t := range matchTokens.list {
		if t.Expires > now {
			kept = append(kept, t)
		}
	}
	matchTokens.list = kept
	matchTokens.saved = time.Now()
	data, _ := json.MarshalIndent(matchTokens.list, "", "  ")
	tmp := lib.dataPath("desktop-match.json.tmp")
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, lib.dataPath("desktop-match.json"))
	}
}

func passPrint(a *account) string { return sha256Hex(a.Salt + "\x00" + a.Hash)[:16] }

// handleDesktopMatchToken：
//
//	POST {}            发一张新凭证，返回 {token, expires}（每个账号最多留 5 张，多了删最旧的）
//	POST {revoke: id}  撤销自己的一张（id 是摘要的前 12 位）
//	GET                自己的凭证 {tokens: [{id, created, expires, lastUsed}]}
func (lib *library) handleDesktopMatchToken(w http.ResponseWriter, r *http.Request) {
	a := currentUser(r)
	if a == nil || a.Role == roleGuest {
		writeJSON(w, 403, map[string]string{"error": "访客账号不能用桌面版的素材清单"})
		return
	}
	matchTokens.Lock()
	defer matchTokens.Unlock()
	lib.matchLoad()
	mine := func() []*matchToken {
		out := []*matchToken{}
		for _, t := range matchTokens.list {
			if t.User == a.Name {
				out = append(out, t)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Created > out[j].Created })
		return out
	}
	switch r.Method {
	case http.MethodGet:
		type row struct {
			ID       string `json:"id"`
			Created  int64  `json:"created"`
			Expires  int64  `json:"expires"`
			LastUsed int64  `json:"lastUsed,omitempty"`
		}
		out := []row{}
		now := time.Now().Unix()
		for _, t := range mine() {
			if t.Expires > now {
				out = append(out, row{t.Hash[:12], t.Created, t.Expires, t.LastUsed})
			}
		}
		writeJSON(w, 200, map[string]any{"tokens": out})
	case http.MethodPost:
		var body struct {
			Revoke string `json:"revoke"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return
		}
		if body.Revoke != "" {
			found := false
			for i, t := range matchTokens.list {
				if t.User == a.Name && strings.HasPrefix(t.Hash, body.Revoke) && len(body.Revoke) >= 12 {
					matchTokens.list = append(matchTokens.list[:i], matchTokens.list[i+1:]...)
					found = true
					break
				}
			}
			if !found {
				writeJSON(w, 404, map[string]string{"error": "没有这张凭证，可能已经撤销或过期了"})
				return
			}
			lib.matchSave()
			lib.activity.add(a.Name, "account", "撤销了一张桌面版素材清单凭证")
			writeJSON(w, 200, map[string]any{"ok": true})
			return
		}
		if old := mine(); len(old) >= matchTokenPerUser {
			drop := map[*matchToken]bool{}
			for _, t := range old[matchTokenPerUser-1:] {
				drop[t] = true
			}
			kept := matchTokens.list[:0]
			for _, t := range matchTokens.list {
				if !drop[t] {
					kept = append(kept, t)
				}
			}
			matchTokens.list = kept
		}
		token := randomToken("vm_")
		now := time.Now()
		t := &matchToken{Hash: sha256Hex(token), User: a.Name, Pass: passPrint(a), Created: now.Unix(), Expires: now.Add(matchTokenTTL).Unix()}
		matchTokens.list = append(matchTokens.list, t)
		lib.matchSave()
		writeJSON(w, 200, map[string]any{"token": token, "expires": t.Expires})
	default:
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
	}
}

// matchAccount：凭证对应的账号（凭证无效、过期、账号停用 / 变成访客 / 改了密码时为 nil）。
func (lib *library) matchAccount(r *http.Request) *account {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(token, "vm_") {
		return nil
	}
	hash := sha256Hex(token)
	matchTokens.Lock()
	defer matchTokens.Unlock()
	lib.matchLoad()
	for _, t := range matchTokens.list {
		if t.Hash != hash {
			continue
		}
		now := time.Now()
		if t.Expires <= now.Unix() {
			return nil
		}
		a := lib.accounts.userByName(t.User)
		if a == nil || a.Disabled || a.Role == roleGuest || passPrint(a) != t.Pass {
			return nil
		}
		if now.Unix()-t.LastUsed > 3600 { // 最近用过的时间，一小时记一次
			t.LastUsed = now.Unix()
			lib.matchSave()
		}
		return a
	}
	return nil
}

// handleDesktopMatch：/desktop-dl/match、/desktop-dl/thumb（凭 matchAccount，handleDesktopDL 转过来）。
func (lib *library) handleDesktopMatch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a := lib.matchAccount(r)
	if a == nil {
		writeJSON(w, 401, map[string]string{"error": "素材清单凭证无效或已过期：在桌面版里打开一次素材库就会换新的", "code": "token"})
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, a))
	switch strings.TrimPrefix(r.URL.Path, desktopDLPath) {
	case "plugins":
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]string{"error": "需要 GET"})
			return
		}
		writeJSON(w, 200, map[string]any{"items": lib.desktopPlugins(a)})
	case "match":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]string{"error": "需要 POST"})
			return
		}
		var body struct {
			GUIDs []string `json:"guids"`
			IDs   []string `json:"ids"`
			Links bool     `json:"links"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return
		}
		writeJSON(w, 200, lib.projectMatch(r, body.GUIDs, body.IDs, body.Links))
	case "thumb":
		lib.handleThumb(w, r)
	case "booth":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]string{"error": "需要 POST"})
			return
		}
		var body struct {
			IDs []string `json:"ids"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return
		}
		writeJSON(w, 200, map[string]any{"items": lib.boothLookup(r, body.IDs)})
	default:
		http.NotFound(w, r)
	}
}

type desktopPluginItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Dir       string `json:"dir"`
	Kind      string `json:"kind"`
	CanImport bool   `json:"canImport"`
}

func pluginCategoryKind(category string) string {
	n := strings.ToLower(strings.Join(strings.Fields(identifyCategory(category).key), ""))
	switch {
	case strings.Contains(n, "模型插件"), strings.Contains(n, "avatarplugin"):
		return "avatars"
	case strings.Contains(n, "世界插件"), strings.Contains(n, "地图插件"), strings.Contains(n, "worldplugin"), strings.Contains(n, "mapplugin"):
		return "worlds"
	}
	return ""
}

func (lib *library) desktopPlugins(user *account) []desktopPluginItem {
	items := []desktopPluginItem{}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		return items
	}
	vis := accountVisibility(user)
	for _, item := range lib.index.Items {
		category, _ := lib.itemCategory(item)
		kind := pluginCategoryKind(category)
		if kind == "" || !vis.allows(lib, item) {
			continue
		}
		title := lib.settings.ItemNames[bindKey(item)]
		if title == "" {
			title = item.Title
		}
		row := desktopPluginItem{ID: item.ID, Title: title, Dir: item.Dir, Kind: kind}
		if canDownloadItem(user, item) {
			for _, f := range item.Files {
				if strings.HasSuffix(strings.ToLower(f.Name), ".unitypackage") || listable(f.Name) {
					row.CanImport = true
					break
				}
			}
		}
		items = append(items, row)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Title < items[j].Title })
	return items
}
