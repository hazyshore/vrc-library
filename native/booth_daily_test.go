package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBoothDaily(t *testing.T) {
	resetOwnedState()
	defer resetOwnedState()
	lib := extensionFixture(t)
	if err := lib.addOwnedItem("boss", boothOwned{ID: "12345", Title: "Dress", Kinds: []string{"free"}}); err != nil {
		t.Fatal(err)
	}
	const issue = `<span class="cur">2026-12-21</span>
		<section id="free">
			<a class="card free is-folded" href="https://shop.booth.pm/items/12345">
				<img class="hero-img" data-fb="https://bad.example/1" data-src="https://booth.pximg.net/1.jpg">
				<div class="name" data-zh="衣服">Dress &amp; Hat</div>
				<span class="dl-btn" data-url="https://bad.example/download"></span>
			</a>
			<a class="card free" href="https://booth.pm/ja/items/12345"></a>
			<a class="card free" href="https://fakebooth.pm/items/54321"></a>
		</section>
		<section id="partial"><a class="card free" href="https://booth.pm/items/12346"><span class="badge warn">部分免费 · 样品/试用</span></a></section>
		<section id="hot"><a class="card paid" href="https://booth.pm/items/12347"><span class="jpy">500 JPY</span></a></section>`
	old := dailyClient
	defer func() {
		dailyClient = old
		clear(dailyCache.issues)
	}()
	hits := 0
	dailyClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		hits++
		if r.Header.Get("Cookie") != "" || r.URL.Host != "loliice.github.io" {
			t.Fatalf("日报请求异常：%v", r.URL)
		}
		body := issue
		switch r.URL.Path {
		case "/booth-daily/archive.html":
			body = `<a href="index.html">最新</a><a href="2026-12-20.html">往期</a><a href="../other.html">无效</a>`
		case "/booth-daily/2026-12-20.html":
			body = strings.Replace(issue, "2026-12-21", "2026-12-20", 1)
		case "/booth-daily/":
		default:
			t.Fatalf("意外请求：%v", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	w := extensionPost(t, lib, "boss", "/api/booth-owned", `{"action":"free-daily","mode":"free"}`)
	var out struct {
		Browse freePage
		Daily  dailyIssue
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Browse.Cards) != 1 || len(out.Daily.Dates) != 1 || strings.Contains(w.Body.String(), "bad.example") {
		t.Fatalf("日报响应异常：%s", w.Body.String())
	}
	if c := out.Browse.Cards[0]; !c.Owned || c.Name != "Dress & Hat" || c.ZH != "衣服" || c.Thumb != "https://booth.pximg.net/1.jpg" {
		t.Fatalf("日报卡片异常：%+v", c)
	}
	for _, group := range []string{"free", "partial", "hot"} {
		page, _, err := lib.browseDaily(t.Context(), roleMember, nil, "", group, 1)
		if err != nil || len(page.Cards) != 1 || page.Cards[0].Owned || hits != 2 {
			t.Fatalf("日报应共享公开索引，领取状态按账号区分：%+v %v", page, err)
		}
		if group == "hot" && page.Cards[0].Price != "500 JPY" || group == "partial" && page.Cards[0].Note != "样品/试用" {
			t.Fatalf("价格或试用提示不符：%+v", page)
		}
	}
	if _, err := loadDailyIssue(t.Context(), "../other"); err == nil || hits != 2 {
		t.Fatal("应拒绝无效日期")
	}
	if past, err := loadDailyIssue(t.Context(), out.Daily.Dates[0]); err != nil || past.Date != "2026-12-20" || hits != 3 {
		t.Fatalf("往期读取失败：%v", err)
	}
}
