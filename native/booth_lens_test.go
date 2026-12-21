package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type boothLensTestTransport func(*http.Request) (*http.Response, error)

func (f boothLensTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBoothLensBuiltinSharedKey(t *testing.T) {
	previous := builtinBoothLensKey
	builtinBoothLensKey = "bl_live_builtin_test"
	t.Cleanup(func() { builtinBoothLensKey = previous })

	lib := &library{dataDir: t.TempDir()}
	admin := &account{Name: "owner", Role: roleAdmin}
	member := &account{Name: "member", Role: roleMember}

	check := func(key string, usingBuiltin bool) {
		t.Helper()
		status, err := lib.boothLensAccess(member)
		if err != nil || status.key != key || status.BuiltinShared != usingBuiltin ||
			status.Shared != (key != "") || !status.BuiltinAvailable || status.Remaining != boothLensDailyLimit {
			t.Fatal("unexpected shared Key status")
		}
	}
	update := func(user *account, body string, code int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/booth-lens-settings", strings.NewReader(body))
		w := httptest.NewRecorder()
		lib.handleBoothLensSettings(w, req.WithContext(context.WithValue(req.Context(), ctxKey{}, user)))
		if w.Code != code || strings.Contains(w.Body.String(), "bl_live_") {
			t.Fatalf("settings returned unexpected status %d or disclosed a Key", w.Code)
		}
	}

	check(builtinBoothLensKey, true)
	update(member, `{"clear":true}`, http.StatusForbidden)
	update(admin, `{"key":"bl_live_override_fixture"}`, http.StatusOK)
	check("bl_live_override_fixture", false)
	update(admin, `{"clear":true}`, http.StatusOK)
	check("", false)
	update(member, `{"useBuiltin":true}`, http.StatusForbidden)
	update(admin, `{"useBuiltin":true}`, http.StatusOK)
	check(builtinBoothLensKey, true)
}

func TestBoothLensSearch(t *testing.T) {
	const key = "bl_live_test_fixture"
	lib := &library{dataDir: t.TempDir(), index: &Index{Items: []*Item{{ID: "closet", Booth: "7000001", Title: "库里的衣装"}}}}
	admin := &account{Name: "admin", Role: roleAdmin, Streamer: true}
	lib.accounts = loadAccounts(lib.dataDir)
	lib.accounts.Accounts = []*account{admin.snapshot()}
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
	if w := call(admin, http.MethodGet, lib.handleBoothLens, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"remaining":3`) || strings.Contains(w.Body.String(), key) {
		t.Fatalf("setup status must show quota without the key: %d %s", w.Code, w.Body)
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
	boothLensClient = &http.Client{Transport: boothLensTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != boothLensOrigin+"/api/decompose" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Fatal("unexpected decompose endpoint or bearer header")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		defer r.MultipartForm.RemoveAll()
		files := r.MultipartForm.File["file"]
		if r.FormValue("detail") != "full" || r.FormValue("topk") != "12" || len(files) != 1 || files[0].Header.Get("Content-Type") != "image/jpeg" || r.FormValue("pool") != "" {
			t.Fatal("expected the full outfit with one file and 12 candidates per part")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"query_id":"private-query","instances":[
			{"group":"whole","pool":"clothing","box":[0,0,1,1],"hits":[{"item_id":7000001,"name":"first","hearts":123},{"item_id":7000001,"name":"duplicate"}]},
			{"group":"upper","pool":"clothing","box":[0.25,0.28,0.75,0.58],"hits":[{"item_id":7000001,"name":"again"},{"item_id":7000002,"name":"R-18 hidden"}]},
			{"group":"hair","pool":"hair","hits":[]}
		]}`))}, nil
	})}
	outfit := `{"decompose":true,"image":"` + img + `"`
	if w := call(admin, http.MethodPost, lib.handleBoothLens, outfit+"}"); w.Code != 400 || calls != 2 {
		t.Fatalf("sent full outfit without consent: %d", w.Code)
	}
	w = call(admin, http.MethodPost, lib.handleBoothLens, outfit+`,"consent":true}`)
	var reply struct {
		Instances []struct {
			Group, Pool string
			Box         []float64
			Hits        []partHit
		}
	}
	if w.Code != 200 || strings.Contains(w.Body.String(), "private-query") || json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply.Instances) != 3 {
		t.Fatalf("invalid decompose result: %d %s", w.Code, w.Body)
	}
	main, upper, hair := reply.Instances[0], reply.Instances[1], reply.Instances[2]
	if main.Group != "whole" || len(main.Hits) != 1 || main.Hits[0].Hearts != 123 || main.Hits[0].InLib != "closet" ||
		upper.Group != "upper" || len(upper.Box) != 4 || upper.Box[1] != 0.28 || len(upper.Hits) != 1 || upper.Hits[0].Booth != "7000001" ||
		hair.Pool != "hair" || hair.Hits == nil || len(hair.Hits) != 0 {
		t.Fatalf("lost metadata, visibility filter or per-part deduplication: %s", w.Body)
	}
	if w := call(admin, http.MethodPost, lib.handleBoothLensSettings, `{"clear":true}`); w.Code != 200 || lib.loadBoothLens().Key != "" {
		t.Fatalf("could not remove the configured key: %d", w.Code)
	}
}

func TestBoothLensQuotaAndPersonalKey(t *testing.T) {
	t.Setenv("VRC_STORE_KEY_FILE", "")
	lib := &library{dataDir: t.TempDir()}
	lib.accounts = loadAccounts(lib.dataDir)
	a := &account{Name: "alice", Role: roleMember, Created: 1}
	b := &account{Name: "bob", Role: roleMember, Created: 1}
	lib.accounts.Accounts = []*account{a, b}
	const shared = "bl_live_shared_test"
	const personal = "bl_live_personal_test"
	if err := writeJSONAtomic(lib.dataPath("booth-lens.json"), boothLensConfig{Key: shared}); err != nil {
		t.Fatal(err)
	}
	call := func(name string, handler http.HandlerFunc, body string) *httptest.ResponseRecorder {
		method := http.MethodPost
		if body == "" {
			method = http.MethodGet
		}
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		handler(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, lib.accounts.userByName(name))))
		if strings.Contains(w.Body.String(), shared) || strings.Contains(w.Body.String(), personal) {
			t.Fatal("returned a key")
		}
		return w
	}
	check := func(name string, remaining int, own bool) {
		t.Helper()
		w := call(name, lib.handleBoothLens, "")
		var access boothLensAccess
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &access) != nil || !access.Shared || access.Personal != own || access.DailyLimit != 3 || access.Remaining != remaining {
			t.Fatalf("unexpected access for %s: %s", name, w.Body)
		}
	}
	if w := call("alice", lib.handleBoothLensSettings, `{"clear":true}`); w.Code != 403 {
		t.Fatal("a member must not overwrite the shared key")
	}
	original := boothLensClient
	t.Cleanup(func() { boothLensClient = original })
	var calls []string
	boothLensClient = &http.Client{Transport: boothLensTestTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.Header.Get("Authorization"))
		code := 200
		if len(calls) == 1 {
			code = 503
		}
		body := `{"hits":[]}`
		if r.URL.Path == "/api/decompose" {
			body = `{"instances":[]}`
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString(partTestPNG(t))
	search := `{"pool":"hair","image":"` + img + `","consent":true}`
	outfit := `{"decompose":true,"image":"` + img + `","consent":true}`
	check("alice", 3, false)
	if w := call("alice", lib.handleBoothLens, search); w.Code != 502 {
		t.Fatalf("unexpected error: %s", w.Body)
	}
	check("alice", 3, false)
	for i, body := range []string{search, outfit, search} {
		if w := call("alice", lib.handleBoothLens, body); w.Code != 200 {
			t.Fatalf("search %d failed: %s", i, w.Body)
		}
		check("alice", 2-i, false)
	}
	lib.accounts = loadAccounts(lib.dataDir)
	if w := call("alice", lib.handleBoothLens, outfit); w.Code != 429 || len(calls) != 4 {
		t.Fatal("fourth shared request was not stopped locally")
	}
	check("bob", 3, false)
	if w := call("alice", lib.handleBoothLensSettings, `{"personal":true,"key":"`+personal+`"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	raw, err := os.ReadFile(lib.dataPath(boothLensPersonalFile(a)))
	if err != nil || strings.Contains(string(raw), personal) {
		t.Fatal("personal key must be saved encrypted")
	}
	check("alice", 0, true)
	if w := call("alice", lib.handleBoothLens, outfit); w.Code != 200 || calls[len(calls)-1] != "Bearer "+personal {
		t.Fatal("personal key should work after exhaustion")
	}
	if w := call("bob", lib.handleBoothLens, search); w.Code != 200 || calls[len(calls)-1] != "Bearer "+shared {
		t.Fatal("other accounts should still use shared key")
	}
	check("bob", 2, false)
	if w := call("alice", lib.handleBoothLensSettings, `{"personal":true,"clear":true}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	check("alice", 0, false)
}

func TestBoothLensConcurrentQuotaAndReset(t *testing.T) {
	s := loadAccounts(t.TempDir())
	user := &account{Name: "admin", Role: roleAdmin}
	s.Accounts = []*account{user.snapshot()}
	now := time.Date(2026, 12, 20, 15, 59, 59, 0, time.UTC)
	before, after := boothLensDay(now), boothLensDay(now.Add(time.Second))
	if before != "2026-12-20" || after != "2026-12-21" {
		t.Fatal("wrong reset time")
	}
	results := make(chan error, 12)
	for range 12 {
		go func() { results <- s.changeBoothLensUsage(user, before, true) }()
	}
	ok := 0
	for range 12 {
		if err := <-results; err == nil {
			ok++
		} else if err != errBoothLensExhausted {
			t.Fatal(err)
		}
	}
	if ok != 3 {
		t.Fatalf("admitted %d concurrent requests", ok)
	}
	if err := s.changeBoothLensUsage(user, after, true); err != nil {
		t.Fatal(err)
	}
	if err := s.changeBoothLensUsage(user, before, false); err != nil {
		t.Fatal(err)
	}
	if left := boothLensRemaining(s.userByName("admin"), after); left != 2 {
		t.Fatalf("late refund changed new day: %d", left)
	}
}
