package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type boothLensTestTransport func(*http.Request) (*http.Response, error)

func (f boothLensTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBoothLensSearch(t *testing.T) {
	const key = "bl_live_test_fixture"
	lib := &library{dataDir: t.TempDir(), index: &Index{Items: []*Item{{ID: "closet", Booth: "7000001", Title: "库里的衣装"}}}}
	admin := &account{Role: roleAdmin, Streamer: true}
	member := &account{Role: roleMember, Perms: map[string]bool{permBooth: false}}
	call := func(actor *account, method string, handler http.HandlerFunc, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		handler(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, actor)))
		return w
	}
	settingsBody := `{"key":"` + key + `"}`
	if w := call(member, http.MethodPost, lib.handleBoothLensSettings, settingsBody); w.Code != 403 {
		t.Fatalf("member can set the key: %d", w.Code)
	}
	if w := call(admin, http.MethodPost, lib.handleBoothLensSettings, settingsBody); w.Code != 200 || strings.Contains(w.Body.String(), key) {
		t.Fatalf("settings failed or exposed the key: %d", w.Code)
	}
	if w := call(admin, http.MethodGet, lib.handleBoothLens, ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"configured":true}` {
		t.Fatalf("setup status must return a flag only: %d %s", w.Code, w.Body)
	}

	calls, limited := 0, false
	original := boothLensClient
	boothLensClient = &http.Client{Transport: boothLensTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != boothLensOrigin+"/api/search" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("unexpected provider endpoint or bearer header")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		defer r.MultipartForm.RemoveAll()
		files := r.MultipartForm.File["files"]
		if r.FormValue("pool") != "hair" || r.FormValue("topk") != "12" || len(files) != 1 || files[0].Header.Get("Content-Type") != "image/jpeg" {
			t.Fatal("request does not match the documented image API")
		}
		file, err := files[0].Open()
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, kind, err := image.DecodeConfig(file); err != nil || kind != "jpeg" {
			t.Fatalf("expected a valid JPEG, got %q, %v", kind, err)
		}
		if limited {
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"7"}}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"hits":[
			{"item_id":7000001,"name":"first","score":0.5,"image_url":"https://booth.pximg.net/poster.jpg","evidence_url":"/api/image?path=match.jpg"},
			{"item_id":7000002,"name":"second","score":0.9,"image_url":"https://example.org/third-party.jpg"},
			{"item_id":7000001,"name":"duplicate"},
			{"item_id":7000003,"name":"R-18 hidden"}
		]}`))}, nil
	})}
	t.Cleanup(func() { boothLensClient = original })

	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString(partTestPNG(t))
	searchBody := `{"pool":"hair","consent":true,"image":"` + img + `"}`
	if w := call(member, http.MethodPost, lib.handleBoothLens, searchBody); w.Code != 403 {
		t.Fatalf("member without BOOTH permission searched: %d", w.Code)
	}
	if w := call(admin, http.MethodPost, lib.handleBoothLens, strings.Replace(searchBody, `"consent":true`, `"consent":false`, 1)); w.Code != 400 || calls != 0 {
		t.Fatalf("uploaded before consent: %d, %d upstream requests", w.Code, calls)
	}
	w := call(admin, http.MethodPost, lib.handleBoothLens, searchBody)
	var result struct{ Hits []partHit }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Hits) != 2 {
		t.Fatalf("unexpected Lens reply: %d %s", w.Code, w.Body)
	}
	first, second := result.Hits[0], result.Hits[1]
	if first.Booth != "7000001" || first.InLib != "closet" || first.URL != "https://booth.pm/ja/items/7000001" || first.Thumb != boothLensOrigin+"/api/image?path=match.jpg" || second.Booth != "7000002" || second.Thumb != "" {
		t.Fatalf("provider order, local match or image selection was lost: %+v", result.Hits)
	}
	limited = true
	if w := call(admin, http.MethodPost, lib.handleBoothLens, searchBody); w.Code != 429 || w.Header().Get("Retry-After") != "7" || calls != 2 {
		t.Fatalf("rate limit was not forwarded as a single request: %d, %d calls", w.Code, calls)
	}
	if w := call(admin, http.MethodPost, lib.handleBoothLensSettings, `{"clear":true}`); w.Code != 200 || lib.loadBoothLens().Key != "" {
		t.Fatalf("could not remove the configured key: %d", w.Code)
	}
}
