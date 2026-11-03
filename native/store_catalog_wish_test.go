package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseWishYen(t *testing.T) {
	for in, want := range map[string]int{"¥ 3,000~": 3000, "¥ 0": 0, "500 JPY": 500, "": -1, "无料": -1} {
		if got := parseWishYen(in); got != want {
			t.Errorf("%q → %d，应是 %d", in, got, want)
		}
	}
}

// 降价：比上次便宜就记下原价；连着降从最早的价格算；涨回去就不算；读不出价格不算
func TestMergeWish(t *testing.T) {
	now := time.Now()
	old := []wishItem{{ID: "1", Yen: 1000}, {ID: "2", Yen: 500}, {ID: "3", Yen: 800, From: 1200, DropAt: now.Add(-time.Hour).Unix()}, {ID: "4", Yen: 300}}
	got := mergeWish(old, []wishItem{{ID: "1", Yen: 700}, {ID: "2", Yen: 600}, {ID: "3", Yen: 600}, {ID: "4", Yen: -1}, {ID: "5", Yen: 100}}, now)
	if !got[0].dropped(now) || got[0].From != 1000 {
		t.Fatalf("降价没记下：%+v", got[0])
	}
	if got[1].dropped(now) || got[2].From != 1200 || !got[2].dropped(now) || got[3].dropped(now) || got[4].dropped(now) {
		t.Fatalf("%+v", got)
	}
	again := mergeWish(got, []wishItem{{ID: "1", Yen: 700}, {ID: "3", Yen: 1300}}, now)
	if !again[0].dropped(now) || again[0].From != 1000 || again[1].dropped(now) {
		t.Fatalf("价格没变时降价标记保留，涨回去就去掉：%+v", again)
	}
	if (wishItem{Yen: 1, From: 2, DropAt: now.Add(-15 * 24 * time.Hour).Unix()}).dropped(now) {
		t.Fatal("降价标记两周后不再显示")
	}
}

// 愿望单：用自己的 BOOTH 登录一页页读完；第二次读到降价时排到最前、标出原价，商店左边的数字跟着变
func TestCatalogWishFeed(t *testing.T) {
	lib := extensionFixture(t)
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	cookie := strings.Repeat("wishcookie", 3)
	price := "¥ 1,500~"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), boothSessionName+"="+cookie) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/wish_list_name_items.json" {
			http.NotFound(w, r)
			return
		}
		next := "2"
		items := fmt.Sprintf(`{"id": 1234111, "name": "Soft Hair", "price": %q, "shop": {"name": "Shop A"}, "thumbnail_image_urls": ["https://booth.pximg.net/a.jpg", "https://evil.example/x.jpg"]}`, price)
		if r.URL.Query().Get("page") == "2" {
			next = "null"
			items = `{"id": 1234222, "name": "Ribbon", "price": "¥ 300", "shop": {"name": "Shop B"}, "thumbnail_image_urls": []}`
		}
		fmt.Fprintf(w, `{"items": [%s], "pagination": {"current_page": 1, "next_page": %s, "total_pages": 2, "total_count": 2}}`, items, next)
	}))
	defer srv.Close()
	old := ownedAccountsBase
	ownedAccountsBase = srv.URL
	defer func() { ownedAccountsBase = old }()
	defer func() { wishState.Lock(); clear(wishState.users); wishState.Unlock() }()

	get := func(query string) catalogResult {
		w := extensionCall(t, lib, "boss", "/api/store-catalog?platform=booth&feed=wish"+query)
		var out catalogResult
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), cookie) {
			t.Fatal("Cookie 不能回传页面")
		}
		return out
	}
	if out := get(""); out.Status != "need_login" {
		t.Fatalf("没填 BOOTH 登录时提示去登录：%+v", out)
	}
	if err := lib.setBoothAccount("boss", func(a *boothAccount) { a.Cookie = cookie }); err != nil {
		t.Fatal(err)
	}
	out := get("")
	if len(out.Cards) != 2 || out.Cards[0].Name != "Soft Hair" || out.Cards[0].Thumb != "https://booth.pximg.net/a.jpg" || out.Cards[1].Price != "¥ 300" || out.Cards[0].Drop != nil || out.Wish == nil || out.Wish.Synced == 0 {
		t.Fatalf("第一次打开就读完整个愿望单：%+v", out)
	}
	price = "¥ 1,200~"
	out = get("&refresh=1")
	if out.Cards[0].Name != "Soft Hair" || out.Cards[0].Drop == nil || out.Cards[0].Drop.From != 1500 || out.Cards[0].Drop.To != 1200 || out.Wish.Drops != 1 {
		t.Fatalf("重新读取后标出降价：%+v %+v", out.Cards[0], out.Wish)
	}
	var st catalogOwned
	if w := extensionCall(t, lib, "boss", "/api/store-catalog?owned=status"); json.Unmarshal(w.Body.Bytes(), &st) != nil || st.WishDrops != 1 {
		t.Fatal("商店左边显示降价件数", w.Body.String())
	}
	if out := func() catalogResult {
		w := extensionCall(t, lib, roleMember, "/api/store-catalog?platform=booth&feed=wish")
		var o catalogResult
		json.Unmarshal(w.Body.Bytes(), &o)
		return o
	}(); out.Status != "need_login" {
		t.Fatalf("别的账号看不到这个账号的愿望单：%+v", out)
	}
	cookie = "changed-login"
	if out := get("&refresh=1"); out.Status != "need_login" || !strings.Contains(out.Notice, "失效") {
		t.Fatalf("登录失效时提示重新登录：%+v", out)
	}
}

// 适配标记：商品名里写到库里「单模型适配」的模型（含日文别名）就标出来
func TestCatalogFits(t *testing.T) {
	lib := extensionFixture(t)
	lib.mu.Lock()
	lib.singleNames = []string{"Manuka", "Kikyo", "Rusk"}
	lib.mu.Unlock()
	old := boothClient
	defer func() { boothClient = old }()
	boothClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(
			`<li class="item-card" data-product-id="7654321" data-product-price="100"><a class="item-card__title-anchor">【マヌカ・Kikyo対応】Knit Set</a><span class="item-card__shop-name">Shop</span><img data-original="https://booth.pximg.net/t.jpg"></li>` +
				`<li class="item-card" data-product-id="7654322" data-product-price="100"><a class="item-card__title-anchor">Plain Hat</a><span class="item-card__shop-name">Shop</span><img data-original="https://booth.pximg.net/t.jpg"></li>`))}, nil
	})}
	catalogPublicCache.Lock()
	clear(catalogPublicCache.rows)
	catalogPublicCache.Unlock()
	defer func() { catalogPublicCache.Lock(); clear(catalogPublicCache.rows); catalogPublicCache.Unlock() }()
	w := extensionCall(t, lib, "boss", "/api/store-catalog?platform=booth&q=FitsFixture")
	var out catalogResult
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Cards) != 2 {
		t.Fatal(w.Body.String())
	}
	if strings.Join(out.Cards[0].Fits, "|") != "Kikyo|Manuka" || len(out.Cards[1].Fits) != 0 {
		t.Fatalf("适配标记不对：%v / %v", out.Cards[0].Fits, out.Cards[1].Fits)
	}
}
