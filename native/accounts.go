package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// 素材库自己的账号：
//   - 账号存在应用数据目录的 accounts.json；密码只存加盐的 PBKDF2-SHA256 慢哈希；
//   - 登录后发一个随机会话号（HttpOnly Cookie，30 天，快到期时自动续），服务端只存它的 SHA-256；
//   - 同一账号连续输错 5 次锁 5 分钟，同一 IP 连续输错 20 次锁 10 分钟；
//   - 第一个管理员来自飞牛「应用设置」里填的用户名和密码（环境变量 wizard_admin_user / wizard_admin_password）。
//     只在填的值变化时才创建或重置，之后在素材库里改的密码不会被重启改回去；
//   - 没登录什么都看不到；改动类请求必须带 X-VRC-Request 请求头（别的网站发不出来，防跨站伪造）；
//   - 管理员能做所有事；成员能浏览和整理（移动、合并、改名、绑定 Booth 号），不能删除、不能改全局设置、不能管账号。

const (
	roleAdmin      = "admin"
	roleMember     = "member"
	roleGuest      = "guest" // 访客：只能浏览，看不到成人内容和被屏蔽的分类（visibility.go）
	sessionCookie  = "vrc_session"
	userCookie     = "vrc_user" // 只给页面用来区分各账号的本地存储，不用于认证
	sessionTTL     = 30 * 24 * time.Hour
	csrfHeader     = "X-VRC-Request"
	maxNameFails   = 5 // 同一账号、同一来源连续输错：锁这个来源对这个账号
	nameLockTime   = 5 * time.Minute
	maxIPFails     = 20 // 同一来源（不管哪个账号）
	ipLockTime     = 10 * time.Minute
	maxGlobalFails = 30 // 同一账号、所有来源加起来：挡住换着 IP 猜同一个账号
	minPasswordLen = 6
)

var pbkdfIter = 310000 // 测试里调小

type account struct {
	Name         string          `json:"name"`
	Role         string          `json:"role"`
	Salt         string          `json:"salt"`
	Hash         string          `json:"hash"`
	Iter         int             `json:"iter"`
	Created      int64           `json:"created"`
	GuidePending bool            `json:"guidePending,omitempty"`
	Disabled     bool            `json:"disabled,omitempty"`
	AutoOff      string          `json:"autoOff,omitempty"` // 系统自动停用的原因（upkeep.go：points = 贡献分扣光）；管理员手动停用 / 启用时清掉
	LastSeen     int64           `json:"lastSeen,omitempty"`
	MyAvatars    []string        `json:"myAvatars,omitempty"`
	Favorites    []string        `json:"favorites,omitempty"` // 收藏的素材（bindKey：第一个压缩包名 + 大小，移动后仍认得）
	Prefs        map[string]any  `json:"prefs,omitempty"`     // 显示偏好（页面保存什么就存什么）
	Perms        map[string]bool `json:"perms,omitempty"`     // 成员的逐项权限（见 permNames）；没设过的项按 defaultPerms
	// BOOTH Lens 共享额度按素材库账号计算，个人 Key 不占用。
	LensDay  string `json:"lensDay,omitempty"`
	LensUsed int    `json:"lensUsed,omitempty"`
	// 每日下载限量（quota.go）：上限（字节，0 不限）、今天的日期、今天已用、今天开始下载过的文件
	DailyLimit int64            `json:"dailyLimit,omitempty"`
	DLDay      string           `json:"dlDay,omitempty"`
	DLUsed     int64            `json:"dlUsed,omitempty"`
	DLFiles    []string         `json:"dlFiles,omitempty"`
	DLBonus    int64            `json:"dlBonus,omitempty"` // 今天用贡献值换的额外额度（字节），换天清零
	Blocked    []string         `json:"blocked,omitempty"` // 访客：看不到的分类（树路径，大分类或其中的小分类）
	Streamer   bool             `json:"streamer,omitempty"`
	StreamDirs []string         `json:"streamDirs,omitempty"`
	Unlocks    map[string]int64 `json:"unlocks,omitempty"` // 念魔法咒语解锁下载的素材：bindKey → 到期时间（spell.go）
}

// 成员可以逐项开关的权限；管理员始终全部拥有
const (
	permOrganize = "organize" // 整理：移动、新建文件夹、撤销、合并补全、统一文件名
	permBooth    = "booth"    // BOOTH 绑定：在 BOOTH 上找、绑定 / 批量找 Booth 号、从 BOOTH 重新获取
	permDelete   = "delete"   // 删除：删除素材（进回收站）、合并时删文件
	permDownload = "download" // 下载原文件：下载压缩包、查看原图
	permUpload   = "upload"   // 上传素材
)

var permNames = []string{permOrganize, permBooth, permDelete, permDownload, permUpload}

// 新建成员和没设过的项的默认值：除了删除和上传都开
var defaultPerms = map[string]bool{permOrganize: true, permBooth: true, permDelete: false, permDownload: true, permUpload: false}

// can：这个账号有没有某项权限。
func (a *account) can(perm string) bool {
	if a == nil {
		return false
	}
	if a.Role == roleAdmin {
		return true
	}
	if a.Role == roleGuest {
		return perm == permDownload && a.Perms[perm] // 访客只可能有「下载原文件」，默认关
	}
	if v, ok := a.Perms[perm]; ok {
		return v
	}
	return defaultPerms[perm]
}

// effectivePerms：页面用的完整权限表。
func (a *account) effectivePerms() map[string]bool {
	out := map[string]bool{}
	for _, p := range permNames {
		out[p] = a.can(p)
	}
	return out
}

var permLabels = map[string]string{permOrganize: "整理", permBooth: "商品来源与 BOOTH", permDelete: "删除", permDownload: "下载原文件", permUpload: "上传"}

type session struct {
	User    string `json:"user"`
	Expires int64  `json:"expires"`
	Created int64  `json:"created"`
	active  int64  // 最近一次请求（只在内存里，用来显示是否在线）
	left    int64  // 页面关掉时报的「离开」（之后没有新请求就算离线）
}

// 页面开着时每分钟发一次心跳；这么久没动静就算离线
// 页面开着时每 30 秒发一次心跳（后台标签页可能被浏览器放慢到每分钟一次）；90 秒没动静就算离线，关页面时立即离线
const onlineWindow = 90

type failure struct {
	count int
	until time.Time
}

type accountStore struct {
	mu       sync.Mutex
	dir      string
	Accounts []*account          `json:"accounts"`
	Imported bool `json:"imported,omitempty"` // 迁移后忽略目标安装时已生效的管理员引导参数。
	AdminSig string              `json:"adminSig,omitempty"` // 最近一次按应用设置创建 / 重置管理员时，用户名和密码的 SHA-256
	Spells   map[string]*spell   `json:"spells,omitempty"`   // 魔法咒语 → 素材（spell.go）
	sessions map[string]*session // 会话号的 SHA-256 → 会话
	fails    map[string]*failure
}

func loadAccounts(dir string) *accountStore {
	s := &accountStore{dir: dir, sessions: map[string]*session{}, fails: map[string]*failure{}}
	if data, err := os.ReadFile(s.path()); err == nil {
		if err := json.Unmarshal(data, s); err != nil {
			log.Printf("账号文件读取失败：%v", err)
		}
	}
	if data, err := os.ReadFile(s.sessionPath()); err == nil {
		_ = json.Unmarshal(data, &s.sessions)
		if s.sessions == nil {
			s.sessions = map[string]*session{}
		}
	}
	return s
}

func (s *accountStore) path() string { return s.dir + string(os.PathSeparator) + "accounts.json" }
func (s *accountStore) sessionPath() string {
	return s.dir + string(os.PathSeparator) + "sessions.json"
}

// saveLocked：调用方持有锁。
func (s *accountStore) saveLocked() error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeBytesAtomic(s.path(), data)
}

func (s *accountStore) saveSessionsLocked() error {
	now := time.Now().Unix()
	for k, v := range s.sessions {
		if v.Expires < now {
			delete(s.sessions, k)
		}
	}
	data, err := json.Marshal(s.sessions)
	if err == nil {
		err = writeBytesAtomic(s.sessionPath(), data)
	}
	if err != nil {
		log.Printf("登录状态保存失败：%v", err)
	}
	return err
}

func hashPassword(password string, salt []byte, iter int) string {
	key, err := pbkdf2.Key(sha256.New, password, salt, iter, 32)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(key)
}

func (a *account) setPassword(password string) {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	a.Salt, a.Iter = base64.StdEncoding.EncodeToString(salt), pbkdfIter
	a.Hash = hashPassword(password, salt, a.Iter)
}

func (a *account) checkPassword(password string) bool {
	salt, err := base64.StdEncoding.DecodeString(a.Salt)
	if err != nil || a.Hash == "" {
		return false
	}
	got := hashPassword(password, salt, a.Iter)
	return subtle.ConstantTimeCompare([]byte(got), []byte(a.Hash)) == 1
}

func validName(name string) error {
	if name == "" || utf8.RuneCountInString(name) > 32 {
		return errors.New("用户名要 1–32 个字")
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return errors.New("用户名不能包含斜杠或控制字符")
		}
	}
	return nil
}

func validPassword(p string) error {
	if utf8.RuneCountInString(p) < minPasswordLen {
		return errors.New("密码至少 6 个字")
	}
	if len(p) > 256 {
		return errors.New("密码太长")
	}
	return nil
}

func (s *accountStore) findLocked(name string) *account {
	for _, a := range s.Accounts {
		if strings.EqualFold(a.Name, name) {
			return a
		}
	}
	return nil
}

func (s *accountStore) activeAdminsLocked() int {
	n := 0
	for _, a := range s.Accounts {
		if a.Role == roleAdmin && !a.Disabled {
			n++
		}
	}
	return n
}

func (s *accountStore) empty() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.Accounts) == 0
}

// bootstrap：按飞牛应用设置里填的管理员创建账号，或在密码改了时重置。返回是否新建了账号。
func (s *accountStore) bootstrap(name, password string, migrateAvatars []string) (bool, error) {
	name = strings.TrimSpace(name)
	if name == "" || password == "" {
		return false, nil
	}
	if err := validName(name); err != nil {
		return false, err
	}
	if err := validPassword(password); err != nil {
		return false, err
	}
	sum := sha256.Sum256([]byte(name + "\x00" + password))
	sig := hex.EncodeToString(sum[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if sig == s.AdminSig && (s.Imported || s.findLocked(name) != nil) {
		return false, nil
	}
	created := false
	a := s.findLocked(name)
	if a == nil {
		a = &account{Name: name, Created: time.Now().Unix(), MyAvatars: migrateAvatars, GuidePending: true}
		s.Accounts = append(s.Accounts, a)
		created = true
	} else {
		s.revokeLocked(a.Name)
	}
	a.Role, a.Disabled = roleAdmin, false
	a.setPassword(password)
	s.Imported = false
	s.AdminSig = sig
	if err := s.saveLocked(); err != nil {
		return created, err
	}
	s.saveSessionsLocked()
	return created, nil
}

func (s *accountStore) revokeLocked(name string) {
	for k, v := range s.sessions {
		if strings.EqualFold(v.User, name) {
			delete(s.sessions, k)
		}
	}
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// login：核对用户名和密码，成功时返回新的会话号。
func (s *accountStore) login(name, password, ip string) (string, *account, error) {
	name = strings.TrimSpace(name)
	// 按「账号 + 来源」锁：外网有人乱猜管理员密码，不会把局域网里的管理员也锁在外面
	nameKey, ipKey, globalKey := "n:"+strings.ToLower(name)+"\x00"+ip, "i:"+ip, "g:"+strings.ToLower(name)
	s.mu.Lock()
	now := time.Now()
	for _, k := range []string{nameKey, ipKey, globalKey} {
		if f := s.fails[k]; f != nil && now.Before(f.until) {
			s.mu.Unlock()
			return "", nil, errors.New("输错次数太多，请 " + itoa(int64(time.Until(f.until).Minutes())+1) + " 分钟后再试")
		}
	}
	a := s.findLocked(name)
	var snap account
	if a != nil {
		snap = *a
	}
	s.mu.Unlock()
	// 哈希放在锁外算（三十多万轮）；用户不存在时也算一次，响应时间不暴露用户名是否存在
	ok := false
	if a != nil {
		ok = snap.checkPassword(password)
	} else {
		(&account{Salt: "AAAAAAAAAAAAAAAAAAAAAA==", Hash: "x", Iter: pbkdfIter}).checkPassword(password)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok && (s.findLocked(name) != a || a.Hash != snap.Hash) {
		return "", nil, errors.New("账号已更新，请重新登录")
	}
	if !ok || a == nil || a.Disabled {
		for k, limit := range map[string]int{nameKey: maxNameFails, ipKey: maxIPFails, globalKey: maxGlobalFails} {
			f := s.fails[k]
			if f == nil || now.After(f.until) && !f.until.IsZero() {
				f = &failure{}
				s.fails[k] = f
			}
			f.count++
			if f.count >= limit {
				lock := nameLockTime
				if k == ipKey {
					lock = ipLockTime
				}
				f.until, f.count = now.Add(lock), 0
			}
		}
		if ok && a != nil && a.Disabled {
			if a.AutoOff == autoOffPoints {
				return "", nil, errors.New("贡献积分已经扣光，这个账号暂时停用了，可请其他成员赠送积分或找管理员加分（积分大于 0 后自动恢复）")
			}
			return "", nil, errors.New("这个账号已停用")
		}
		return "", nil, errors.New("用户名或密码不对")
	}
	delete(s.fails, nameKey)
	delete(s.fails, ipKey)
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	token := base64.RawURLEncoding.EncodeToString(buf)
	s.sessions[tokenKey(token)] = &session{User: a.Name, Created: now.Unix(), Expires: now.Add(sessionTTL).Unix(), active: now.Unix()}
	a.LastSeen = now.Unix()
	_ = s.saveLocked()
	s.saveSessionsLocked()
	out := *a
	return token, &out, nil
}

// userByToken：会话有效时返回账号的一份拷贝；快到期时自动续期。
func (s *accountStore) userByToken(token string) *account {
	if token == "" {
		return nil
	}
	key := tokenKey(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[key]
	now := time.Now()
	if sess == nil || sess.Expires < now.Unix() {
		return nil
	}
	a := s.findLocked(sess.User)
	if a == nil || a.Disabled {
		delete(s.sessions, key)
		return nil
	}
	sess.active = now.Unix()
	if time.Unix(sess.Expires, 0).Sub(now) < sessionTTL/2 {
		sess.Expires = now.Add(sessionTTL).Unix()
		s.saveSessionsLocked()
	}
	if now.Unix()-a.LastSeen > 3600 {
		a.LastSeen = now.Unix()
		_ = s.saveLocked()
	}
	return a.snapshot()
}

// snapshot：给请求用的账号副本。切片和 map 都复制一份：请求在锁外读它们，
// 同时别的请求可能在锁内改原账号（收藏、权限、念咒语解锁），共用同一个 map 会让 Go 直接崩溃。
func (a *account) snapshot() *account {
	out := *a
	out.Favorites = append([]string(nil), a.Favorites...)
	out.MyAvatars = append([]string(nil), a.MyAvatars...)
	out.Blocked = append([]string(nil), a.Blocked...)
	out.StreamDirs = append([]string(nil), a.StreamDirs...)
	out.Perms = make(map[string]bool, len(a.Perms))
	for k, v := range a.Perms {
		out.Perms[k] = v
	}
	out.Unlocks = make(map[string]int64, len(a.Unlocks))
	for k, v := range a.Unlocks {
		out.Unlocks[k] = v
	}
	out.Prefs = make(map[string]any, len(a.Prefs))
	for k, v := range a.Prefs {
		out.Prefs[k] = v
	}
	return &out
}

// left：页面关掉了（心跳带 bye）。这台设备立即算离线，下次有请求再算在线。
func (s *accountStore) left(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess := s.sessions[tokenKey(token)]; sess != nil {
		sess.left = sess.active // 等于这次请求记的 active：算离线；之后（下一秒起）再有请求又算在线
	}
}

func (s *accountStore) logout(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, tokenKey(token))
	s.saveSessionsLocked()
}

// update：在锁内修改某个账号并保存。
func (s *accountStore) update(name string, fn func(a *account) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	if a == nil {
		return errors.New("账号不存在")
	}
	before := a.snapshot()
	if err := fn(a); err != nil {
		*a = *before
		return err
	}
	if err := s.saveLocked(); err != nil {
		*a = *before
		return err
	}
	return nil
}

/* ---------- 请求里的当前账号 ---------- */

type ctxKey struct{}

func currentUser(r *http.Request) *account {
	a, _ := r.Context().Value(ctxKey{}).(*account)
	return a
}

func isAdmin(r *http.Request) bool {
	a := currentUser(r)
	return a != nil && a.Role == roleAdmin
}

// requiredRole：public 不用登录；member 登录就行；admin 只有管理员。没列出的改动类请求默认要管理员。
func requiredRole(method, path string) string {
	switch path {
	case "/api/source-vision", "/api/source-gpt":
		return roleAdmin
	case "/api/store-browser-config":
		return roleAdmin
	case "/api/store-browser", "/api/store-catalog", "/api/store-shelf", "/api/itch-owned", "/api/gumroad-owned", "/api/payhip-owned":
		return "perm:" + permBooth
	case "/api/source-search":
		if method == http.MethodGet {
			return "perm:" + permBooth
		}
		return roleAdmin
	case "/healthz", "/login", "/login/style.css", "/login/scene.js", "/login/form.js", "/login/scene.webp",
		"/login/locales.js", "/js/i18n.js", "/js/vendor/trim-web-app.js",
		"/icon.svg", "/api/login", "/api/logout", "/api/me",
		"/docs/qq-robot.md", "/docs/robot-integrations.md", "/docs/bot-api.md", "/docs/usage-notice.md":
		return "public"
	case "/api/trash", "/api/trash-file", "/api/backup", "/api/migration", "/api/migration-preview/paths", "/api/source-migration/import", "/api/source-migration/export", "/api/desktop-roots", "/api/candidate", "/api/folder-mode",
		"/api/accounts", "/api/diag", "/api/about/support", "/api/about/docker-update", "/diag", "/api/https", "/api/https/ca.crt", "/api/network", "/api/booth-accelerator", "/api/product-archive", "/api/extension-settings", "/api/bot-admin", "/api/category-template":
		return roleAdmin
	case "/api/live2d/core":
		return roleAdmin
	case "/api/assistant-admin":
		return roleAdmin // 里面有共用的 AI Key
	case "/api/assistant/status", "/api/assistant/chat", "/api/assistant/job", "/api/assistant/stop", "/api/assistant/reset":
		return roleMember // 访客能不能用看设置，在 handler 里查
	case "/api/boards":
		return roleMember // 每个账号存自己的搭配图；访客在 handler 里拒绝
	case "/api/booth-owned":
		return roleMember // 每个账号用自己的 BOOTH 登录、看自己的已购；绑定 / 下载在 handler 里按权限查，访客不能用
	case "/api/extension/lookup-batch":
		return roleMember // 批量查询是 POST，但只读（访客能不能用见 guestAllowed 和扩展设置）
	case "/api/delete", "/api/delete-preview", "/api/dup-review":
		return "perm:" + permDelete
	case "/raw", "/api/desktop-ticket":
		return roleMember // 有「下载原文件」权限，或念咒语解锁了这个素材（handleRaw 里检查）
	case "/api/desktop-match-token":
		return roleMember // 桌面版素材清单凭证：各人发、撤销自己的，访客在 handler 里拒绝
	case "/api/settings", "/api/plan", "/api/subplan":
		if method == http.MethodGet || method == http.MethodHead {
			return roleMember
		}
		return roleAdmin
	case "/api/move", "/api/undo", "/api/mkdir", "/api/rmdir", "/api/fix-names", "/api/strays", "/api/item-name":
		return "perm:" + permOrganize
	case "/api/suggest-ai": // 整理建议的 AI 兜底：看进度谁都行，开始要「整理」权限（用的是管理员的 Key）
		if method == http.MethodGet || method == http.MethodHead {
			return roleMember
		}
		return "perm:" + permOrganize
	case "/api/part-find": // 照图找件：成员能用（访客在 handler 里拒绝），建部位档案要「整理」权限（handler 里查）
		return roleMember
	case "/api/booth-lens", "/api/booth-lens-settings":
		return "perm:" + permBooth // 修改共享 Key 还需管理员权限，由 handler 校验
	case "/api/merge":
		if method == http.MethodGet || method == http.MethodHead {
			return roleMember // 看合并方案
		}
		return "perm:" + permOrganize
	case "/api/booth-bind", "/api/booth-batch", "/api/booth-refresh", "/api/booth-search", "/api/sources", "/api/source-review", "/api/source-import", "/api/no-source", "/api/source-direct", "/api/product-assist", "/api/store-media", "/api/youtube-poster", "/api/youtube-lease", "/api/source-preview", "/api/source-image":
		return "perm:" + permBooth
	case "/api/netdisk", "/api/upload/start", "/api/upload/check", "/api/upload/chunk", "/api/upload/finish", "/api/upload/cancel", "/api/upload/status":
		return "perm:" + permUpload
	case "/api/shop", "/api/shop/image", "/api/rescan", "/api/check", "/api/favorite", "/api/contrib", "/api/adult", "/api/ping", "/api/spell", "/api/spell/cast": // contrib：调整只有管理员；adult：标记要「整理」权限、分类只有管理员（各自 handler 里检查）
		return roleMember
	}
	if method == http.MethodGet || method == http.MethodHead {
		return roleMember
	}
	return roleAdmin
}

// clientIP：对方的地址。不看 X-Real-Ip / X-Forwarded-For 这类请求头——谁都能随便填，
// 暴露到外网后别人可以每次换一个假 IP 绕开登录锁定。经内网穿透进来时，要拿到访客的真实 IP，
// 用 HTTPS 端口的「代理协议」（https.go / proxyproto.go），连接的对方地址就是真实 IP。
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func secureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// authMiddleware：认证、防跨站伪造、按角色放行。
func (lib *library) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 机器人接口与旧入口共用 Bearer Token 校验，不看网页 Cookie。
		// 这里不放行别的东西——handler 自己验证，没有凭据一律 401
		if strings.HasPrefix(r.URL.Path, botPrefix) || strings.HasPrefix(r.URL.Path, legacyBotPrefix) ||
			strings.HasPrefix(r.URL.Path, botDownloadPath) || r.URL.Path == mcpPath {
			if lib.bot == nil {
				botErr(w, 404, "not_found", "机器人接口没有启用")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		// 桌面版取素材文件：凭下载票据（desktopdl.go 里检查），不看 Cookie
		if strings.HasPrefix(r.URL.Path, desktopDLPath) {
			next.ServeHTTP(w, r)
			return
		}
		need := requiredRole(r.Method, r.URL.Path)
		var user *account
		if c, err := r.Cookie(instanceCookieName(sessionCookie)); err == nil {
			user = lib.accounts.userByToken(c.Value)
		}
		if user != nil {
			r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, user))
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if redirectLibraryEntry(w, r.URL.Path, user != nil) {
				return
			}
		}
		// 改动类请求必须带自定义请求头：别的网站（包括飞牛上同域名下的其他应用）发跨域请求带不上它
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get(csrfHeader) == "" {
			writeJSON(w, 403, map[string]string{"error": "请求缺少 " + csrfHeader + " 头"})
			return
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/") {
			w, r = withPoints(w, r)
		}
		if need == "public" {
			next.ServeHTTP(w, r)
			return
		}
		if user == nil {
			if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/thumb" || r.URL.Path == "/raw" {
				writeJSON(w, 401, map[string]string{"error": "请先登录", "login": "1"})
				return
			}
			http.Error(w, "请先登录", http.StatusUnauthorized)
			return
		}
		// 访客：只能用浏览相关的接口（返回内容按可见范围过滤，见 visibility.go）
		if user.Role == roleGuest && !guestAllowed(r.Method, r.URL.Path) {
			writeJSON(w, 403, map[string]string{"error": "访客账号不能使用这个功能"})
			return
		}
		if need == roleAdmin && user.Role != roleAdmin {
			writeJSON(w, 403, map[string]string{"error": "需要管理员权限"})
			return
		}
		if perm, ok := strings.CutPrefix(need, "perm:"); ok && !user.can(perm) {
			writeJSON(w, 403, map[string]string{"error": "这个账号没有「" + permLabels[perm] + "」权限，请找管理员开通"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// 浏览器的 Cookie 不按端口区分，飞牛测试包需要单独的登录 Cookie。
func instanceCookieName(name string) string {
	if deployment == fnosTestDeployment {
		return name + "_test"
	}
	return name
}

func setSessionCookies(w http.ResponseWriter, r *http.Request, token, name string, maxAge int) {
	secure := secureRequest(r)
	http.SetCookie(w, &http.Cookie{Name: instanceCookieName(sessionCookie), Value: token, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
	http.SetCookie(w, &http.Cookie{Name: instanceCookieName(userCookie), Value: url.QueryEscape(name), Path: "/", MaxAge: maxAge, Secure: secure, SameSite: http.SameSiteLaxMode})
}

/* ---------- 接口 ---------- */

// handleLogin：POST /api/login {name, password}
func (lib *library) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	if lib.accounts.empty() {
		writeJSON(w, 409, map[string]string{"error": "还没有管理员账号", "setup": "1"})
		return
	}
	token, a, err := lib.accounts.login(body.Name, body.Password, clientIP(r))
	if err != nil {
		log.Printf("登录失败：%q 来自 %s：%v", body.Name, clientIP(r), err)
		writeJSON(w, 401, map[string]string{"error": err.Error()})
		return
	}
	setSessionCookies(w, r, token, a.Name, int(sessionTTL.Seconds()))
	lib.activity.add(a.Name, "login", "登录（"+clientIP(r)+"）")
	writeJSON(w, 200, map[string]any{"ok": true, "name": a.Name, "role": a.Role})
}

func (lib *library) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(instanceCookieName(sessionCookie)); err == nil {
		lib.accounts.logout(c.Value)
	}
	setSessionCookies(w, r, "", "", -1)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleMe：GET 当前账号；POST 改自己的密码 {oldPassword, newPassword}、显示偏好 {prefs}、我的模型 {myAvatars}。
func (lib *library) handleMe(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user == nil {
		writeJSON(w, 401, map[string]any{"error": "请先登录", "login": "1", "setup": lib.accounts.empty(), "localRecovery": lib.localRecovery && r.Host == lib.listen})
		return
	}
	if r.Method == http.MethodPost {
		var body struct {
			OldPassword *string        `json:"oldPassword"`
			NewPassword *string        `json:"newPassword"`
			Prefs       map[string]any `json:"prefs"`
			MyAvatars   *[]string      `json:"myAvatars"`
			Streamer    *bool          `json:"streamer"`
			StreamDirs  *[]string      `json:"streamDirs"`
			GuideDone   bool           `json:"guideDone"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		if body.NewPassword != nil {
			if user.Role == roleGuest { // 访客账号常是几个人共用：密码只能由管理员重置
				writeJSON(w, 403, map[string]string{"error": "访客账号不能修改密码，需要时请找管理员重置"})
				return
			}
			if err := validPassword(*body.NewPassword); err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			if body.OldPassword == nil || !user.checkPassword(*body.OldPassword) {
				writeJSON(w, 400, map[string]string{"error": "原密码不对"})
				return
			}
		}
		var streamDirs []string
		if body.StreamDirs != nil {
			var err error
			streamDirs, err = lib.cleanTreePaths(*body.StreamDirs)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
		}
		err := lib.accounts.update(user.Name, func(a *account) error {
			if body.GuideDone {
				a.GuidePending = false
			}
			if body.StreamDirs != nil {
				a.StreamDirs = streamDirs
			}
			if body.Streamer != nil {
				a.Streamer = *body.Streamer
			}
			if body.NewPassword != nil {
				a.setPassword(*body.NewPassword)
			}
			if body.Prefs != nil {
				if a.Prefs == nil {
					a.Prefs = map[string]any{}
				}
				for k, v := range body.Prefs {
					if _, exists := a.Prefs[k]; len(k) <= 40 && (exists || len(a.Prefs) < 100) {
						a.Prefs[k] = v
					}
				}
			}
			if body.MyAvatars != nil {
				a.MyAvatars = *body.MyAvatars
			}
			return nil
		})
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		if body.NewPassword != nil {
			// 改密码后其他设备上的登录全部失效，当前设备换一个新会话
			lib.accounts.mu.Lock()
			lib.accounts.revokeLocked(user.Name)
			lib.accounts.saveSessionsLocked()
			lib.accounts.mu.Unlock()
			token, a, err := lib.accounts.login(user.Name, *body.NewPassword, clientIP(r))
			if err == nil {
				setSessionCookies(w, r, token, a.Name, int(sessionTTL.Seconds()))
			}
		}
		user = lib.accounts.userByName(user.Name)
		if body.Streamer != nil || body.StreamDirs != nil {
			lib.catalogRevision.Add(1)
		}
	}
	lib.mu.RLock()
	categorySetup := user.Role == roleAdmin && lib.settings.CategorySetupPending
	lib.mu.RUnlock()
	writeJSON(w, 200, map[string]any{"name": user.Name, "role": user.Role, "prefs": nonNilMap(user.Prefs), "favorites": len(user.Favorites), "perms": user.effectivePerms(),
		"quota": lib.accounts.quota(user.Name), "streamer": user.Streamer, "streamDirs": user.StreamDirs,
		"guidePending": user.GuidePending, "categorySetupPending": categorySetup, "deployment": appUpdateChannel()})
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// names：所有账号名（贡献排行里没得过分的也列出来）。
func (s *accountStore) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.Accounts))
	for _, a := range s.Accounts {
		out = append(out, a.Name)
	}
	return out
}

func (s *accountStore) userByName(name string) *account {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	if a == nil {
		return nil
	}
	return a.snapshot()
}

// handleFavorite：POST /api/favorite {id, on}
func (lib *library) handleFavorite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	lib.mu.RLock()
	item := lib.item(body.ID)
	if !lib.visibilityFor(r).allows(lib, item) {
		item = nil
	}
	key := ""
	if item != nil {
		key = bindKey(item)
	}
	lib.mu.RUnlock()
	if item == nil {
		writeJSON(w, 404, map[string]string{"error": "素材已不存在，请刷新后重试"})
		return
	}
	err := lib.accounts.update(currentUser(r).Name, func(a *account) error {
		kept := a.Favorites[:0]
		for _, f := range a.Favorites {
			if f != key {
				kept = append(kept, f)
			}
		}
		a.Favorites = kept
		if body.On {
			a.Favorites = append(a.Favorites, key)
		}
		return nil
	})
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "fav": body.On})
}

// favSet：当前账号收藏的素材（bindKey 集合）。
func favSet(r *http.Request) map[string]bool {
	out := map[string]bool{}
	if a := currentUser(r); a != nil {
		for _, f := range a.Favorites {
			out[f] = true
		}
	}
	return out
}

// myAvatarsOf：当前账号的「我的模型」。
func myAvatarsOf(r *http.Request) []string {
	if a := currentUser(r); a != nil {
		return a.MyAvatars
	}
	return nil
}

type accountRow struct {
	Name     string          `json:"name"`
	Role     string          `json:"role"`
	Created  int64           `json:"created"`
	LastSeen int64           `json:"lastSeen,omitempty"`
	Disabled bool            `json:"disabled,omitempty"`
	AutoOff  string          `json:"autoOff,omitempty"` // 系统自动停用的原因（points：贡献分扣光）
	Sessions int             `json:"sessions"`
	Online   int             `json:"online"`           // 现在开着页面的设备数
	Recent   int             `json:"recent"`           // 5 分钟内用过的设备数（手机锁屏、后台标签页会被系统暂停，心跳停了就不算「在线」）
	Active   int64           `json:"active,omitempty"` // 最近一次活动（应用启动以来）
	Self     bool            `json:"self,omitempty"`
	Perms    map[string]bool `json:"perms"`
	Limit    int64           `json:"limit"` // 每日下载上限（字节，0 不限）
	Today    int64           `json:"today"` // 今天已下载
	Blocked  []string        `json:"blocked,omitempty"`
}

// handleAccounts：管理员管理账号。GET 列表；POST {action: create|reset|role|disable|enable|delete, name, password, role}
func (lib *library) handleAccounts(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	s := lib.accounts
	if r.Method == http.MethodPost {
		var body struct {
			Action   string          `json:"action"`
			Name     string          `json:"name"`
			Password string          `json:"password"`
			Role     string          `json:"role"`
			Perms    map[string]bool `json:"perms"`
			LimitGB  float64         `json:"limitGB"` // action=limit：每日下载上限（GB，0 不限）
			Blocked  []string        `json:"blocked"` // action=blocked：访客看不到的分类
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		body.Name = strings.TrimSpace(body.Name)
		var err error
		if body.Action == "blocked" {
			var dirs []string
			if dirs, err = lib.cleanTreePaths(body.Blocked); err == nil {
				err = s.update(body.Name, func(a *account) error {
					if a.Role != roleGuest {
						return errors.New("只有访客账号能设置看不到的分类")
					}
					a.Blocked = dirs
					return nil
				})
			}
		} else if body.Action == "perms" {
			err = s.setPerms(body.Name, body.Perms)
		} else if body.Action == "limit" {
			if body.LimitGB < 0 || body.LimitGB > 1e6 {
				err = errors.New("上限请填 0（不限）或正数（GB）")
			} else {
				err = s.setLimit(body.Name, int64(body.LimitGB*(1<<30)))
			}
		} else {
			err = s.adminAction(me.Name, body.Action, body.Name, body.Password, body.Role)
		}
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		log.Printf("账号：%s 对 %q 执行了 %s", me.Name, body.Name, body.Action)
		switch body.Action {
		case "blocked", "role", "perms", "create", "disable", "enable", "delete":
			lib.catalogRevision.Add(1)
		}
		if body.Action == "create" || body.Action == "role" {
			if a := s.userByName(body.Name); a != nil && a.Role == roleMember && lib.contribs != nil {
				lib.enrollMember(a.Name, time.Now()) // 新成员送分（以前当过成员的不再送）
			}
		}
		lib.note(r, "account", accountActionText(body.Action, body.Name, body.Role))
	}
	s.mu.Lock()
	rows := []accountRow{}
	for _, a := range s.Accounts {
		n, online, recent, active := 0, 0, 0, int64(0)
		now := time.Now().Unix()
		for _, sess := range s.sessions {
			if strings.EqualFold(sess.User, a.Name) && sess.Expires > now {
				n++
				if now-sess.active < onlineWindow && sess.left < sess.active {
					online++
				}
				if now-sess.active < 300 {
					recent++
				}
				active = max(active, sess.active)
			}
		}
		rollQuotaLocked(a, time.Now())
		rows = append(rows, accountRow{Name: a.Name, Role: a.Role, Created: a.Created, LastSeen: a.LastSeen, Disabled: a.Disabled, AutoOff: a.AutoOff, Sessions: n, Online: online, Recent: recent, Active: active, Self: strings.EqualFold(a.Name, me.Name), Perms: a.effectivePerms(),
			Limit: a.DailyLimit, Today: a.DLUsed, Blocked: a.Blocked})
	}
	s.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Role != rows[j].Role {
			return rows[i].Role == roleAdmin
		}
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})
	writeJSON(w, 200, map[string]any{"accounts": rows})
}

func (s *accountStore) adminAction(me, action, name, password, role string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	self := strings.EqualFold(name, me)
	switch action {
	case "create":
		if err := validName(name); err != nil {
			return err
		}
		if a != nil {
			return errors.New("已经有这个用户名了")
		}
		if err := validPassword(password); err != nil {
			return err
		}
		if role != roleAdmin && role != roleGuest {
			role = roleMember
		}
		a = &account{Name: name, Role: role, Created: time.Now().Unix(), GuidePending: role != roleGuest}
		a.setPassword(password)
		s.Accounts = append(s.Accounts, a)
	case "reset":
		if a == nil {
			return errors.New("账号不存在")
		}
		if err := validPassword(password); err != nil {
			return err
		}
		a.setPassword(password)
		s.revokeLocked(a.Name)
	case "role":
		if a == nil {
			return errors.New("账号不存在")
		}
		if role != roleAdmin && role != roleMember && role != roleGuest {
			return errors.New("未知角色")
		}
		if a.Role == roleAdmin && role != roleAdmin && !a.Disabled && s.activeAdminsLocked() <= 1 {
			return errors.New("至少要留一个管理员")
		}
		a.Role = role
	case "disable":
		if a == nil {
			return errors.New("账号不存在")
		}
		if self {
			return errors.New("不能停用自己")
		}
		if a.Role == roleAdmin && !a.Disabled && s.activeAdminsLocked() <= 1 {
			return errors.New("至少要留一个管理员")
		}
		a.Disabled, a.AutoOff = true, ""
		s.revokeLocked(a.Name)
	case "enable":
		if a == nil {
			return errors.New("账号不存在")
		}
		a.Disabled, a.AutoOff = false, ""
	case "delete":
		if a == nil {
			return errors.New("账号不存在")
		}
		if self {
			return errors.New("不能删除自己")
		}
		if a.Role == roleAdmin && !a.Disabled && s.activeAdminsLocked() <= 1 {
			return errors.New("至少要留一个管理员")
		}
		kept := s.Accounts[:0]
		for _, x := range s.Accounts {
			if x != a {
				kept = append(kept, x)
			}
		}
		s.Accounts = kept
		s.revokeLocked(name)
	default:
		return errors.New("未知操作")
	}
	s.saveSessionsLocked()
	return s.saveLocked()
}

// myAvatars：当前账号的「我的模型」；没有账号系统时（只在测试里）用全局设置。
func (lib *library) myAvatars(r *http.Request) []string {
	if lib.accounts == nil {
		lib.mu.RLock()
		defer lib.mu.RUnlock()
		return avatarSelections(lib.settings.MyAvatars)
	}
	return avatarSelections(myAvatarsOf(r))
}

// canDelete：能不能删除文件（进回收站）——管理员，或有「删除」权限的成员；没有账号系统时（只在测试里）不限。
func (lib *library) canDelete(r *http.Request) bool {
	return lib.accounts == nil || currentUser(r).can(permDelete)
}

// setPerms：改某个成员的逐项权限（只认 permNames 里的项）。
func (s *accountStore) setPerms(name string, perms map[string]bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	if a == nil {
		return errors.New("账号不存在")
	}
	if a.Role == roleAdmin {
		return errors.New("管理员始终拥有全部权限")
	}
	if a.Perms == nil {
		a.Perms = map[string]bool{}
	}
	for _, p := range permNames {
		if v, ok := perms[p]; ok {
			a.Perms[p] = v
		}
	}
	return s.saveLocked()
}

func accountActionText(action, name, role string) string {
	switch action {
	case "create":
		return "新建账号「" + name + "」"
	case "reset":
		return "重置「" + name + "」的密码"
	case "role":
		if role == roleAdmin {
			return "把「" + name + "」设为管理员"
		}
		return "把「" + name + "」设为成员"
	case "disable":
		return "停用账号「" + name + "」"
	case "enable":
		return "启用账号「" + name + "」"
	case "delete":
		return "删除账号「" + name + "」"
	case "perms":
		return "修改「" + name + "」的权限"
	case "limit":
		return "修改「" + name + "」的每日下载上限"
	}
	return action + "「" + name + "」"
}
