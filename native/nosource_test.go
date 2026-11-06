package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// 标为不需要商品来源：不再算「没有商品来源」，能按「不需要来源」筛出来，撤销后恢复；已有 BOOTH 号的不改
func TestNoSourceMark(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/Mine.zip", "A/Mine.png", "A/Bound.zip")
	lib := newTestLibrary(t, root)
	mine, bound := findItem(t, lib, "Mine"), findItem(t, lib, "Bound")
	bound.Booth = "1234567"

	post := func(body string) map[string]int {
		w := httptest.NewRecorder()
		lib.routes().ServeHTTP(w, httptest.NewRequest("POST", "/api/no-source", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("no-source %s：%d %s", body, w.Code, w.Body.String())
		}
		var out map[string]int
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	total := func(kind string) int {
		w := httptest.NewRecorder()
		lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/items?kind="+kind, nil))
		var out struct {
			Total int `json:"total"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out.Total
	}

	if !needsBooth(mine) {
		t.Fatal("一开始应算没有商品来源")
	}
	out := post(`{"ids":["` + mine.ID + `","` + bound.ID + `"],"reason":"self"}`)
	if out["changed"] != 1 || out["skipped"] != 1 {
		t.Fatalf("应标 1 个、跳过已有 BOOTH 号的 1 个：%v", out)
	}
	if needsBooth(mine) || mine.NoSource != "self" {
		t.Fatalf("标过后不应再算没有商品来源：%q", mine.NoSource)
	}
	if lib.settings.NoSource[bindKey(mine)] != "self" {
		t.Fatal("应记在设置里")
	}
	if n := total("nosource"); n != 1 {
		t.Fatalf("「不需要来源」筛选应有 1 个，得到 %d", n)
	}
	if n := total("nobooth"); n != 0 {
		t.Fatalf("「没有商品来源」里不应再有它，得到 %d", n)
	}
	// 商店已下架（0.148.16）：同样算无公开来源
	post(`{"ids":["` + mine.ID + `"],"reason":"delisted"}`)
	if needsBooth(mine) || mine.NoSource != "delisted" || lib.settings.NoSource[bindKey(mine)] != "delisted" {
		t.Fatalf("商店已下架也要能标：%q", mine.NoSource)
	}
	post(`{"ids":["` + mine.ID + `"],"reason":""}`)
	if !needsBooth(mine) || mine.NoSource != "" {
		t.Fatal("撤销后应恢复为没有商品来源")
	}

	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, httptest.NewRequest("POST", "/api/no-source", strings.NewReader(`{"ids":["`+mine.ID+`"],"reason":"bogus"}`)))
	if w.Code != 400 {
		t.Fatalf("未知原因应拒绝：%d", w.Code)
	}
}
