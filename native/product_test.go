package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGumroadProductBodyAndGallery(t *testing.T) {
	const page = `<meta property="og:image" content="https://public-files.gumroad.com/one">
 <script type="application/ld+json">{"@type":"Product","name":"Short","description":"Summary"}</script>
 <div data-page='{"props":{"product":{"seller":{"name":"Creator"},"name":"Demo","price_cents":400,"currency_code":"usd","description_html":"<h2>Features</h2><p>One<br>Two</p><script>hidden</script><a href=\"https://example.org/guide\">Manual</a>","covers":[{"type":"image","url":"https://public-files.gumroad.com/one"},{"type":"video","url":"https://public-files.gumroad.com/video"},{"type":"image","url":"https://public-files.gumroad.com/two"}]}}}'></div>`
	c := parseProduct(page, "https://creator.gumroad.com/l/demo")
	d := c.Details
	if c.Name != "Demo" || c.Shop != "Creator" || d.Price != "USD 4.00" || d.Fetched == 0 || len(d.Images) != 2 || strings.Contains(d.Desc, "hidden") || !strings.Contains(d.Desc, "One\nTwo") || !strings.Contains(d.Desc, "https://example.org/guide") {
		t.Fatal(c, d)
	}
}

func TestSingleSourceRefreshAndBrowserSupplement(t *testing.T) {
	lib, item := sourceFixture(t)
	old := readSourceMeta
	defer func() { readSourceMeta = old }()
	available := false
	readSourceMeta = func(_ context.Context, ref string) (sourceCandidate, string) {
		if !available {
			return sourceCandidate{}, "商店返回 HTTP 403。"
		}
		return sourceCandidate{Name: "Refreshed", Shop: "Seller", Details: &productDetails{Desc: "Full text", Price: "USD 4", Fetched: 123}}, ""
	}
	const first = "https://artist.gumroad.com/l/item"
	const second = "https://artist.gumroad.com/l/second"
	call := func(url, action string, code int) sourceCandidate {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"id": item.ID, "url": url, "action": action, "card": catalogCard{Name: "Browser", Desc: "Browser text", Images: []string{"https://img.itch.zone/one", "https://127.0.0.1/local", "javascript:bad"}}})
		w := httptest.NewRecorder()
		lib.routes().ServeHTTP(w, httptest.NewRequest("POST", "/api/source-direct", strings.NewReader(string(body))))
		if w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
		var out struct{ Source sourceCandidate }
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.Source
	}
	if call(first, "link", 200).Details != nil {
		t.Fatal("抓取失败应只记录来源")
	}
	call(second, "link", 200)
	available = true
	call(first, "refresh", 400)
	c := call(second, "refresh", 200)
	if c.Linked || c.Details.Desc != "Full text" || item.Source.URL != second || item.Source.Name != "Refreshed" {
		t.Fatal(c, item.Source)
	}
	available = false
	call(second, "refresh", 502)
	call(first, "supplement", 400)
	call("https://payhip.com/b/other", "supplement", 400)
	call(second, "supplement", 200)
	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, httptest.NewRequest("GET", "/api/item?passive=1&id="+item.ID, nil))
	var out struct {
		Item   Item
		Linked []sourceCandidate
	}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Linked) != 0 || out.Item.Source.URL != second || !out.Item.Source.Details.ViaBrowser || len(out.Item.Source.Details.Images) != 1 || out.Item.Source.Details.Desc != "Browser text" {
		t.Fatal(w.Body.String())
	}
	if lib.view(item).Source.Details != nil {
		t.Fatal("列表不应携带全部介绍和图片")
	}
	call(second, "unlink", 200)
	if item.Source != nil || lib.settings.SourceReviews[bindKey(item)].Confirmed != "" {
		t.Fatal("解除不应恢复之前的商品")
	}
}

func TestRichProductVariablePriceAndSafeBody(t *testing.T) {
	const page = `<div data-page='{"props":{"product":{"name":"Test coat","seller":{"name":"Shop"},"pwyw":{"suggested_price_cents":null},"currency_code":"eur","price_cents":3500,"description_html":"<h1>Features</h1><p style=\"font-size:24px;position:fixed;text-align:center\"><strong>Bold</strong><br><em><u>Details</u></em></p><ul><li><a href=\"http://example.org/guide\" onclick=\"bad()\">Manual</a></li></ul><img src=\"https://public-files.gumroad.com/demo\"><img src=\"https://127.0.0.1/bad\"><script>bad()</script><a href=\"javascript:bad()\">Unsafe</a><iframe src=\"https://example.org/bad\"></iframe><div data-url=\"https://www.youtube.com/watch?v=abcdefghijk\"><iframe src=\"https://www.youtube-nocookie.com/embed/abcdefghijk\"></iframe></div>"}}}'></div>`
	c := parseProduct(page, "https://studio.gumroad.com/l/coat")
	body := c.Details.Body
	if c.Details.Price != "EUR 35.00+" || body == nil || len(body.Images) != 1 {
		t.Fatalf("价格或图文解析失败：%+v", c.Details)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{`"size":24`, `"align":"center"`, `"kind":"h1"`, `"kind":"strong"`, `"kind":"em"`, `"kind":"u"`, `"kind":"li"`, "http://example.org/guide", `"kind":"youtube"`} {
		if !strings.Contains(text, want) {
			t.Errorf("缺少 %s：%s", want, text)
		}
	}
	for _, bad := range []string{"127.0.0.1", "javascript:", "bad()", "onclick", "example.org/bad", "position", "iframe"} {
		if strings.Contains(text, bad) {
			t.Errorf("不应保留 %s", bad)
		}
	}
	if strings.Count(text, "abcdefghijk") != 1 {
		t.Fatal("嵌入视频应仅保留一份")
	}
}

func TestProductMediaKeepsAnimationAndCache(t *testing.T) {
	lib, item := sourceFixture(t)
	c, err := browserProduct("https://artist.gumroad.com/l/dress", catalogCard{
		Name: "Dress", BodyHTML: `<p>Demo</p><img src="https://public-files.gumroad.com/anim">`,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.updateSources(func(_ map[string]sourceReview, s *settings) error { return confirmProduct(s, bindKey(item), c) }); err != nil {
		t.Fatal(err)
	}
	palette := color.Palette{color.Black, color.White}
	one := image.NewPaletted(image.Rect(0, 0, 2, 2), palette)
	two := image.NewPaletted(one.Rect, palette)
	two.SetColorIndex(0, 0, 1)
	var raw bytes.Buffer
	if err := gif.EncodeAll(&raw, &gif.GIF{Image: []*image.Paletted{one, two}, Delay: []int{5, 5}}); err != nil {
		t.Fatal(err)
	}
	old := sourceImageHTTP
	defer func() { sourceImageHTTP = old }()
	calls := 0
	sourceImageHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, ContentLength: int64(raw.Len()), Body: io.NopCloser(bytes.NewReader(raw.Bytes())), Request: r}, nil
	})}
	for _, index := range []string{"0", "0", "-1", "1", "abc"} {
		w := httptest.NewRecorder()
		lib.handleSourceImage(w, httptest.NewRequest("GET", "/api/source-image?id="+item.ID+"&candidate="+c.ID+"&inline="+index, nil))
		if index != "0" {
			if w.Code != 404 {
				t.Fatal(index, w.Code)
			}
			continue
		}
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/gif" || !bytes.Equal(w.Body.Bytes(), raw.Bytes()) {
			t.Fatal("动图或缓存被更改", w.Code)
		}
	}
	if calls != 1 {
		t.Fatalf("相同图片应从缓存读取，实际请求 %d 次", calls)
	}
}
