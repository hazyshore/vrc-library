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

func TestBoothOwnedMediaRoutes(t *testing.T) {
	resetOwnedState()
	defer resetOwnedState()
	previous, oldHTTP := boothNet, sourceImageHTTP
	defer func() { boothNet, sourceImageHTTP = previous, oldHTTP }()
	lib := newTestLibrary(t, t.TempDir())
	user := &account{Name: "buyer", Role: roleMember}
	const thumb = "https://booth.pximg.net/c/300x300/i/123456/cover.png"
	const full = "https://booth.pximg.net/i/123456/cover.png"
	it := boothOwned{ID: "123456", Title: "Sample", Thumb: thumb, Kinds: []string{"free"}}
	if err := lib.addOwnedItem(user.Name, it); err != nil {
		t.Fatal(err)
	}
	boothOwnedState.Lock()
	st := ownedState(user.Name)
	st.free, st.freeAt = &boothFreeItem{boothOwned: it, Images: []freeImage{{Full: full, Thumb: thumb}}}, time.Now()
	boothOwnedState.Unlock()
	link, err := freeListURL("", "media-test", "", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	freeListCache.Lock()
	freeListCache.pages[link] = freeListCached{at: time.Now(), page: freePage{Cards: []freeCard{{ID: it.ID, Thumb: thumb}}}}
	freeListCache.Unlock()
	defer func() {
		freeListCache.Lock()
		delete(freeListCache.pages, link)
		freeListCache.Unlock()
	}()
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var got []string
	via := newDirectTransport()
	via.RegisterProtocol("https", sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Referer() != "https://booth.pm/" {
			t.Fatal("商品图不应携带用户登录信息")
		}
		got = append(got, r.URL.String())
		return &http.Response{StatusCode: 200, Request: r, Body: io.NopCloser(bytes.NewReader(img.Bytes())), ContentLength: int64(img.Len())}, nil
	}))
	boothNet = &proxyFallback{managed: &proxyFallback{via: via}}
	sourceImageHTTP = &http.Client{Transport: publicStoreTransport{boothNet}}
	call := func(a *account, body, token string, want int) []byte {
		t.Helper()
		method, uri := "GET", "/api/booth-owned"
		if body != "" {
			method = "POST"
		}
		if token != "" {
			uri += "?image=" + token
		}
		r := httptest.NewRequest(method, uri, strings.NewReader(body))
		r.Header.Set("Cookie", "session=test")
		w := httptest.NewRecorder()
		lib.handleBoothOwned(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, a)))
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	type response struct {
		Media map[string]string
		Free  struct{ Media map[string]string }
	}
	read := func(body string) response {
		t.Helper()
		var d response
		if err := json.Unmarshal(call(user, body, "", 200), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	const browse = `{"action":"free-browse","q":"media-test","page":1}`
	if len(read(browse).Media) != 0 {
		t.Fatal("未配置代理时应保留原图链接")
	}
	boothNet.managedOn.Store(true)
	id := read(browse).Media[thumb]
	d := read(`{"action":"free","url":"123456"}`)
	if id == "" || d.Media[thumb] != id || d.Free.Media[thumb] != id || d.Free.Media[full] == "" || read("").Media[thumb] != id {
		t.Fatal("列表、已购与图集应复用同一账号的图片票据", d)
	}
	call(&account{Name: "other", Role: roleMember}, "", id, 404)
	call(&account{Name: user.Name, Role: roleGuest}, "", id, 403)
	call(user, "", "https://booth.pximg.net/unissued", 404)
	if !bytes.Equal(call(user, "", id, 200), img.Bytes()) {
		t.Fatal("缩略图读取失败")
	}
	boothNet.managedOn.Store(false)
	boothNet.via = via
	call(user, "", d.Free.Media[full], 200)
	if strings.Join(got, ",") != thumb+","+full {
		t.Fatal(got)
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
