package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// 机器人文件票据（POST shares）和魔法咒语（POST spells）：
//   - 全部分类都可以（0.83.1 起去掉了「允许机器人提供的分类」）；仍要在 Token 绑定账号的可见范围内（访客屏蔽的分类、
//     成人内容默认不出现），Token 要有对应 scope。
//   - Token 绑定的账号要是非访客、有「下载原文件」权限；素材要在它的可见范围内。
//   - 文件票据：只给只有一个文件的素材（不现场打包），≤120 秒内开始下载，256 bit 随机、只存摘要；
//     下载路由 /coopanion-download/<票据> 每次都重新检查 Token、账号、许可和文件没被换掉，支持 HEAD / Range，最多 6 次请求。
//   - 同一个 Token + 幂等键：内容一样返回同一个结果，内容不同 409；幂等记录存盘。
//   - 咒语复用 spell.go（7 天有效、多人可用、念成功后单素材 7 天可下载）；日志和操作记录不写咒语原文。

const (
	botShareMaxTTL   = 120 * time.Second
	botShareResume   = 30 * time.Minute // 开始下载后，续传（Range）还能接着请求多久
	botShareMaxUses  = 6
	botHashWait      = 7 * time.Second
	botFileNameLimit = 180
	botAudienceError = "audience 无效：channel 需要以小写字母开头，最多 32 位，只能含小写字母、数字、下划线或连字符。其他字段最多 128 字且不能含控制字符。"
)

type botShare struct {
	ID         string            `json:"id"`
	TokenID    string            `json:"token"`
	TokenName  string            `json:"tokenName"`
	User       string            `json:"user"`
	ItemKey    string            `json:"itemKey"` // bindKey：重新检查许可、可见范围时找素材
	ItemID     string            `json:"itemId"`
	Title      string            `json:"title"`
	Root       int               `json:"root"`
	Rel        string            `json:"rel"` // 授权根目录下的相对路径（斜杠）
	Name       string            `json:"name"`
	Size       int64             `json:"size"`
	MTime      int64             `json:"mtime"` // 纳秒：文件被换掉（大小或修改时间变了）就不给
	SHA        string            `json:"sha256"`
	TicketHash string            `json:"ticket"` // 票据的 SHA-256
	Created    int64             `json:"created"`
	Expires    int64             `json:"expires"` // 这之前要开始下载
	Started    int64             `json:"started,omitempty"`
	Uses       int               `json:"uses,omitempty"`
	Revoked    int64             `json:"revoked,omitempty"`
	Audience   map[string]string `json:"audience,omitempty"`
	Idem       string            `json:"idem"`
}

type botShareView struct {
	ID        string            `json:"id"`
	TokenName string            `json:"tokenName"`
	User      string            `json:"user"`
	Title     string            `json:"title"`
	Name      string            `json:"name"`
	Size      int64             `json:"size"`
	Created   int64             `json:"created"`
	Status    string            `json:"status"` // waiting / downloading / done / expired / revoked
	Uses      int               `json:"uses"`
	Audience  map[string]string `json:"audience,omitempty"`
	Idem      string            `json:"idem"`
}

func (sh *botShare) view(now int64) botShareView {
	st := "waiting"
	switch {
	case sh.Revoked != 0:
		st = "revoked"
	case sh.Started != 0 && now-sh.Started > int64(botShareResume/time.Second):
		st = "done"
	case sh.Started != 0:
		st = "downloading"
	case now >= sh.Expires:
		st = "expired"
	}
	return botShareView{ID: sh.ID, TokenName: sh.TokenName, User: sh.User, Title: sh.Title, Name: sh.Name, Size: sh.Size, Created: sh.Created,
		Status: st, Uses: sh.Uses, Audience: sh.Audience, Idem: sh.Idem}
}

type botSpellRecord struct {
	ID        string            `json:"id"`
	TokenName string            `json:"tokenName"`
	User      string            `json:"user"`
	ItemID    string            `json:"itemId"`
	Title     string            `json:"title"`
	Created   int64             `json:"created"`
	Expires   int64             `json:"expires"`
	Audience  map[string]string `json:"audience,omitempty"`
	Idem      string            `json:"idem"`
}

// 票据明文只在内存里（重启后丢失）：同一个幂等键重放时还能给回同一个下载地址；重启后没开始下载的换一张新票据
var botTickets = struct {
	sync.Mutex
	plain map[string]string // share ID → 票据明文
}{plain: map[string]string{}}

var (
	idemKeyRe         = regexp.MustCompile(`^[0-9a-f]{64}$`)
	botChannelPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
)

// audience 记录调用方声明的平台与会话，不参与素材权限校验。
func cleanAudience(in map[string]string) (map[string]string, bool) {
	out := map[string]string{}
	for _, k := range []string{"channel", "conversation", "userId", "messageId"} {
		v := strings.TrimSpace(in[k])
		if utf8.RuneCountInString(v) > 128 || strings.ContainsFunc(v, unicode.IsControl) {
			return nil, false
		}
		if v != "" {
			out[k] = v
		}
	}
	return out, botChannelPattern.MatchString(out["channel"])
}

func audienceText(a map[string]string) string {
	platform := a["channel"]
	switch platform {
	case "qq":
		platform = "QQ"
	case "discord":
		platform = "Discord"
	case "telegram":
		platform = "Telegram"
	case "":
		platform = "未知平台"
	}
	if a["conversation"] != "" {
		return platform + " " + a["conversation"]
	}
	return platform
}

// botIdemCheck：同一个 Token + 幂等键已经处理过：内容一样返回原结果（written = true），内容不同 409。
func (lib *library) botIdemCheck(w http.ResponseWriter, c *botCaller, kind, key, reqHash string, fill func(json.RawMessage) json.RawMessage) bool {
	s := lib.bot
	s.mu.Lock()
	rec := s.Idem[c.tok.ID+"\x00"+kind+"\x00"+key]
	s.mu.Unlock()
	if rec == nil {
		return false
	}
	if rec.Hash != reqHash {
		botErr(w, 409, "idempotency_conflict", "同一个幂等键已经用于另一个请求")
		return true
	}
	result := rec.Result
	if fill != nil {
		result = fill(result)
		if result == nil {
			return true // fill 已经写好错误
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(rec.Status)
	_, _ = w.Write(result)
	return true
}

func (lib *library) botIdemSave(c *botCaller, kind, key, reqHash string, status int, result any) {
	b, _ := json.Marshal(result)
	s := lib.bot
	s.mu.Lock()
	s.Idem[c.tok.ID+"\x00"+kind+"\x00"+key] = &botIdem{Token: c.tok.ID, Kind: kind, Key: key, Hash: reqHash, Result: b, Status: status, Created: time.Now().Unix()}
	_ = s.saveLocked()
	s.mu.Unlock()
}

// botOrigin：下载地址的前缀，和机器人请求用的服务地址同源（反向代理加了前缀时看 X-Forwarded-Prefix）。
func botOrigin(r *http.Request) string {
	scheme := "http"
	if secureRequest(r) {
		scheme = "https"
	}
	prefix := "/"
	if p := r.Header.Get("X-Forwarded-Prefix"); strings.HasPrefix(p, "/") && !strings.ContainsAny(p, "?#\\ \"'<>") && !strings.Contains(p, "..") {
		prefix = strings.TrimRight(p, "/") + "/"
	}
	return scheme + "://" + r.Host + prefix
}

/* ---------- 文件摘要（缓存：同一个文件不重复算） ---------- */

var botHashes = struct {
	sync.Mutex
	done    map[string]string        // 路径 + 大小 + 修改时间 → sha256
	running map[string]chan struct{} // 正在算的
}{done: map[string]string{}, running: map[string]chan struct{}{}}

// fileSHA：算文件的 SHA-256；超过 wait 还没算完返回 ""（后台继续算，下次直接用）。
func fileSHA(abs string, size, mtime int64, wait time.Duration) string {
	key := fmt.Sprintf("%s\x00%d\x00%d", abs, size, mtime)
	botHashes.Lock()
	if h, ok := botHashes.done[key]; ok {
		botHashes.Unlock()
		return h
	}
	ch, running := botHashes.running[key]
	if !running {
		ch = make(chan struct{})
		botHashes.running[key] = ch
		go func() {
			sum := ""
			if f, err := os.Open(abs); err == nil {
				h := sha256.New()
				if _, err := io.Copy(h, f); err == nil {
					sum = hex.EncodeToString(h.Sum(nil))
				}
				f.Close()
			}
			botHashes.Lock()
			if sum != "" {
				if len(botHashes.done) > 2000 {
					botHashes.done = map[string]string{}
				}
				botHashes.done[key] = sum
			}
			delete(botHashes.running, key)
			botHashes.Unlock()
			close(ch)
		}()
	}
	botHashes.Unlock()
	select {
	case <-ch:
	case <-time.After(wait):
		return ""
	}
	botHashes.Lock()
	defer botHashes.Unlock()
	return botHashes.done[key]
}

// safeFile：授权根目录下的普通文件（不是符号链接、没有跳出根目录）。
func safeFile(root, rel string) (string, os.FileInfo, error) {
	if rel == "" || strings.Contains(rel, "\\") || path.Clean("/"+rel) != "/"+rel {
		return "", nil, fmt.Errorf("路径无效")
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", nil, err
	}
	realAbs, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", nil, err
	}
	if !strings.HasPrefix(realAbs, strings.TrimRight(realRoot, string(filepath.Separator))+string(filepath.Separator)) {
		return "", nil, fmt.Errorf("文件不在授权目录里")
	}
	st, err := os.Lstat(abs)
	if err != nil {
		return "", nil, err
	}
	if !st.Mode().IsRegular() {
		return "", nil, fmt.Errorf("不是普通文件")
	}
	return abs, st, nil
}

/* ---------- POST shares ---------- */

func (lib *library) botCreateShare(w http.ResponseWriter, r *http.Request, c *botCaller) {
	var body struct {
		ItemID           string            `json:"itemId"`
		Mode             string            `json:"mode"`
		ExpiresInSeconds int               `json:"expiresInSeconds"`
		MaxBytes         int64             `json:"maxBytes"`
		IdempotencyKey   string            `json:"idempotencyKey"`
		Audience         map[string]string `json:"audience"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body) != nil {
		botErr(w, 400, "bad_request", "请求格式错误")
		return
	}
	if body.ExpiresInSeconds == 0 {
		body.ExpiresInSeconds = int(botShareMaxTTL / time.Second)
	}
	aud, okAud := cleanAudience(body.Audience)
	switch {
	case !botIDPattern(body.ItemID):
		botErr(w, 400, "bad_request", "itemId 格式不对")
		return
	case body.Mode != "file":
		botErr(w, 400, "bad_request", "mode 只能是 file")
		return
	case body.ExpiresInSeconds < 1 || body.ExpiresInSeconds > int(botShareMaxTTL/time.Second):
		botErr(w, 400, "bad_request", "expiresInSeconds 需要在 1～120 之间")
		return
	case body.MaxBytes <= 0:
		botErr(w, 400, "bad_request", "maxBytes 需要大于 0")
		return
	case !idemKeyRe.MatchString(body.IdempotencyKey):
		botErr(w, 400, "bad_request", "idempotencyKey 需要是 64 位小写十六进制")
		return
	case !okAud:
		botErr(w, 400, "bad_request", botAudienceError)
		return
	}
	canon, _ := json.Marshal([]any{body.ItemID, body.Mode, body.ExpiresInSeconds, body.MaxBytes, aud})
	reqHash := sha256Hex(string(canon))
	origin := botOrigin(r)
	// 重放：同一个结果；票据明文在内存里就给回同一个地址，重启后丢了且还没开始下载就换一张新票据
	if lib.botIdemCheck(w, c, "share", body.IdempotencyKey, reqHash, func(saved json.RawMessage) json.RawMessage {
		var res map[string]any
		_ = json.Unmarshal(saved, &res)
		id, _ := res["id"].(string)
		ticket, err := lib.botTicketFor(id)
		if err != nil {
			botErr(w, 409, "share_unavailable", err.Error())
			return nil
		}
		res["deliveryUrl"] = origin + strings.TrimPrefix(botDownloadPath, "/") + ticket
		b, _ := json.Marshal(res)
		return b
	}) {
		return
	}
	if c.acct.Role == roleGuest || !c.acct.can(permDownload) {
		botErr(w, 403, "forbidden", "Token 绑定的账号没有「下载原文件」权限（访客不行）")
		return
	}
	lib.mu.RLock()
	if !lib.botIndexReady(w) {
		lib.mu.RUnlock()
		return
	}
	item, status, code, msg := lib.botFindItem(c, body.ItemID)
	if item == nil {
		lib.mu.RUnlock()
		botErr(w, status, code, msg)
		return
	}
	if len(item.Files) != 1 || item.Root >= len(lib.rootPaths()) {
		lib.mu.RUnlock()
		botErr(w, 409, "not_single_file", "这个素材不是单个文件（多个文件或只有图片），不能直接发送")
		return
	}
	root := lib.rootPaths()[item.Root]
	rel := strings.TrimPrefix(path.Join(item.Base, item.Files[0].Name), "./")
	share := &botShare{ID: "share_" + randomHex(8), TokenID: c.tok.ID, TokenName: c.tok.Name, User: c.acct.Name, ItemKey: bindKey(item), ItemID: item.ID,
		Title: item.Title, Root: item.Root, Rel: rel, Name: path.Base(item.Files[0].Name), Audience: aud, Idem: body.IdempotencyKey}
	lib.mu.RUnlock()
	if utf8.RuneCountInString(share.Name) > botFileNameLimit || strings.ContainsAny(share.Name, "/\\\x00") {
		botErr(w, 409, "bad_file_name", "文件名太长或含有不能用的字符")
		return
	}
	abs, st, err := safeFile(root, rel)
	if err != nil {
		botErr(w, 409, "file_unavailable", "文件现在读不到（可能刚被移动）")
		return
	}
	if st.Size() > body.MaxBytes {
		botErr(w, 413, "too_large", fmt.Sprintf("文件 %s，超过这次允许的上限", formatBytes(st.Size())))
		return
	}
	share.Size, share.MTime = st.Size(), st.ModTime().UnixNano()
	if share.SHA = fileSHA(abs, share.Size, share.MTime, botHashWait); share.SHA == "" {
		botErr(w, 409, "preparing", "文件比较大，还在计算校验值，请过几秒用同一个幂等键再试")
		return
	}
	ticket := randomToken("")
	now := time.Now()
	share.TicketHash, share.Created, share.Expires = sha256Hex(ticket), now.Unix(), now.Add(time.Duration(body.ExpiresInSeconds)*time.Second).Unix()
	s := lib.bot
	s.mu.Lock()
	s.Shares = append(s.Shares, share)
	err = s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		botErr(w, 500, "internal", "保存失败")
		return
	}
	botTickets.Lock()
	botTickets.plain[share.ID] = ticket
	botTickets.Unlock()
	res := map[string]any{"status": "ready", "id": share.ID, "fileName": share.Name, "sizeBytes": share.Size, "sha256": share.SHA,
		"expiresAt": botTime(time.Unix(share.Expires, 0))}
	lib.botIdemSave(c, "share", body.IdempotencyKey, reqHash, 200, res) // 存盘的结果不含下载地址（票据只存摘要）
	res["deliveryUrl"] = origin + strings.TrimPrefix(botDownloadPath, "/") + ticket
	lib.activity.add(c.acct.Name, "bot", fmt.Sprintf("机器人「%s」为 %s 准备发送「%s」的 %s（%s，%s）", c.tok.Name, audienceText(aud), share.Title, share.Name, formatBytes(share.Size), share.ID))
	writeJSON(w, 200, res)
}

// botTicketFor：幂等重放时给回下载票据：内存里有就用原来的；没有（重启过）而且还没开始下载、没撤销，就换一张新的。
func (lib *library) botTicketFor(id string) (string, error) {
	botTickets.Lock()
	t := botTickets.plain[id]
	botTickets.Unlock()
	s := lib.bot
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sh := range s.Shares {
		if sh.ID != id {
			continue
		}
		if sh.Revoked != 0 {
			return "", fmt.Errorf("这张票据已经撤销")
		}
		if t != "" {
			return t, nil
		}
		if sh.Started != 0 {
			return "", fmt.Errorf("这张票据已经开始下载，不能再换新的")
		}
		t = randomToken("")
		sh.TicketHash = sha256Hex(t)
		sh.Expires = max(sh.Expires, time.Now().Add(botShareMaxTTL).Unix())
		_ = s.saveLocked()
		botTickets.Lock()
		botTickets.plain[id] = t
		botTickets.Unlock()
		return t, nil
	}
	return "", fmt.Errorf("找不到这张票据")
}

/* ---------- DELETE shares/:id ---------- */

func (lib *library) botRevokeShare(w http.ResponseWriter, c *botCaller, id string) {
	if !botIDPattern(id) {
		botErr(w, 400, "bad_request", "id 格式不对")
		return
	}
	s := lib.bot
	s.mu.Lock()
	var found *botShare
	for _, sh := range s.Shares {
		if sh.ID == id {
			found = sh
		}
	}
	if found == nil || !strings.EqualFold(found.User, c.acct.Name) && c.acct.Role != roleAdmin {
		s.mu.Unlock()
		botErr(w, 404, "not_found", "没有这张票据")
		return
	}
	if found.Revoked == 0 {
		found.Revoked = time.Now().Unix()
		_ = s.saveLocked()
	}
	s.mu.Unlock()
	botTickets.Lock()
	delete(botTickets.plain, id)
	botTickets.Unlock()
	writeJSON(w, 200, map[string]string{"status": "revoked", "id": id})
}

/* ---------- GET /coopanion-download/<票据> ---------- */

func (lib *library) handleBotDownload(w http.ResponseWriter, r *http.Request) {
	rec := &botRecorder{ResponseWriter: w}
	w = rec
	defer noteBotReject("", r, rec)
	fail := func(status int, code, msg string) { botErr(w, status, code, msg) }
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		fail(405, "method_not_allowed", "需要 GET 或 HEAD")
		return
	}
	ticket := strings.TrimPrefix(r.URL.Path, botDownloadPath)
	if ticket == "" || len(ticket) > 100 || strings.Contains(ticket, "/") {
		fail(404, "not_found", "票据无效")
		return
	}
	hash := sha256Hex(ticket)
	now := time.Now()
	s := lib.bot
	s.mu.Lock()
	var sh *botShare
	for _, x := range s.Shares {
		if x.TicketHash == hash {
			sh = x
		}
	}
	var tok *botToken
	if sh != nil {
		for _, t := range s.Tokens {
			if t.ID == sh.TokenID {
				tok = t
			}
		}
	}
	switch {
	case sh == nil:
		s.mu.Unlock()
		fail(404, "not_found", "票据无效")
		return
	case sh.Revoked != 0:
		s.mu.Unlock()
		fail(410, "revoked", "票据已撤销")
		return
	case sh.Started == 0 && now.Unix() >= sh.Expires, sh.Started != 0 && now.Sub(time.Unix(sh.Started, 0)) > botShareResume:
		s.mu.Unlock()
		fail(410, "expired", "票据已过期")
		return
	case r.Method == http.MethodGet && sh.Uses >= botShareMaxUses:
		s.mu.Unlock()
		fail(429, "too_many_requests", "这张票据的请求次数用完了")
		return
	case tok == nil || tok.Revoked != 0 || tok.Expires != 0 && now.Unix() >= tok.Expires:
		s.mu.Unlock()
		fail(403, "token_revoked", "生成票据的 Token 已撤销或过期")
		return
	}
	share := *sh
	s.mu.Unlock()
	acct := lib.accounts.userByName(share.User)
	if acct == nil || acct.Disabled || acct.Role == roleGuest || !acct.can(permDownload) {
		fail(403, "account_disabled", "账号已停用或没有下载权限")
		return
	}
	// 素材还在、还在允许分享的分类里、账号还看得到
	caller := &botCaller{tok: tok, acct: acct}
	lib.mu.RLock()
	allowed, root := false, ""
	if lib.index != nil && share.Root < len(lib.rootPaths()) {
		root = lib.rootPaths()[share.Root]
		for _, item := range lib.index.Items {
			if bindKey(item) == share.ItemKey && item.Root == share.Root && lib.botVisible(caller, item) {
				allowed = true
				break
			}
		}
	}
	lib.mu.RUnlock()
	if !allowed {
		fail(403, "not_visible", "素材已经不在了，或者这个账号看不到")
		return
	}
	abs, st, err := safeFile(root, share.Rel)
	if err != nil {
		fail(410, "file_gone", "文件已经不在原来的位置")
		return
	}
	if st.Size() != share.Size || st.ModTime().UnixNano() != share.MTime {
		fail(409, "file_changed", "文件已经被替换，请重新生成票据")
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		fail(410, "file_gone", "文件读不到")
		return
	}
	defer f.Close()
	if fst, err := f.Stat(); err != nil || !os.SameFile(fst, st) || fst.Size() != share.Size {
		fail(409, "file_changed", "文件已经被替换，请重新生成票据")
		return
	}
	if r.Method == http.MethodGet {
		s.mu.Lock()
		first := sh.Started == 0
		if first {
			sh.Started = now.Unix()
		}
		sh.Uses++
		_ = s.saveLocked()
		s.mu.Unlock()
		if first {
			if q, err := lib.accounts.startDownload(acct.Name, downloadKey(abs), share.Size); err != nil {
				refuseQuota(w, q)
				return
			}
			lib.activity.download(acct.Name, abs, fmt.Sprintf("机器人「%s」发送「%s」的 %s（%s）", share.TokenName, share.Title, share.Name, formatBytes(share.Size)))
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(share.Name))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-SHA256", share.SHA)
	http.ServeContent(w, r, "", st.ModTime(), io.NewSectionReader(f, 0, share.Size))
}

/* ---------- POST spells ---------- */

func (lib *library) botCreateSpell(w http.ResponseWriter, r *http.Request, c *botCaller) {
	var body struct {
		ItemID         string            `json:"itemId"`
		IdempotencyKey string            `json:"idempotencyKey"`
		Audience       map[string]string `json:"audience"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body) != nil {
		botErr(w, 400, "bad_request", "请求格式错误")
		return
	}
	aud, okAud := cleanAudience(body.Audience)
	switch {
	case !botIDPattern(body.ItemID):
		botErr(w, 400, "bad_request", "itemId 格式不对")
		return
	case !idemKeyRe.MatchString(body.IdempotencyKey):
		botErr(w, 400, "bad_request", "idempotencyKey 需要是 64 位小写十六进制")
		return
	case !okAud:
		botErr(w, 400, "bad_request", botAudienceError)
		return
	}
	canon, _ := json.Marshal([]any{body.ItemID, aud})
	reqHash := sha256Hex(string(canon))
	// 重放：0.82.2 存下的结果漏了 expiresAt（那一行被注释吞掉），按咒语记录补上
	if lib.botIdemCheck(w, c, "spell", body.IdempotencyKey, reqHash, func(saved json.RawMessage) json.RawMessage {
		var res map[string]any
		_ = json.Unmarshal(saved, &res)
		if _, ok := res["expiresAt"]; !ok {
			lib.bot.mu.Lock()
			for _, sp := range lib.bot.Spells {
				if sp.Idem == body.IdempotencyKey && sp.ID == res["id"] {
					res["expiresAt"] = botTime(time.Unix(sp.Expires, 0))
				}
			}
			lib.bot.mu.Unlock()
		}
		b, _ := json.Marshal(res)
		return b
	}) {
		return
	}
	if c.acct.Role == roleGuest || !c.acct.can(permDownload) {
		botErr(w, 403, "forbidden", "Token 绑定的账号没有「下载原文件」权限（访客不行）")
		return
	}
	lib.mu.RLock()
	if !lib.botIndexReady(w) {
		lib.mu.RUnlock()
		return
	}
	item, status, code, msg := lib.botFindItem(c, body.ItemID)
	if item == nil {
		lib.mu.RUnlock()
		botErr(w, status, code, msg)
		return
	}
	key, title, id := bindKey(item), item.Title, item.ID
	lib.mu.RUnlock()
	text, sp, err := lib.accounts.createSpell(c.acct.Name, key, title)
	if err != nil {
		botErr(w, 500, "internal", "保存失败")
		return
	}
	rec := &botSpellRecord{ID: "spell_" + randomHex(8), TokenName: c.tok.Name, User: c.acct.Name, ItemID: id, Title: title,
		Created: sp.Created, Expires: sp.Expires, Audience: aud, Idem: body.IdempotencyKey}
	s := lib.bot
	s.mu.Lock()
	s.Spells = append(s.Spells, rec)
	_ = s.saveLocked()
	s.mu.Unlock()
	res := map[string]any{
		"status":             "ready",
		"id":                 rec.ID,
		"itemId":             body.ItemID, // 原样给回，机器人会核对；可能是商品号
		"spell":              text,
		"expiresAt":          botTime(time.Unix(sp.Expires, 0)),
		"unlockSeconds":      int64(unlockTTL / time.Second),
		"multiUse":           true,
		"visibilityRequired": true,
	}
	lib.botIdemSave(c, "spell", body.IdempotencyKey, reqHash, 200, res)
	lib.activity.add(c.acct.Name, "bot", fmt.Sprintf("机器人「%s」为 %s 生成了「%s」的魔法咒语（%s）", c.tok.Name, audienceText(aud), title, rec.ID))
	writeJSON(w, 200, res)
}
