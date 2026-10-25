package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStoreBrowserIsolationAndConfiguration(t *testing.T) {
	lib := extensionFixture(t)
	const token = "private-browser-test-token-do-not-return"
	var profiles []string
	var downloadFlags []bool
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("组件需要专用 Bearer 密钥")
		}
		if r.Header.Get("Cookie") != "" {
			t.Error("不能把素材库 Cookie 转发给组件")
		}
		if r.URL.Path == "/health" {
			writeJSON(w, 200, map[string]any{"service": "vrc-store-browser", "protocol": 1})
			return
		}
		if r.URL.Path == "/download" {
			_, _ = w.Write([]byte(r.URL.Query().Get("profile")))
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		p, _ := body["profile"].(string)
		profiles = append(profiles, p)
		allowed, _ := body["allowDownloads"].(bool)
		downloadFlags = append(downloadFlags, allowed)
		if len(p) != 64 || p == "spoof-other-account" {
			t.Error("profile 必须由已登录账号计算")
		}
		writeJSON(w, 200, map[string]any{"tabs": []any{}, "url": "https://booth.pm/ja", "width": 1280, "height": 900})
	}))
	defer worker.Close()
	for _, user := range []string{"", roleGuest, roleMember} {
		if w := extensionCall(t, lib, user, "/api/store-browser-config"); w.Code != 401 && w.Code != 403 {
			t.Fatal("配置只给管理员", user, w.Code)
		}
	}
	w := extensionPost(t, lib, "boss", "/api/store-browser-config", `{"url":"`+worker.URL+`","token":"`+token+`"}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), token) {
		t.Fatal(w.Code, w.Body.String())
	}
	backup, err := lib.makeBackup()
	if err != nil || strings.Contains(string(backup), token) {
		t.Fatal("普通备份不能包含组件密钥", err)
	}
	for _, user := range []string{"boss", roleMember} {
		w = extensionPost(t, lib, user, "/api/store-browser", `{"action":"snapshot","profile":"spoof-other-account","allowDownloads":true}`)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if len(profiles) != 2 || profiles[0] == profiles[1] {
		t.Fatal("不能共享浏览器登录资料", profiles)
	}
	if len(downloadFlags) != 2 || !downloadFlags[0] || downloadFlags[1] {
		t.Fatal("浏览器写入权限必须由服务器重算，不能靠客户端放开", downloadFlags)
	}
	for i, user := range []string{"boss", roleMember} {
		w = extensionCall(t, lib, user, "/api/store-browser?download="+strings.Repeat("a", 32))
		if w.Code != 200 || w.Body.String() != profiles[i] {
			t.Fatal("下载必须强制使用本人账号范围", w.Code)
		}
	}
	for _, user := range []string{roleGuest} {
		w = extensionPost(t, lib, user, "/api/store-browser", `{"action":"snapshot"}`)
		if w.Code != 401 && w.Code != 403 {
			t.Fatal("未登录或访客不能操作个人浏览器", w.Code)
		}
	}
	anon := httptest.NewRequest(http.MethodPost, "/api/store-browser", strings.NewReader(`{"action":"snapshot"}`))
	anon.Header.Set(csrfHeader, "1")
	anonResult := httptest.NewRecorder()
	lib.routes().ServeHTTP(anonResult, anon)
	if anonResult.Code != 401 {
		t.Fatal("未登录不能操作浏览器", anonResult.Code)
	}
	lib.accounts.update(roleMember, func(a *account) error { a.Perms = map[string]bool{permDownload: false}; return nil })
	if w = extensionCall(t, lib, roleMember, "/api/store-browser?download="+strings.Repeat("a", 32)); w.Code != 403 {
		t.Fatal("关闭下载权限后不能转存浏览器文件", w.Code)
	}
	lib.accounts.update(roleMember, func(a *account) error { a.Perms = map[string]bool{permBooth: false}; return nil })
	if w = extensionPost(t, lib, roleMember, "/api/store-browser", `{"action":"snapshot"}`); w.Code != 403 {
		t.Fatal("服务器必须检查成员权限", w.Code)
	}
	if w = extensionPost(t, lib, "boss", "/api/store-browser", `{"action":"export-cookies"}`); w.Code != 400 {
		t.Fatal("不能暴露任意浏览器调试/会话接口")
	}
	if w = extensionCall(t, lib, "boss", "/api/store-browser?download=../secret"); w.Code != 400 {
		t.Fatal("不能使用任意下载路径")
	}
	if w = extensionPost(t, lib, "boss", "/api/store-browser-config", `{"url":"https://different.example"}`); w.Code != 400 {
		t.Fatal("更换地址不能自动发送原密钥")
	}
	if lib.storeBrowserConfig().URL != worker.URL {
		t.Fatal("失败配置不能覆盖原连接")
	}
	a := &account{Name: "same", Created: 1, Salt: "first"}
	b := &account{Name: "same", Created: 1, Salt: "second"}
	if storeBrowserProfile(a) == storeBrowserProfile(b) {
		t.Fatal("同名新账号不能取得旧账号登录资料")
	}
}

func TestStoreBrowserRefusesRedirectAndWrongWorker(t *testing.T) {
	lib := extensionFixture(t)
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked = true }))
	defer other.Close()
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 307) }))
	defer worker.Close()
	w := extensionPost(t, lib, "boss", "/api/store-browser-config", `{"url":"`+worker.URL+`","token":"`+strings.Repeat("s", 40)+`"}`)
	if w.Code != 400 || leaked {
		t.Fatal("组件重定向不能收到专用密钥")
	}
	wrong := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"service": "vrc-source-worker", "version": 1})
	}))
	defer wrong.Close()
	w = extensionPost(t, lib, "boss", "/api/store-browser-config", `{"url":"`+wrong.URL+`","token":"`+strings.Repeat("s", 40)+`"}`)
	if w.Code != 400 {
		t.Fatal("不能把 Lens 组件当完整浏览器")
	}
}
