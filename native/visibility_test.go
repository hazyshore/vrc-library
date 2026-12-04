package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamDetailCategoryVisibility(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "服装/通常/Coat.zip", "服装/通常/Coat.png", "服装/屏蔽/Hat.zip", "只有隐藏素材/Ｒ１８.zip", "标记成人/Dress.zip")
	lib := newTestLibrary(t, root)
	lib.settings.AdultDirs = []string{"0/标记成人"}
	lib.index.EmptyDirs = []string{"0/空分类/子类"}
	lib.tree = buildTree(lib.index)
	v := &visibility{streamer: true, blocked: []string{"0/服装/屏蔽"}}
	tree := lib.guestTree(v)
	for _, p := range []string{"0", "0/服装", "0/服装/通常", "0/服装/屏蔽", "0/只有隐藏素材", "0/标记成人", "0/空分类", "0/空分类/子类", "0/不存在"} {
		if got, want := lib.detailPathVisible(v, p), findNode(tree, p) != nil; got != want {
			t.Errorf("%s: visible=%v, tree=%v", p, got, want)
		}
	}
}

func TestLiveModeFiltersToolResults(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "未整理/Hoodie.zip", "未整理/lewdNSFW.zip", "未整理/全角Ｒ１８.zip",
		"常服/Coat.zip", "屏蔽/Special.zip")
	lib := newTestLibrary(t, root)
	item := findItem(t, lib, "Hoodie")
	lib.suggestions = map[string][]suggestion{item.ID: {
		{Path: "0/屏蔽", Name: "屏蔽"},
		{Path: "0/常服", Name: "常服", Why: []string{"像「Special」"}},
	}}
	admin := &account{Role: roleAdmin, Streamer: true, StreamDirs: []string{"0/屏蔽"}}
	get := func(handler http.HandlerFunc, path string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, admin))
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, result := range []string{
		get(lib.handleItems, "/api/items"),
		get(lib.handleItem, "/api/item?passive=1&id="+item.ID),
		get(lib.handleSuggestions, "/api/suggestions?dir=0/未整理"),
		get(lib.handleSources, "/api/sources?status=all"),
	} {
		if !strings.Contains(result, "Hoodie") || !strings.Contains(result, "0/常服") {
			t.Fatalf("visible material and suggestion missing: %s", result)
		}
		for _, hidden := range []string{"lewdNSFW", "全角Ｒ１８", "0/屏蔽", "Special"} {
			if strings.Contains(result, hidden) {
				t.Fatalf("live mode exposed %s: %s", hidden, result)
			}
		}
	}
}

// 访客：看不到成人内容（BOOTH R-18、标为成人内容的分类、手动标记）和屏蔽的分类；只能用浏览相关的接口。
func TestGuestVisibility(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"衣服/泳装/Bikini.zip", "衣服/泳装/Bikini.png", // BOOTH 标了 R-18
		"衣服/常服/Shirt.zip", "衣服/常服/Shirt.png",
		"衣服/情趣/Lace.zip", "衣服/情趣/Lace.png", // 在标为成人内容的分类里
		"饰品/Ring.zip", "饰品/Ring.png", // 访客屏蔽的大分类
		"头发/Twin.zip", "头发/Twin.png",
	)
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "visitor", "visitor-password", "guest")
	lib.accounts.update("visitor", func(a *account) error { a.Blocked = []string{"0/饰品"}; return nil })
	bikini := findItem(t, lib, "Bikini")
	lib.mu.Lock()
	bikini.Booth = "1234567"
	lib.boothCache["1234567"] = &boothInfo{Status: "ok", Adult: true}
	lib.settings.AdultDirs = []string{"0/衣服/情趣"}
	lib.mu.Unlock()
	twin := findItem(t, lib, "Twin")

	h := lib.routes()
	do := func(method, path, body, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		}
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	login := func(name, pass string) string {
		w := do("POST", "/api/login", `{"name":"`+name+`","password":"`+pass+`"}`, "")
		for _, c := range w.Result().Cookies() {
			if c.Name == sessionCookie {
				return c.Value
			}
		}
		t.Fatalf("%s 登录失败：%s", name, w.Body.String())
		return ""
	}
	boss, guest := login("boss", "boss-password"), login("visitor", "visitor-password")
	titles := func(cookie string) []string {
		var out struct {
			Items []struct {
				Title string `json:"title"`
				Adult bool   `json:"adult"`
			} `json:"items"`
		}
		json.Unmarshal(do("GET", "/api/items?limit=500", "", cookie).Body.Bytes(), &out)
		var list []string
		for _, it := range out.Items {
			s := it.Title
			if it.Adult {
				s += "(18+)"
			}
			list = append(list, s)
		}
		return list
	}
	all := strings.Join(titles(boss), ",")
	if !strings.Contains(all, "Bikini(18+)") || !strings.Contains(all, "Lace(18+)") || strings.Contains(all, "Shirt(18+)") || !strings.Contains(all, "Ring") {
		t.Fatalf("管理员看到全部，成人内容带 18+：%s", all)
	}
	if got := strings.Join(titles(guest), ","); strings.Contains(got, "Bikini") || strings.Contains(got, "Lace") || strings.Contains(got, "Ring") || !strings.Contains(got, "Shirt") || !strings.Contains(got, "Twin") {
		t.Fatalf("访客不应看到成人内容和屏蔽的分类：%s", got)
	}
	// 分类树：屏蔽的大分类不出现，数量只算看得到的
	var tree treeNode
	json.Unmarshal(do("GET", "/api/tree", "", guest).Body.Bytes(), &tree)
	treeJSON := do("GET", "/api/tree", "", guest).Body.String()
	if strings.Contains(treeJSON, "饰品") || tree.Count != 2 {
		t.Fatalf("访客的分类树不对：%d %s", tree.Count, treeJSON)
	}
	// 直接按 ID 要也不给：详情、缩略图、原文件
	if w := do("GET", "/api/item?id="+bikini.ID, "", guest); w.Code != 404 {
		t.Fatalf("访客不应能打开成人内容的详情：%d", w.Code)
	}
	if w := do("GET", "/thumb?id="+bikini.ID+"&n=Bikini.png", "", guest); w.Code != 404 {
		t.Fatalf("访客不应能看成人内容的缩略图：%d", w.Code)
	}
	if w := do("GET", "/api/item?id="+twin.ID, "", guest); w.Code != 200 || strings.Contains(w.Body.String(), root) {
		t.Fatalf("访客能看的素材详情应能打开，且不带 NAS 路径：%d", w.Code)
	}
	// 下载原文件默认关
	if w := do("GET", "/raw?id="+twin.ID+"&n=Twin.zip", "", guest); w.Code != 403 {
		t.Fatalf("访客默认不能下载原文件：%d", w.Code)
	}
	// 只能用浏览相关的接口
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/peek?dir=0"}, {"GET", "/api/moves"},
		{"POST", "/api/move"}, {"POST", "/api/adult"}, {"POST", "/api/settings"}, {"GET", "/api/activity"},
	} {
		if w := do(c.method, c.path, "{}", guest); w.Code != 403 {
			t.Fatalf("访客不应能用 %s %s：%d", c.method, c.path, w.Code)
		}
	}
	// 标签页对访客开放，但只按看得到的素材统计
	for _, p := range []string{"/api/tags", "/api/shops", "/api/gap"} {
		if w := do("GET", p, "", guest); w.Code != 200 {
			t.Fatalf("访客应能打开标签页 %s：%d", p, w.Code)
		}
	}
	if w := do("GET", "/api/tags", "", guest); !strings.Contains(w.Body.String(), `"total":2`) {
		t.Fatalf("访客的标签页总数只算看得到的：%s", w.Body.String())
	}
	if w := do("GET", "/api/state", "", guest); w.Code != 200 || strings.Contains(w.Body.String(), root) || !strings.Contains(w.Body.String(), `"count":2`) {
		t.Fatalf("访客的状态不应带 NAS 路径，数量只算看得到的：%s", w.Body.String())
	}
	if w := do("POST", "/api/favorite", `{"id":"`+bikini.ID+`","on":true}`, guest); w.Code != 404 {
		t.Fatalf("访客不应能收藏看不到的素材：%d", w.Code)
	}
	// 手动标为「不是成人内容」后，访客能看到
	if w := do("POST", "/api/me", `{"streamer":true,"streamDirs":["0/衣服/常服","0/头发"]}`, boss); w.Code != 200 {
		t.Fatalf("enable streamer: %d %s", w.Code, w.Body.String())
	}
	if got := strings.Join(titles(boss), ","); got != "Ring" {
		t.Fatalf("streamer should hide R18 and selected subtrees: %s", got)
	}
	if got := strings.Join(titles(guest), ","); !strings.Contains(got, "Twin") {
		t.Fatalf("another account's streamer mode changed guest visibility: %s", got)
	}
	for _, path := range []string{"/api/item?id=" + bikini.ID, "/thumb?id=" + twin.ID + "&n=Twin.png", "/raw?id=" + twin.ID + "&n=Twin.zip"} {
		if w := do("GET", path, "", boss); w.Code != 404 {
			t.Fatalf("%s still visible in streamer mode: %d", path, w.Code)
		}
	}
	if w := do("GET", "/api/tree?streamerFolders=1", "", boss); !strings.Contains(w.Body.String(), "常服") || strings.Contains(w.Body.String(), "coverId") {
		t.Fatalf("picker must allow unblocking without showing thumbnails: %s", w.Body.String())
	}
	if w := do("POST", "/api/me", `{"streamer":false}`, boss); w.Code != 200 || !strings.Contains(w.Body.String(), "常服") || !strings.Contains(strings.Join(titles(boss), ","), "Bikini") {
		t.Fatal("disabling streamer mode should restore the library and remember selections")
	}
	for _, on := range []string{"true", "false"} {
		do("POST", "/api/me", `{"streamer":`+on+`,"streamDirs":[]}`, guest)
		if strings.Contains(strings.Join(titles(guest), ","), "Ring") || strings.Contains(do("GET", "/api/tree?streamerFolders=1", "", guest).Body.String(), "饰品") {
			t.Fatal("personal settings must preserve guest restrictions")
		}
	}
	if w := do("POST", "/api/adult", `{"ids":["`+bikini.ID+`"],"mark":"safe"}`, boss); w.Code != 200 {
		t.Fatalf("标记失败：%d %s", w.Code, w.Body.String())
	}
	if got := strings.Join(titles(guest), ","); !strings.Contains(got, "Bikini") {
		t.Fatalf("标为非成人内容后访客应能看到：%s", got)
	}
	// 管理员设置访客的屏蔽分类、成人内容的分类
	if w := do("POST", "/api/accounts", `{"action":"blocked","name":"visitor","blocked":["0/头发","0/饰品"]}`, boss); w.Code != 200 {
		t.Fatalf("设置屏蔽分类失败：%d %s", w.Code, w.Body.String())
	}
	if got := strings.Join(titles(guest), ","); strings.Contains(got, "Twin") {
		t.Fatalf("新屏蔽的分类应立即生效：%s", got)
	}
	if w := do("POST", "/api/accounts", `{"action":"blocked","name":"boss","blocked":["0/头发"]}`, boss); w.Code != 400 {
		t.Fatal("只有访客账号能设置屏蔽分类")
	}
	if w := do("POST", "/api/adult", `{"dirs":["0/衣服/常服"]}`, boss); w.Code != 200 {
		t.Fatalf("设置成人内容的分类失败：%d", w.Code)
	}
	if got := strings.Join(titles(guest), ","); strings.Contains(got, "Shirt") {
		t.Fatalf("新标为成人内容的分类应对访客隐藏：%s", got)
	}
	// 访客不能自己改密码；管理员可以重置
	if w := do("POST", "/api/me", `{"oldPassword":"visitor-password","newPassword":"changed-123"}`, guest); w.Code != 403 {
		t.Fatalf("访客不应能自己改密码：%d", w.Code)
	}
	if w := do("POST", "/api/accounts", `{"action":"reset","name":"visitor","password":"reset-by-admin"}`, boss); w.Code != 200 {
		t.Fatalf("管理员应能重置访客密码：%d %s", w.Code, w.Body.String())
	}
	// 管理员可以给访客开下载
	lib.accounts.update("visitor", func(a *account) error { a.Perms = map[string]bool{permDownload: true, permOrganize: true}; return nil })
	if u := lib.accounts.userByName("visitor"); !u.can(permDownload) || u.can(permOrganize) {
		t.Fatal("访客只可能有下载权限")
	}
}
