package main

import (
	"archive/zip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 桌面版下载票据：登录后换票据，凭票据（不带 Cookie）列出压缩包里的 unitypackage、只取出其中一个；
// 票据只对这一个素材有效；访客不能换；乱填的票据不行
func TestDesktopTicket(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/avatar.png", "B/other.zip", "B/other.png")
	zf, err := os.Create(filepath.Join(root, "A", "avatar.zip"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	for name, body := range map[string]string{"Avatar/Avatar_v1.unitypackage": "PACKAGE-BYTES", "Avatar/readme.txt": "hi"} {
		fw, _ := zw.Create(name)
		_, _ = fw.Write([]byte(body))
	}
	nested, err := zw.Create("Full/Eku.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nested.Write(desktopArchiveFixture(t, archiveFixtureMember{"Eku.unitypackage", []byte("ONLY-EKU"), zip.Store})); err != nil {
		t.Fatal(err)
	}
	_ = zw.Close()
	_ = zf.Close()
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "visitor", "visitor-password", "guest")
	h := lib.routes()
	boss, _, _ := lib.accounts.login("boss", "boss-password", "1.1.1.1")
	visitor, _, _ := lib.accounts.login("visitor", "visitor-password", "1.1.1.1")
	item := findItem(t, lib, "avatar")
	ticketFor := func(token, id string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/desktop-ticket", strings.NewReader(`{"id":"`+id+`"}`))
		r.Header.Set(csrfHeader, "1")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	if w := ticketFor(visitor, item.ID); w.Code != 403 {
		t.Fatalf("访客不能换票据：%d %s", w.Code, w.Body.String())
	}
	w := ticketFor(boss, item.ID)
	var res struct{ Ticket string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Ticket == "" {
		t.Fatalf("换票据失败：%d %s", w.Code, w.Body.String())
	}
	tq := "t=" + url.QueryEscape(res.Ticket)
	w = get("/desktop-dl/contents?" + tq)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"entry":"Avatar/Avatar_v1.unitypackage"`) || strings.Contains(w.Body.String(), "avatar.png") {
		t.Fatalf("应列出压缩包里的 unitypackage、不列图片：%d %s", w.Code, w.Body.String())
	}
	w = get("/desktop-dl/file?" + tq + "&n=avatar.zip&entry=" + url.QueryEscape("Avatar/Avatar_v1.unitypackage"))
	if w.Code != 200 || w.Body.String() != "PACKAGE-BYTES" {
		t.Fatalf("应只取出这一个 unitypackage：%d %q", w.Code, w.Body.String())
	}
	w = get("/desktop-dl/contents?nested=1&" + tq)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"archives":["Full/Eku.zip"]`) {
		t.Fatalf("应列出子包路径：%d %s", w.Code, w.Body.String())
	}
	w = get("/desktop-dl/file?" + tq + "&n=avatar.zip&archive=Full%2FEku.zip&entry=Eku.unitypackage")
	if w.Code != 200 || w.Body.String() != "ONLY-EKU" || w.Header().Get("Content-Length") != "8" {
		t.Fatalf("只发送选中的包：%d %q", w.Code, w.Body.String())
	}
	if w = get("/desktop-dl/file?" + tq + "&n=avatar.zip&entry=" + url.QueryEscape("Avatar/readme.txt")); w.Code == 200 {
		t.Fatal("只能取出 unitypackage")
	}
	if w = get("/desktop-dl/file?" + tq + "&n=other.zip"); w.Code == 200 {
		t.Fatal("票据只对换票据的那个素材有效")
	}
	if w = get("/desktop-dl/contents?t=vd_nope"); w.Code != 401 {
		t.Fatalf("乱填的票据不行：%d", w.Code)
	}
	if w = get("/desktop-dl/contents"); w.Code != 401 {
		t.Fatalf("没有票据不行：%d", w.Code)
	}
}
