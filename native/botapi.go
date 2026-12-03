package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// 机器人共用 /api/bot/v1/，契约见 static/docs/bot-api.md。
//   - 只认 Authorization: Bearer <专用 Token>，不看 Cookie、不要 CSRF 头；管理 Token 的网页（/api/bot-admin）照旧要管理员登录。
//   - Token 由管理员创建，绑定一个素材库账号和一组 scope；只存 SHA-256 摘要，明文只在创建时显示一次。
//   - 每次请求都重新检查：Token 没撤销没过期、账号还在没停用、scope 够；可见范围沿用账号（访客的屏蔽分类），
//     成人内容默认不出现（创建 Token 时可以单独允许）。
//   - 返回的都是只读 DTO：没有 NAS 路径、解压密码、Cookie；查询不触发补图、抓资料、写说明。
//   - 文件票据和咒语在 botshare.go，免费鸡蛋在 botfree.go。

const (
	botPrefix       = "/api/bot/v1/"
	legacyBotPrefix = "/api/coopanion/v1/"
	botDownloadPath = "/coopanion-download/"
	botRatePerMin   = 120
	botMaxLimit     = 10
	botDescMax      = 2400
	botFilesMax     = 20
)

var botScopeNames = []string{"catalog:read", "stats:read", "freebies:read", "freebies:download", "share:create", "share:revoke", "spell:create"}

type botToken struct {
	ID       string   `json:"id"`   // bt_ + 12 位十六进制（给人看、撤销用，不是凭据）
	Name     string   `json:"name"` // 管理员起的名字（「肥鱼」）
	Hash     string   `json:"hash"` // SHA-256(明文) 十六进制
	User     string   `json:"user"` // 绑定的素材库账号
	Scopes   []string `json:"scopes"`
	Adult    bool     `json:"adult,omitempty"` // 允许成人内容（默认不出现）
	Created  int64    `json:"created"`
	Expires  int64    `json:"expires,omitempty"` // 0 = 不过期
	Revoked  int64    `json:"revoked,omitempty"`
	LastUsed int64    `json:"lastUsed,omitempty"`
}

func (t *botToken) has(scope string) bool { return containsString(t.Scopes, scope) }

type botIdem struct {
	Token   string          `json:"token"`
	Kind    string          `json:"kind"` // share / spell
	Key     string          `json:"key"`
	Hash    string          `json:"hash"` // 请求内容摘要：同一个幂等键换了内容 → 409
	Result  json.RawMessage `json:"result"`
	Status  int             `json:"status"`
	Created int64           `json:"created"`
}

type botStore struct {
	mu     sync.Mutex
	path   string
	Tokens []*botToken          `json:"tokens"`
	Shares []*botShare          `json:"shares"`
	Spells []*botSpellRecord    `json:"spells"`
	Jobs   []*botJob            `json:"jobs"` // 下载免费鸡蛋的任务（botfreedl.go）
	Idem   map[string]*botIdem  `json:"idem"`
	rate   map[string][]int64 // Token → 最近一分钟的请求时间（只在内存里）
}

func loadBotStore(path string) *botStore {
	s := &botStore{path: path, Idem: map[string]*botIdem{}, rate: map[string][]int64{}}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, s); err != nil {
			log.Printf("机器人接口：读取 %s 失败：%v", path, err)
		}
	}
	if s.Idem == nil {
		s.Idem = map[string]*botIdem{}
	}
	return s
}

// saveLocked：调用方持有 s.mu。顺便清掉过期很久的票据、幂等记录。
func (s *botStore) saveLocked() error {
	cut := time.Now().Add(-14 * 24 * time.Hour).Unix()
	kept := s.Shares[:0]
	for _, sh := range s.Shares {
		if sh.Created >= cut {
			kept = append(kept, sh)
		}
	}
	s.Shares = kept
	keptSp := s.Spells[:0]
	for _, sp := range s.Spells {
		if sp.Created >= cut {
			keptSp = append(keptSp, sp)
		}
	}
	s.Spells = keptSp
	keptJobs := s.Jobs[:0]
	for _, j := range s.Jobs {
		if j.Created >= cut {
			keptJobs = append(keptJobs, j)
		}
	}
	s.Jobs = keptJobs
	for k, v := range s.Idem {
		if v.Created < cut {
			delete(s.Idem, k)
		}
	}
	return writeJSONAtomic(s.path, s)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func randomToken(prefix string) string {
	b := make([]byte, 32) // 256 bit
	_, _ = rand.Read(b)
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

/* ---------- 错误与通用 ---------- */

func botErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

func botTime(t time.Time) string { return t.Format(time.RFC3339) }

var botIDPattern = func(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// botLimit：limit 参数（1～10，默认 def）；不合法返回 0。
func botLimit(raw string, def int) int {
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > botMaxLimit {
		return 0
	}
	return n
}

// 游标：偏移量 + 筛选条件指纹（换了条件或 Token 的旧游标拒绝，不会静默错页）
type botCursor struct {
	O int    `json:"o"`
	P int    `json:"p,omitempty"` // 免费鸡蛋：BOOTH 页码
	F string `json:"f"`
}

func encodeCursor(c botCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(raw, finger string) (botCursor, bool) {
	if raw == "" {
		return botCursor{F: finger}, true
	}
	if len(raw) > 256 {
		return botCursor{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	var c botCursor
	if err != nil || json.Unmarshal(b, &c) != nil || c.F != finger || c.O < 0 || c.P < 0 {
		return botCursor{}, false
	}
	return c, true
}

func cursorFinger(parts ...string) string { return sha256Hex(strings.Join(parts, "\x00"))[:16] }

/* ---------- 认证 ---------- */

type botCaller struct {
	tok  *botToken // 副本
	acct *account  // 副本
}

// botAuth：检查 Bearer Token；失败时已写好错误响应，返回 nil。
func (lib *library) botAuth(w http.ResponseWriter, r *http.Request) *botCaller {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" || len(raw) > 256 {
		botErr(w, 401, "unauthorized", "缺少或无效的机器人凭据")
		return nil
	}
	hash := sha256Hex(raw)
	s := lib.bot
	now := time.Now()
	s.mu.Lock()
	var tok *botToken
	for _, t := range s.Tokens {
		if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(hash)) == 1 {
			tok = t
		}
	}
	if tok == nil || tok.Revoked != 0 || tok.Expires != 0 && now.Unix() >= tok.Expires {
		s.mu.Unlock()
		botErr(w, 401, "unauthorized", "机器人凭据无效、已过期或已撤销")
		return nil
	}
	// 限流：每个 Token 每分钟 botRatePerMin 次
	recent := s.rate[tok.ID][:0]
	for _, t := range s.rate[tok.ID] {
		if now.Unix()-t < 60 {
			recent = append(recent, t)
		}
	}
	if len(recent) >= botRatePerMin {
		s.rate[tok.ID] = recent
		s.mu.Unlock()
		w.Header().Set("Retry-After", "30")
		botErr(w, 429, "rate_limited", "请求太频繁，请稍后再试")
		return nil
	}
	s.rate[tok.ID] = append(recent, now.Unix())
	if now.Unix()-tok.LastUsed > 300 {
		tok.LastUsed = now.Unix()
		_ = s.saveLocked()
	}
	copyTok := *tok
	copyTok.Scopes = append([]string(nil), tok.Scopes...)
	s.mu.Unlock()
	a := lib.accounts.userByName(copyTok.User)
	if a == nil || a.Disabled {
		botErr(w, 403, "account_disabled", "Token 绑定的素材库账号不存在或已停用")
		return nil
	}
	return &botCaller{tok: &copyTok, acct: a}
}

func (c *botCaller) need(w http.ResponseWriter, scope string) bool {
	if !c.tok.has(scope) {
		botErr(w, 403, "forbidden", "这个 Token 没有 "+scope+" 权限")
		return false
	}
	return true
}

// botVisible：这个调用方能不能看到这个素材。调用方持有 lib.mu 读锁。
func (lib *library) botVisible(c *botCaller, item *Item) bool {
	if item == nil {
		return false
	}
	if c.acct.Role == roleGuest {
		if !(&visibility{blocked: c.acct.Blocked}).allows(lib, item) {
			return false
		}
	}
	return c.tok.Adult || !lib.isAdultLocked(item)
}

/* ---------- 路由 ---------- */

// 两条入口共用认证、限流和幂等记录，已有 Coopanion 客户端可继续使用原地址。
func (lib *library) handleBot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rest, current := strings.CutPrefix(r.URL.Path, botPrefix)
	if !current {
		rest = strings.TrimPrefix(r.URL.Path, legacyBotPrefix)
	}
	rec := &botRecorder{ResponseWriter: w}
	w = rec
	c := lib.botAuth(w, r)
	if c == nil {
		noteBotReject("", r, rec)
		return
	}
	defer noteBotReject(c.tok.Name, r, rec)
	method := r.Method
	get := method == http.MethodGet || method == http.MethodHead
	switch {
	case rest == "info":
		if !get {
			botErr(w, 405, "method_not_allowed", "需要 GET")
			return
		}
		lib.botInfo(w, c)
	case rest == "search":
		if !get {
			botErr(w, 405, "method_not_allowed", "需要 GET")
			return
		}
		if c.need(w, "catalog:read") {
			lib.botSearch(w, r, c)
		}
	case strings.HasPrefix(rest, "items/"):
		if !get {
			botErr(w, 405, "method_not_allowed", "需要 GET")
			return
		}
		if c.need(w, "catalog:read") {
			lib.botItem(w, c, strings.TrimPrefix(rest, "items/"))
		}
	case rest == "facets":
		if !get {
			botErr(w, 405, "method_not_allowed", "需要 GET")
			return
		}
		if c.need(w, "catalog:read") {
			lib.botFacets(w, r, c)
		}
	case rest == "stats":
		if !get {
			botErr(w, 405, "method_not_allowed", "需要 GET")
			return
		}
		if c.need(w, "stats:read") {
			lib.botStats(w, c)
		}
	case rest == "freebies":
		if !get {
			botErr(w, 405, "method_not_allowed", "需要 GET")
			return
		}
		if c.need(w, "freebies:read") {
			lib.botFreebies(w, r, c)
		}
	case rest == "freebies/downloads":
		if method != http.MethodPost {
			botErr(w, 405, "method_not_allowed", "需要 POST")
			return
		}
		if c.need(w, "freebies:download") {
			lib.botFreeDownload(w, r, c)
		}
	case strings.HasPrefix(rest, "freebies/downloads/"):
		if !get {
			botErr(w, 405, "method_not_allowed", "需要 GET")
			return
		}
		if c.need(w, "freebies:download") {
			lib.botFreeJob(w, c, strings.TrimPrefix(rest, "freebies/downloads/"))
		}
	case strings.HasPrefix(rest, "freebies/"):
		if !get {
			botErr(w, 405, "method_not_allowed", "需要 GET")
			return
		}
		if c.need(w, "freebies:read") {
			lib.botFreePreview(w, c, strings.TrimPrefix(rest, "freebies/"))
		}
	case rest == "shares":
		if method != http.MethodPost {
			botErr(w, 405, "method_not_allowed", "需要 POST")
			return
		}
		if c.need(w, "share:create") {
			lib.botCreateShare(w, r, c)
		}
	case strings.HasPrefix(rest, "shares/"):
		if method != http.MethodDelete {
			botErr(w, 405, "method_not_allowed", "需要 DELETE")
			return
		}
		if c.need(w, "share:revoke") {
			lib.botRevokeShare(w, c, strings.TrimPrefix(rest, "shares/"))
		}
	case rest == "spells":
		if method != http.MethodPost {
			botErr(w, 405, "method_not_allowed", "需要 POST")
			return
		}
		if c.need(w, "spell:create") {
			lib.botCreateSpell(w, r, c)
		}
	default:
		botErr(w, 404, "not_found", "没有这个接口")
	}
}

/* ---------- info ---------- */

func (lib *library) botInfo(w http.ResponseWriter, c *botCaller) {
	caps := []string{}
	if c.tok.has("catalog:read") {
		caps = append(caps, "search", "detail", "facets")
	}
	if c.tok.has("stats:read") {
		caps = append(caps, "stats")
	}
	if c.tok.has("freebies:read") {
		caps = append(caps, "freebies", "freebiePreview")
	}
	if c.tok.has("freebies:download") && c.acct.can(permUpload) && c.acct.Role != roleGuest {
		caps = append(caps, "freebieDownload")
	}
	if c.tok.has("share:create") && c.tok.has("share:revoke") && c.acct.can(permDownload) && c.acct.Role != roleGuest {
		caps = append(caps, "share")
	}
	if c.tok.has("spell:create") && c.acct.can(permDownload) && c.acct.Role != roleGuest {
		caps = append(caps, "spell")
	}
	writeJSON(w, 200, map[string]any{
		"protocolVersion": 1, "libraryVersion": version, "authentication": "bearer",
		"serverTime": botTime(time.Now()), "capabilities": caps, "audienceChannelPattern": botChannelPattern.String(),
	})
}

/* ---------- 素材 DTO ---------- */

type botItemDTO struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Kind         string   `json:"kind"`
	Category     string   `json:"category"`
	Avatars      []string `json:"avatars"`
	Tags         []string `json:"tags"`
	SizeBytes    int64    `json:"sizeBytes"`
	FileCount    int      `json:"fileCount"`
	ShareAllowed bool     `json:"shareAllowed"`
	Match        string   `json:"match,omitempty"` // search：keyword（名称 / 店铺 / 标签包含关键词）、source（商品链接 / 商品号对上已确认的来源）
	SameBody     *sameBody `json:"sameBody,omitempty"` // search 带 family=1 时：按共通素体找到的，不是正式适配
}

// categoryLabel：「单模型适配 Single / Maya / 衣服」（不带授权根目录，不暴露 NAS 路径）
func categoryLabel(dir string) string {
	if dir == "" || dir == "." {
		return ""
	}
	return strings.Join(strings.Split(dir, "/"), " / ")
}

// botDTO：调用方持有 lib.mu 读锁。
func (lib *library) botDTO(item *Item) botItemDTO {
	d := botItemDTO{ID: item.ID, Title: item.Title, Kind: item.Kind, Category: categoryLabel(item.Dir),
		Avatars: []string{}, Tags: []string{}, FileCount: len(item.Files), ShareAllowed: true} // 0.83.1 起全部分类都允许（仍按可见范围）
	for _, a := range lib.avatarsByID[item.ID] {
		if !containsString(d.Avatars, a.Name) {
			d.Avatars = append(d.Avatars, a.Name)
		}
	}
	if info := lib.boothCache[item.Booth]; info != nil {
		for _, t := range info.Tags {
			if len(d.Tags) >= 12 {
				break
			}
			d.Tags = append(d.Tags, t)
		}
	}
	for _, f := range item.Files {
		d.SizeBytes += f.Size
	}
	if item.Kind == "extracted" && item.Count > 0 {
		d.FileCount = item.Count
	}
	return d
}

// botIndexReady：索引还没建好时写 503。调用方持有读锁。
func (lib *library) botIndexReady(w http.ResponseWriter) bool {
	if lib.index == nil {
		botErr(w, 503, "index_not_ready", "素材索引还没建好，请稍后再试")
		return false
	}
	return true
}

func (lib *library) botFreshness() (string, bool) {
	at := time.Now()
	if lib.index != nil && !lib.index.ScanTime.IsZero() {
		at = lib.index.ScanTime
	}
	return botTime(at), lib.scanning || lib.settling
}

/* ---------- search ---------- */

func (lib *library) botSearch(w http.ResponseWriter, r *http.Request, c *botCaller) {
	q := r.URL.Query()
	query, avatar, category := strings.TrimSpace(q.Get("query")), strings.TrimSpace(q.Get("avatar")), strings.Trim(strings.TrimSpace(q.Get("category")), "/")
	limit := botLimit(q.Get("limit"), 6)
	if utf8.RuneCountInString(query) > 200 || utf8.RuneCountInString(avatar) > 80 || utf8.RuneCountInString(category) > 160 || limit == 0 {
		botErr(w, 400, "bad_request", "参数无效：query ≤200 字、avatar ≤80 字、category ≤160 字、limit 1～10")
		return
	}
	family := q.Get("family") == "1"
	cur, ok := decodeCursor(q.Get("cursor"), cursorFinger("search", c.tok.ID, query, avatar, category, q.Get("family")))
	if !ok {
		botErr(w, 400, "bad_cursor", "游标无效或筛选条件变了，请从第一页重新查")
		return
	}
	avatar = avatarFilterName(avatar)
	booth := ""
	if strings.Contains(query, "/items/") || bindPattern.MatchString(query) {
		booth = parseBoothRef(query)
	}
	terms := strings.Fields(strings.ToLower(query))
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if !lib.botIndexReady(w) {
		return
	}
	type hit struct {
		item  *Item
		match string
		same  *sameBody
	}
	var hits []hit
	var peers map[string]sameBody
	if family {
		_, peers = lib.bodyPeersOf(avatar)
	}
	for _, item := range lib.index.Items {
		if !lib.botVisible(c, item) {
			continue
		}
		if category != "" && !underPath(treePath(item.Root, item.Dir), category) && !underPath(item.Dir, category) {
			continue
		}
		var same *sameBody
		if avatar != "" {
			found := false
			for _, a := range lib.avatarsByID[item.ID] {
				found = found || strings.EqualFold(a.Name, avatar)
			}
			if !found {
				if same = lib.sameBodyOf(item, peers); same == nil {
					continue
				}
			}
		}
		match := "keyword"
		if booth != "" {
			src := lib.confirmedSource(item)
			if item.Booth != booth && (src == nil || parseBoothRef(src.URL) != booth) {
				continue
			}
			match = "source"
		} else if len(terms) > 0 {
			text := item.Title + " " + item.Dir + " " + item.Booth
			if src := lib.confirmedSource(item); src != nil {
				text += " " + src.Name + " " + src.Shop
			}
			if info := lib.boothCache[item.Booth]; info != nil {
				text += " " + info.Shop + " " + info.Name
			}
			hay := strings.ToLower(text) + " " + lib.itemTagText[item.ID]
			okAll := true
			for _, t := range terms {
				okAll = okAll && strings.Contains(hay, t)
			}
			if !okAll {
				continue
			}
		}
		hits = append(hits, hit{item, match, same})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if (hits[i].same == nil) != (hits[j].same == nil) {
			return hits[i].same == nil // 正式适配在前
		}
		return hits[i].item.Added > hits[j].item.Added
	})
	items := []botItemDTO{}
	for i := cur.O; i < len(hits) && len(items) < limit; i++ {
		d := lib.botDTO(hits[i].item)
		d.Match = hits[i].match
		d.SameBody = hits[i].same
		items = append(items, d)
	}
	var next any
	if end := cur.O + len(items); end < len(hits) {
		next = encodeCursor(botCursor{O: end, F: cur.F})
	}
	asOf, scanning := lib.botFreshness()
	writeJSON(w, 200, map[string]any{"items": items, "total": len(hits), "nextCursor": next, "asOf": asOf, "scanning": scanning})
}

/* ---------- items/:id ---------- */

func (lib *library) botItem(w http.ResponseWriter, c *botCaller, id string) {
	if !botIDPattern(id) {
		botErr(w, 400, "bad_request", "素材 ID 格式不对")
		return
	}
	lib.mu.RLock()
	if !lib.botIndexReady(w) {
		lib.mu.RUnlock()
		return
	}
	item, status, code, msg := lib.botFindItem(c, id)
	if item == nil {
		lib.mu.RUnlock()
		botErr(w, status, code, msg)
		return
	}
	d := lib.botDTO(item)
	booth := item.Booth
	var fetched int64
	if info := lib.boothCache[booth]; info != nil {
		fetched = info.Fetched
	}
	source := ""
	if booth != "" {
		source = "https://booth.pm/ja/items/" + booth
	} else if src := lib.confirmedSource(item); src != nil {
		source = src.URL
	}
	files := []map[string]any{}
	for i, f := range item.Files {
		if i >= botFilesMax {
			break
		}
		files = append(files, map[string]any{"id": "f" + strconv.Itoa(i), "name": f.Name, "sizeBytes": f.Size})
	}
	lib.mu.RUnlock()
	// 只读已经缓存的商品介绍（应用数据目录里的），不联网、不读压缩包
	desc := ""
	if booth != "" {
		desc = lib.cachedIntro(booth, fetched)
	}
	truncated := false
	if rs := []rune(desc); len(rs) > botDescMax {
		desc, truncated = string(rs[:botDescMax]), true
	}
	out := map[string]any{}
	b, _ := json.Marshal(d)
	_ = json.Unmarshal(b, &out)
	delete(out, "match")
	out["description"], out["descriptionTruncated"], out["sourceUrl"], out["files"] = desc, truncated, source, files
	writeJSON(w, 200, out)
}

/* ---------- facets ---------- */

func (lib *library) botFacets(w http.ResponseWriter, r *http.Request, c *botCaller) {
	q := r.URL.Query()
	kind, query := q.Get("kind"), foldText(strings.TrimSpace(q.Get("query")))
	limit := botLimit(q.Get("limit"), 10)
	if kind != "avatars" && kind != "categories" && kind != "shops" || utf8.RuneCountInString(query) > 80 || limit == 0 {
		botErr(w, 400, "bad_request", "参数无效：kind=avatars|categories|shops，query ≤80 字，limit 1～10")
		return
	}
	cur, ok := decodeCursor(q.Get("cursor"), cursorFinger("facets", c.tok.ID, kind, query))
	if !ok {
		botErr(w, 400, "bad_cursor", "游标无效或筛选条件变了，请从第一页重新查")
		return
	}
	lib.mu.RLock()
	if !lib.botIndexReady(w) {
		lib.mu.RUnlock()
		return
	}
	counts := map[string]int{}
	labels := map[string]string{}
	for _, item := range lib.index.Items {
		if !lib.botVisible(c, item) {
			continue
		}
		if kind == "avatars" {
			seen := map[string]bool{}
			for _, a := range lib.avatarsByID[item.ID] {
				if !seen[a.Name] {
					seen[a.Name] = true
					counts[a.Name]++
					labels[a.Name] = a.Name
				}
			}
			continue
		}
		if kind == "shops" {
			shop := ""
			if info := lib.boothCache[item.Booth]; info != nil {
				shop = info.Shop
			}
			if src := lib.confirmedSource(item); shop == "" && src != nil {
				shop = src.Shop
			}
			if shop != "" {
				counts[shop]++
				labels[shop] = shop
			}
			continue
		}
		if item.Dir == "" || item.Dir == "." {
			continue
		}
		parts := strings.Split(item.Dir, "/")
		for i := range parts {
			rel := strings.Join(parts[:i+1], "/")
			id := treePath(item.Root, rel)
			counts[id]++
			labels[id] = categoryLabel(rel)
		}
	}
	lib.mu.RUnlock()
	type row struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Count int    `json:"count"`
	}
	var rows []row
	for id, n := range counts {
		if query == "" || strings.Contains(foldText(labels[id]), query) {
			rows = append(rows, row{id, labels[id], n})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Count != rows[j].Count {
			return rows[i].Count > rows[j].Count
		}
		return naturalLess(rows[i].Label, rows[j].Label)
	})
	items := []row{}
	for i := cur.O; i < len(rows) && len(items) < limit; i++ {
		if len(rows[i].ID) <= 160 {
			items = append(items, rows[i])
		}
	}
	var next any
	if end := cur.O + limit; end < len(rows) {
		next = encodeCursor(botCursor{O: end, F: cur.F})
	}
	writeJSON(w, 200, map[string]any{"items": items, "nextCursor": next})
}

/* ---------- stats ---------- */

func (lib *library) botStats(w http.ResponseWriter, c *botCaller) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if !lib.botIndexReady(w) {
		return
	}
	items, files := 0, 0
	var size int64
	seen := map[string]bool{}
	for _, item := range lib.index.Items {
		if !lib.botVisible(c, item) {
			continue
		}
		items++
		for _, f := range item.Files {
			key := strconv.Itoa(item.Root) + "\x00" + item.Base + "\x00" + f.Name // 同一个文件只算一次；不同目录的两份副本算两份
			if seen[key] {
				continue
			}
			seen[key] = true
			files++
			size += f.Size
		}
	}
	asOf, scanning := lib.botFreshness()
	writeJSON(w, 200, map[string]any{"scope": "visible", "itemCount": items, "fileCount": files, "sizeBytes": size,
		"sizeDefinition": "visible_unique_file_entries", "asOf": asOf, "scanning": scanning})
}

/* ---------- 管理（网页，管理员登录） ---------- */

type botTokenView struct {
	botToken
	Hash   string `json:"hash,omitempty"`
	Status string `json:"status"` // active / expired / revoked
}

// handleBotAdmin：
//
//	GET  /api/bot-admin                                      Token 列表、允许分享的分类、最近的文件票据和咒语
//	GET  /api/bot-admin?idem=<幂等键>                         按幂等键查（排查机器人那边「结果未知」的请求）
//	POST /api/bot-admin {action:"create", name, user, scopes, days, adult} 新建 Token（明文只在这次返回）
//	POST /api/bot-admin {action:"revoke", id}                 撤销 Token
//	POST /api/bot-admin {action:"share-revoke", id}           撤销一张文件票据
func (lib *library) handleBotAdmin(w http.ResponseWriter, r *http.Request) {
	s := lib.bot
	var created map[string]any
	if r.Method == http.MethodPost {
		var body struct {
			Action string   `json:"action"`
			ID     string   `json:"id"`
			Name   string   `json:"name"`
			User   string   `json:"user"`
			Scopes []string `json:"scopes"`
			Days   int      `json:"days"`
			Adult  bool     `json:"adult"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		var err error
		switch body.Action {
		case "create":
			created, err = lib.createBotToken(body.Name, body.User, body.Scopes, body.Days, body.Adult)
			if err == nil {
				lib.note(r, "account", "新建机器人 Token「"+strings.TrimSpace(body.Name)+"」（账号 "+body.User+"）")
			}
		case "revoke":
			s.mu.Lock()
			found := false
			for _, t := range s.Tokens {
				if t.ID == body.ID && t.Revoked == 0 {
					t.Revoked, found = time.Now().Unix(), true
					lib.note(r, "account", "撤销机器人 Token「"+t.Name+"」")
				}
			}
			if found {
				err = s.saveLocked()
			}
			s.mu.Unlock()
		case "share-revoke":
			s.mu.Lock()
			for _, sh := range s.Shares {
				if sh.ID == body.ID && sh.Revoked == 0 {
					sh.Revoked = time.Now().Unix()
				}
			}
			err = s.saveLocked()
			s.mu.Unlock()
		default:
			err = errors.New("未知操作")
		}
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
	} else if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	now := time.Now().Unix()
	s.mu.Lock()
	tokens := []botTokenView{}
	for _, t := range s.Tokens {
		v := botTokenView{botToken: *t}
		switch {
		case t.Revoked != 0:
			v.Status = "revoked"
		case t.Expires != 0 && now >= t.Expires:
			v.Status = "expired"
		default:
			v.Status = "active"
		}
		tokens = append(tokens, v)
	}
	botRejects.Lock()
	rejects := []botReject{}
	for i := len(botRejects.list) - 1; i >= 0; i-- {
		rejects = append(rejects, botRejects.list[i])
	}
	botRejects.Unlock()
	shares := []botShareView{}
	for i := len(s.Shares) - 1; i >= 0 && len(shares) < 100; i-- {
		shares = append(shares, s.Shares[i].view(now))
	}
	jobs := []map[string]any{}
	for i := len(s.Jobs) - 1; i >= 0 && len(jobs) < 50; i-- {
		j := s.Jobs[i]
		jobs = append(jobs, map[string]any{"id": j.ID, "tokenName": j.TokenName, "user": j.User, "booth": j.Booth, "title": j.Title,
			"files": len(j.Files), "created": j.Created, "ready": j.Ready, "audience": j.Audience})
	}
	spells := []*botSpellRecord{}
	for i := len(s.Spells) - 1; i >= 0 && len(spells) < 100; i-- {
		spells = append(spells, s.Spells[i])
	}
	var idem []map[string]any
	if key := strings.TrimSpace(r.URL.Query().Get("idem")); key != "" {
		for _, v := range s.Idem {
			if strings.HasPrefix(v.Key, key) {
				var res map[string]any
				_ = json.Unmarshal(v.Result, &res)
				delete(res, "spell") // 排查只要看处理了没有，不显示咒语原文
				idem = append(idem, map[string]any{"token": v.Token, "kind": v.Kind, "key": v.Key, "status": v.Status, "created": v.Created, "result": res})
			}
		}
	}
	s.mu.Unlock()
	lanURLs, lanNote := lanBaseURLs(lib.listen)
	out := map[string]any{"tokens": tokens, "scopes": botScopeNames, "shares": shares, "spells": spells, "jobs": jobs,
		"accounts": lib.accounts.names(), "version": version, "lanUrls": lanURLs, "lanNote": lanNote, "rejects": rejects}
	if idem != nil {
		out["idem"] = idem
	}
	if created != nil {
		out["created"] = created
	}
	writeJSON(w, 200, out)
}

func (lib *library) createBotToken(name, user string, scopes []string, days int, adult bool) (map[string]any, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 40 {
		return nil, errors.New("请给 Token 起个名字（40 字以内）")
	}
	a := lib.accounts.userByName(user)
	if a == nil {
		return nil, errors.New("绑定的账号不存在")
	}
	if days < 0 || days > 3650 {
		return nil, errors.New("有效期 0（不过期）～3650 天")
	}
	var clean []string
	for _, sc := range scopes {
		if !containsString(botScopeNames, sc) {
			return nil, errors.New("未知权限：" + sc)
		}
		if !containsString(clean, sc) {
			clean = append(clean, sc)
		}
	}
	if len(clean) == 0 {
		return nil, errors.New("至少选一项权限")
	}
	secret := randomToken("vrcb_")
	now := time.Now()
	t := &botToken{ID: "bt_" + randomHex(6), Name: name, Hash: sha256Hex(secret), User: a.Name, Scopes: clean, Adult: adult, Created: now.Unix()}
	if days > 0 {
		t.Expires = now.Add(time.Duration(days) * 24 * time.Hour).Unix()
	}
	s := lib.bot
	s.mu.Lock()
	s.Tokens = append(s.Tokens, t)
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": t.ID, "token": secret}, nil
}

/* ---------- 接入信息：内网 HTTP 地址 ---------- */

// lanBaseURLs：机器人（Coopanion / NapCat 容器）该填的服务地址：本机内网 IPv4 + HTTP 监听端口。
// 用内网 HTTP，不走外网 HTTPS：都在同一台 NAS 上，不出局域网，更快也少一层暴露。
// 跳过回环和 Docker 的虚拟网卡（docker0、br-…、veth…）；常见的 192.168 / 10 网段排前面。
// 只监听 127.0.0.1 时容器访问不到，返回说明。
func lanBaseURLs(listen string) ([]string, string) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil || port == "" {
		return nil, "读不出监听端口"
	}
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() {
		if ip.IsLoopback() {
			return nil, "素材库只监听本机（" + listen + "），机器人容器访问不到；请把监听地址改成 0.0.0.0 或内网 IP"
		}
		return []string{"http://" + net.JoinHostPort(host, port) + "/"}, ""
	}
	ifaces, _ := net.Interfaces()
	type cand struct {
		url  string
		rank int
	}
	var cands []cand
	for _, ifc := range ifaces {
		name := strings.ToLower(ifc.Name)
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 ||
			strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "br-") || strings.HasPrefix(name, "veth") || strings.HasPrefix(name, "virbr") {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP.To4()
			if ip == nil || !ip.IsPrivate() {
				continue
			}
			rank := 2
			switch {
			case ip[0] == 192 && ip[1] == 168:
				rank = 0
			case ip[0] == 10:
				rank = 1
			}
			cands = append(cands, cand{"http://" + net.JoinHostPort(ip.String(), port) + "/", rank})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].rank < cands[j].rank })
	var out []string
	for _, c := range cands {
		if !containsString(out, c.url) {
			out = append(out, c.url)
		}
	}
	if len(out) == 0 {
		return nil, "没找到内网 IPv4 地址，请手动填 NAS 的内网 IP 和端口 " + port
	}
	return out, ""
}

/* ---------- 找素材：素材编号，或 BOOTH 商品号 ---------- */

// botFindItem：id 可以是素材编号（搜索结果里的 id），也可以是 BOOTH 商品号（「发送素材 9006622 咒语」）。
// 商品号要正好对上一个看得到的素材（Booth 号或已确认的 BOOTH 来源）；对上好几个时让对方改用素材编号。
// 找不到时 item 为 nil，并给出要返回的状态和说明。调用方持有 lib.mu 读锁。
func (lib *library) botFindItem(c *botCaller, id string) (item *Item, status int, code, msg string) {
	if it := lib.item(id); it != nil && lib.botVisible(c, it) {
		return it, 0, "", ""
	}
	if booth := parseBoothRef(id); booth != "" && booth == id {
		var hits []*Item
		for _, it := range lib.index.Items {
			if !lib.botVisible(c, it) {
				continue
			}
			src := lib.confirmedSource(it)
			if it.Booth == booth || src != nil && parseBoothRef(src.URL) == booth {
				hits = append(hits, it)
			}
		}
		switch len(hits) {
		case 1:
			return hits[0], 0, "", ""
		case 0:
			return nil, 404, "not_found", "库里没有绑定 BOOTH 商品 " + booth + " 的素材，或者看不到"
		default:
			return nil, 409, "ambiguous", fmt.Sprintf("BOOTH 商品 %s 对应库里 %d 个素材，请先搜索，用结果里的素材编号", booth, len(hits))
		}
	}
	return nil, 404, "not_found", "没有这个素材，或者看不到"
}

/* ---------- 最近被拒绝的请求（只在内存里，设置页里看，排查「库那边拒绝了」用） ---------- */

type botReject struct {
	Time   int64  `json:"time"`
	Token  string `json:"token"` // Token 名称；凭据不对时为空
	Method string `json:"method"`
	Path   string `json:"path"` // 不含查询参数
	Status int    `json:"status"`
	Code   string `json:"code"`
	Error  string `json:"error"`
}

var botRejects = struct {
	sync.Mutex
	list []botReject
}{}

// botRecorder：记下 4xx / 5xx 的状态和错误说明（错误体里只有说明和错误码，没有凭据）。
type botRecorder struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (b *botRecorder) WriteHeader(code int) {
	b.status = code
	b.ResponseWriter.WriteHeader(code)
}

func (b *botRecorder) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = 200
	}
	if b.status >= 400 && len(b.body) < 2048 {
		b.body = append(b.body, p...)
	}
	return b.ResponseWriter.Write(p)
}

func noteBotReject(token string, r *http.Request, rec *botRecorder) {
	if rec.status < 400 {
		return
	}
	var e struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	_ = json.Unmarshal(rec.body, &e)
	p := r.URL.Path
	if strings.HasPrefix(p, botDownloadPath) {
		p = botDownloadPath + "…" // 票据不记
	}
	x := botReject{Time: time.Now().Unix(), Token: token, Method: r.Method, Path: p, Status: rec.status, Code: e.Code, Error: e.Error}
	log.Printf("机器人接口：拒绝 %s %s（Token %q）：%d %s %s", x.Method, x.Path, token, x.Status, x.Code, x.Error)
	botRejects.Lock()
	botRejects.list = append(botRejects.list, x)
	if n := len(botRejects.list); n > 50 {
		botRejects.list = botRejects.list[n-50:]
	}
	botRejects.Unlock()
}
