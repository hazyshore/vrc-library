package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ownedCard：和 BOOTH「已购资料库」页面里一个商品的写法一样（按 2026-10 保存的真实页面精简）。
func ownedCard(id, title, shop string, files ...[2]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="bg-white p-16 desktop:rounded-8"><div class="flex gap-8"><a target="_blank" href="https://booth.pm/zh-cn/items/%s"><img class="l-library-item-thumbnail" src="https://booth.pximg.net/x/i/%s/a_base_resized.jpg" width="80"></a>`, id, id)
	fmt.Fprintf(&b, `<div><a href="https://booth.pm/zh-cn/items/%s"><div class="text-text-default font-bold text-16 mb-8 break-all">%s</div></a>`, id, title)
	fmt.Fprintf(&b, `<a href="https://x.booth.pm/"><img alt="s"><div class="text-14 text-text-gray600 break-all">%s</div></a></div></div>`, shop)
	for _, f := range files {
		fmt.Fprintf(&b, `<div class="mt-16"><div class="min-w-0"><div class="text-14">%s</div></div><div class="js-download-button" data-href="https://booth.pm/downloadables/%s" data-label="Download"></div></div>`, f[0], f[1])
	}
	b.WriteString(`</div>`)
	return b.String()
}

func ownedPageHTML(path string, last int, cards ...string) string {
	links := ""
	for p := 1; p <= last; p++ {
		links += fmt.Sprintf(`<a href="https://accounts.booth.pm/library%s?page=%d">%d</a>`, path, p, p)
	}
	return `<html><body><div class="w-full">` + strings.Join(cards, "") + links + `</div></body></html>`
}

func TestParseBoothSession(t *testing.T) {
	value := strings.Repeat("Ab1%2F", 8)
	for in, ok := range map[string]bool{
		value: true,
		"Cookie: a=1; " + boothSessionName + "=" + value + "; b=2": true,
		boothSessionName + "=" + value:                             true,
		"short":                                                    false,
		"has space " + value:                                       false,
	} {
		got, err := parseBoothSession(in)
		if (err == nil) != ok || ok && got != value {
			t.Errorf("%q → %q %v", in, got, err)
		}
	}
}

func TestParseBoothOwned(t *testing.T) {
	page := ownedPageHTML("", 3,
		ownedCard("111", "Cute &amp; Dress", "Shop A", [2]string{"Cute_Dress_v1.zip", "9001"}, [2]string{"Cute_Dress_v2.zip", "9002"}),
		ownedCard("222", "Hair", "Shop B", [2]string{"Hair.zip", "9003"}))
	items, last := parseBoothOwned(page, "purchase", "")
	if len(items) != 2 || last != 3 {
		t.Fatalf("应解析出 2 个商品、3 页：%d %d", len(items), last)
	}
	a := items[0]
	if a.ID != "111" || a.Title != "Cute & Dress" || a.Shop != "Shop A" || len(a.Files) != 2 || a.Files[1].ID != "9002" || a.Files[1].Name != "Cute_Dress_v2.zip" || !strings.HasPrefix(a.Thumb, "https://booth.pximg.net/") {
		t.Fatalf("字段不对：%+v", a)
	}
	// 礼物页的分页链接不算已购的页数
	if _, last := parseBoothOwned(ownedPageHTML("/gifts", 5), "purchase", ""); last != 1 {
		t.Fatalf("不同列表的分页混了：%d", last)
	}
}

// 全流程：读取三个列表（分页、合并同一商品）→ 按文件名对上库里的压缩包 → 绑定 → 下载缺的到 NAS。
func TestBoothOwnedFlow(t *testing.T) {
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	cookie := strings.Repeat("goodcookie", 3)
	var downloads int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), boothSessionName+"="+cookie) {
			http.Redirect(w, r, "/users/sign_in", http.StatusFound)
			return
		}
		page := r.URL.Query().Get("page")
		switch {
		// 已购页不带分页链接（真实 BOOTH 的写法可能和保存下来的不一样）：也要一页页往后读到空页
		case r.URL.Path == "/library" && page == "1":
			fmt.Fprint(w, ownedPageHTML("", 0, ownedCard("111", "Cute Dress", "Shop A", [2]string{"Cute_Dress_v1.zip", "9001"})))
		case r.URL.Path == "/library" && page == "2":
			fmt.Fprint(w, ownedPageHTML("", 0, ownedCard("222", "Missing Hair", "Shop B", [2]string{"Missing_Hair.zip", "9003"})))
		case r.URL.Path == "/library/free_downloads":
			// 页码超出后一直给同一页（有的网站这样）：不能一直读下去；商品没有可下载文件也要能显示
			fmt.Fprint(w, ownedPageHTML("/free_downloads", 0, ownedCard("333", "External Link Item", "Shop C")))
		case r.URL.Path == "/library/gifts" && page == "1":
			// 礼物里也有 111：合并来源和文件
			fmt.Fprint(w, ownedPageHTML("/gifts", 1, ownedCard("111", "Cute Dress", "Shop A", [2]string{"Cute_Dress_v2.zip", "9002"})))
		case strings.HasPrefix(r.URL.Path, "/library"):
			fmt.Fprint(w, ownedPageHTML("", 1))
		case r.URL.Path == "/downloadables/9003":
			downloads++
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="Missing_Hair.zip"`)
			fmt.Fprint(w, "PK-fake-zip-content")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldA, oldD, oldF, oldR := ownedAccountsBase, ownedDownloadBase, ownedFill, ownedRescan
	ownedAccountsBase, ownedDownloadBase = srv.URL, srv.URL
	filled, rescans := 0, 0
	ownedFill = func(*library, []*Item) { filled++ }
	ownedRescan = func(*library) { rescans++ }
	defer func() { ownedAccountsBase, ownedDownloadBase, ownedFill, ownedRescan = oldA, oldD, oldF, oldR }()
	resetOwnedState()
	defer resetOwnedState()

	root := t.TempDir()
	touch(t, root, "Clothes/Cute Dress/Cute_Dress_v1.zip", "Clothes/Cute Dress/a.png")
	os.MkdirAll(filepath.Join(root, "未整理"), 0o755)
	lib := newTestLibrary(t, root)
	local := findItem(t, lib, "Cute Dress")
	const u = "boss"

	// Cookie 不对：读取失败、保留上次（空）清单，并说明登录失效
	lib.setBoothAccount(u, func(a *boothAccount) { a.Cookie = strings.Repeat("badcookie0", 3) })
	lib.startBoothOwnedSync(u)
	waitOwnedSync(t, u)
	if a := lib.boothAccount(u); a.OK || !strings.Contains(a.Error, "登录已失效") || len(lib.boothOwnedItems(u).Items) != 0 {
		t.Fatalf("Cookie 不对应说明登录失效：%+v", a)
	}

	lib.setBoothAccount(u, func(a *boothAccount) { a.Cookie = cookie })
	revision := lib.catalogRevision.Load()
	lib.startBoothOwnedSync(u)
	waitOwnedSync(t, u)
	saved := lib.boothOwnedItems(u)
	if len(saved.Items) != 3 || len(saved.Items[0].Files) != 2 || strings.Join(saved.Items[0].Kinds, ",") != "purchase,gift" || !lib.boothAccount(u).OK {
		t.Fatalf("应读完两页、合并礼物、免费下载只读一次：%+v", saved)
	}
	if lib.catalogRevision.Load() <= revision {
		t.Fatal("同步完成后应通知打开的素材列表刷新已购状态")
	}

	m := lib.queryMatcher()
	lib.mu.RLock()
	views := lib.boothOwnedViews(saved.Items, m, nil)
	lib.mu.RUnlock()
	if views[0].Status != "match" || !views[0].Files[0].Have || views[0].Files[1].Have || views[1].Status != "missing" {
		t.Fatalf("对应关系不对：%+v", views)
	}
	if views[2].Files == nil || len(views[2].Files) != 0 {
		t.Fatal("没有文件的商品也要给空数组（null 会让页面出错）")
	}

	bound, err := lib.bindOwned(u, nil, []string{"111", "222"})
	if err != nil || len(bound) != 1 || local.Booth != "111" || lib.settings.BoothBinds[bindKey(local)] != "111" {
		t.Fatalf("文件名对上的应绑定：%v %v %q", bound, err, local.Booth)
	}
	time.Sleep(50 * time.Millisecond)
	if filled != 1 {
		t.Fatal("绑定后应补资料")
	}

	// 下载：没选位置不行；选了以后存到「位置/商品名/文件名」，并按压缩包绑定商品号
	if _, err := lib.queueBoothDownloads(u, []string{"9003"}); err == nil {
		t.Fatal("没选下载位置时应拒绝")
	}
	lib.setBoothAccount(u, func(a *boothAccount) { a.Target = "0/未整理" })
	if n, err := lib.queueBoothDownloads(u, []string{"9003", "9003", "unknown"}); err != nil || n != 1 {
		t.Fatalf("应排进 1 个：%d %v", n, err)
	}
	waitOwnedDownloads(t)
	dest := filepath.Join(root, "未整理", "Missing Hair", "Missing_Hair.zip")
	if data, err := os.ReadFile(dest); err != nil || string(data) != "PK-fake-zip-content" {
		t.Fatalf("应下载到 %s：%v", dest, err)
	}
	if lib.settings.BoothBinds[strings.ToLower("Missing_Hair.zip")+"\x0019"] != "222" || rescans != 1 {
		t.Fatalf("下载后应绑定并入库扫描：%v %d", lib.settings.BoothBinds, rescans)
	}
	// 再下一次：同名同大小，跳过
	lib.queueBoothDownloads(u, []string{"9003"})
	waitOwnedDownloads(t)
	if boothDL.list[len(boothDL.list)-1].Status != "skipped" || downloads != 2 {
		t.Fatalf("已有同名同大小的应跳过：%+v", *boothDL.list[len(boothDL.list)-1])
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "未整理", "Missing Hair")); len(entries) != 2 { // 压缩包 + 下载说明.txt
		t.Fatalf("不应多出副本：%d", len(entries))
	}
}

// 「Manuka.zip」这种只有模型名的文件，别的全套衣服里也有：光凭文件名不能算，还要标题像
func TestOwnedGenericNames(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"Single/Manuka/Pacha Party/Manuka.zip", "Single/Manuka/Pacha Party/LIME.zip", // 别的商品
		"Clothes/純白のシュガー Kikyo/Kikyo.zip",                                   // 就是这个商品（文件名通用，但标题对得上）
		"Tools/Cosmic_Springjoint_by_Raivo/Cosmic_Springjoint_by_Raivo.zip") // 文件名够特别，不看标题
	lib := newTestLibrary(t, root)
	lib.singleNames = []string{"Manuka", "Lime", "Kikyo"}
	items := []boothOwned{
		{ID: "1", Title: "【10アバター対応】純白のシュガー❤ (Full Set フルセット)", Files: []boothOwnedFile{{ID: "a", Name: "Kikyo.zip"}, {ID: "b", Name: "Manuka.zip"}, {ID: "c", Name: "LIME.zip"}}},
		{ID: "2", Title: "【Unity/VRChat】Cosmic Springjoint by Raivo", Files: []boothOwnedFile{{ID: "d", Name: "Cosmic_Springjoint_by_Raivo.zip"}}},
	}
	m := lib.queryMatcher()
	lib.mu.RLock()
	views := lib.boothOwnedViews(items, m, nil)
	lib.mu.RUnlock()
	sugar := views[0]
	if sugar.Status != "match" || len(sugar.Local) != 1 || sugar.Local[0].Title != "Kikyo" {
		t.Fatalf("只应对上标题相同的素材，不能把别的商品里的 Manuka.zip 算进来：%+v", sugar.Local)
	}
	if !sugar.Files[0].Have || sugar.Files[1].Have || sugar.Files[2].Have {
		t.Fatalf("别的商品里的同名通用文件不算「库里有」：%+v", sugar.Files)
	}
	if views[1].Status != "match" || len(views[1].Local) != 1 {
		t.Fatalf("特别的文件名应直接对上：%+v", views[1])
	}
	// 文件名够特别，但对上的素材已经绑着别的商品、标题也不像：是那个商品自己的文件（同一家店每个商品都附的包），不算「库里有」
	touch(t, root, "Clothes/Ocean Diver/Shop_Common_Pack.zip", "Clothes/Ocean Diver/a.png", "Clothes/Mermaid Suit Old/Mermaid_Suit_Body.zip", "Clothes/Mermaid Suit Old/b.png")
	lib = newTestLibrary(t, root)
	for _, item := range lib.index.Items {
		if item.Title == "Ocean Diver" || item.Title == "Mermaid Suit Old" {
			item.Booth = "500"
		}
	}
	m = lib.queryMatcher()
	lib.mu.RLock()
	views = lib.boothOwnedViews([]boothOwned{{ID: "3", Title: "Mermaid Suit", Files: []boothOwnedFile{{ID: "e", Name: "Shop_Common_Pack.zip"}, {ID: "f", Name: "Mermaid_Suit_Body.zip"}}}}, m, nil)
	lib.mu.RUnlock()
	if v := views[0]; v.Files[0].Have || !v.Files[1].Have || v.Status != "other" || len(v.Local) != 1 {
		t.Fatalf("绑着别的商品、标题不像的同名文件不算；标题像的标「绑着别的商品」：%+v", v)
	}
	for name, generic := range map[string]bool{"Manuka.zip": true, "LIME_v1.2.zip": true, "Texture.zip": true, "Body_Kikyo.unitypackage": true,
		"Moonlight_Dress_1.0.3.zip": false, "Manuka_Pussy.zip": false, "Hoodie.7z.001": false, "a1.zip": true,
		"Ring_V03.zip":          true, // 去掉版本号只剩「Ring」：太常见，要再看标题
		"SetUpIntroduction.zip": true, "導入説明書.zip": true, "MissionMermaidenSuit_v1.0.zip": false} {
		if got := ownedGenericName(name, m); got != generic {
			t.Errorf("%s：通用=%v，期望 %v", name, got, generic)
		}
	}
}

// 按账号隔离：各自的 Cookie、清单、下载记录互相看不到；访客不能用；绑定 / 下载按权限
func TestBoothOwnedPerAccount(t *testing.T) {
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Cookie"), "membercookie") && r.URL.Path == "/library" && r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, ownedPageHTML("", 0, ownedCard("555", "Member Item", "Shop", [2]string{"Member_Item.zip", "7001"})))
			return
		}
		fmt.Fprint(w, ownedPageHTML("", 0))
	}))
	defer srv.Close()
	oldA := ownedAccountsBase
	ownedAccountsBase = srv.URL
	defer func() { ownedAccountsBase = oldA }()
	resetOwnedState()
	defer resetOwnedState()

	lib := extensionFixture(t) // 管理员 boss、成员 member（默认没有上传权限）、访客 guest
	legacy := `{"cookie":"` + strings.Repeat("admincookie", 3) + `","target":"0/A"}`
	os.WriteFile(lib.dataPath("booth-account.json"), []byte(legacy), 0o600)

	if w := extensionCall(t, lib, roleGuest, "/api/booth-owned"); w.Code != 403 {
		t.Fatalf("访客不能用：%d", w.Code)
	}
	memberCookie := strings.Repeat("membercookie", 3)
	if w := extensionPost(t, lib, roleMember, "/api/booth-owned", `{"action":"cookie","cookie":"`+memberCookie+`"}`); w.Code != 200 || strings.Contains(w.Body.String(), memberCookie) {
		t.Fatalf("成员能连自己的账号，响应里不能带 Cookie：%d %s", w.Code, w.Body.String())
	}
	waitOwnedSync(t, roleMember)
	member := extensionCall(t, lib, roleMember, "/api/booth-owned").Body.String()
	if !strings.Contains(member, `"hasCookie":true`) || !strings.Contains(member, "Member Item") || !strings.Contains(member, `"canDownload":false`) {
		t.Fatalf("成员应看到自己的清单：%s", member)
	}
	// 管理员第一次打开：接过升级前的那一份；看不到成员的清单
	admin := extensionCall(t, lib, "boss", "/api/booth-owned").Body.String()
	if strings.Contains(admin, "Member Item") || !strings.Contains(admin, `"target":"0/A"`) || lib.boothAccount("boss").Cookie != strings.Repeat("admincookie", 3) {
		t.Fatalf("管理员应接过旧的一份、看不到成员的：%s", admin)
	}
	if fileExistsPath(lib.dataPath("booth-account.json")) || lib.boothAccount(roleMember).Cookie != memberCookie {
		t.Fatal("旧文件应归掉，成员的不受影响")
	}
	// 权限：成员默认没有上传权限，不能选下载位置、不能下载；绑定照常（有 BOOTH 绑定权限）
	for _, body := range []string{`{"action":"download","files":["7001"]}`, `{"action":"download","files":["7001"],"existing":true}`, `{"action":"free-download","url":"777","existing":true}`, `{"action":"target","target":"0/A"}`} {
		if w := extensionPost(t, lib, roleMember, "/api/booth-owned", body); w.Code != 403 {
			t.Fatalf("没有上传权限：%s → %d", body, w.Code)
		}
	}
	if w := extensionPost(t, lib, roleMember, "/api/booth-owned", `{"action":"bind","ids":["555"]}`); w.Code != 200 {
		t.Fatalf("绑定：%d %s", w.Code, w.Body.String())
	}
	// 下载记录只给排的人看；一个账号停止不影响别人
	boothDL.Lock()
	boothDL.list = []*boothDownload{{User: roleMember, File: "1", Name: "m.zip", Status: "queued"}, {User: "boss", File: "2", Name: "b.zip", Status: "queued"}}
	boothDL.Unlock()
	if body := extensionCall(t, lib, "boss", "/api/booth-owned").Body.String(); strings.Contains(body, "m.zip") || !strings.Contains(body, "b.zip") {
		t.Fatalf("下载记录要隔离：%s", body)
	}
	extensionPost(t, lib, roleMember, "/api/booth-owned", `{"action":"stop"}`)
	boothDL.Lock()
	m, b := boothDL.list[0].Status, boothDL.list[1].Status
	boothDL.list = nil
	boothDL.Unlock()
	if m != "failed" || b != "queued" {
		t.Fatalf("停止只停自己的：%s %s", m, b)
	}
	// 断开只删自己的
	extensionPost(t, lib, roleMember, "/api/booth-owned", `{"action":"cookie","cookie":""}`)
	if lib.boothAccount(roleMember).Cookie != "" || lib.boothAccount("boss").Cookie == "" {
		t.Fatal("断开只影响自己")
	}
}

func resetOwnedState() {
	boothAcct.Lock()
	boothAcct.loaded, boothAcct.all = false, nil
	boothAcct.Unlock()
	boothOwnedState.Lock()
	boothOwnedState.users = map[string]*ownedUserState{}
	boothOwnedState.Unlock()
	boothDL.Lock()
	boothDL.list = nil
	boothDL.Unlock()
}

func waitOwnedSync(t *testing.T, user string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		boothOwnedState.Lock()
		running := ownedState(user).running
		boothOwnedState.Unlock()
		if !running {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("读取已购超时")
}

func waitOwnedDownloads(t *testing.T) {
	t.Helper()
	for i := 0; i < 300; i++ {
		boothDL.Lock()
		running := boothDL.running
		boothDL.Unlock()
		if !running {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("下载超时")
}
