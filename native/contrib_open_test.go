package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// 贡献排行和趋势所有人都能看：成员能看别人的趋势，访客也能看排行和趋势；记录只给自己（访客没有），访客不进排行、不能兑换。
func TestContribOpenToAll(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.contribs = loadContrib(filepath.Join(t.TempDir(), "contrib.json"))
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	lib.accounts.adminAction("boss", "create", "visitor", "visitor-password", "guest")
	lib.contribs.award("boss", "upload", "上传 Secret", 5, []string{"a"}, nil)
	lib.contribs.award("kid", "bind", "绑定 Hat", 3, []string{"b"}, nil)

	h := lib.routes()
	do := func(method, path, body, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		}
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	login := func(name, pass string) string {
		w := do("POST", "/api/login", `{"name":"`+name+`","password":"`+pass+`"}`, "")
		for _, c := range w.Result().Cookies() {
			if c.Name == sessionCookie {
				return c.Value
			}
		}
		t.Fatalf("%s 登录失败：%s", name, w.Body.String())
		return ""
	}
	type view struct {
		Board  []struct{ User string }       `json:"board"`
		Recent []struct{ User, Text string } `json:"recent"`
		Daily  []struct{ Points int }        `json:"daily"`
		Quota  any                           `json:"quota"`
	}
	get := func(cookie, query string) view {
		w := do("GET", "/api/contrib?"+query, "", cookie)
		if w.Code != 200 {
			t.Fatalf("GET %s：%d %s", query, w.Code, w.Body.String())
		}
		var v view
		json.Unmarshal(w.Body.Bytes(), &v)
		return v
	}
	today := func(v view) int { return v.Daily[len(v.Daily)-1].Points }
	kid, guest := login("kid", "kid-password"), login("visitor", "visitor-password")

	v := get(kid, "trend=boss")
	if today(v) != 5 {
		t.Fatalf("成员应能看 boss 的趋势：%+v", v.Daily[len(v.Daily)-1])
	}
	for _, e := range v.Recent {
		if e.User != "kid" {
			t.Fatalf("成员只看自己的记录：%+v", v.Recent)
		}
	}
	if v = get(kid, "trend="); today(v) != 8 {
		t.Fatal("trend 为空是所有账号合计")
	}
	if v = get(kid, ""); today(v) != 3 {
		t.Fatal("不传 trend 时成员看自己的")
	}

	v = get(guest, "trend=")
	if today(v) != 8 || len(v.Recent) != 0 || v.Quota != nil {
		t.Fatalf("访客能看合计趋势，但没有记录和额度：%+v", v)
	}
	if today(get(guest, "trend=kid")) != 3 {
		t.Fatal("访客能看某个成员的趋势")
	}
	for _, b := range v.Board {
		if b.User == "visitor" {
			t.Fatalf("访客不进排行：%+v", v.Board)
		}
	}
	if len(v.Board) != 2 {
		t.Fatalf("排行应有 boss 和 kid：%+v", v.Board)
	}
	if w := do("POST", "/api/contrib", `{"action":"redeem","gb":1}`, guest); w.Code != 403 {
		t.Fatalf("访客不能兑换：%d", w.Code)
	}
}

// 已注销的账号不进排行（得分记录保留）；可用积分管理员能看每个人的，成员只看到自己的。
func TestContribBoardAccountsAndBalance(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.contribs = loadContrib(filepath.Join(t.TempDir(), "contrib.json"))
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	lib.accounts.adminAction("boss", "create", "gone", "gone-password", "member")
	lib.contribs.award("kid", "bind", "绑定 Hat", 30, []string{"b"}, nil)
	lib.contribs.award("gone", "bind", "绑定 Cap", 9, []string{"c"}, nil)
	lib.contribs.award("kid", "upkeep", "每日维持", -4, []string{"u"}, nil)
	if err := lib.accounts.adminAction("boss", "delete", "gone", "", ""); err != nil {
		t.Fatal(err)
	}
	h := lib.routes()
	login := func(name, pass string) string {
		r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"name":"`+name+`","password":"`+pass+`"}`))
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			if c.Name == sessionCookie {
				return c.Value
			}
		}
		t.Fatalf("%s 登录失败：%s", name, w.Body.String())
		return ""
	}
	type row struct {
		User            string
		Balance, Earned int
	}
	var v struct {
		Me    row   `json:"me"`
		Board []row `json:"board"`
		Daily []struct{ Points, Close int }
		Kline string `json:"kline"`
	}
	get := func(cookie string) map[string]row {
		r := httptest.NewRequest("GET", "/api/contrib?trend=", nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		v.Board = nil
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		out := map[string]row{}
		for _, b := range v.Board {
			out[b.User] = b
		}
		return out
	}
	admin := get(login("boss", "boss-password"))
	if len(admin) != 2 || admin["gone"].User != "" {
		t.Fatalf("已注销的账号不进排行：%+v", admin)
	}
	if admin["kid"].Balance != 26 || admin["kid"].Earned != 30 {
		t.Fatalf("管理员看到的是扣分后的实际积分：%+v", admin["kid"])
	}
	if v.Daily[len(v.Daily)-1].Points != 39 {
		t.Fatalf("注销账号的得分仍算在合计趋势里：%+v", v.Daily[len(v.Daily)-1])
	}
	if v.Kline != "balance" || v.Daily[len(v.Daily)-1].Close != 35 {
		t.Fatalf("管理员的 K 线按可用积分（扣掉每日维持）：%s %+v", v.Kline, v.Daily[len(v.Daily)-1])
	}
	member := get(login("kid", "kid-password"))
	if member["kid"].Balance != 0 || member["kid"].Earned != 30 || member["boss"].Balance != 0 {
		t.Fatalf("排行里不给成员看可用积分：%+v", member)
	}
	if v.Kline != "earned" || v.Daily[len(v.Daily)-1].Close != 39 {
		t.Fatalf("成员看合计的 K 线按累计得分，不露出别人的可用积分：%s %+v", v.Kline, v.Daily[len(v.Daily)-1])
	}
	if v.Me.Balance != 26 {
		t.Fatalf("成员自己的可用积分不能被一起清掉：%+v", v.Me)
	}
}

// 改动类请求得的分会放进响应头 X-VRC-Points（没得分就没有这个头）。
func TestContribPointsHeader(t *testing.T) {
	lib := &library{contribs: loadContrib(filepath.Join(t.TempDir(), "contrib.json"))}
	run := func(key string) string {
		r := httptest.NewRequest("POST", "/api/x", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, &account{Name: "kid", Role: roleMember}))
		w, r2 := withPoints(httptest.NewRecorder(), r)
		lib.contrib(r2, "bind", "绑定", 3, []string{key}, nil)
		lib.contrib(r2, "upload", "上传", 10, []string{"up:" + key}, nil)
		writeJSON(w, 200, map[string]bool{"ok": true})
		return w.(*pointsWriter).ResponseWriter.(*httptest.ResponseRecorder).Header().Get("X-VRC-Points")
	}
	if got := run("a"); got != "13" {
		t.Fatalf("第一次应得 13 分：%q", got)
	}
	if got := run("a"); got != "" {
		t.Fatalf("同一个素材不重复计分，不该有这个头：%q", got)
	}
}
