package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

// 「在 BOOTH 上找」里直接填其他商店链接：一步记成已确认来源；BOOTH 链接、已绑 BOOTH 的素材拒绝
func TestSourceDirect(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/Mine.zip", "A/Bound.zip")
	lib := newTestLibrary(t, root)
	mine, bound := findItem(t, lib, "Mine"), findItem(t, lib, "Bound")
	bound.Booth = "1234567"
	old := readSourceMeta
	readSourceMeta = func(context.Context, string) (sourceCandidate, bool) {
		return sourceCandidate{Name: "Hair Set", Shop: "Artist"}, true
	}
	defer func() { readSourceMeta = old }()
	post := func(id, url string) int {
		w := httptest.NewRecorder()
		lib.routes().ServeHTTP(w, httptest.NewRequest("POST", "/api/source-direct", strings.NewReader(`{"id":"`+id+`","url":"`+url+`"}`)))
		return w.Code
	}
	if code := post(mine.ID, "https://booth.pm/ja/items/1234567"); code != 400 {
		t.Fatalf("BOOTH 链接应引导去「绑定」：%d", code)
	}
	if code := post(bound.ID, "https://payhip.com/b/abc"); code != 400 {
		t.Fatalf("已绑 BOOTH 的素材应拒绝：%d", code)
	}
	lib.settings.NoSource = map[string]string{bindKey(mine): "unknown"}
	if code := post(mine.ID, "https://www.payhip.com/b/abc?ref=x"); code != 200 {
		t.Fatalf("Payhip 链接应保存：%d", code)
	}
	if mine.Source == nil || mine.Source.Platform != "payhip" || mine.Source.URL != "https://payhip.com/b/abc" || mine.Source.Name != "Hair Set" {
		t.Fatalf("应记成已确认的 Payhip 来源：%+v", mine.Source)
	}
	if needsBooth(mine) || mine.NoSource != "" || lib.settings.NoSource[bindKey(mine)] != "" {
		t.Fatal("有来源后不再算没有来源，也去掉「无公开来源」")
	}
	// 再填一次同一个链接不会重复添加候选
	post(mine.ID, "https://payhip.com/b/abc")
	if n := len(lib.settings.SourceReviews[bindKey(mine)].Candidates); n != 1 {
		t.Fatalf("同一链接只存一个候选：%d", n)
	}
}
