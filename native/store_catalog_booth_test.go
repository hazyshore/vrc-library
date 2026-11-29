package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestCatalogBoothFiltersAndPagination(t *testing.T) {
	in := url.Values{"category": {"3D衣装"}, "tag": {"桔梗 &/?"}, "sort": {"price_asc"}, "min_price": {"100"}, "max_price": {"1500"}, "vrchat": {"1"}, "adult": {"include"}, "in_stock": {"true"}, "type": {"digital"}}
	raw, err := catalogBoothURL("Kikyo & /?", 2, in)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if u.Host != "booth.pm" || u.Path != "/ja/browse/3D衣装" || q.Get("q") != "Kikyo & /?" || q.Get("page") != "2" || strings.Join(q["tags[]"], "|") != "VRChat|桔梗 &/?" {
		t.Fatal(raw)
	}
	for _, key := range []string{"sort", "min_price", "max_price", "adult", "in_stock", "type"} {
		if q.Get(key) != in.Get(key) {
			t.Fatal(key, raw)
		}
	}
	free, err := catalogBoothURL("衣装", 3, url.Values{"max_price": {"0"}})
	if err != nil || !strings.Contains(free, "/ja/search/") || !strings.Contains(free, "max_price=0") || strings.Contains(free, "?q=") || strings.Contains(free, "adult=") {
		t.Fatal(free, err)
	}
	lib := extensionFixture(t)
	multi := url.Values{"tag": {"髪型", " 桔梗 ", "髪型", "", "VRChat"}, "vrchat": {"1"}}
	if raw, err := catalogBoothURL("", 1, multi); err != nil {
		t.Fatal(err)
	} else if u, _ := url.Parse(raw); strings.Join(u.Query()["tags[]"], "|") != "VRChat|髪型|桔梗" {
		t.Fatalf("多个标签同时带上，重复和空的去掉：%s", raw)
	}
	if _, err := catalogBoothURL("", 1, url.Values{"tag": {"a", "b", "c", "d", "e", "f", "g"}}); err == nil {
		t.Fatal("标签太多应拒绝")
	}
	for _, params := range []string{"category=https://evil/", "sort=unknown", "tag=" + url.QueryEscape(strings.Repeat("桔", 81)), "min_price=-1", "max_price=1.5", "max_price=10000001", "min_price=200&max_price=100", "type=anything", "in_stock=1", "adult=only", "vrchat=yes"} {
		w := extensionCall(t, lib, "boss", "/api/store-catalog?platform=booth&"+params)
		if w.Code != 400 {
			t.Fatal(params, w.Code, w.Body.String())
		}
	}
}

func TestCatalogBoothCounterAndFilterCache(t *testing.T) {
	old := boothClient
	defer func() { boothClient = old }()
	catalogPublicCache.Lock()
	clear(catalogPublicCache.rows)
	catalogPublicCache.Unlock()
	defer func() { catalogPublicCache.Lock(); clear(catalogPublicCache.rows); catalogPublicCache.Unlock() }()
	calls := 0
	boothClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		page := `<title>999,999点を通販</title><b>対象商品 1,234 件</b><li class="item-card" data-product-id="1234567" data-product-price="0"><a class="item-card__title-anchor">Cute Dress</a></li><a rel='next'>次へ</a>`
		if r.URL.Query().Get("max_price") == "0" {
			page = `<title>999,999点を通販</title><b>対象商品 0 件</b>`
		}
		if r.URL.Query().Get("tag") == "challenge" {
			page = `<title>0件</title><p>Verify</p>`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(page))}, nil
	})}
	lib := extensionFixture(t)
	for _, suffix := range []string{"", "", "&max_price=0"} {
		w := extensionCall(t, lib, "boss", "/api/store-catalog?platform=booth&q=CatalogFilterCache"+suffix)
		var out catalogResult
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Total == nil {
			t.Fatal(w.Code, w.Body.String())
		}
		want := 1234
		if suffix != "" {
			want = 0
		}
		if *out.Total != want || (want == 0 && len(out.Cards) != 0) || (want > 0 && !out.More) {
			t.Fatal(out)
		}
	}
	if calls != 2 {
		t.Fatal("条件不同不能命中同一缓存", calls)
	}
	if catalogBoothCount(`<title>999件</title>`) != nil {
		t.Fatal("不能把 SEO 标题当筛选总数")
	}
	if _, err := catalogBooth(context.Background(), "https://booth.pm/ja/items?tag=challenge", "", 1); err == nil {
		t.Fatal("验证页不能报作无结果")
	}
}

func TestCatalogBoothLiveReadOnly(t *testing.T) {
	if os.Getenv("VRC_LIVE_CATALOG") != "1" {
		t.Skip("explicit public read-only probe")
	}
	for _, params := range []url.Values{
		{"vrchat": {"1"}, "sort": {"new"}, "max_price": {"0"}},
		{"category": {"3D衣装"}, "vrchat": {"1"}, "sort": {"price_asc"}, "min_price": {"100"}, "max_price": {"1500"}, "adult": {"include"}, "in_stock": {"true"}, "type": {"digital"}},
	} {
		raw, err := catalogBoothURL("", 1, params)
		if err != nil {
			t.Fatal(err)
		}
		out, err := catalogBooth(context.Background(), raw, "", 1)
		if err != nil || len(out.Cards) == 0 || out.Total == nil {
			t.Fatal(raw, out, err)
		}
		t.Logf("public filters=%v total=%d cards=%d more=%v", params, *out.Total, len(out.Cards), out.More)
	}
}
