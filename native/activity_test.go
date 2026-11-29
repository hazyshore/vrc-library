package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 操作记录：移动、下载、登录都记下是谁；成员的移动记录只看得到自己的，也只能撤销自己的；在线状态
func TestActivityAndOwnMoves(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip", "A/x.png", "A/y.zip", "A/y.png", "D/z.zip", "D/z.png", "B/keep.txt", "C/keep.txt")
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.activity = loadActivity(filepath.Join(t.TempDir(), "activity.json"))
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	h := lib.routes()
	login := func(name, pass string) string {
		r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"name":"`+name+`","password":"`+pass+`"}`))
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			if c.Name == sessionCookie && c.Value != "" {
				return c.Value
			}
		}
		t.Fatalf("%s 登录失败：%d %s", name, w.Code, w.Body.String())
		return ""
	}
	boss, kid := login("boss", "boss-password"), login("kid", "kid-password")
	do := func(token, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	x, y, z := findItem(t, lib, "x"), findItem(t, lib, "y"), findItem(t, lib, "z")
	if w := do(boss, "POST", "/api/move", `{"ids":["`+x.ID+`"],"target":"0/B"}`); w.Code != 200 {
		t.Fatalf("管理员移动失败：%d %s", w.Code, w.Body.String())
	}
	waitScan(lib)
	if w := do(kid, "POST", "/api/move", `{"ids":["`+y.ID+`"],"target":"0/C"}`); w.Code != 200 {
		t.Fatalf("成员移动失败：%d %s", w.Code, w.Body.String())
	}
	waitScan(lib)
	moves := func(token string) []moveBatch {
		var out []moveBatch
		_ = json.Unmarshal(do(token, "GET", "/api/moves", "").Body.Bytes(), &out)
		return out
	}
	all, mine := moves(boss), moves(kid)
	if len(all) != 2 || len(mine) != 1 || mine[0].User != "kid" || mine[0].Items[0].Title != "y" {
		t.Fatalf("管理员看全部，成员只看自己的：%+v / %+v", all, mine)
	}
	var bossBatch string
	for _, b := range all {
		if b.User == "boss" {
			bossBatch = b.ID
		}
	}
	if w := do(kid, "POST", "/api/undo", `{"id":"`+bossBatch+`"}`); w.Code != 403 {
		t.Fatalf("成员不能撤销别人的移动：%d", w.Code)
	}

	// 下载压缩包记一次，断点续传的重复请求不重复记；看图不算下载
	for range 3 {
		do(kid, "GET", "/raw?id="+z.ID+"&n=z.zip", "")
	}
	do(kid, "GET", "/raw?id="+z.ID+"&n=z.png", "")
	list := func(token, query string) []activityEntry {
		var out struct {
			Entries []activityEntry `json:"entries"`
		}
		_ = json.Unmarshal(do(token, "GET", "/api/activity?"+query, "").Body.Bytes(), &out)
		return out.Entries
	}
	kinds := func(entries []activityEntry) string {
		var k []string
		for _, e := range entries {
			k = append(k, e.User+":"+e.Kind)
		}
		return strings.Join(k, ",")
	}
	if got := kinds(list(kid, "user=boss")); got != "kid:download,kid:move,kid:login" {
		t.Fatalf("成员只看自己的操作记录（传了别人的名字也不行）：%s", got)
	}
	if got := kinds(list(boss, "")); got != "kid:download,kid:move,boss:move,kid:login,boss:login" {
		t.Fatalf("管理员看所有人的：%s", got)
	}
	if got := kinds(list(boss, "user=kid&kind=move")); got != "kid:move" {
		t.Fatalf("按账号和类型筛选：%s", got)
	}

	// 在线：最近有请求的会话算在线
	lib.accounts.mu.Lock()
	for _, s := range lib.accounts.sessions {
		if s.User == "kid" {
			s.active = time.Now().Add(-10 * time.Minute).Unix()
		}
	}
	lib.accounts.mu.Unlock()
	var accounts struct {
		Accounts []accountRow `json:"accounts"`
	}
	_ = json.Unmarshal(do(boss, "GET", "/api/accounts", "").Body.Bytes(), &accounts)
	online := map[string]int{}
	for _, a := range accounts.Accounts {
		online[a.Name] = a.Online
	}
	if online["boss"] != 1 || online["kid"] != 0 {
		t.Fatalf("刚请求过的在线，10 分钟没动静的离线：%v", online)
	}
}
