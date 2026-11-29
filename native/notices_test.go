package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNoticesPublishEditDelete(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/X.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	post := func(body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/notices", strings.NewReader(body)))
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	list := func() []notice {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/notices", nil))
		var out struct{ Notices []notice }
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Notices
	}
	if lib.noticeLatest() != 0 || len(list()) != 0 {
		t.Fatal("一开始没有公告")
	}
	if code, _ := post(`{"title":"  ","body":"x"}`); code != 400 {
		t.Fatalf("没有标题不能发布：%d", code)
	}
	code, first := post(`{"title":"第一条","body":"内容"}`)
	if code != 200 {
		t.Fatalf("发布失败：%d %v", code, first)
	}
	id := first["notice"].(map[string]any)["id"].(string)
	created := lib.noticeLatest()
	if created == 0 {
		t.Fatal("页面要能知道有新公告")
	}
	if code, _ := post(`{"title":"第二条","pinned":true}`); code != 200 {
		t.Fatal("没有内容也能发布")
	}
	got := list()
	if len(got) != 2 || got[0].Title != "第二条" {
		t.Fatalf("置顶的在前：%+v", got)
	}
	if code, _ := post(`{"id":"` + id + `","title":"第一条（改）","body":"新内容"}`); code != 200 {
		t.Fatal("改不了")
	}
	got = list()
	if got[1].Title != "第一条（改）" || got[1].Created != created || got[1].Updated == 0 {
		t.Fatalf("修改后发布时间不变：%+v", got[1])
	}
	if lib.noticeLatest() != got[1].Updated || got[1].Updated <= got[0].Created {
		t.Fatalf("修改要算没看过：%d %+v", lib.noticeLatest(), got)
	}
	if code, _ := post(`{"id":"nope","title":"x"}`); code != 404 {
		t.Fatal("改不存在的公告")
	}
	if code, _ := post(`{"delete":"` + id + `"}`); code != 200 || len(list()) != 1 {
		t.Fatalf("删不掉：%d", code)
	}
	reopened := newTestLibrary(t, root)
	reopened.dataDir = lib.dataDir
	if reopened.noticeLatest() == 0 {
		t.Fatal("重启后公告还在")
	}
}

func TestNoticesAccess(t *testing.T) {
	if !guestAllowed(http.MethodGet, "/api/notices") || guestAllowed(http.MethodPost, "/api/notices") {
		t.Fatal("访客能看不能发")
	}
	if requiredRole(http.MethodPost, "/api/notices") != roleAdmin || requiredRole(http.MethodGet, "/api/notices") != roleMember {
		t.Fatal("只有管理员能发布")
	}
}
