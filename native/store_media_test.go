package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPublicStoreAcceleration(t *testing.T) {
	for _, client := range []*http.Client{storeHTTP, sourceImageHTTP} {
		if _, ok := client.Transport.(publicStoreTransport); !ok {
			t.Fatal("public store transport missing")
		}
	}
	p := &proxyFallback{managed: &proxyFallback{}}
	tr := publicStoreTransport{p}
	for _, raw := range []string{
		"https://gumroad.com/discover", "https://heartmarksman.gumroad.com/l/Fern_by_Heartmarksman",
		"https://public-files.gumroad.com/1", "https://public.gumroadusercontent.com/a",
		"https://payhip.com/b/Duonc", "https://images.payhip.com/cover",
		"https://itch.io/game-assets", "https://artist.itch.io/asset", "https://img.itch.zone/a.png",
		"https://jinxxy.com/artist/item", "https://assets.jinxxy-cdn.com/1",
		"https://booth.pm/ja/items/123456", "https://booth.pximg.net/image",
	} {
		r := httptest.NewRequest("GET", raw, nil)
		p.managedOn.Store(false)
		if tr.route(r) != p {
			t.Fatal("external", raw)
		}
		p.managedOn.Store(true)
		if tr.route(r) != p.managed {
			t.Fatal("managed", raw)
		}
	}
	for _, raw := range []string{"https://payhip.com.example.com/b/a", "https://notgumroad.com/l/item", "http://payhip.com/b/abc", "https://itch.io:8000/", "https://127.0.0.1/", "https://images.gstatic.com/pic", "https://example.com/"} {
		if tr.route(httptest.NewRequest("GET", raw, nil)) != p {
			t.Fatal("unexpected managed route", raw)
		}
	}
	if p.forRequest(httptest.NewRequest("GET", "https://api.itch.io/profile", nil)) != p {
		t.Fatal("unrelated client affected")
	}
	if tr.route(httptest.NewRequest("POST", "https://gumroad.com/", nil)) != p {
		t.Fatal("POST affected")
	}
}

func TestCatalogMediaScope(t *testing.T) {
	lib := &library{dataDir: t.TempDir()}
	owner := &account{Name: "user", Role: roleAdmin}
	const cover = "https://images.payhip.com/test"
	const inline = "https://img.itch.zone/test"
	refs := lib.catalogMedia.issue(owner, []catalogCard{{Thumb: cover, Images: []string{cover, "https://unrelated.test/private", "https://localhost/sensitive"}, Body: &productBody{Images: []string{inline}}}})
	if len(refs) != 2 || refs[cover] == "" || refs[inline] == "" {
		t.Fatal(refs)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	old := sourceImageHTTP
	defer func() { sourceImageHTTP = old }()
	count := 0
	sourceImageHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != cover || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected target", r.URL)
		}
		count++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(buf.Bytes())), ContentLength: int64(buf.Len()), Request: r}, nil
	})}
	get := func(a *account, key string, want int) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/store-media?id="+key, nil)
		w := httptest.NewRecorder()
		lib.handleStoreMedia(w, req.WithContext(context.WithValue(req.Context(), ctxKey{}, a)))
		if w.Code != want || want == 200 && !bytes.Equal(w.Body.Bytes(), buf.Bytes()) {
			t.Fatal(w.Code, w.Body.Len())
		}
	}
	get(owner, refs[cover], 200)
	get(&account{Name: "other", Role: roleAdmin}, refs[cover], 404)
	get(&account{Name: "user", Role: roleGuest}, refs[cover], 404)
	get(&account{Name: "user", Role: roleAdmin, Streamer: true}, refs[cover], 404)
	get(owner, "invalid", 404)
	entry := lib.catalogMedia.entries[refs[cover]]
	entry.until = time.Now().Add(-time.Minute)
	lib.catalogMedia.entries[refs[cover]] = entry
	get(owner, refs[cover], 404)
	if count != 1 {
		t.Fatal(count)
	}
}

func TestStoreProbeHTML(t *testing.T) {
	for _, status := range []int{200, 302, 403} {
		tr := sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Referer") != "" {
				t.Fatal("unexpected referer")
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/html"}, "Location": {"/test"}}, Body: io.NopCloser(strings.NewReader("<html></html>"))}, nil
		})
		result := probeBoothResource(context.Background(), tr, "https://payhip.com/", "text/html")
		if result["ok"] != (status == 200) || result["status"] != status || (result["redirect"] == true) != (status == 302) {
			t.Fatal(result)
		}
	}
}
