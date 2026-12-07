package main

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"
)

// 成员每日下载限量：家里宽带上行太多会被运营商封，管理员可以给每个成员设每天最多下载多少。
//   - 按 NAS 的系统时间，每天 0 点重新计算；
//   - 每开始下载一个新文件，就把这个文件的大小算进当天的用量（同一天里再下同一个文件、断点续传都不重复算）；
//   - 只在开始下载一个新文件之前检查：没超就让这个文件完整下完（哪怕下完会超出），超了之后不能再开始新的下载；
//     已经开始的下载不会被中途掐断；
//   - 管理员不限量；只算下载压缩包等文件，看预览图、原图不算。

// quotaDay：今天的日期（NAS 本地时间），换天就清零。
func quotaDay(now time.Time) string { return now.Format("2006-01-02") }

type quotaState struct {
	Limit int64 `json:"limit"`           // 每天上限（字节，含今天兑换的额外额度），0 不限
	Used  int64 `json:"used"`            // 今天已用
	Bonus int64 `json:"bonus,omitempty"` // 其中用贡献值换来的额外额度
}

// rollQuotaLocked：换了一天就把用量清零。调用方持有 s.mu。
func rollQuotaLocked(a *account, now time.Time) {
	if day := quotaDay(now); a.DLDay != day {
		a.DLDay, a.DLUsed, a.DLFiles, a.DLBonus = day, 0, nil, 0
	}
}

func (a *account) limited() bool { return a.Role != roleAdmin && a.DailyLimit > 0 }

// dayLimit：今天的上限 = 每日限量 + 今天兑换的额外额度。调用方已 rollQuotaLocked。
func (a *account) dayLimit() int64 { return a.DailyLimit + a.DLBonus }

// limitedUser：这个账号有没有每日下载限量（贡献值兑换额度只对它们有用）。
func (s *accountStore) limitedUser(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	return a != nil && a.limited()
}

// addBonus：给今天加额外下载额度（贡献值兑换），过了 0 点作废。
func (s *accountStore) addBonus(name string, bytes int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	if a == nil {
		return errors.New("账号不存在")
	}
	rollQuotaLocked(a, time.Now())
	a.DLBonus += bytes
	return s.saveLocked()
}

// quota：这个账号今天的额度和用量。
func (s *accountStore) quota(name string) quotaState {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	if a == nil {
		return quotaState{}
	}
	rollQuotaLocked(a, time.Now())
	out := quotaState{Used: a.DLUsed}
	if a.limited() {
		out.Limit, out.Bonus = a.dayLimit(), a.DLBonus
	}
	return out
}

var errQuota = errors.New("今天的下载额度已用完")

// canStartDownload：只检查不记账（页面点下载前先问一声）。
func (s *accountStore) canStartDownload(name, key string) (quotaState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	if a == nil {
		return quotaState{}, nil
	}
	rollQuotaLocked(a, time.Now())
	q := quotaState{Used: a.DLUsed}
	if !a.limited() {
		return q, nil
	}
	q.Limit, q.Bonus = a.dayLimit(), a.DLBonus
	if containsString(a.DLFiles, key) || a.DLUsed < a.dayLimit() {
		return q, nil
	}
	return q, errQuota
}

// startDownload：开始下载一个文件。今天已经开始过的文件（续传、重下）直接放行不重复算；
// 新文件在额度没用完时放行并把大小记上。
func (s *accountStore) startDownload(name, key string, size int64) (quotaState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	if a == nil {
		return quotaState{}, nil
	}
	rollQuotaLocked(a, time.Now())
	q := quotaState{Used: a.DLUsed}
	if a.limited() {
		q.Limit, q.Bonus = a.dayLimit(), a.DLBonus
	}
	if containsString(a.DLFiles, key) {
		return q, nil
	}
	if a.limited() && a.DLUsed >= a.dayLimit() {
		return q, errQuota
	}
	a.DLUsed += size
	a.DLFiles = append(a.DLFiles, key)
	q.Used = a.DLUsed
	_ = s.saveLocked()
	return q, nil
}

// setLimit：管理员给成员设每日下载上限（字节，0 不限）。
func (s *accountStore) setLimit(name string, limit int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.findLocked(name)
	if a == nil {
		return errors.New("账号不存在")
	}
	if a.Role == roleAdmin {
		return errors.New("管理员不限量")
	}
	a.DailyLimit = max(limit, 0)
	return s.saveLocked()
}

func quotaMessage(q quotaState) string {
	return fmt.Sprintf("今天的下载额度（%s）已用完（今天已下载 %s），明天 0 点后恢复。已经开始的下载不受影响；需要多下可以在「设置 → 账号与积分 → 贡献」用贡献值兑换今天的额外额度，或找管理员调高额度。",
		formatBytes(q.Limit), formatBytes(q.Used))
}

// refuseQuota：直接打开下载链接时（不经过页面检查）给一个看得懂的页面。
func refuseQuota(w http.ResponseWriter, q quotaState) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusTooManyRequests)
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>下载额度已用完</title>`+
		`<body style="font-family:system-ui,sans-serif;max-width:520px;margin:15vh auto;padding:0 16px;line-height:1.7">`+
		`<h2>下载额度已用完</h2><p>%s</p><p><a href="./">返回素材库</a></p>`, html.EscapeString(quotaMessage(q)))
}

// handleDownloadCheck：GET /api/download-check?id=&n=。页面点下载前先问：能不能开始这个下载、今天用了多少。
func (lib *library) handleDownloadCheck(w http.ResponseWriter, r *http.Request) {
	a := currentUser(r)
	if a == nil {
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	file, item, ok := lib.resolveFileFor(r, r.URL.Query().Get("id"), r.URL.Query().Get("n"))
	if !ok {
		writeJSON(w, 404, map[string]string{"error": "文件已经不在了，请刷新"})
		return
	}
	lib.mu.RLock()
	allowed := canDownloadItem(a, item)
	lib.mu.RUnlock()
	if !allowed {
		writeJSON(w, 200, map[string]any{"ok": false, "error": errNoDownload.Error()})
		return
	}
	q, err := lib.accounts.canStartDownload(a.Name, downloadKey(file))
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": quotaMessage(q), "quota": q})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "quota": q})
}

// downloadKey：同一个文件（按 NAS 上的路径，不分大小写）。
func downloadKey(file string) string { return strings.ToLower(file) }
