package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 操作记录：谁在什么时候登录、下载、上传、移动、删除、绑定了什么。
// 存在应用数据目录的 activity.json，最多留 maxActivity 条；管理员能看所有账号的，成员只能看自己的。

const (
	maxActivity      = 5000
	downloadDedupe   = 10 * time.Minute // 同一个人在这段时间内重复下载同一个文件（断点续传、分段请求）只记一次
	activitySaveWait = 3 * time.Second
)

type activityEntry struct {
	Time int64  `json:"time"`
	User string `json:"user"`
	Kind string `json:"kind"` // login download upload move undo delete merge rename bind organize account
	Text string `json:"text"`
}

type activityLog struct {
	mu        sync.Mutex
	path      string
	entries   []activityEntry
	lastDL    map[string]time.Time // 用户 + 文件 → 最近一次记下载的时间
	saveTimer *time.Timer
}

func loadActivity(path string) *activityLog {
	l := &activityLog{path: path, lastDL: map[string]time.Time{}}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &l.entries)
	}
	return l
}

func (l *activityLog) add(user, kind, text string) {
	if l == nil || user == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, activityEntry{Time: time.Now().Unix(), User: user, Kind: kind, Text: text})
	if len(l.entries) > maxActivity {
		l.entries = append([]activityEntry(nil), l.entries[len(l.entries)-maxActivity:]...)
	}
	// 下载可能很密：攒几秒再一起写盘
	if l.saveTimer == nil {
		l.saveTimer = time.AfterFunc(activitySaveWait, l.save)
	}
}

func (l *activityLog) save() {
	l.mu.Lock()
	l.saveTimer = nil
	data, err := json.Marshal(l.entries)
	l.mu.Unlock()
	if err == nil {
		err = writeBytesAtomic(l.path, data)
	}
	if err != nil {
		log.Printf("操作记录保存失败：%v", err)
	}
}

// download：记一次下载；同一个人短时间内重复下载同一个文件只记一次。
func (l *activityLog) download(user, key, text string) {
	if l == nil || user == "" {
		return
	}
	l.mu.Lock()
	k := strings.ToLower(user) + "\x00" + key
	if t, ok := l.lastDL[k]; ok && time.Since(t) < downloadDedupe {
		l.mu.Unlock()
		return
	}
	l.lastDL[k] = time.Now()
	if len(l.lastDL) > 2000 {
		for k, t := range l.lastDL {
			if time.Since(t) >= downloadDedupe {
				delete(l.lastDL, k)
			}
		}
	}
	l.mu.Unlock()
	l.add(user, "download", text)
}

// list：最新的在前；user 为空时是所有账号的。skip 是前面几页已经给过的条数。
func (l *activityLog) list(user, kind string, skip, limit int) ([]activityEntry, bool) {
	if l == nil {
		return []activityEntry{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []activityEntry{}
	for i := len(l.entries) - 1; i >= 0; i-- {
		e := l.entries[i]
		if user != "" && !strings.EqualFold(e.User, user) || kind != "" && e.Kind != kind {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(out) == limit {
			return out, true
		}
		out = append(out, e)
	}
	return out, false
}

// note：记一条当前账号的操作。
func (lib *library) note(r *http.Request, kind, text string) {
	if a := currentUser(r); a != nil {
		lib.activity.add(a.Name, kind, text)
	}
}

// handleActivity：GET /api/activity?user=&kind=&skip=。成员只能看自己的。
func (lib *library) handleActivity(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	user := q.Get("user")
	if isMember(r) {
		user = currentUserName(r)
	}
	skip, _ := strconv.Atoi(q.Get("skip"))
	entries, more := lib.activity.list(user, q.Get("kind"), max(skip, 0), 100)
	writeJSON(w, 200, map[string]any{"entries": entries, "more": more})
}

// tagMoves：给刚记下的移动记录写上是谁做的（成员在移动记录里只看得到自己的）。
func (lib *library) tagMoves(r *http.Request, ids ...string) {
	a := currentUser(r)
	if a == nil || len(ids) == 0 {
		return
	}
	want := map[string]bool{}
	for _, id := range ids {
		if id != "" {
			want[id] = true
		}
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	batches := lib.loadMoves()
	changed := false
	for _, b := range batches {
		if want[b.ID] && b.User == "" {
			b.User, changed = a.Name, true
		}
	}
	if changed {
		if err := lib.saveMoves(batches); err != nil {
			log.Printf("移动记录保存失败：%v", err)
		}
	}
}

func currentUserName(r *http.Request) string {
	if a := currentUser(r); a != nil {
		return a.Name
	}
	return ""
}

// isMember：登录的是成员（不是管理员）。不认证时（只在测试里）不算。
func isMember(r *http.Request) bool {
	a := currentUser(r)
	return a != nil && a.Role != roleAdmin
}

// moveSummary：「移动 3 个素材到 衣服/女仆服」，只有一个时写名字。
func moveSummary(b *moveBatch) string {
	what := fmt.Sprintf("%d 个素材", len(b.Items))
	if len(b.Items) == 1 {
		what = "「" + b.Items[0].Title + "」"
	}
	target := b.Target
	if target == "" {
		target = "根目录"
	}
	return "移动" + what + "到 " + target
}
