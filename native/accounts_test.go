package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func init() { pbkdfIter = 1000 } // 测试里不需要三十多万轮

func TestPasswordHash(t *testing.T) {
	a := &account{}
	a.setPassword("correct horse")
	if !a.checkPassword("correct horse") || a.checkPassword("wrong") {
		t.Fatal("密码核对不对")
	}
	if strings.Contains(a.Hash, "correct") || a.Salt == "" {
		t.Fatal("不应存明文，应有盐")
	}
	b := &account{}
	b.setPassword("correct horse")
	if b.Hash == a.Hash {
		t.Fatal("同一密码两次哈希应不同（不同的盐）")
	}
}

func TestBootstrapAdmin(t *testing.T) {
	dir := t.TempDir()
	s := loadAccounts(dir)
	created, err := s.bootstrap("hazy", "first-pass", []string{"Airi"})
	if err != nil || !created {
		t.Fatalf("应新建管理员：%v %v", created, err)
	}
	if _, a, err := s.login("hazy", "first-pass", "1.1.1.1"); err != nil || a.Role != roleAdmin || len(a.MyAvatars) != 1 {
		t.Fatalf("登录：%v %+v", err, a)
	}
	// 在素材库里改了密码；重启时应用设置没变，不应被改回去
	_ = s.update("hazy", func(a *account) error { a.setPassword("changed-in-app"); return nil })
	s = loadAccounts(dir)
	if created, _ := s.bootstrap("hazy", "first-pass", nil); created {
		t.Fatal("不应重复创建")
	}
	if _, _, err := s.login("hazy", "changed-in-app", "1.1.1.1"); err != nil {
		t.Fatalf("应用设置没变时不应重置密码：%v", err)
	}
	// 应用设置里换了新密码：重置
	s.bootstrap("hazy", "reset-pass", nil)
	if _, _, err := s.login("hazy", "reset-pass", "1.1.1.1"); err != nil {
		t.Fatalf("应按新的应用设置重置密码：%v", err)
	}
	if _, err := s.bootstrap("hazy", "123", nil); err == nil {
		t.Fatal("太短的密码应拒绝")
	}
}

func TestLoginLockout(t *testing.T) {
	s := loadAccounts(t.TempDir())
	s.bootstrap("hazy", "good-password", nil)
	for i := 0; i < maxNameFails; i++ {
		if _, _, err := s.login("hazy", "bad", "2.2.2.2"); err == nil {
			t.Fatal("错误密码不应登录")
		}
	}
	if _, _, err := s.login("hazy", "good-password", "2.2.2.2"); err == nil || !strings.Contains(err.Error(), "分钟后") {
		t.Fatalf("同一来源连续输错后应锁定：%v", err)
	}
	// 别的来源（比如局域网里的自己）不受影响：外网有人乱猜不会把管理员锁在外面
	if _, _, err := s.login("hazy", "good-password", "3.3.3.3"); err != nil {
		t.Fatalf("别的来源应能照常登录：%v", err)
	}
	// 换着来源猜同一个账号：加起来到上限也锁
	for i := 0; i < maxGlobalFails; i++ {
		s.login("hazy", "bad", "10.0.0."+itoa(int64(i)))
	}
	if _, _, err := s.login("hazy", "good-password", "3.3.3.3"); err == nil {
		t.Fatal("同一账号被很多来源猜过之后应整体锁定")
	}
	if _, _, err := s.login("nobody", "x", "4.4.4.4"); err == nil || !strings.Contains(err.Error(), "用户名或密码不对") {
		t.Fatalf("不存在的用户名应和密码错误同样提示：%v", err)
	}
}

func TestAdminActions(t *testing.T) {
	s := loadAccounts(t.TempDir())
	s.bootstrap("boss", "boss-password", nil)
	if err := s.adminAction("boss", "create", "kid", "kid-password", "member"); err != nil {
		t.Fatal(err)
	}
	if err := s.adminAction("boss", "create", "KID", "x-password", "member"); err == nil {
		t.Fatal("用户名不分大小写，不应重复")
	}
	for _, act := range []string{"delete", "disable"} {
		if err := s.adminAction("boss", act, "boss", "", ""); err == nil {
			t.Fatalf("不应能%s自己", act)
		}
	}
	if err := s.adminAction("boss", "role", "boss", "", "member"); err == nil {
		t.Fatal("至少要留一个管理员")
	}
	token, _, _ := s.login("kid", "kid-password", "5.5.5.5")
	if s.userByToken(token) == nil {
		t.Fatal("应能登录")
	}
	s.adminAction("boss", "reset", "kid", "new-kid-password", "")
	if s.userByToken(token) != nil {
		t.Fatal("重置密码后旧登录应失效")
	}
	token, _, _ = s.login("kid", "new-kid-password", "5.5.5.5")
	s.adminAction("boss", "disable", "kid", "", "")
	if s.userByToken(token) != nil {
		t.Fatal("停用后登录应失效")
	}
	if _, _, err := s.login("kid", "new-kid-password", "5.5.5.5"); err == nil {
		t.Fatal("停用的账号不应能登录")
	}
}

// 认证、防跨站伪造、按角色放行
func TestAuthMiddleware(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip", "A/x.png", "B/y.zip")
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	h := lib.routes()
	do := func(method, path, body, cookie string, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		}
		if csrf {
			r.Header.Set(csrfHeader, "1")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("GET", "/api/items", "", "", false); w.Code != 401 {
		t.Fatalf("未登录应 401：%d", w.Code)
	}
	if w := do("GET", "/thumb?id=x", "", "", false); w.Code != 401 {
		t.Fatalf("未登录不应能看缩略图：%d", w.Code)
	}
	for path, target := range map[string]string{
		"/": "login", "/index.html": "login", "/login/": "../login",
		"/login/index.html": "../login", "/index.html/": "../login", "/login/index.html/": "../../login",
	} {
		if w := do("GET", path, "", "", false); w.Code != 302 || w.Header().Get("Location") != target {
			t.Fatalf("未登录打开 %s 应跳到登录页：%d %s", path, w.Code, w.Header().Get("Location"))
		}
	}
	if w := do("GET", "/login", "", "", false); w.Code != 200 || !strings.Contains(w.Body.String(), "login/scene.webp?v="+assetTag) {
		t.Fatalf("登录页应能打开：%d", w.Code)
	}
	// 登录页的资源在登录前就要用，并且带指纹缓存。
	for asset, mime := range map[string]string{
		"style.css": "text/css", "scene.js": "javascript", "form.js": "javascript", "scene.webp": "image/webp",
	} {
		w := do("GET", "/login/"+asset+"?v="+assetTag, "", "", false)
		if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), mime) || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("登录前应能缓存 %s：%d %v", asset, w.Code, w.Header())
		}
	}
	if w := do("GET", "/js/main.js", "", "", false); w.Code == 200 {
		t.Fatalf("其他前端脚本不应免登录：%d", w.Code)
	}
	if w := do("POST", "/api/login", `{"name":"boss","password":"boss-password"}`, "", false); w.Code != 403 {
		t.Fatalf("没有 %s 头的改动请求应拒绝：%d", csrfHeader, w.Code)
	}
	login := func(name, pass string) string {
		w := do("POST", "/api/login", `{"name":"`+name+`","password":"`+pass+`"}`, "", true)
		for _, c := range w.Result().Cookies() {
			if c.Name == sessionCookie {
				if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
					t.Fatal("会话 Cookie 应 HttpOnly + SameSite=Lax")
				}
				return c.Value
			}
		}
		t.Fatalf("%s 登录失败：%s", name, w.Body.String())
		return ""
	}
	boss, kid := login("boss", "boss-password"), login("kid", "kid-password")
	if w := do("GET", "/login/", "", boss, false); w.Code != 302 || w.Header().Get("Location") != "../" {
		t.Fatalf("已登录打开旧地址应回到素材库：%d %s", w.Code, w.Header().Get("Location"))
	}
	if w := do("GET", "/api/items", "", kid, false); w.Code != 200 {
		t.Fatalf("成员应能浏览：%d", w.Code)
	}
	if w := do("POST", "/api/delete", `{"ids":[]}`, kid, true); w.Code != 403 {
		t.Fatalf("成员不应能删除：%d", w.Code)
	}
	if w := do("POST", "/api/settings", `{}`, kid, true); w.Code != 403 {
		t.Fatalf("成员不应能改全局设置：%d", w.Code)
	}
	if w := do("GET", "/api/accounts", "", kid, false); w.Code != 403 {
		t.Fatalf("成员不应能看账号列表：%d", w.Code)
	}
	if w := do("POST", "/api/move", `{"ids":[],"target":"0/B"}`, kid, true); w.Code == 403 || w.Code == 401 {
		t.Fatalf("成员应能移动：%d", w.Code)
	}
	if w := do("POST", "/api/merge", `{"id":"x","choices":{"a":"delete-new"}}`, kid, true); w.Code != 403 {
		t.Fatalf("成员合并时删文件应拒绝：%d", w.Code)
	}
	if w := do("GET", "/api/accounts", "", boss, false); w.Code != 200 || !strings.Contains(w.Body.String(), "kid") {
		t.Fatalf("管理员应能看账号列表：%d", w.Code)
	}
	if w := do("POST", "/api/settings", `{}`, boss, true); w.Code != 200 {
		t.Fatalf("管理员应能改设置：%d", w.Code)
	}
	if w := do("POST", "/api/logout", ``, kid, true); w.Code != 200 {
		t.Fatal("退出")
	}
	if w := do("GET", "/api/items", "", kid, false); w.Code != 401 {
		t.Fatalf("退出后应失效：%d", w.Code)
	}
}

// 收藏和我的模型每人一份
func TestFavoritesAndMyAvatarsPerUser(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip", "A/x.png", "A/y.zip", "A/y.png")
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	h := lib.routes()
	tokens := map[string]string{}
	for name, pass := range map[string]string{"boss": "boss-password", "kid": "kid-password"} {
		tok, _, err := lib.accounts.login(name, pass, "9.9.9.9")
		if err != nil {
			t.Fatal(err)
		}
		tokens[name] = tok
	}
	call := func(who, method, path, body string) map[string]any {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: tokens[who]})
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 200 {
			t.Fatalf("%s %s %s：%d %s", who, method, path, w.Code, w.Body.String())
		}
		return out
	}
	x := findItem(t, lib, "x")
	call("kid", "POST", "/api/favorite", `{"id":"`+x.ID+`","on":true}`)
	kidFav := call("kid", "GET", "/api/items?kind=fav", "")
	bossFav := call("boss", "GET", "/api/items?kind=fav", "")
	if kidFav["total"].(float64) != 1 || bossFav["total"].(float64) != 0 {
		t.Fatalf("收藏应每人一份：kid=%v boss=%v", kidFav["total"], bossFav["total"])
	}
	items := call("kid", "GET", "/api/items", "")["items"].([]any)
	marked := 0
	for _, it := range items {
		if it.(map[string]any)["fav"] == true {
			marked++
		}
	}
	if marked != 1 {
		t.Fatalf("列表里应标出 1 个收藏：%d", marked)
	}
	call("kid", "POST", "/api/me", `{"myAvatars":["Airi"],"prefs":{"theme":"dark"}}`)
	me := call("kid", "GET", "/api/me", "")
	if me["prefs"].(map[string]any)["theme"] != "dark" {
		t.Fatalf("偏好应保存：%v", me)
	}
	if got := lib.accounts.userByName("boss").MyAvatars; len(got) != 0 {
		t.Fatalf("我的模型应每人一份：%v", got)
	}
	// 改密码：原密码不对时拒绝
	r := httptest.NewRequest("POST", "/api/me", strings.NewReader(`{"oldPassword":"wrong","newPassword":"another-pass"}`))
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: tokens["kid"]})
	r.Header.Set(csrfHeader, "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("原密码不对应拒绝：%d", w.Code)
	}
}

// 安装 / 升级向导写下的一次性文件：读取后创建管理员并删除
func TestAdminHandoffFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "admin-handoff"), []byte("hazy\nhandoff-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := &library{dataDir: dir, accounts: loadAccounts(dir)}
	lib.bootstrapAdmin("")
	if _, err := os.Stat(filepath.Join(dir, "admin-handoff")); !os.IsNotExist(err) {
		t.Fatal("读完应删除，不把密码留在磁盘上")
	}
	if _, a, err := lib.accounts.login("hazy", "handoff-pass", "1.2.3.4"); err != nil || a.Role != roleAdmin {
		t.Fatalf("应创建管理员：%v", err)
	}
}

// 成员的逐项权限：整理、BOOTH 绑定、删除、下载原文件
func TestMemberPerms(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip", "A/x.png", "B/y.zip")
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	h := lib.routes()
	token, a, _ := lib.accounts.login("kid", "kid-password", "7.7.7.7")
	if !a.can(permOrganize) || !a.can(permBooth) || !a.can(permDownload) || a.can(permDelete) {
		t.Fatalf("默认权限应是：整理、BOOTH、下载开，删除关：%v", a.effectivePerms())
	}
	status := func(method, path, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	x := findItem(t, lib, "x")
	if c := status("GET", "/raw?id="+x.ID+"&n=x.png", ""); c != 200 {
		t.Fatalf("默认应能看原图：%d", c)
	}
	if err := lib.accounts.setPerms("kid", map[string]bool{permOrganize: false, permDownload: false, permDelete: true, "bogus": true}); err != nil {
		t.Fatal(err)
	}
	if c := status("POST", "/api/move", `{"ids":[],"target":"0/B"}`); c != 403 {
		t.Fatalf("关掉整理后不应能移动：%d", c)
	}
	if c := status("GET", "/raw?id="+x.ID+"&n=x.png", ""); c != 403 {
		t.Fatalf("关掉下载后不应能看原图：%d", c)
	}
	if c := status("GET", "/thumb?id="+x.ID+"&n=x.png&w=360", ""); c == 403 || c == 401 {
		t.Fatalf("缩略图照样能看：%d", c)
	}
	lib.settings.AllowDelete = true // 删除还要「设置 → 回收站」里的总开关打开
	if c := status("POST", "/api/delete", `{"ids":[]}`); c == 403 || c == 401 {
		t.Fatalf("打开删除后应能调删除：%d", c)
	}
	if c := status("POST", "/api/booth-search", `{}`); c == 403 {
		t.Fatalf("BOOTH 绑定没关，不应拒绝：%d", c)
	}
	if lib.accounts.userByName("kid").Perms["bogus"] {
		t.Fatal("不认识的权限项不应存")
	}
	if err := lib.accounts.setPerms("boss", map[string]bool{permDelete: false}); err == nil {
		t.Fatal("管理员的权限不能改")
	}
}

// 在线设备数：心跳后算在线，关页面（bye）立即算离线，之后再有请求又算在线。
func TestOnlineDevices(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	h := lib.routes()
	do := func(method, path, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(""))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	boss, _, _ := lib.accounts.login("boss", "boss-password", "1.1.1.1")
	kid1, _, _ := lib.accounts.login("kid", "kid-password", "1.1.1.2")
	kid2, _, _ := lib.accounts.login("kid", "kid-password", "1.1.1.3")
	online := func() float64 {
		var out struct {
			Accounts []struct {
				Name   string  `json:"name"`
				Online float64 `json:"online"`
			} `json:"accounts"`
		}
		json.Unmarshal(do("GET", "/api/accounts", boss).Body.Bytes(), &out)
		for _, a := range out.Accounts {
			if a.Name == "kid" {
				return a.Online
			}
		}
		return -1
	}
	if n := online(); n != 2 {
		t.Fatalf("刚在两台设备上登录，应算 2 台在线：%v", n)
	}
	do("POST", "/api/ping?bye=1", kid2)
	if n := online(); n != 1 {
		t.Fatalf("一台关了页面，应剩 1 台在线：%v", n)
	}
	if w := do("POST", "/api/ping?bye=1", kid1); w.Code != 200 {
		t.Fatalf("bye：%d", w.Code)
	}
	if n := online(); n != 0 {
		t.Fatalf("关页面后应立即离线：%v", n)
	}
	time.Sleep(1100 * time.Millisecond) // 时间按秒算：下一秒的请求才算重新在线
	do("GET", "/api/ping", kid1)
	if n := online(); n != 1 {
		t.Fatalf("重新打开页面后应又算在线：%v", n)
	}
}
