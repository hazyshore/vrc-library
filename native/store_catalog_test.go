package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCatalogValidationAndPermissions(t *testing.T) {
	lib := extensionFixture(t)
	if w := extensionCall(t, lib, roleGuest, "/api/store-catalog?platform=booth&q=Hair"); w.Code != 403 {
		t.Fatal("访客不能用商店页", w.Code)
	}
	// RipperStore、闲鱼在 0.94.0 删除：只认 BOOTH
	for _, q := range []string{"platform=else", "platform=ripper&q=Hair", "platform=xianyu&q=Hair", "platform=booth&page=0", "platform=booth&url=https://127.0.0.1/items/12345", "platform=booth&url=https://forum.ripper.store/topic/123/x"} {
		if w := extensionCall(t, lib, "boss", "/api/store-catalog?"+q); w.Code != 400 {
			t.Fatal(q, w.Code)
		}
	}
	for _, raw := range []string{"http://booth.pximg.net/x", "https://booth.pximg.net.evil/x", "https://img.alicdn.com/x", "https://127.0.0.1/x", "data:text/html,xx"} {
		if catalogImage(raw) != "" {
			t.Fatal(raw)
		}
	}
	if catalogURL("https://booth.pm/en/items/1234567?token=private") != "https://booth.pm/ja/items/1234567" || catalogURL("https://www.goofish.com/item?id=123") != "" {
		t.Fatal("只认 BOOTH 商品链接，并去掉查询参数")
	}
}

func TestCatalogBoothPublicCacheAndLocalLookup(t *testing.T) {
	lib := extensionFixture(t)
	lib.mu.Lock()
	lib.index.Items[0].Booth = "1234567"
	lib.mu.Unlock()
	old := boothClient
	defer func() { boothClient = old }()
	calls := 0
	boothClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "adult=t" {
			t.Error("不能转发素材库登录凭据")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`<li class="item-card" data-product-id="1234567" data-product-price="100"><a class="item-card__title-anchor">Cute Dress</a><span class="item-card__shop-name">Shop</span><img data-original="https://booth.pximg.net/test.jpg"></li><a rel="next">next</a>`))}, nil
	})}
	catalogPublicCache.Lock()
	clear(catalogPublicCache.rows)
	catalogPublicCache.Unlock()
	// boss 的「BOOTH 已购」里有这件：只有 boss 看到已购标记（缓存是公共的，标记每次按账号加）
	boothOwnedState.Lock()
	st := ownedState("boss")
	st.loaded, st.saved = true, boothOwnedSaved{Synced: 1, Items: []boothOwned{{ID: "1234567", Kinds: []string{"purchase"}}}}
	boothOwnedState.Unlock()
	defer func() { boothOwnedState.Lock(); delete(boothOwnedState.users, "boss"); boothOwnedState.Unlock() }()
	for _, user := range []string{"boss", roleMember} {
		w := extensionCall(t, lib, user, "/api/store-catalog?platform=booth&q=NativeFixture")
		var out catalogResult
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Cards) != 1 || !out.More || out.Cards[0].Library == nil || out.Cards[0].Library.Status != "confirmed_match" {
			t.Fatal(w.Code, w.Body.String())
		}
		if mine := user == "boss"; (len(out.Cards[0].Owned) == 1) != mine || out.Owned == nil || (out.Owned.Count == 1) != mine {
			t.Fatalf("%s 的已购标记不对：%+v %+v", user, out.Cards[0].Owned, out.Owned)
		}
	}
	if w := extensionCall(t, lib, "boss", "/api/store-catalog?owned=status"); !strings.Contains(w.Body.String(), `"count":1`) {
		t.Fatal("读已购状态", w.Body.String())
	}
	if calls != 1 {
		t.Fatal("公共商品搜索应复用缓存", calls)
	}
	lib.mu.Lock()
	lib.index.Items[0].Booth = ""
	lib.mu.Unlock()
	w := extensionCall(t, lib, "boss", "/api/store-catalog?platform=booth&q=NativeFixture")
	if strings.Contains(w.Body.String(), `"status":"confirmed_match"`) {
		t.Fatal("库内对应不能跟随商品页缓存", w.Body.String())
	}
	catalogPublicCache.Lock()
	clear(catalogPublicCache.rows)
	catalogPublicCache.Unlock()
}
