package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const novaProduct = "https://novapies.com/b/63Hfh"
const novaMarketplace = novaProduct + "?layout=mp&marketplace=search"

func TestPayhipOfflineImport(t *testing.T) {
	lib, item := sourceFixture(t)
	old := readSourceMeta
	defer func() { readSourceMeta = old }()
	readSourceMeta = func(context.Context, string) (sourceCandidate, string) {
		t.Fatal("离线导入不应请求商店")
		return sourceCandidate{}, ""
	}
	src, _ := normalizeSource(sourceCandidate{URL: novaProduct, Evidence: "手动关联商品"})
	lib.settings.SourceReviews = map[string]sourceReview{bindKey(item): {Confirmed: src.ID, Candidates: []sourceCandidate{src}}}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	importPage := func(url, name string, cover []byte, want int) {
		t.Helper()
		card := catalogCard{URL: url, Name: name, Shop: "Nova", Desc: "Description", Price: "$6", BodyHTML: "<form>private</form>", Thumb: "https://images.payhip.com/cover?private=1"}
		w := sourceRequest(t, lib.handleSourceDirect, map[string]any{"id": item.ID, "url": novaProduct, "action": "import-payhip", "card": card, "cover": cover})
		if w.Code != want || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code, w.Body)
		}
	}
	importPage("https://payhip.com/b/63Hfh", "Wrong shop", nil, 400)
	importPage(novaProduct, "Just a moment...", nil, 400)
	importPage(novaProduct, "Invalid image", []byte("not an image"), 400)
	importPage(novaMarketplace, "Winter", img.Bytes(), 200)
	c := lib.confirmedSource(item)
	if c.Name != "Winter" || !c.Details.Imported || c.Details.ViaBrowser || c.Details.Desc != "Description" || c.Thumb != "https://images.payhip.com/cover" || c.Preview == "" {
		t.Fatal(c, c.Details)
	}
	lib.cleanProductCache(true)
	for _, shot := range []string{"", "&image=0"} {
		w := httptest.NewRecorder()
		lib.handleSourceImage(w, httptest.NewRequest("GET", "/api/source-image?id="+item.ID+"&candidate="+c.ID+shot, nil))
		if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), img.Bytes()) {
			t.Fatal("列表和详情应能离线读取导入封面", shot, w.Code)
		}
	}
}

func TestPayhipCustomProduct(t *testing.T) {
	for _, raw := range []string{novaProduct, novaMarketplace, novaProduct + "/?token=private#section"} {
		if ref := storeProductURL("payhip", raw); ref != novaProduct || !publicAssistURL.MatchString(ref) || storeHost(ref) != "" {
			t.Fatal("独立店铺应保留域名，仍须校验公网 IP", ref)
		}
	}
	for _, raw := range []string{"https://example.org/b/63Hfh", "https://novapies.com.evil.test/b/63Hfh", "https://novapies.com/b-account", novaProduct + "/order", "https://novapies.com/b/.."} {
		if storeProductURL("payhip", raw) != "" || publicAssistURL.MatchString(raw) {
			t.Fatal("不应识别为公开 Payhip 商品", raw)
		}
	}
	const other = "https://other.example/b/63Hfh?layout=mp"
	if ref := storeProductURL("payhip", other+"&marketplace=search&token=private"); ref != other || publicAssistURL.MatchString(ref) || storeHost(ref) != "" {
		t.Fatal("带商城标识的其他域名不能交给后台扩展或商店代理", ref)
	}
	c := parseProduct(`<h1 class="product-title">Winter</h1><a class="logo-link">Nova</a>
		<span class="product-price">$6</span><div class="product-gallery"><img data-src="https://images.payhip.com/cover"></div>
		<div class="product-description-wrapper"><div class="product-description"><b>Details</b></div></div>`, novaProduct)
	if c.Name != "Winter" || c.Shop != "Nova" || c.Thumb != "https://images.payhip.com/cover" || c.Details.Price != "$6" || c.Details.Body == nil || c.Details.Desc != "Details" {
		t.Fatal(c, c.Details)
	}
	var out catalogResult
	parseStoreListing(&out, "payhip", `<a href="`+novaMarketplace+`"><img data-src="https://images.payhip.com/cover"><span class="product-name">Winter</span><span class="store-name">Nova</span><span class="price">$6</span></a>`, payhipCatalogURL)
	if len(out.Cards) != 1 || out.Cards[0].URL != novaProduct || out.Cards[0].Shop != "Nova" || out.Cards[0].Price != "$6" {
		t.Fatal(out)
	}
}

func TestPayhipLegacyRefresh(t *testing.T) {
	lib, item := sourceFixture(t)
	key := bindKey(item)
	prev := sourceCandidate{ID: "old", URL: novaMarketplace, Platform: "novapies.com", Evidence: "手动关联商品", Details: &productDetails{Price: "$6"}}
	duplicate := sourceCandidate{ID: "duplicate", URL: novaProduct, Platform: "novapies.com", Rejected: true}
	lib.settings.SourceReviews = map[string]sourceReview{key: {Confirmed: prev.ID, Candidates: []sourceCandidate{duplicate, prev}}}
	lib.settings.collapseProductLinks()
	lib.settings.collapseProductLinks()
	c := lib.confirmedSource(item)
	if c == nil || c.URL != novaProduct || c.Platform != "payhip" || c.Details != prev.Details || len(lib.settings.SourceReviews[key].Candidates) != 1 {
		t.Fatal(c)
	}
	old := sourceHTTP
	defer func() { sourceHTTP = old }()
	sourceHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != novaProduct {
			t.Error(r.URL)
		}
		return &http.Response{StatusCode: 202, Body: io.NopCloser(strings.NewReader("<title>Checking</title>")), Request: r}, nil
	})}
	req := map[string]any{"id": item.ID, "action": "refresh", "url": novaMarketplace}
	w := sourceRequest(t, lib.handleSourceDirect, req)
	if w.Code != 502 || !strings.Contains(w.Body.String(), "HTTP 202") || !strings.Contains(w.Body.String(), "验证") || lib.confirmedSource(item).Details != prev.Details {
		t.Fatal(w.Code, w.Body)
	}
	req["action"] = "supplement"
	req["card"] = catalogCard{Name: "Winter", Shop: "Nova", Desc: "Details"}
	w = sourceRequest(t, lib.handleSourceDirect, req)
	if w.Code != 200 || item.Source == nil || item.Source.Name != "Winter" || item.Source.Details.Price != "$6" || item.Source.Details.Desc != "Details" {
		t.Fatal(w.Code, w.Body)
	}
}

func TestPayhipWorkerProductIdentity(t *testing.T) {
	lib := extensionFixture(t)
	a := lib.accounts.userByName("boss")
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Host, Code, Action string }
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Action != "detail" || body.Host != "novapies.com" || body.Code != "63Hfh" {
			t.Error(body)
		}
		writeJSON(w, 200, payhipPage{Cards: []catalogCard{
			{URL: "https://payhip.com/b/63Hfh", Name: "Wrong host", Price: "$4"},
			{URL: novaProduct, Name: "Winter", Price: "$6", Images: []string{"https://images.payhip.com/cover"}},
		}})
	}))
	defer worker.Close()
	if err := lib.writeStoreConfig("store-browser.json", storeBrowserSettings{URL: worker.URL, Token: strings.Repeat("X", 40), Mode: "worker"}); err != nil {
		t.Fatal(err)
	}
	fresh, notice := lib.productFallback(context.Background(), a, novaProduct)
	if notice != "" || fresh.Name != "Winter" || fresh.Thumb != "https://images.payhip.com/cover" || fresh.Details == nil || fresh.Details.ViaBrowser {
		t.Fatal(fresh, notice)
	}
}

func TestPayhipCatalogAssist(t *testing.T) {
	lib, _ := sourceFixture(t)
	a := &account{Name: "tester", Role: roleAdmin}
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), ctxKey{}, a), 5*time.Second)
	defer cancel()
	old := storeHTTP
	defer func() { storeHTTP = old }()
	storeHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 202, Body: http.NoBody, Request: r}, nil
	})}
	lib.assists.online = map[string]time.Time{a.Name: time.Now().Add(time.Minute)}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		r := httptest.NewRequest("GET", "/api/store-catalog?platform=payhip&q=nova", nil).WithContext(ctx)
		r.Header.Set("X-VRC-Request", "1")
		w := httptest.NewRecorder()
		lib.handleStoreCatalog(w, r)
		done <- w
	}()
	token, ref := lib.assists.claim(ctx, a)
	if ref != payhipCatalogURL || token == "" {
		t.Fatal("只允许读取固定公开目录", ref)
	}
	rows := []catalogCard{
		{URL: novaMarketplace, Name: "Winter", Shop: "Nova", Thumb: "https://images.payhip.com/cover", Synced: true, BodyHTML: "private"},
		{URL: novaProduct, Name: "Nova duplicate"}, {URL: "https://payhip.com/b/Book", Name: "Book"},
		{URL: "https://example.org/b/id", Name: "Nova unrelated"}, {URL: "https://payhip.com/b-account", Name: "Nova account"},
	}
	body, _ := json.Marshal(map[string]any{"action": "finish", "user": a.Name, "token": token, "url": ref, "cards": rows})
	w := httptest.NewRecorder()
	lib.handleProductAssist(w, httptest.NewRequest("POST", "/api/product-assist", strings.NewReader(string(body))).WithContext(ctx))
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	w = <-done
	var out catalogResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Status != "ok" || len(out.Cards) != 1 || out.Cards[0].URL != novaProduct || out.Cards[0].Synced || strings.Contains(w.Body.String(), "private") {
		t.Fatal(w.Code, w.Body)
	}
}
