package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestItemsDirectFilter(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "FullSet/Loose.zip", "FullSet/Loose.png", "FullSet/泳装/Bikini.zip", "FullSet/泳装/Bikini.png")
	lib := newTestLibrary(t, root)
	get := func(query string) []string {
		rec := httptest.NewRecorder()
		lib.handleItems(rec, httptest.NewRequest("GET", "/api/items?"+query, nil))
		var data struct {
			Items []struct {
				Title string `json:"title"`
			} `json:"items"`
		}
		json.Unmarshal(rec.Body.Bytes(), &data)
		var titles []string
		for _, i := range data.Items {
			titles = append(titles, i.Title)
		}
		return titles
	}
	if got := get("dir=0/FullSet"); len(got) != 2 {
		t.Fatalf("默认含子分类：%v", got)
	}
	if got := get("dir=0/FullSet&direct=1"); len(got) != 1 || got[0] != "Loose" {
		t.Fatalf("只看本层：%v", got)
	}
}

// 搜索也查 BOOTH 资料里的店铺名和商品名
func TestSearchShopName(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/KHI_SCV1.zip", "A/Other.zip")
	lib := newTestLibrary(t, root)
	item := findItem(t, lib, "KHI_SCV1")
	item.Booth = "8638101"
	lib.boothCache["8638101"] = &boothInfo{Status: "ok", Shop: "KHI Studio", Name: "脱げる濡れる透ける SwimsuitCollection"}
	for q, want := range map[string]int{"khi studio": 1, "swimsuit": 1, "nothing-like-this": 0} {
		r := httptest.NewRequest("GET", "/api/items?q="+url.QueryEscape(q), nil)
		w := httptest.NewRecorder()
		lib.handleItems(w, r)
		var out struct {
			Total int `json:"total"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if out.Total != want {
			t.Errorf("搜「%s」应找到 %d 个，得到 %d", q, want, out.Total)
		}
	}
}
