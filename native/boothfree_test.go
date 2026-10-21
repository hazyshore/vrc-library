package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 免费商品：只取价格为 0 的版本的文件；下载带版本号和登录 Cookie；下载前记进自己的清单
func TestBoothFree(t *testing.T) {
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	cookie := strings.Repeat("freecookie", 3)
	var gotLink string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ja/items/777.json":
			fmt.Fprint(w, `{"name":"【Free】Mermaid Suit","price":"¥ 0","shop":{"name":"Yaoki"},
				"images":[{"original":"https://booth.pximg.net/c/a.jpg"}],
				"variations":[
					{"price":0,"downloadable":{"musics":[],"no_musics":[
						{"name":"Suit_v1.0.zip","file_size":"44.5 MB","url":"https://booth.pm/downloadables/8001?variation_id=55"},
						{"name":"UV.zip","file_size":"4.77 MB","url":"https://booth.pm/downloadables/8002?variation_id=55"}]}},
					{"price":500,"downloadable":null}]}`)
		case "/ja/items/778.json":
			fmt.Fprint(w, `{"name":"Paid","price":"¥ 1,000","variations":[{"price":1000,"downloadable":null}]}`)
		case "/downloadables/8002":
			w.Header().Set("Content-Type", "application/zip")
			fmt.Fprint(w, "PK-uv")
		case "/downloadables/8001":
			if !strings.Contains(r.Header.Get("Cookie"), cookie) {
				http.Redirect(w, r, "/users/sign_in", http.StatusFound)
				return
			}
			gotLink = r.URL.RequestURI()
			w.Header().Set("Content-Type", "application/zip")
			fmt.Fprint(w, "PK-suit")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldD, oldF, oldR := ownedDownloadBase, ownedFill, ownedRescan
	ownedDownloadBase = srv.URL
	ownedFill, ownedRescan = func(*library, []*Item) {}, func(*library) {}
	defer func() { ownedDownloadBase, ownedFill, ownedRescan = oldD, oldF, oldR }()
	resetOwnedState()
	defer resetOwnedState()

	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "未整理"), 0o755)
	lib := newTestLibrary(t, root)
	const u = "boss"

	it, err := lib.freeLookup(u, "777")
	if err != nil || len(it.Files) != 2 || it.Paid != 1 || it.Files[0].Variation != "55" || it.Files[0].Size != "44.5 MB" || it.Shop != "Yaoki" {
		t.Fatalf("应读到两个免费文件、一个收费版本：%+v %v", it, err)
	}
	if v := it.Variations; len(v) != 2 || v[0].Price != 0 || len(v[0].Files) != 2 || v[1].Price != 500 || len(it.Images) != 1 {
		t.Fatalf("档位和图片不对：%+v %+v", it.Variations, it.Images)
	}
	if paid, err := lib.freeLookup(u, "778"); err != nil || len(paid.Files) != 0 {
		t.Fatalf("收费商品没有免费文件：%+v %v", paid, err)
	}
	if _, err := lib.queueBoothFree(u, "778", nil); err == nil {
		t.Fatal("没有免费文件时应拒绝")
	}
	if _, err := lib.freeLookup(u, "999"); err == nil || !strings.Contains(err.Error(), "没有这个商品") {
		t.Fatalf("不存在的商品应说明：%v", err)
	}

	if _, err := lib.queueBoothFree(u, "777", []string{"8001"}); err == nil {
		t.Fatal("没连 BOOTH 账号时应拒绝")
	}
	lib.setBoothAccount(u, func(a *boothAccount) { a.Cookie, a.Target = cookie, "0/未整理" })
	if n, err := lib.queueBoothFree(u, "777", []string{"8001"}); err != nil || n != 1 {
		t.Fatalf("应排进 1 个：%d %v", n, err)
	}
	waitOwnedDownloads(t)
	if gotLink != "/downloadables/8001?variation_id=55" {
		t.Fatalf("下载链接应带版本号：%q", gotLink)
	}
	if data, err := os.ReadFile(filepath.Join(root, "未整理", "【Free】Mermaid Suit", "Suit_v1.0.zip")); err != nil || string(data) != "PK-suit" {
		t.Fatalf("应下载到商品名文件夹：%v %+v", err, *boothDL.list[0])
	}
	// 再下第二个：同一个商品文件夹；有下载说明，重新扫描后整个文件夹算一个素材，并按第一个压缩包绑到这个商品
	if n, err := lib.queueBoothFree(u, "777", []string{"8002"}); err != nil || n != 1 {
		t.Fatalf("第二个应排进：%d %v", n, err)
	}
	waitOwnedDownloads(t)
	note, _ := os.ReadFile(filepath.Join(root, "未整理", "【Free】Mermaid Suit", "下载说明.txt"))
	if !strings.Contains(string(note), "https://booth.pm/ja/items/777") {
		t.Fatalf("应写下载说明：%q", note)
	}
	var folder []*Item
	for _, item := range newTestLibrary(t, root).index.Items {
		if strings.Contains(item.Base, "Mermaid") {
			folder = append(folder, item)
		}
	}
	if len(folder) != 1 || folder[0].Kind != "folder" || len(folder[0].Files) != 2 || lib.settings.BoothBinds[bindKey(folder[0])] != "777" {
		t.Fatalf("商品文件夹应算一个素材：%d %+v", len(folder), *folder[0])
	}
	// 换个位置再下：存到新选的分类里，并记成默认；不存在的文件夹不行
	if err := lib.setOwnedTarget(u, "0/没有这个"); err == nil {
		t.Fatal("不存在的文件夹应拒绝")
	}
	os.MkdirAll(filepath.Join(root, "Clothes"), 0o755)
	if err := lib.setOwnedTarget(u, "0/Clothes"); err != nil {
		t.Fatal(err)
	}
	lib.queueBoothFree(u, "777", []string{"8001"})
	waitOwnedDownloads(t)
	if _, err := os.Stat(filepath.Join(root, "Clothes", "【Free】Mermaid Suit", "Suit_v1.0.zip")); err != nil || lib.boothAccount(u).Target != "0/Clothes" {
		t.Fatalf("应下载到新选的位置：%v %q", err, lib.boothAccount(u).Target)
	}
	saved := lib.boothOwnedItems(u).Items
	if len(saved) != 1 || saved[0].ID != "777" || saved[0].Kinds[0] != "free" || len(saved[0].Files) != 2 {
		t.Fatalf("下载前应记进清单：%+v", saved)
	}
	// 再记一次：不重复
	lib.addOwnedItem(u, it.boothOwned)
	if n := len(lib.boothOwnedItems(u).Items); n != 1 {
		t.Fatalf("同一个商品只记一条：%d", n)
	}
}

// 浏览免费商品：只列价格为 0 的卡片，读出总件数和页数；自己领过的、库里有的标出来；同一页不重复读
func TestBrowseFree(t *testing.T) {
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	card := func(id, price, title string) string {
		return `<li class="item-card l-card" data-product-id="` + id + `" data-product-price="` + price + `"><img data-original="https://booth.pximg.net/c/300x300/i/` + id + `/a.jpg">` +
			`<a class="item-card__title-anchor--multiline nav" href="https://booth.pm/ja/items/` + id + `">` + title + `</a><div class="item-card__shop-name">Shop ` + id + `</div></li>`
	}
	hits := 0
	var query, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		query, path = r.URL.RawQuery, r.URL.EscapedPath()
		fmt.Fprint(w, `<div>1,234件</div><ul>`+card("101", "0", "Free &amp; Cute")+card("102", "500", "Paid")+card("103", "0", "Mine")+
			`</ul><a href="/ja/browse/x?page=2&amp;max_price=0">2</a><a href="/ja/browse/x?max_price=0&amp;page=21">21</a>`)
	}))
	defer srv.Close()
	oldD := ownedDownloadBase
	ownedDownloadBase = srv.URL
	defer func() { ownedDownloadBase = oldD }()
	resetOwnedState()
	defer resetOwnedState()
	freeListCache.Lock()
	freeListCache.pages = map[string]freeListCached{}
	freeListCache.Unlock()

	root := t.TempDir()
	touch(t, root, "Clothes/Mine/Mine.zip", "Clothes/Mine/a.png")
	lib := newTestLibrary(t, root)
	for _, item := range lib.index.Items {
		item.Booth = "103"
	}
	lib.addOwnedItem("boss", boothOwned{ID: "101", Title: "Free & Cute", Kinds: []string{"free"}, Files: []boothOwnedFile{}})

	p, err := lib.browseFree("boss", nil, "3D衣装", "水着", "new", "", 2)
	if err != nil || len(p.Cards) != 2 || p.Total != 1234 || p.Pages != 21 {
		t.Fatalf("应只有两个免费卡片、1234 件、21 页：%+v %v", p, err)
	}
	if c := p.Cards[0]; c.Name != "Free & Cute" || !c.Owned || c.Have || c.Shop != "Shop 101" || !strings.HasSuffix(c.Thumb, "/101/a.jpg") {
		t.Fatalf("第一张卡片不对：%+v", c)
	}
	if !p.Cards[1].Have || p.Cards[1].Owned {
		t.Fatalf("库里有的应标出：%+v", p.Cards[1])
	}
	for _, want := range []string{"max_price=0", "tags%5B%5D=VRChat", "sort=new", "page=2", "q=%E6%B0%B4%E7%9D%80"} {
		if !strings.Contains(query, want) {
			t.Fatalf("列表地址缺 %s：%s", want, query)
		}
	}
	lib.browseFree("boss", nil, "3D衣装", "水着", "new", "", 2)
	if hits != 1 {
		t.Fatalf("同一页 10 分钟内不应重复读：%d", hits)
	}
	if _, err := lib.browseFree("boss", nil, "../admin", "", "", "", 1); err == nil {
		t.Fatal("未知分类应拒绝")
	}

	// 部分免费：不限价格、搜「無料 关键词」；价格不是 0 的只留标题写着無料 / Free 的（免费更新不算）
	p, err = lib.browseFree("boss", nil, "", "水着", "new", "muryo", 1)
	// 不选分类时关键词放在 /ja/search/<词> 里（/ja/items?q= 会被 BOOTH 跳转并丢掉页码）
	if err != nil || strings.Contains(query, "max_price") || strings.Contains(query, "q=") || path != "/ja/search/%E7%84%A1%E6%96%99%20%E6%B0%B4%E7%9D%80" {
		t.Fatalf("部分免费的地址不对：%s ? %s %v", path, query, err)
	}
	lib.browseFree("boss", nil, "", "水着", "new", "muryo", 3)
	if !strings.Contains(query, "page=3") {
		t.Fatalf("搜索地址也要带页码：%s", query)
	}
	if len(p.Cards) != 2 {
		t.Fatalf("标题没写無料的收费商品不列：%+v", p.Cards)
	}
	if p := parseFreePage(`<title>2ページ目 - 水着に関する人気の同人グッズ161点を通販できる!</title><b>対象商品 161 件</b>`, false); p.Total != 161 {
		t.Fatalf("第 2 页以后的总数写法（带空格）也要认：%d", p.Total)
	}
	got := parseFreePage(card("201", "300", "【しなの1日無料！】Cubea°EYE")+card("202", "500", "無料アップデート対応 Hair")+card("203", "200", "【FREEあり】Pose")+card("204", "0", "Plain"), true)
	if len(got.Cards) != 3 || got.Cards[0].Price != "¥ 300~" || got.Cards[1].ID != "203" || got.Cards[2].Price != "" {
		t.Fatalf("部分免费的卡片筛选不对：%+v", got.Cards)
	}
}
