package main

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// 只在已授权的扩展在线时转交公开商品页。任务随原请求结束，结果仍由原请求
// 按原有绑定、可见范围和保存逻辑处理。扩展无需知道本地素材名、路径或 ID。
type productAssists struct {
	mu     sync.Mutex
	online map[string]time.Time
	wake   chan struct{}
	jobs   []*productAssist
}
type productAssist struct {
	owner, ref, token string
	done              chan struct{}
	result            assistResult
	waiters           int
}

type assistResult struct {
	product sourceCandidate
	cards   []catalogCard
}

var publicAssistURL = regexp.MustCompile(`^https://(?:(?:[\w-]+\.)?gumroad\.com/l/[\w-]+|(?:payhip\.com|(?:www\.)?novapies\.com)/b/[\w-]{1,100}|[\w-]+\.itch\.io/[\w-]+|(?:www\.)?jinxxy\.com/[\w.-]+/[\w.-]+)$`)

func canAssist(a *account) bool {
	return a.can(permBooth) && a.Name != "" && !extensionSettings.get().Disabled
}

func (q *productAssists) request(ctx context.Context, a *account, ref string) (sourceCandidate, bool) {
	c, notice := q.read(ctx, a, ref)
	return c, notice == ""
}

func (q *productAssists) read(ctx context.Context, a *account, ref string) (sourceCandidate, string) {
	if !publicAssistURL.MatchString(ref) || len(ref) > 1100 {
		return sourceCandidate{}, "此链接不支持自动补全，可在原站用扩展「补资料」。"
	}
	result, notice := q.wait(ctx, a, ref)
	return result.product, notice
}

func (q *productAssists) wait(ctx context.Context, a *account, ref string) (assistResult, string) {
	if !canAssist(a) {
		return assistResult{}, "当前未开放扩展补全。"
	}
	if ctx.Err() != nil {
		return assistResult{}, "请求已取消。"
	}
	q.mu.Lock()
	if !time.Now().Before(q.online[a.Name]) {
		q.mu.Unlock()
		return assistResult{}, "未检测到此账号的自动补全扩展。请在浏览器登录同一素材库账号，开启「自动补全商品资料」后重试。"
	}
	var job *productAssist
	count := 0
	for _, j := range q.jobs {
		if j.owner == a.Name {
			count++
			if j.ref == ref {
				job = j
				break
			}
		}
	}
	if job == nil {
		if count >= 12 || len(q.jobs) >= 128 {
			q.mu.Unlock()
			return assistResult{}, "扩展补全队列已满，请稍后重试。"
		}
		job = &productAssist{owner: a.Name, ref: ref, done: make(chan struct{})}
		q.jobs = append(q.jobs, job)
		if q.wake != nil {
			close(q.wake)
			q.wake = nil
		}
	}
	job.waiters++
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		job.waiters--
		if job.waiters == 0 {
			for i, j := range q.jobs {
				if j == job {
					q.jobs = slices.Delete(q.jobs, i, i+1)
					break
				}
			}
		}
	}()
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	case <-job.done:
		if (job.result.product.Details != nil || len(job.result.cards) != 0) && canAssist(a) {
			return job.result, ""
		}
		if ref == payhipCatalogURL {
			return assistResult{}, "请更新扩展，在浏览器打开 Payhip 目录完成验证后重试。"
		}
		return assistResult{}, "浏览器扩展也未读到资料，请打开原站核对并点扩展「补资料」。"
	}
	return assistResult{}, "等待浏览器扩展超时，请检查扩展连接后重试。"
}

// 多个设备同时在线也只交给一台。完成后立即作废随机令牌。
func (q *productAssists) claim(ctx context.Context, a *account) (string, string) {
	var deadline time.Time
	defer func() {
		if ctx.Err() != nil {
			q.mu.Lock()
			if q.online[a.Name] == deadline {
				delete(q.online, a.Name)
			}
			q.mu.Unlock()
		}
	}()
	timer := time.NewTimer(18 * time.Second)
	defer timer.Stop()
	for ctx.Err() == nil && canAssist(a) {
		q.mu.Lock()
		if q.online == nil {
			q.online = make(map[string]time.Time)
		}
		now := time.Now()
		for user, until := range q.online {
			if now.After(until) {
				delete(q.online, user)
			}
		}
		deadline = now.Add(22 * time.Second)
		q.online[a.Name] = deadline
		for _, j := range q.jobs {
			if j.owner == a.Name && j.token == "" {
				j.token = randomHex(24)
				token, ref := j.token, j.ref
				q.mu.Unlock()
				return token, ref
			}
		}
		if q.wake == nil {
			q.wake = make(chan struct{})
		}
		wake := q.wake
		q.mu.Unlock()
		select {
		case <-wake:
		case <-timer.C:
			return "", ""
		case <-ctx.Done():
			return "", ""
		}
	}
	return "", ""
}

func (q *productAssists) finish(owner, token, ref string, result assistResult) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.owner == owner && j.ref == ref && token != "" && j.token == token {
			select {
			case <-j.done:
				return false
			default:
			}
			j.result = result
			close(j.done)
			return true
		}
	}
	return false
}

func (lib *library) handleProductAssist(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		Action, User, Token, URL string
		Card                     *catalogCard
		Cards                    []catalogCard
	}
	a := currentUser(r)
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&b) != nil || !canAssist(a) || a.Name != b.User {
		writeJSON(w, 403, map[string]string{"error": "请核对素材库账号、商品来源权限和扩展设置"})
		return
	}
	switch b.Action {
	case "claim":
		token, ref := lib.assists.claim(r.Context(), a)
		writeJSON(w, 200, map[string]string{"token": token, "url": ref})
	case "finish":
		var result assistResult
		var err error
		if b.URL == payhipCatalogURL {
			result.cards = payhipCatalogCards(b.Cards)
		} else if b.Card != nil {
			if !publicAssistURL.MatchString(b.URL) || blockedProductName(b.Card.Name) {
				writeJSON(w, 400, map[string]string{"error": "请在商店完成验证后重试"})
				return
			}
			result.product, err = browserProduct(b.URL, *b.Card)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
		}
		if !lib.assists.finish(a.Name, b.Token, b.URL, result) {
			writeJSON(w, 409, map[string]string{"error": "补全请求已结束"})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		writeJSON(w, 400, map[string]string{"error": "未知操作"})
	}
}

func blockedProductName(name string) bool {
	s := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range []string{"just a moment", "attention required!", "sorry, you have been blocked", "verify you are human", "access denied", "page not found", "product not found", "404 not found", "404 -", "error 403"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return s == "404"
}
