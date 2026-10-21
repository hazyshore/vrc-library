package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func extensionFixture(t *testing.T) *library {
	t.Helper()
	root := t.TempDir()
	touch(t, root, "A/Cute_Dress_Maya_v1.0.zip", "A/Cute_Dress_Maya_v1.0.png",
		"B/Cute Dress Shinano Ver2.0.zip", "B/Cute Dress Shinano Ver2.0.png",
		"Other/Hair.zip", "Hidden/Secret Dress.zip", "Other/Shop Two.zip", "Other/Candidate.zip")
	lib := newTestLibrary(t, root)
	lib.avatarsByID = map[string][]AvatarRef{}
	lib.settings.SourceReviews = map[string]sourceReview{}
	lib.accounts = loadAccounts(t.TempDir())
	if _, err := lib.accounts.bootstrap("boss", "boss-password", nil); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{roleMember, roleGuest} {
		if err := lib.accounts.adminAction("boss", "create", role, role+"-password", role); err != nil {
			t.Fatal(err)
		}
	}
	lib.accounts.update(roleGuest, func(a *account) error { a.Blocked = []string{"0/Hidden"}; return nil })
	return lib
}

func extensionCall(t *testing.T, lib *library, user, endpoint string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("GET", endpoint, nil)
	if user != "" {
		token, _, err := lib.accounts.login(user, user+"-password", "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	}
	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, r)
	return w
}

func extensionGet(t *testing.T, lib *library, user string, query url.Values) extensionLookup {
	t.Helper()
	w := extensionCall(t, lib, user, "/api/extension/lookup?"+query.Encode())
	if w.Code != 200 {
		t.Fatalf("lookup: %d %s", w.Code, w.Body.String())
	}
	var out extensionLookup
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Matches == nil {
		t.Fatal("空结果也应为数组")
	}
	return out
}

func extensionReview(t *testing.T, lib *library, title, ref string, confirmed, rejected bool) {
	t.Helper()
	item := findItem(t, lib, title)
	c, err := normalizeSource(sourceCandidate{URL: ref, Name: "A Product", Evidence: "private-note-password"})
	if err != nil {
		t.Fatal(err)
	}
	c.Rejected = rejected
	review := sourceReview{Candidates: []sourceCandidate{c}}
	if confirmed {
		review.Confirmed = c.ID
	}
	lib.settings.SourceReviews[bindKey(item)] = review
}

func TestExtensionSourceLookup(t *testing.T) {
	lib := extensionFixture(t)
	first, second := findItem(t, lib, "Cute_Dress_Maya_v1.0"), findItem(t, lib, "Cute Dress Shinano Ver2.0")
	first.Booth, second.Booth = "1234567", "1234567"
	lib.avatarsByID[first.ID] = []AvatarRef{{Name: "Maya"}}
	for _, ref := range []string{"https://booth.pm/en/items/1234567", "https://shop.booth.pm/items/1234567?utm_source=extension"} {
		out := extensionGet(t, lib, roleMember, url.Values{"url": {ref}, "name": {"Hair"}})
		if out.Status != "confirmed_match" || out.Total != 2 || out.Source.URL != "https://booth.pm/ja/items/1234567" {
			t.Fatalf("跨语言/店铺应返回所有版本，不混入名称猜测：%+v", out)
		}
		for _, m := range out.Matches {
			if m.MatchKind != "confirmed" || len(m.Versions) != 1 || len(m.FileNames) != 1 || m.ThumbnailURL == "" || m.LibraryURL != "?item="+url.QueryEscape(m.ItemID) {
				t.Fatalf("需包含核对信息和真实详情链接：%+v", m)
			}
		}
	}
	page := extensionGet(t, lib, roleMember, url.Values{"url": {"https://booth.pm/ja/items/1234567"}, "limit": {"1"}})
	next := extensionGet(t, lib, roleMember, url.Values{"url": {"https://booth.pm/ja/items/1234567"}, "limit": {"1"}, "offset": {"1"}})
	if page.Total != 2 || !page.HasMore || next.HasMore || page.Matches[0].ItemID == next.Matches[0].ItemID {
		t.Fatal("分页不稳定")
	}
	emptyPage := extensionGet(t, lib, roleMember, url.Values{"url": {"https://booth.pm/ja/items/1234567"}, "offset": {"99"}})
	if emptyPage.Status != "confirmed_match" || emptyPage.Total != 2 || len(emptyPage.Matches) != 0 {
		t.Fatal("翻到末页不能变成未入库")
	}
}

func TestExtensionGumroadCandidates(t *testing.T) {
	lib := extensionFixture(t)
	extensionReview(t, lib, "Hair", "https://one.gumroad.com/l/hair", true, false)
	extensionReview(t, lib, "Shop Two", "https://two.gumroad.com/l/hair", true, false)
	extensionReview(t, lib, "Candidate", "https://three.gumroad.com/l/hair", false, false)
	extensionReview(t, lib, "Secret Dress", "https://four.gumroad.com/l/hair", false, true)
	for host, status := range map[string]string{"one": "confirmed_match", "two": "confirmed_match", "three": "candidate_match", "four": "no_visible_match", "absent": "no_visible_match"} {
		out := extensionGet(t, lib, roleMember, url.Values{"url": {"https://" + host + ".gumroad.com/l/hair?utm_source=test"}})
		if out.Status != status || (status != "no_visible_match" && out.Total != 1) {
			t.Fatalf("同 slug 不同店铺、候选、排除：%s %+v", host, out)
		}
	}
	w := extensionCall(t, lib, roleMember, "/api/extension/lookup?url="+url.QueryEscape("https://one.gumroad.com/l/hair"))
	if strings.Contains(w.Body.String(), "private-note-password") || strings.Contains(w.Body.String(), lib.roots[0]) {
		t.Fatal("查询不能带出候选备注或 NAS 根路径")
	}
}

func TestExtensionNameFallback(t *testing.T) {
	lib := extensionFixture(t)
	for _, name := range []string{"ＣＵＴＥ dress", "cute_dress", "CuteDress", "Cute Dress (V3.0)"} {
		out := extensionGet(t, lib, roleMember, url.Values{"url": {"https://booth.pm/en/items/7654321"}, "name": {name}})
		if out.Status != "name_match" || out.Total != 2 {
			t.Fatalf("名称兜底应标疑似且保留两个模型版本：%s %+v", name, out)
		}
		for _, m := range out.Matches {
			if m.MatchKind != "name" || m.MatchedName == "" || m.NameScore == 0 {
				t.Fatalf("名称不能算准确入库：%+v", m)
			}
		}
	}
	// 素材文件夹的名称可能是帖子标题，用压缩包名兜底。
	item := findItem(t, lib, "Candidate")
	item.Title = "Unrelated Topic"
	item.Files = []FileEntry{{Name: "Artist_Fairy_Wings_Maya_Ver1.2.zip", Size: 10}}
	out := extensionGet(t, lib, roleMember, url.Values{"name": {"Fairy Wings"}})
	if out.Status != "name_match" || out.Total != 1 || out.Matches[0].MatchedName != item.Files[0].Name {
		t.Fatalf("未查询压缩包名称：%+v", out)
	}
	// 已确认来源的名称和本地缓存的 BOOTH 名称也是可核对线索，不产生联网补充。
	extensionReview(t, lib, "Hair", "https://one.gumroad.com/l/hair", true, false)
	if got := extensionGet(t, lib, roleMember, url.Values{"name": {"A Product"}}); got.Status != "name_match" || got.Total != 1 {
		t.Fatalf("来源名称未参与查询：%+v", got)
	}
	if got := extensionGet(t, lib, roleMember, url.Values{"name": {"Totally unrelated product"}}); got.Status != "no_visible_match" {
		t.Fatal(got)
	}
	if item.Booth != "" || item.Source != nil || len(lib.settings.BoothBinds) != 0 {
		t.Fatal("粗略查询不能写绑定")
	}
}

func TestExtensionNameScoring(t *testing.T) {
	for _, tc := range []struct {
		a, b  string
		match bool
	}{
		{"Cute Dress", "Ｃｕｔｅ_Dress_Ver1.0.zip", true},
		{"Fairy Wings", "Wings Fairy Maya", true},
		{"Moonlight Dress", "Moonligt Dress", true},
		{"しなの髪", "シナノ髪_v1.0.zip", true},
		{"AK-105", "AK-107", false},
		{"Maya", "Mayonnaise", false},
		{"AB", "Fabric", false},
		{"Cute Dress", "Hair Texture", false},
	} {
		if got := extensionNameScore(extensionNameKey(tc.a), extensionNameKey(tc.b)); (got > 0) != tc.match {
			t.Errorf("%q / %q = %d, match=%v", tc.a, tc.b, got, tc.match)
		}
	}
}

func TestExtensionVisibilityAndAuth(t *testing.T) {
	lib := extensionFixture(t)
	secret := findItem(t, lib, "Secret Dress")
	secret.Booth = "1234567"
	adult := findItem(t, lib, "Cute_Dress_Maya_v1.0")
	adult.Title = "Unique Private Outfit"
	adult.Booth = "7654321"
	lib.boothCache[adult.Booth] = &boothInfo{Adult: true}
	for _, query := range []url.Values{
		{"url": {"https://booth.pm/en/items/1234567"}},
		{"url": {"https://booth.pm/en/items/7654321"}},
		{"name": {"Secret Dress"}}, {"name": {"Unique Private Outfit"}},
	} {
		out := extensionGet(t, lib, roleGuest, query)
		if out.Status != "no_visible_match" || out.Total != 0 || len(out.Matches) != 0 {
			t.Fatalf("不能泄露隐藏匹配的数量或存在性：%+v", out)
		}
	}
	for _, endpoint := range []string{"/api/extension/info", "/api/extension/lookup?name=Hair"} {
		w := extensionCall(t, lib, "", endpoint)
		if w.Code != 401 {
			t.Fatalf("未登录不能查询：%d %s", w.Code, w.Body.String())
		}
		for _, user := range []string{roleMember, roleGuest} {
			w = extensionCall(t, lib, user, endpoint)
			if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("只读会话接口不应放宽 CORS 或缓存：%d %v", w.Code, w.Header())
			}
		}
	}
	// 旧会话在停用后立即失效，不能把无权限伪装成素材不存在。
	token, _, _ := lib.accounts.login(roleMember, roleMember+"-password", "127.0.0.1")
	lib.accounts.adminAction("boss", "disable", roleMember, "", "")
	r := httptest.NewRequest("GET", "/api/extension/lookup?name=Hair", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("停用账号仍可查询")
	}
}

func TestExtensionValidationAndReadiness(t *testing.T) {
	lib := extensionFixture(t)
	for _, query := range []string{"", "name=%21", "name=a", "name=" + strings.Repeat("a", 257),
		"name=Hair&limit=0", "name=Hair&limit=51", "name=Hair&offset=-1", "name=Hair&offset=x",
		"url=http://shop.gumroad.com/l/hair", "url=https://127.0.0.1/item", "url=https://booth.pm/", "url=broken&name=Hair"} {
		if w := extensionCall(t, lib, roleMember, "/api/extension/lookup?"+query); w.Code != 400 {
			t.Fatalf("应拒绝无效查询 %s：%d %s", query, w.Code, w.Body.String())
		}
	}
	if w := extensionCall(t, lib, roleMember, "/api/extension/missing"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	token, _, _ := lib.accounts.login(roleMember, roleMember+"-password", "127.0.0.1")
	r := httptest.NewRequest("HEAD", "/api/extension/info", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, r)
	if w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Fatal("协议不支持的请求应明确拒绝")
	}
	lib.index = nil
	if w := extensionCall(t, lib, roleMember, "/api/extension/lookup?name=Hair"); w.Code != 503 {
		t.Fatal("索引没准备好不能显示成无匹配")
	}
}

// 性能回归：1.5 万个素材、每个 4 个文件，名字长度都相近（每个都要走到两字组合打分，最坏情况）。
// 0.70.1 前约 400 ms / 次；缓存名字规范化、复用打分用的表后约 70 ms（开发机）。
//
//	go test -run xxx -bench ExtensionLookup .
func BenchmarkExtensionLookup(b *testing.B) {
	lib := &library{boothCache: map[string]*boothInfo{}, avatarsByID: map[string][]AvatarRef{}}
	lib.settings.SourceReviews = map[string]sourceReview{}
	var items []*Item
	for i := 0; i < 15000; i++ {
		it := &Item{ID: fmt.Sprintf("id%d", i), Title: fmt.Sprintf("Cute_Dress_Number%d_Maya_v1.%d", i, i%9), Dir: "A/B", Kind: "pair"}
		for f := 0; f < 4; f++ {
			it.Files = append(it.Files, FileEntry{Name: fmt.Sprintf("Cute_Dress_Number%d_part%d_Ver2.%d.zip", i, f, f), Ext: ".zip"})
		}
		items = append(items, it)
	}
	lib.index = &Index{Items: items}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		w := httptest.NewRecorder()
		lib.handleExtensionLookup(w, httptest.NewRequest("GET", "/api/extension/lookup?url=https://booth.pm/ja/items/1234567&name=Some+Cute+Dress+for+Shinano", nil), "normal")
		if w.Code != 200 {
			b.Fatal(w.Code, w.Body.String())
		}
	}
}
