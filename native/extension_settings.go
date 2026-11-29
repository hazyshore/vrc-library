package main

import (
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// 「设置 → 浏览器扩展」：管理员可以整体关掉扩展查询、不给访客用、调名称匹配的灵敏度；
// 看最近谁用扩展查过（只记在内存里，应用重启后从头算）。配置存在数据目录 extension.json。

type extensionConfig struct {
	Disabled  bool   `json:"disabled,omitempty"`  // 默认开
	NoGuests  bool   `json:"noGuests,omitempty"`  // 默认访客也能用
	NameMatch string `json:"nameMatch,omitempty"` // "" / normal：正常；strict：只要名字一样或整段包含；off：不按名称找
}

func (c extensionConfig) nameMode() string {
	switch c.NameMatch {
	case "strict", "off":
		return c.NameMatch
	}
	return "normal"
}

var extensionSettings = &extensionStore{}

type extensionStore struct {
	mu   sync.RWMutex
	path string
	cfg  extensionConfig
}

func (s *extensionStore) load(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path, s.cfg = path, extensionConfig{}
	if data, err := os.ReadFile(path); err == nil {
		json.Unmarshal(data, &s.cfg)
	}
}

func (s *extensionStore) get() extensionConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *extensionStore) set(c extensionConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		if err := writeJSONAtomic(s.path, c); err != nil {
			return err
		}
	}
	s.cfg = c
	return nil
}

/* ---------- 使用情况：谁、什么时候、查了多少个商品、用的哪个浏览器 ---------- */

type extensionUser struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Last    int64  `json:"last"`    // 最后一次请求（毫秒）
	Queries int    `json:"queries"` // 查过的商品数（批量查询按里面的个数算）
	Today   int    `json:"today"`
	day     string
	Client  string `json:"client,omitempty"` // 浏览器（从 User-Agent 粗略认）
}

var extensionUsage = &extensionUsageLog{users: map[string]*extensionUser{}}

type extensionUsageLog struct {
	mu    sync.Mutex
	users map[string]*extensionUser
}

// record：n 是这次查了几个商品（info 这类连接检查记 0，只更新最后时间）。
func (l *extensionUsageLog) record(a *account, r *http.Request, n int) {
	if a == nil {
		return
	}
	now := time.Now()
	day := now.Format("2006-01-02")
	l.mu.Lock()
	defer l.mu.Unlock()
	u := l.users[a.Name]
	if u == nil {
		u = &extensionUser{Name: a.Name}
		l.users[a.Name] = u
	}
	if u.day != day {
		u.day, u.Today = day, 0
	}
	u.Role, u.Last, u.Client = a.Role, now.UnixMilli(), browserName(r.UserAgent())
	u.Queries += n
	u.Today += n
}

func (l *extensionUsageLog) list() []extensionUser {
	day := time.Now().Format("2006-01-02")
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]extensionUser, 0, len(l.users))
	for _, u := range l.users {
		c := *u
		if c.day != day {
			c.Today = 0
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	return out
}

// browserName：User-Agent 里认出常见浏览器，只给设置页看个大概。
func browserName(ua string) string {
	for _, b := range []struct{ key, name string }{
		{"Edg/", "Edge"}, {"OPR/", "Opera"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
	} {
		if strings.Contains(ua, b.key) {
			return b.name
		}
	}
	return ""
}

// handleExtensionSettings：GET 配置 + 使用情况 + 接入信息；POST {disabled, noGuests, nameMatch} 保存。只有管理员。
func (lib *library) handleExtensionSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var c extensionConfig
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&c) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		if c.NameMatch == "normal" {
			c.NameMatch = ""
		}
		if c.NameMatch != "" && c.NameMatch != "strict" && c.NameMatch != "off" {
			writeJSON(w, 400, map[string]string{"error": "名称匹配只能是 normal、strict 或 off"})
			return
		}
		if err := extensionSettings.set(c); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		lib.note(r, "settings", "修改浏览器扩展设置")
	default:
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	c := extensionSettings.get()
	writeJSON(w, 200, map[string]any{
		"disabled": c.Disabled, "noGuests": c.NoGuests, "nameMatch": c.nameMode(),
		"protocolVersion": extensionProtocol, "libraryVersion": version, "maxBatch": extensionMaxBatch,
		"usage": extensionUsage.list(),
	})
}
