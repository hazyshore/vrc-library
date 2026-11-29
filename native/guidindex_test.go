package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakePackage：做一个只有这些 GUID 目录的 unitypackage（tar.gz）。
func fakePackage(t *testing.T, guids ...string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, g := range guids {
		for name, body := range map[string]string{g + "/asset": "x", g + "/asset.meta": "guid: " + g, g + "/pathname": "Assets/" + g} {
			_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
			_, _ = tw.Write([]byte(body))
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func guidOf(c byte) string { return strings.Repeat(string(c), 32) }

// 工程素材清单：单独的 unitypackage 和 zip 里的都认得；三个素材都有的 GUID（自带的着色器之类）不算数；
// 导入记录里的素材 ID 也一起返回资料；访客不能用
func TestProjectMatch(t *testing.T) {
	root := t.TempDir()
	shared := guidOf('f')
	write := func(rel string, data []byte) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Outfit/dress.unitypackage", fakePackage(t, guidOf('a'), guidOf('b'), guidOf('c'), shared))
	write("Outfit/dress.png", []byte("img"))
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	fw, _ := zw.Create("Hair/hair.unitypackage")
	_, _ = fw.Write(fakePackage(t, guidOf('d'), guidOf('e'), shared))
	_ = zw.Close()
	write("Hair/hair.zip", zbuf.Bytes())
	write("Hair/hair.png", []byte("img"))
	write("Shader/shader.unitypackage", fakePackage(t, shared))
	write("Shader/shader.png", []byte("img"))
	write("Other/other.unitypackage", fakePackage(t, guidOf('9')))
	var cover bytes.Buffer
	_ = png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	write("Other/other.png", cover.Bytes())

	guidIdx.Lock()
	guidIdx.loaded, guidIdx.entries, guidIdx.inv = false, nil, nil
	guidIdx.Unlock()
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "visitor", "visitor-password", "guest")
	h := lib.routes()
	boss, _, _ := lib.accounts.login("boss", "boss-password", "1.1.1.1")
	visitor, _, _ := lib.accounts.login("visitor", "visitor-password", "1.1.1.1")
	other := findItem(t, lib, "other")
	matchTokens.Lock()
	matchTokens.loaded, matchTokens.list = false, nil
	matchTokens.Unlock()
	withCookie := func(method, path, session, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set(csrfHeader, "1")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := withCookie("POST", "/api/desktop-match-token", visitor, `{}`); w.Code != 403 {
		t.Fatalf("访客不能领凭证：%d", w.Code)
	}
	w := withCookie("POST", "/api/desktop-match-token", boss, `{}`)
	var tok struct{ Token string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &tok) != nil || !strings.HasPrefix(tok.Token, "vm_") {
		t.Fatalf("领凭证失败：%d %s", w.Code, w.Body.String())
	}
	bearer := func(method, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	post := func(token, body string) *httptest.ResponseRecorder { return bearer("POST", "/desktop-dl/match", token, body) }
	if w := post("", `{}`); w.Code != 401 {
		t.Fatalf("没有凭证不行：%d", w.Code)
	}
	if w := post("vm_nope", `{}`); w.Code != 401 {
		t.Fatalf("乱填的凭证不行：%d", w.Code)
	}
	if w := bearer("GET", "/desktop-dl/contents", tok.Token, ""); w.Code == 200 {
		t.Fatal("素材清单凭证不能当下载票据用")
	}
	if w := bearer("GET", "/desktop-dl/thumb?id="+url.QueryEscape(other.ID)+"&n=other.png&w=240", tok.Token, ""); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("凭证应能取封面缩略图：%d %s", w.Code, w.Body.String())
	}
	// 0.148.21：按 BOOTH 商品号找库里的素材（AI 改模回复里的商品号变成素材卡片）
	lib.mu.Lock()
	other.Booth = "7654321"
	lib.mu.Unlock()
	if w := bearer("POST", "/desktop-dl/booth", tok.Token, `{"ids":["7654321","1111111","x/../1"]}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"`+other.ID+`"`) || !strings.Contains(w.Body.String(), `"cover":"other.png"`) || strings.Contains(w.Body.String(), "1111111") {
		t.Fatalf("按商品号找素材：%d %s", w.Code, w.Body.String())
	}
	if w := bearer("POST", "/desktop-dl/booth", "", `{"ids":["7654321"]}`); w.Code != 401 {
		t.Fatalf("没有凭证不能查：%d", w.Code)
	}
	body := `{"guids":["` + guidOf('a') + `","` + guidOf('b') + `","` + guidOf('E') + `","` + shared + `"],"ids":["` + other.ID + `"]}`
	var res struct {
		Items []struct {
			Title    string
			Hits     int
			Sample   int
			Full     bool
			Imported bool
		}
		Building bool
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		res.Items, res.Building = nil, false
		w := post(tok.Token, body)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil {
			t.Fatalf("比对失败：%d %s", w.Code, w.Body.String())
		}
		if !res.Building && len(res.Items) >= 3 || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := map[string]string{}
	for _, it := range res.Items {
		got[it.Title] = strings.Join([]string{itoa(int64(it.Hits)), itoa(int64(it.Sample)), map[bool]string{true: "full"}[it.Full], map[bool]string{true: "imported"}[it.Imported]}, "/")
	}
	want := map[string]string{"dress": "2/4/full/", "hair": "1/3/full/", "other": "0/0//imported"}
	for title, w := range want {
		if got[title] != w {
			t.Fatalf("%s 应为 %s，实际 %v", title, w, got)
		}
	}
	if _, ok := got["shader"]; ok || len(got) != 3 {
		t.Fatalf("三个素材共用的 GUID 不算数：%v", got)
	}

	// 设置里能看到自己的凭证、撤销后不能再用
	w = withCookie("GET", "/api/desktop-match-token", boss, "")
	var list struct{ Tokens []struct{ ID string } }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Tokens) != 1 {
		t.Fatalf("应列出 1 张凭证：%d %s", w.Code, w.Body.String())
	}
	// links 只有要求时才给：素材 ID → 工程里属于它的 GUID（桌面版写给 Unity 插件标来源）
	var plain, linked struct {
		Items []struct{ ID string }
		Links map[string][]string
	}
	_ = json.Unmarshal(post(tok.Token, body).Body.Bytes(), &plain)
	if plain.Links != nil {
		t.Fatalf("没要 links 不该返回：%v", plain.Links)
	}
	w = post(tok.Token, strings.Replace(body, `{"guids"`, `{"links":true,"guids"`, 1))
	if json.Unmarshal(w.Body.Bytes(), &linked) != nil || len(linked.Links) == 0 {
		t.Fatalf("links 没返回：%s", w.Body.String())
	}
	for id, guids := range linked.Links {
		if len(guids) == 0 || id == other.ID {
			t.Fatalf("links 不对：%v", linked.Links)
		}
	}
	if w = withCookie("POST", "/api/desktop-match-token", boss, `{"revoke":"`+list.Tokens[0].ID+`"}`); w.Code != 200 {
		t.Fatalf("撤销失败：%d %s", w.Code, w.Body.String())
	}
	if w = post(tok.Token, body); w.Code != 401 {
		t.Fatalf("撤销后不能再用：%d", w.Code)
	}
}
