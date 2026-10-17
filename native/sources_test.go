package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sourceRequest(t *testing.T, fn http.HandlerFunc, body any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	fn(w, httptest.NewRequest("POST", "/", bytes.NewReader(data)))
	return w
}
func sourceFixture(t *testing.T) (*library, *Item) {
	t.Helper()
	root := t.TempDir()
	touch(t, root, "Assets/Unknown.zip", "Assets/Unknown.png", "Assets/Other.zip")
	lib := newTestLibrary(t, root)
	return lib, findItem(t, lib, "Unknown")
}
func addSourceForTest(t *testing.T, lib *library, item *Item, ref string) sourceCandidate {
	t.Helper()
	c := sourceCandidate{URL: ref, Name: "Test Hair", Shop: "Test Artist"}
	w := sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "add", "candidate": c})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	return lib.settings.SourceReviews[bindKey(item)].Candidates[0]
}
func sourceQueueCount(t *testing.T, lib *library, status string) int {
	t.Helper()
	w := httptest.NewRecorder()
	lib.handleSources(w, httptest.NewRequest("GET", "/api/sources?status="+status, nil))
	var out struct {
		Total int `json:"total"`
	}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatal(w.Body.String())
	}
	return out.Total
}

func TestSourceReviewLifecycle(t *testing.T) {
	lib, item := sourceFixture(t)
	c := addSourceForTest(t, lib, item, "https://artist.gumroad.com/l/hair?utm_source=lens")
	addSourceForTest(t, lib, item, "https://artist.gumroad.com/l/hair#reviews")
	if len(lib.settings.SourceReviews[bindKey(item)].Candidates) != 1 || item.Source != nil || item.Booth != "" {
		t.Fatal("候选应去重且不自动绑定")
	}
	confirm := map[string]any{"id": item.ID, "action": "confirm", "candidateId": c.ID}
	if w := sourceRequest(t, lib.handleSourceReview, confirm); w.Code != 400 {
		t.Fatal("未核对不应确认")
	}
	if w := sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "reject", "candidateId": c.ID}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	confirm["reviewed"] = true
	if w := sourceRequest(t, lib.handleSourceReview, confirm); w.Code != 400 {
		t.Fatal("已排除的候选不应确认")
	}
	sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "restore", "candidateId": c.ID})
	if w := sourceRequest(t, lib.handleSourceReview, confirm); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if item.Source == nil || item.Source.Platform != "gumroad" || item.Booth != "" || needsBooth(item) {
		t.Fatal("Gumroad 应是独立已确认来源")
	}
	if sourceQueueCount(t, lib, "pending") != 1 || sourceQueueCount(t, lib, "confirmed") != 1 {
		t.Fatal("队列状态不正确")
	}
	// 重启并重新扫描后仍能按文件指纹恢复，备份也包含记录。
	fresh := newTestLibrary(t, lib.roots[0])
	fresh.dataDir = lib.dataDir
	fresh.loadAnalysisState()
	fresh.install(scanLibrary(fresh.roots, nil, nil))
	if findItem(t, fresh, "Unknown").Source == nil {
		t.Fatal("重启丢失来源")
	}
	data, err := lib.makeBackup()
	if err != nil {
		t.Fatal(err)
	}
	backup, err := parseBackup(data)
	if err != nil || backup.Settings.SourceReviews[bindKey(item)].Confirmed != c.ID {
		t.Fatal("备份缺少来源")
	}
	// 过期页面不能覆盖其他人的确认。
	if w := sourceRequest(t, lib.handleSourceReview, confirm); w.Code != 400 {
		t.Fatal("应拒绝旧版本确认")
	}
	if w := sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "unconfirm", "expected": c.ID}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if item.Source != nil || !needsBooth(item) {
		t.Fatal("撤销应恢复待核对")
	}
}

func TestSourceBoothConfirmationAndConflict(t *testing.T) {
	lib, item := sourceFixture(t)
	c := addSourceForTest(t, lib, item, "https://shop.booth.pm/items/5070785")
	w := sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "confirm", "candidateId": c.ID, "reviewed": true})
	if w.Code != 200 || item.Booth != "5070785" || lib.settings.BoothBinds[bindKey(item)] != "5070785" {
		t.Fatal(w.Body.String())
	}
	if !fileExists(lib.roots[0], "Assets/Unknown.zip") {
		t.Fatal("确认不应改文件名")
	}
	other, _ := normalizeSource(sourceCandidate{URL: "https://artist.gumroad.com/l/hair"})
	sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "add", "candidate": other})
	w = sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "confirm", "candidateId": other.ID, "expected": c.ID, "reviewed": true})
	if w.Code != 400 || item.Booth != "5070785" {
		t.Fatal("不能静默覆盖现有 BOOTH 绑定")
	}
}

func TestSourceAmbiguousFilesDoNotBindTogether(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/Same.zip", "B/Same.zip")
	lib := newTestLibrary(t, root)
	var item *Item
	for _, i := range lib.index.Items {
		if i.Title == "Same" {
			item = i
			break
		}
	}
	if item == nil {
		t.Fatal("missing fixture")
	}
	w := sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "add", "candidate": sourceCandidate{URL: "https://artist.gumroad.com/l/hair"}})
	if w.Code != 400 || len(lib.settings.SourceReviews) != 0 {
		t.Fatal("不能因同名同大小而把两个素材关联为一个")
	}
}

func TestSourceImportAtomicAndUntrustedStatus(t *testing.T) {
	lib, item := sourceFixture(t)
	valid := map[string]any{"key": bindKey(item), "review": map[string]any{"confirmed": "forged", "candidates": []sourceCandidate{{URL: "https://artist.gumroad.com/l/hair", Rejected: true}}}}
	bad := map[string]any{"id": "missing", "candidates": []sourceCandidate{{URL: "https://shop.booth.pm/items/12345"}}}
	w := sourceRequest(t, lib.handleSourceImport, map[string]any{"rows": []any{valid, bad}})
	if w.Code != 400 || len(lib.settings.SourceReviews) != 0 {
		t.Fatal("有无效行时不能部分导入")
	}
	w = sourceRequest(t, lib.handleSourceImport, map[string]any{"rows": []any{valid}})
	r := lib.settings.SourceReviews[bindKey(item)]
	if w.Code != 200 || len(r.Candidates) != 1 || r.Confirmed != "" || r.Candidates[0].Rejected || item.Source != nil {
		t.Fatal("不能相信导入文件的确认、排除状态")
	}
	// 导出结构可以直接导回，且没有重复候选。
	out := httptest.NewRecorder()
	lib.handleSources(out, httptest.NewRequest("GET", "/api/sources?export=1", nil))
	var exported any
	json.Unmarshal(out.Body.Bytes(), &exported)
	w = sourceRequest(t, lib.handleSourceImport, exported)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"added":0`) {
		t.Fatal(w.Body.String())
	}
	lib.dataDir = filepath.Join(t.TempDir(), "nonexistent")
	w = sourceRequest(t, lib.handleSourceReview, map[string]any{"id": item.ID, "action": "confirm", "candidateId": r.Candidates[0].ID, "reviewed": true})
	if w.Code == 200 || item.Source != nil || lib.settings.SourceReviews[bindKey(item)].Confirmed != "" {
		t.Fatal("保存失败不得发布确认")
	}
}

func TestSourceReferencesAndNetworkBoundary(t *testing.T) {
	for _, raw := range []string{"javascript:alert(1)", "http://artist.gumroad.com/l/hair", "https://127.0.0.1/product", "https://localhost/product", "https://nas.local/p", "https://user:pass@example.com/p", "https://example.com:8443/p", "https://booth.pm/", "https://artist.gumroad.com/", "https://booth.pm/items/12345x"} {
		if _, _, err := canonicalSource(raw); err == nil {
			t.Errorf("应拒绝 %s", raw)
		}
	}
	for _, raw := range []string{"https://booth.pm.evil.com/items/12345", "https://evilbooth.pm/items/12345"} {
		p, _, _ := canonicalSource(raw)
		if p == "booth" {
			t.Fatal("伪造 BOOTH 域名")
		}
	}
	// Payhip：带不带 www 都认成同一个商品，平台名统一
	for _, raw := range []string{"https://payhip.com/b/hair", "https://www.payhip.com/b/hair?ref=lens"} {
		p, ref, err := canonicalSource(raw)
		if err != nil || p != "payhip" || ref != "https://payhip.com/b/hair" {
			t.Errorf("Payhip %s → %s %s %v", raw, p, ref, err)
		}
	}
	if _, _, err := canonicalSource("https://payhip.com/hairshop"); err == nil {
		t.Error("Payhip 店铺首页不算商品页")
	}
	_, a, _ := canonicalSource("https://store.example.com/product?id=1&utm_source=lens")
	_, b, _ := canonicalSource("https://store.example.com/product?id=2")
	if a == b || strings.Contains(a, "utm_") {
		t.Fatal("其他商店商品 query 不能丢失")
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.2", "169.254.169.254", "100.64.1.1", "198.18.0.18", "::1", "fd00::1", "::ffff:192.168.1.1", "64:ff9b::a00:1", "2002:7f00:1::1"} {
		if sourcePublicIP(net.ParseIP(ip)) {
			t.Errorf("应阻止 %s", ip)
		}
	}
	if !sourcePublicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("应允许公网地址")
	}
	request := httptest.NewRequest("GET", "http://127.0.0.1/", nil)
	if sourceHTTP.CheckRedirect(request, nil) == nil {
		t.Fatal("应拒绝重定向到本机")
	}
	if _, _, err := fetchSource(context.Background(), "https://127.0.0.1/", 20); err == nil {
		t.Fatal("不能请求内网")
	}
}

func TestSourceMetadataAndPermissions(t *testing.T) {
	c := parseSourceMeta(`<META content='Hair &amp; Dress' property='og:title'><meta property="og:image" content="/cover.jpg"><meta name="og:site_name" content="Artist">`, "https://artist.gumroad.com/l/hair")
	if c.Name != "Hair & Dress" || c.Thumb != "https://artist.gumroad.com/cover.jpg" || c.Shop != "Artist" {
		t.Fatalf("%+v", c)
	}
	c = parseSourceMeta(`<meta property="og:image" content="http://127.0.0.1/pic"><title>Fallback</title>`, "https://example.com/product")
	if c.Thumb != "" || c.Name != "Fallback" {
		t.Fatal("不安全商品图应忽略")
	}
	lib, _ := sourceFixture(t)
	lib.accounts = loadAccounts(lib.dataDir)
	lib.accounts.bootstrap("admin", "test-password", nil)
	lib.accounts.adminAction("admin", "create", "reader", "test-password", "member")
	lib.accounts.update("reader", func(a *account) error { a.Perms = map[string]bool{permBooth: false}; return nil })
	token, _, _ := lib.accounts.login("reader", "test-password", "1.1.1.1")
	for _, path := range []string{"/api/sources", "/api/source-review", "/api/source-import", "/api/source-preview", "/api/source-image", "/api/source-worker", "/api/source-search"} {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
		r.Header.Set(csrfHeader, "1")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		w := httptest.NewRecorder()
		lib.authMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })).ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("%s 没有权限仍可操作：%d", path, w.Code)
		}
	}
}

type sourceRoundTrip func(*http.Request) (*http.Response, error)

func (f sourceRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSourceImageRejectsHTMLAndOversize(t *testing.T) {
	lib, item := sourceFixture(t)
	c := addSourceForTest(t, lib, item, "https://artist.gumroad.com/l/hair")
	r := lib.settings.SourceReviews[bindKey(item)]
	r.Candidates[0].Thumb = "https://cdn.example.com/pic"
	lib.settings.SourceReviews[bindKey(item)] = r
	old := sourceHTTP
	defer func() { sourceHTTP = old }()
	sourceHTTP = &http.Client{Transport: sourceRoundTrip(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("<html>Not an image</html>")), Request: req, Header: http.Header{}}, nil
	})}
	w := httptest.NewRecorder()
	lib.handleSourceImage(w, httptest.NewRequest("GET", "/api/source-image?id="+item.ID+"&candidate="+c.ID, nil))
	if w.Code != 502 || strings.Contains(w.Body.String(), "<html>") {
		t.Fatal("代理不能返回 HTML 作为图片")
	}
	_, _, err := fetchSource(context.Background(), "https://cdn.example.com/pic", 3)
	if err == nil {
		t.Fatal("应限制响应体积")
	}
	if _, err := os.Stat(filepath.Join(lib.roots[0], "Assets", "Unknown.png")); err != nil {
		t.Fatal("不能修改本地封面")
	}
}
