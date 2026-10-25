package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseBoothFollowFallback(t *testing.T) {
	// 不是商品卡片写法时：按商品链接切块，同一商品的图片链接和标题链接算一个
	page := `<div><a href="https://booth.pm/ja/items/111"><img src="https://booth.pximg.net/a.jpg" alt="Cute &amp; Dress"></a><a href="https://booth.pm/ja/items/111">Cute Dress</a></div>
<div><a href="https://shop.booth.pm/items/222"><img data-original="https://booth.pximg.net/b.jpg"></a><a href="https://shop.booth.pm/items/222"> Hair Set </a></div>
<a href="/dashboard?page=3">3</a>`
	cards, more := parseBoothFollow(page, 1)
	if len(cards) != 2 || cards[0].Name != "Cute & Dress" || cards[0].Thumb != "https://booth.pximg.net/a.jpg" || cards[1].Name != "Hair Set" || cards[1].URL != "https://booth.pm/ja/items/222" || !more {
		t.Fatalf("%+v %v", cards, more)
	}
	if _, more := parseBoothFollow(page, 3); more {
		t.Fatal("最后一页不该再有下一页")
	}
}

func TestCatalogFollowUsesOwnLogin(t *testing.T) {
	lib := extensionFixture(t)
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	cookie := strings.Repeat("followcookie", 3)
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), boothSessionName+"="+cookie) {
			http.Redirect(w, r, "/users/sign_in", http.StatusFound)
			return
		}
		if r.URL.Path != "/dashboard" {
			http.NotFound(w, r)
			return
		}
		pages++
		fmt.Fprint(w, `<li class="item-card" data-product-id="7654321" data-product-price="500"><a class="item-card__title-anchor">New Hair</a><span class="item-card__shop-name">Shop</span><img data-original="https://booth.pximg.net/n.jpg"></li><a rel="next" href="/dashboard?page=2">next</a>`)
	}))
	defer srv.Close()
	old := ownedAccountsBase
	ownedAccountsBase = srv.URL
	defer func() { ownedAccountsBase = old }()
	followCache.Lock()
	clear(followCache.rows)
	followCache.Unlock()

	get := func(user string) catalogResult {
		w := extensionCall(t, lib, user, "/api/store-catalog?platform=booth&feed=follow&page=1")
		var out catalogResult
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(user, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), cookie) {
			t.Fatal("Cookie 不能回传页面")
		}
		return out
	}
	if out := get("boss"); out.Status != "need_login" || len(out.Cards) != 0 {
		t.Fatalf("没填 BOOTH 登录时提示去登录：%+v", out)
	}
	if err := lib.setBoothAccount("boss", func(a *boothAccount) { a.Cookie = cookie }); err != nil {
		t.Fatal(err)
	}
	out := get("boss")
	if out.Status != "ok" || len(out.Cards) != 1 || out.Cards[0].Name != "New Hair" || out.Cards[0].Price != "¥ 500" || !out.More {
		t.Fatalf("%+v", out)
	}
	get("boss")
	if pages != 1 {
		t.Fatal("同一账号短时间内复用缓存", pages)
	}
	if out := get(roleMember); out.Status != "need_login" {
		t.Fatalf("别的账号不能用这个账号的 BOOTH 登录：%+v", out)
	}
	if err := lib.setBoothAccount("boss", func(a *boothAccount) { a.Cookie = strings.Repeat("expired", 4) }); err != nil {
		t.Fatal(err)
	}
	followCache.Lock()
	clear(followCache.rows)
	followCache.Unlock()
	if out := get("boss"); out.Status != "need_login" || !strings.Contains(out.Notice, "失效") {
		t.Fatalf("登录失效时提示重新登录：%+v", out)
	}
	if w := extensionCall(t, lib, roleGuest, "/api/store-catalog?platform=booth&feed=follow"); w.Code != 403 {
		t.Fatal("访客不能看", w.Code)
	}
}
