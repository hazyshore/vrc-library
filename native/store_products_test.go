package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestProductReadFailureNotice(t *testing.T) {
	old := storeHTTP
	defer func() { storeHTTP = old }()
	for _, tc := range []struct {
		status     int
		text, want string
	}{
		{403, "", "HTTP 403"},
		{200, "<title>Attention Required! | Cloudflare</title>", "验证页"},
		{200, "<html></html>", "没有可用"},
	} {
		storeHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.text)), Request: r}, nil
		})}
		c, notice, err := resolveProduct(context.Background(), "https://creator.gumroad.com/l/test", "")
		if err != nil || c.Details != nil || !strings.Contains(notice, tc.want) {
			t.Fatal(c, notice, err)
		}
	}
	if !strings.Contains(productReadNotice(context.DeadlineExceeded), "超时") {
		t.Fatal("应显示超时原因")
	}
}

func TestStoreListings(t *testing.T) {
	for _, tc := range []struct{ platform, page, ref string }{
		{"gumroad", `<div data-page='{"props":{"search_results":{"total":1,"products":[{"name":"Dress","url":"https://shop.gumroad.com/l/dress?layout=discover","price_cents":395,"currency_code":"usd"}]}}}'></div>`, "https://shop.gumroad.com/l/dress"},
		{"itch.io", `<div class="game_cell has_cover"><a class="title game_link" href="https://creator.itch.io/dress">Dress</a><div class="price_value">$10</div></div>`, "https://creator.itch.io/dress"},
		{"jinxxy", `<a href="/market/browse"><img alt="market"></a><a href="/shop/dress"><img alt="Dress"></a>`, "https://jinxxy.com/shop/dress"},
		{"payhip", `<a href="/b/AbC"><img alt="Dress"></a><a href="/b/AbC"><img alt="Dress"></a>`, "https://payhip.com/b/AbC"},
	} {
		var out catalogResult
		parseStoreListing(&out, tc.platform, tc.page, storeBrowseURL(tc.platform, "", 1))
		if len(out.Cards) != 1 || out.Cards[0].URL != tc.ref || out.Cards[0].Name != "Dress" {
			t.Fatalf("%s %+v", tc.platform, out)
		}
	}
	for _, raw := range []string{"https://gumroad.com.example.org/l/x", "https://127.0.0.1/", "http://itch.io/", "https://example.com@payhip.com/b/x", "https://example.org/"} {
		if storeHost(raw) != "" {
			t.Fatal(raw)
		}
	}
	from := httptest.NewRequest("GET", "https://payhip.com/b/abc", nil)
	to := httptest.NewRequest("GET", "https://other.example.org/b/abc", nil)
	if storeHTTP.CheckRedirect(to, []*http.Request{from}) == nil {
		t.Fatal("跨站跳转必须重新核对")
	}
}

func TestProductSchemaAndReplacementLookup(t *testing.T) {
	page := `<meta property="og:image" content="/dress.jpg"><script type="application/ld+json">{"@graph":[{"@type":"Product","name":"Dress","description":"VRC","keywords":["Hair","Hair","VRChat"],"offers":{"price":"5.50","priceCurrency":"USD","seller":{"name":"Shop"}}}]}</script>`
	c := parseProduct(page, "https://jinxxy.com/shop/dress")
	if c.Name != "Dress" || c.Shop != "Shop" || c.Details.Price != "USD 5.50" || len(c.Details.Tags) != 2 || c.Thumb != "https://jinxxy.com/dress.jpg" {
		t.Fatal(c, c.Details)
	}
	lib := extensionFixture(t)
	item := findItem(t, lib, "Hair")
	item.Booth = "1234567"
	lib.settings.BoothBinds = map[string]string{bindKey(item): item.Booth}
	old := storeHTTP
	defer func() { storeHTTP = old }()
	storeHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(page)), Request: r}, nil
	})}
	post := func(action string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/source-direct", strings.NewReader(`{"id":"`+item.ID+`","url":"`+c.URL+`","action":"`+action+`"}`))
		lib.handleSourceDirect(w, req)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
	}
	post("link")
	post("link")
	if item.Booth != "" || item.Source == nil || item.Source.URL != c.URL || lib.settings.BoothBinds[bindKey(item)] != "" || len(lib.settings.SourceReviews[bindKey(item)].Candidates) != 1 {
		t.Fatal("新商品应替换旧 BOOTH 绑定且不得重复添加")
	}
	query := url.Values{"url": {c.URL}}
	if got := extensionGet(t, lib, roleMember, query); got.Status != "confirmed_match" {
		t.Fatal(got)
	}
	post("unlink")
	if got := extensionGet(t, lib, roleMember, query); got.Status == "confirmed_match" {
		t.Fatal(got)
	}
}

func TestStoreShelfIsolationAndChanges(t *testing.T) {
	lib := extensionFixture(t)
	post := func(user, body string, code int) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/store-shelf", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, lib.accounts.userByName(user)))
		lib.handleStoreShelf(w, r)
		if w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	wish := `{"platform":"gumroad","action":"wish","enabled":true,"card":{"url":"https://shop.gumroad.com/l/hair","name":"Hair","price":"USD 3"}}`
	post(roleGuest, wish, 403)
	post("boss", wish, 200)
	post("boss", `{"platform":"gumroad","action":"import","links":["https://shop.gumroad.com/l/hair","https://shop.gumroad.com/l/other","https://example.org/b/invalid"]}`, 400)
	entries, err := lib.readShelf("boss")
	if err != nil || len(entries) != 1 || len(entries.list("gumroad", "owned", 1).Cards) != 0 {
		t.Fatal(entries, err)
	}
	for _, user := range []string{"boss", roleMember} {
		w := extensionCall(t, lib, user, "/api/store-catalog?platform=gumroad&feed=wish")
		var out catalogResult
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || (len(out.Cards) == 1) != (user == "boss") {
			t.Fatal(w.Body.String())
		}
	}
	card := catalogCard{URL: "https://shop.gumroad.com/l/hair", Name: "Hair", Price: "USD 2"}
	entries.decorate(&card, true)
	if !card.Changed || !card.Wished {
		t.Fatal(card)
	}
}

func TestItchLibraryPagination(t *testing.T) {
	client := &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.itch.io" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatal("授权请求错误")
		}
		var data string
		switch r.URL.Query().Get("page") {
		case "1", "2":
			data = `{"owned_keys":[{"game":{"title":"Dress","url":"https://artist.itch.io/dress"}}]}`
		case "3":
			data = `{"owned_keys":[]}`
		default:
			t.Fatal("应停在空页")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), Request: r}, nil
	})}
	entries, err := itchLibrary(context.Background(), "test-token", client)
	if err != nil || len(entries) != 1 || !entries["https://artist.itch.io/dress"].Synced {
		t.Fatal(entries, err)
	}
}

func TestCollapseProductLinks(t *testing.T) {
	s := settings{SourceReviews: map[string]sourceReview{
		"old": {Confirmed: "one", Candidates: []sourceCandidate{
			{ID: "one", Platform: "gumroad", Name: "Old"},
			{ID: "two", Platform: "gumroad", Linked: true},
			{ID: "three", Platform: "payhip", Linked: true, Rejected: true},
		}},
		"manual": {Candidates: []sourceCandidate{{ID: "other", Linked: true}}},
	}, BoothBinds: map[string]string{"manual": "1234567"}}
	s.collapseProductLinks()
	s.collapseProductLinks()
	rev := s.SourceReviews["old"]
	if rev.Confirmed != "two" || rev.Candidates[0].Name != "Old" || rev.Candidates[1].Linked || rev.Candidates[2].Linked || s.SourceReviews["manual"].Confirmed != "" || s.SourceReviews["manual"].Candidates[0].Linked {
		t.Fatal(s.SourceReviews)
	}
}
