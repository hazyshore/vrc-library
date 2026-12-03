package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

// 公告板（js/notice.js）：本地公告由管理员发布，所有账号（含访客）都能看。
// 本地公告保存在 notices.json，GitHub 公告单独同步和缓存。
//   GET  /api/notices                         {notices}：置顶的在前，其余新的在前
//   POST /api/notices {title, body, pinned}   发布；带 id 时修改（也会提醒，见 noticeLatest）
//   POST /api/notices {delete: id}            删除
// 页面靠 /api/state 的 noticeAt（最新一次发布或修改的时间）判断有没有没看过的，看过到哪里记在账号的显示偏好里。

const (
	noticeMaxTitle = 80
	noticeMaxBody  = 5000
	noticeMaxCount = 200
)

type notice struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Pinned  bool   `json:"pinned,omitempty"`
	Author  string `json:"author,omitempty"`
	Created int64  `json:"created"`
	Updated int64  `json:"updated,omitempty"` // 发布后改过才有
	Remote  bool   `json:"remote,omitempty"`
}

type noticeBoard struct {
	sync.Mutex
	loaded      bool
	list        []*notice
	remote      *notice
	remoteClock int64 // 撤下后也保留最后一次提醒的时间
}

// 调用方持有 lib.notices 锁。
func (lib *library) noticesLoad() {
	if lib.notices.loaded {
		return
	}
	lib.notices.loaded = true
	if data, err := os.ReadFile(lib.dataPath("notices.json")); err == nil {
		_ = json.Unmarshal(data, &lib.notices.list)
	}
}

func (n *notice) changedAt() int64 { return max(n.Created, n.Updated) }

// noticeLatest：最新一次发布或修改的时间，没有公告时为 0。
func (lib *library) noticeLatest() int64 {
	lib.notices.Lock()
	defer lib.notices.Unlock()
	lib.noticesLoad()
	return lib.noticeLatestLocked()
}

func (lib *library) noticeLatestLocked() int64 {
	var at int64
	if n := lib.notices.remote; n != nil {
		at = n.changedAt()
	}
	for _, n := range lib.notices.list {
		at = max(at, n.changedAt())
	}
	return at
}

// noticeSave：调用方持有 lib.notices 锁。list 是改完的整份，写成功才换上。
func (lib *library) noticeSave(list []*notice) error {
	if err := writeJSONAtomic(lib.dataPath("notices.json"), list); err != nil {
		return errors.New("保存失败：" + err.Error())
	}
	lib.notices.list = list
	return nil
}

func (lib *library) handleNotices(w http.ResponseWriter, r *http.Request) {
	lib.notices.Lock()
	defer lib.notices.Unlock()
	lib.noticesLoad()
	switch r.Method {
	case http.MethodGet:
		list := append([]*notice{}, lib.notices.list...)
		if lib.notices.remote != nil {
			list = append(list, lib.notices.remote)
		}
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Pinned != list[j].Pinned {
				return list[i].Pinned
			}
			return list[i].Created > list[j].Created
		})
		writeJSON(w, 200, map[string]any{"notices": list})
	case http.MethodPost:
		var body struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Body   string `json:"body"`
			Pinned bool   `json:"pinned"`
			Delete string `json:"delete"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		lib.noticePost(w, r, body.ID, body.Title, body.Body, body.Delete, body.Pinned)
	default:
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
	}
}

// noticePost：调用方持有 lib.notices 锁。
func (lib *library) noticePost(w http.ResponseWriter, r *http.Request, id, title, text, drop string, pinned bool) {
	list := make([]*notice, 0, len(lib.notices.list)+1)
	if drop != "" {
		var gone *notice
		for _, n := range lib.notices.list {
			if n.ID == drop {
				gone = n
			} else {
				list = append(list, n)
			}
		}
		if gone == nil {
			writeJSON(w, 404, map[string]string{"error": "这条公告已经不在了"})
			return
		}
		if err := lib.noticeSave(list); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		lib.note(r, "account", "删除公告「"+gone.Title+"」")
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}
	title, text = boardClip(title, noticeMaxTitle), boardClip(text, noticeMaxBody)
	if title == "" {
		writeJSON(w, 400, map[string]string{"error": "公告要有标题"})
		return
	}
	now := max(time.Now().Unix(), lib.noticeLatestLocked()+1, lib.notices.remoteClock+1)
	if id == "" {
		if len(lib.notices.list) >= noticeMaxCount {
			writeJSON(w, 409, map[string]string{"error": fmt.Sprintf("公告最多 %d 条，先删掉一些旧的", noticeMaxCount)})
			return
		}
		item := &notice{ID: randomHex(8), Title: title, Body: text, Pinned: pinned, Author: uploadUser(r), Created: now}
		if err := lib.noticeSave(append(append(list, lib.notices.list...), item)); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		lib.note(r, "account", "发布公告「"+title+"」")
		writeJSON(w, 200, map[string]any{"ok": true, "notice": item})
		return
	}
	found := false
	for _, n := range lib.notices.list {
		if n.ID == id {
			changed := *n
			changed.Title, changed.Body, changed.Pinned, changed.Updated = title, text, pinned, now
			n, found = &changed, true
		}
		list = append(list, n)
	}
	if !found {
		writeJSON(w, 404, map[string]string{"error": "这条公告已经不在了"})
		return
	}
	if err := lib.noticeSave(list); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	lib.note(r, "account", "修改公告「"+title+"」")
	writeJSON(w, 200, map[string]any{"ok": true})
}
