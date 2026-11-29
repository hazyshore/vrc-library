package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type botTest struct {
	t    *testing.T
	lib  *library
	h    http.Handler
	root string
}

func newBotTest(t *testing.T) *botTest {
	t.Helper()
	root := t.TempDir()
	touch(t, root, "Clothes/Maya Dress/Maya_Dress.zip", "Clothes/Maya Dress/a.png",
		"Clothes/Two Files/One.zip", "Clothes/Two Files/Two.zip", "Clothes/Two Files/b.png",
		"Adult/Hot/Hot.zip", "Secret/Hidden/Hidden.zip", "Single/Airi/Airi_Hair.zip")
	os.WriteFile(filepath.Join(root, "Clothes", "Maya Dress", "Maya_Dress.zip"), []byte("PK-maya-dress-content"), 0o644)
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	lib.accounts.adminAction("boss", "create", "peek", "peek-password", "guest")
	lib.accounts.update("peek", func(a *account) error { a.Blocked = []string{"0/Secret"}; return nil })
	lib.bot = loadBotStore(filepath.Join(t.TempDir(), "bot.json"))
	lib.activity = loadActivity(filepath.Join(t.TempDir(), "activity.json"))
	lib.settings.AdultDirs = []string{"0/Adult"}
	lib.avatarsByID = map[string][]AvatarRef{}
	for _, item := range lib.index.Items {
		if strings.Contains(item.Title, "Maya") {
			lib.avatarsByID[item.ID] = []AvatarRef{{Name: "Maya"}}
		}
	}
	return &botTest{t: t, lib: lib, h: lib.routes(), root: root}
}

func (b *botTest) token(user string, scopes ...string) string {
	b.t.Helper()
	out, err := b.lib.createBotToken("肥鱼", user, scopes, 0, false)
	if err != nil {
		b.t.Fatal(err)
	}
	return out["token"].(string)
}

func (b *botTest) do(method, path, token, body string) (*httptest.ResponseRecorder, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func (b *botTest) itemID(title string) string {
	return findItem(b.t, b.lib, title).ID
}

func idemKey(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// 认证：没有凭据、只有 Cookie、Token 撤销 / 账号停用都不行；能力表按 scope
func TestBotAuth(t *testing.T) {
	b := newBotTest(t)
	if w, out := b.do("GET", "/api/coopanion/v1/info", "", ""); w.Code != 401 || out["code"] != "unauthorized" {
		t.Fatalf("没有凭据应 401 JSON：%d %v", w.Code, out)
	}
	session, _, _ := b.lib.accounts.login("boss", "boss-password", "1.2.3.4")
	r := httptest.NewRequest("GET", "/api/coopanion/v1/info", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("网页登录 Cookie 不能当机器人凭据：%d", w.Code)
	}
	tok := b.token("kid", "catalog:read", "stats:read")
	w, out := b.do("GET", "/api/coopanion/v1/info", tok, "")
	if w.Code != 200 || fmt.Sprint(out["capabilities"]) != "[search detail facets stats]" || out["protocolVersion"] != float64(1) {
		t.Fatalf("能力表应只列授权的：%d %v", w.Code, out)
	}
	if w, _ := b.do("GET", "/api/coopanion/v1/freebies", tok, ""); w.Code != 403 {
		t.Fatalf("没有 freebies:read 应 403：%d", w.Code)
	}
	if w, _ := b.do("POST", "/api/coopanion/v1/search", tok, ""); w.Code != 405 {
		t.Fatalf("方法不对应 405：%d", w.Code)
	}
	if w, _ := b.do("GET", "/api/coopanion/v1/nope", tok, ""); w.Code != 404 {
		t.Fatalf("没有的接口应 404：%d", w.Code)
	}
	// 账号停用：立即失效
	b.lib.accounts.adminAction("boss", "disable", "kid", "", "")
	if w, out := b.do("GET", "/api/coopanion/v1/info", tok, ""); w.Code != 403 || out["code"] != "account_disabled" {
		t.Fatalf("账号停用后应 403：%d %v", w.Code, out)
	}
	b.lib.accounts.adminAction("boss", "enable", "kid", "", "")
	// 撤销 Token：立即失效
	b.lib.bot.mu.Lock()
	b.lib.bot.Tokens[0].Revoked = time.Now().Unix()
	b.lib.bot.mu.Unlock()
	if w, _ := b.do("GET", "/api/coopanion/v1/info", tok, ""); w.Code != 401 {
		t.Fatalf("撤销后应 401：%d", w.Code)
	}
	// 存盘的只有摘要
	data, _ := os.ReadFile(b.lib.bot.path)
	if strings.Contains(string(data), tok) {
		t.Fatal("Token 明文不能存盘")
	}
}

// 查询：可见范围（成人内容默认不出现、访客的屏蔽分类）、分页游标、详情不带路径和密码、统计
func TestBotCatalog(t *testing.T) {
	b := newBotTest(t)
	member := b.token("kid", "catalog:read", "stats:read")
	guest := b.token("peek", "catalog:read", "stats:read")

	_, out := b.do("GET", "/api/coopanion/v1/search?limit=10", member, "")
	if out["total"] != float64(4) { // Maya Dress、Two Files、Hidden、Airi_Hair；成人的不出现
		t.Fatalf("成员应看到 4 个（不含成人内容）：%v", out)
	}
	_, out = b.do("GET", "/api/coopanion/v1/search?limit=10", guest, "")
	if out["total"] != float64(3) {
		t.Fatalf("访客还看不到屏蔽的分类：%v", out)
	}
	// 分页：每页 1 个，用游标翻完不重复
	seen := map[string]bool{}
	cursor := ""
	for i := 0; i < 10; i++ {
		_, page := b.do("GET", "/api/coopanion/v1/search?limit=1&cursor="+cursor, member, "")
		items := page["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("每页 1 个：%v", page)
		}
		seen[items[0].(map[string]any)["id"].(string)] = true
		next, _ := page["nextCursor"].(string)
		if next == "" {
			break
		}
		cursor = next
	}
	if len(seen) != 4 {
		t.Fatalf("翻完应正好 4 个：%d", len(seen))
	}
	_, first := b.do("GET", "/api/coopanion/v1/search?limit=1", member, "")
	if w, out := b.do("GET", "/api/coopanion/v1/search?limit=1&query=maya&cursor="+first["nextCursor"].(string), member, ""); w.Code != 400 || out["code"] != "bad_cursor" {
		t.Fatalf("换了条件的旧游标应 400：%d %v", w.Code, out)
	}
	if w, _ := b.do("GET", "/api/coopanion/v1/search?limit=11", member, ""); w.Code != 400 {
		t.Fatal("limit 超过 10 应 400")
	}
	_, out = b.do("GET", "/api/coopanion/v1/search?query=maya&avatar=Maya", member, "")
	items := out["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["category"] != "Clothes" || items[0].(map[string]any)["match"] != "keyword" {
		t.Fatalf("按名称和模型找：%v", out)
	}
	// 详情：没有 NAS 路径、密码；看不到的 404
	w, detail := b.do("GET", "/api/coopanion/v1/items/"+b.itemID("Maya Dress"), member, "")
	body := w.Body.String()
	if w.Code != 200 || detail["fileCount"] != float64(1) || strings.Contains(body, b.root) || strings.Contains(body, "nasPath") || strings.Contains(body, "password") {
		t.Fatalf("详情不对或带了路径：%s", body)
	}
	if w, _ := b.do("GET", "/api/coopanion/v1/items/"+b.itemID("Hot"), member, ""); w.Code != 404 {
		t.Fatal("成人内容默认看不到")
	}
	if w, _ := b.do("GET", "/api/coopanion/v1/items/"+b.itemID("Hidden"), guest, ""); w.Code != 404 {
		t.Fatal("访客屏蔽的分类看不到")
	}
	// 分类和模型
	_, out = b.do("GET", "/api/coopanion/v1/facets?kind=avatars", member, "")
	if fmt.Sprint(out["items"]) != "[map[count:1 id:Maya label:Maya]]" {
		t.Fatalf("模型统计：%v", out)
	}
	_, out = b.do("GET", "/api/coopanion/v1/facets?kind=categories&query=cloth", guest, "")
	if fmt.Sprint(out["items"]) != "[map[count:2 id:0/Clothes label:Clothes]]" {
		t.Fatalf("分类统计：%v", out)
	}
	// 统计：可见的素材和文件（去重），访客少一个
	_, out = b.do("GET", "/api/coopanion/v1/stats", member, "")
	if out["itemCount"] != float64(4) || out["fileCount"] != float64(5) || out["sizeDefinition"] != "visible_unique_file_entries" {
		t.Fatalf("统计：%v", out)
	}
	_, out = b.do("GET", "/api/coopanion/v1/stats", guest, "")
	if out["itemCount"] != float64(3) {
		t.Fatalf("访客统计只算看得到的：%v", out)
	}
	// 允许成人内容的 Token
	adult, _ := b.lib.createBotToken("adult", "kid", []string{"catalog:read"}, 0, true)
	_, out = b.do("GET", "/api/coopanion/v1/search?limit=10", adult["token"].(string), "")
	if out["total"] != float64(5) {
		t.Fatalf("允许成人内容时应看到 5 个：%v", out)
	}
}

// 文件票据：要允许分享的分类；单文件；下载内容和校验一致；幂等；撤销、过期、文件被换掉都不给
func TestBotShares(t *testing.T) {
	b := newBotTest(t)
	tok := b.token("kid", "catalog:read", "share:create", "share:revoke")
	guestTok := b.token("peek", "share:create", "share:revoke")
	maya := b.itemID("Maya Dress")
	req := func(item, key string, maxBytes int) string {
		return fmt.Sprintf(`{"itemId":%q,"mode":"file","expiresInSeconds":120,"maxBytes":%d,"idempotencyKey":%q,"audience":{"channel":"qq","conversation":"group:1","userId":"2","messageId":"3"}}`, item, maxBytes, key)
	}
	// 全部分类都可以发（0.83.1 起没有「允许机器人提供的分类」）
	if w, out := b.do("POST", "/api/coopanion/v1/shares", tok, req(maya, idemKey("a"), 1<<20)); w.Code != 200 || out["status"] != "ready" {
		t.Fatalf("任何分类的单文件素材都应能发：%d %v", w.Code, out)
	}
	if w, _ := b.do("POST", "/api/coopanion/v1/shares", guestTok, req(maya, idemKey("g"), 1<<20)); w.Code != 403 {
		t.Fatal("访客账号的 Token 不能发文件")
	}
	if w, out := b.do("POST", "/api/coopanion/v1/shares", tok, req(b.itemID("Two Files"), idemKey("b"), 1<<20)); w.Code != 409 || out["code"] != "not_single_file" {
		t.Fatalf("多文件应 409：%d %v", w.Code, out)
	}
	if w, _ := b.do("POST", "/api/coopanion/v1/shares", tok, req(maya, idemKey("c"), 5)); w.Code != 413 {
		t.Fatal("超过 maxBytes 应 413")
	}
	w, out := b.do("POST", "/api/coopanion/v1/shares", tok, req(maya, idemKey("d"), 1<<20))
	sum := sha256.Sum256([]byte("PK-maya-dress-content"))
	if w.Code != 200 || out["status"] != "ready" || out["sha256"] != hex.EncodeToString(sum[:]) || out["fileName"] != "Maya_Dress.zip" {
		t.Fatalf("应准备好票据：%d %v", w.Code, out)
	}
	url := out["deliveryUrl"].(string)
	if !strings.HasPrefix(url, "http://example.com/coopanion-download/") {
		t.Fatalf("下载地址应和服务地址同源：%s", url)
	}
	// 重放：同一个结果；同一个幂等键换内容 409
	_, again := b.do("POST", "/api/coopanion/v1/shares", tok, req(maya, idemKey("d"), 1<<20))
	if again["id"] != out["id"] || again["deliveryUrl"] != url {
		t.Fatalf("同一个幂等键应返回同一个结果：%v", again)
	}
	if w, _ := b.do("POST", "/api/coopanion/v1/shares", tok, req(maya, idemKey("d"), 1<<21)); w.Code != 409 {
		t.Fatal("同一个幂等键换了内容应 409")
	}
	// 下载：HEAD、Range、完整内容；票据明文不存盘
	path := strings.TrimPrefix(url, "http://example.com")
	if w, _ := b.do("HEAD", path, "", ""); w.Code != 200 || w.Header().Get("Content-Length") != "21" {
		t.Fatalf("HEAD：%d %v", w.Code, w.Header())
	}
	r := httptest.NewRequest("GET", path, nil)
	r.Header.Set("Range", "bytes=0-1")
	rw := httptest.NewRecorder()
	b.h.ServeHTTP(rw, r)
	if rw.Code != 206 || rw.Body.String() != "PK" {
		t.Fatalf("Range：%d %q", rw.Code, rw.Body.String())
	}
	if w, _ := b.do("GET", path, "", ""); w.Code != 200 || w.Body.String() != "PK-maya-dress-content" {
		t.Fatalf("完整下载：%d", w.Code)
	}
	data, _ := os.ReadFile(b.lib.bot.path)
	if strings.Contains(string(data), strings.TrimPrefix(path, "/coopanion-download/")) {
		t.Fatal("票据明文不能存盘")
	}
	// 文件被换掉：不给
	os.WriteFile(filepath.Join(b.root, "Clothes", "Maya Dress", "Maya_Dress.zip"), []byte("PK-replaced-content!!"), 0o644)
	os.Chtimes(filepath.Join(b.root, "Clothes", "Maya Dress", "Maya_Dress.zip"), time.Now().Add(time.Hour), time.Now().Add(time.Hour))
	if w, _ := b.do("GET", path, "", ""); w.Code != 409 {
		t.Fatalf("文件换了应 409：%d", w.Code)
	}
	// 新票据 → 撤销 → 下载 410；撤销幂等
	_, out = b.do("POST", "/api/coopanion/v1/shares", tok, req(maya, idemKey("e"), 1<<20))
	id, path2 := out["id"].(string), strings.TrimPrefix(out["deliveryUrl"].(string), "http://example.com")
	for i := 0; i < 2; i++ {
		if w, res := b.do("DELETE", "/api/coopanion/v1/shares/"+id, tok, ""); w.Code != 200 || res["status"] != "revoked" {
			t.Fatalf("撤销：%d %v", w.Code, res)
		}
	}
	if w, _ := b.do("GET", path2, "", ""); w.Code != 410 {
		t.Fatalf("撤销后应 410：%d", w.Code)
	}
	// 过期：开始下载前过了期限
	_, out = b.do("POST", "/api/coopanion/v1/shares", tok, req(maya, idemKey("f"), 1<<20))
	b.lib.bot.mu.Lock()
	b.lib.bot.Shares[len(b.lib.bot.Shares)-1].Expires = time.Now().Add(-time.Second).Unix()
	b.lib.bot.mu.Unlock()
	if w, _ := b.do("GET", strings.TrimPrefix(out["deliveryUrl"].(string), "http://example.com"), "", ""); w.Code != 410 {
		t.Fatalf("过期应 410：%d", w.Code)
	}
	// 素材对这个账号看不到了（标成成人内容）：已有票据也不给
	_, out = b.do("POST", "/api/coopanion/v1/shares", tok, req(maya, idemKey("h"), 1<<20))
	b.lib.settings.AdultMarks = map[string]string{bindKey(findItem(t, b.lib, "Maya Dress")): "adult"}
	if w, _ := b.do("GET", strings.TrimPrefix(out["deliveryUrl"].(string), "http://example.com"), "", ""); w.Code != 403 {
		t.Fatalf("看不到以后应 403：%d", w.Code)
	}
	if w, _ := b.do("GET", "/coopanion-download/nope", "", ""); w.Code != 404 {
		t.Fatal("乱填的票据应 404")
	}
}

// 咒语：生成后访客登录能兑换；幂等重放同一句；日志不写原文
func TestBotSpells(t *testing.T) {
	b := newBotTest(t)
	tok := b.token("kid", "spell:create")
	maya := b.itemID("Maya Dress")
	body := fmt.Sprintf(`{"itemId":%q,"idempotencyKey":%q,"audience":{"channel":"qq","conversation":"private:1","userId":"1","messageId":"9"}}`, maya, idemKey("s"))
	w, out := b.do("POST", "/api/coopanion/v1/spells", tok, body)
	spellText, _ := out["spell"].(string)
	if w.Code != 200 || len(strings.Split(spellText, "·")) != 4 || out["unlockSeconds"] != float64(604800) || out["multiUse"] != true {
		t.Fatalf("生成咒语：%d %v", w.Code, out)
	}
	_, again := b.do("POST", "/api/coopanion/v1/spells", tok, body)
	if again["spell"] != spellText || again["id"] != out["id"] {
		t.Fatalf("同一个幂等键应返回同一句：%v", again)
	}
	b.lib.accounts.mu.Lock()
	n := len(b.lib.accounts.Spells)
	sp := b.lib.accounts.Spells[spellText]
	b.lib.accounts.mu.Unlock()
	if n != 1 || sp == nil || sp.By != "kid" {
		t.Fatalf("重放不应多生成：%d %+v", n, sp)
	}
	expiresAt, ok := out["expiresAt"].(string)
	if !ok || expiresAt == "" {
		t.Fatal("咒语响应必须包含 expiresAt")
	}
	expires, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil || expires.Unix() != sp.Expires {
		t.Fatal("expiresAt 必须是与实际咒语一致的 RFC3339 失效时间")
	}
	if again["expiresAt"] != expiresAt {
		t.Fatal("幂等重放必须保留同一个 expiresAt")
	}
	// 0.82.2 存下的缺 expiresAt 的幂等记录：重放时按咒语记录补上
	b.lib.bot.mu.Lock()
	for _, rec := range b.lib.bot.Idem {
		if rec.Kind == "spell" {
			var res map[string]any
			_ = json.Unmarshal(rec.Result, &res)
			delete(res, "expiresAt")
			rec.Result, _ = json.Marshal(res)
		}
	}
	b.lib.bot.mu.Unlock()
	if _, old := b.do("POST", "/api/coopanion/v1/spells", tok, body); old["expiresAt"] != expiresAt {
		t.Fatalf("旧记录重放应补上 expiresAt：%v", old)
	}
	for _, e := range b.lib.activity.entries {
		if strings.Contains(e.Text, spellText) {
			t.Fatal("操作记录不能写咒语原文")
		}
	}
}

// 免费鸡蛋：today 按日本时间、意思是「今天检查时还免费」；BOOTH 连不上 503
func TestBotFreebies(t *testing.T) {
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(503)
			return
		}
		cards := ""
		for i := 0; i < 3; i++ {
			cards += fmt.Sprintf(`<li class="item-card l-card" data-product-id="10%d" data-product-price="0"><a class="item-card__title-anchor--multiline nav" href="x">Free %d</a><div class="item-card__shop-name">Shop</div></li>`, i, i)
		}
		fmt.Fprint(w, `<b>対象商品 3 件</b><ul>`+cards+`</ul>`)
	}))
	defer srv.Close()
	old := ownedDownloadBase
	ownedDownloadBase = srv.URL
	defer func() { ownedDownloadBase = old }()
	freeListCache.Lock()
	freeListCache.pages = map[string]freeListCached{}
	freeListCache.Unlock()
	b := newBotTest(t)
	tok := b.token("kid", "freebies:read")
	_, out := b.do("GET", "/api/coopanion/v1/freebies?period=today&limit=2", tok, "")
	items := out["items"].([]any)
	if out["timezone"] != "Asia/Tokyo" || out["dateMeaning"] != "available_checked_on_date" || len(items) != 2 || out["nextCursor"] == nil ||
		items[0].(map[string]any)["freeStatus"] != "free" || items[0].(map[string]any)["publishedAt"] != nil {
		t.Fatalf("today：%v", out)
	}
	if out["date"] != time.Now().In(tokyo).Format("2006-01-02") {
		t.Fatalf("date 应是日本时间的今天：%v", out["date"])
	}
	_, next := b.do("GET", "/api/coopanion/v1/freebies?period=today&limit=2&cursor="+out["nextCursor"].(string), tok, "")
	if len(next["items"].([]any)) != 1 || next["nextCursor"] != nil {
		t.Fatalf("第二页：%v", next)
	}
	_, latest := b.do("GET", "/api/coopanion/v1/freebies", tok, "")
	if latest["dateMeaning"] != "latest" {
		t.Fatalf("latest：%v", latest)
	}
	fail = true
	freeListCache.Lock()
	freeListCache.pages = map[string]freeListCached{}
	freeListCache.Unlock()
	if w, out := b.do("GET", "/api/coopanion/v1/freebies?period=today", tok, ""); w.Code != 503 {
		t.Fatalf("BOOTH 连不上应 503，不能返回空列表：%d %v", w.Code, out)
	}
	_ = io.Discard
}

// 接入信息：内网 HTTP 地址；指定 IP 就用它；只监听本机时说明容器访问不到
func TestLanBaseURLs(t *testing.T) {
	if urls, note := lanBaseURLs("192.168.1.20:18891"); len(urls) != 1 || urls[0] != "http://192.168.1.20:18891/" || note != "" {
		t.Fatalf("指定 IP：%v %q", urls, note)
	}
	if urls, note := lanBaseURLs("127.0.0.1:18891"); len(urls) != 0 || !strings.Contains(note, "只监听本机") {
		t.Fatalf("只监听本机：%v %q", urls, note)
	}
	urls, note := lanBaseURLs(":18891")
	for _, u := range urls {
		if !strings.HasPrefix(u, "http://") || !strings.HasSuffix(u, ":18891/") {
			t.Fatalf("应是内网 HTTP 地址：%v", urls)
		}
	}
	if len(urls) == 0 && note == "" {
		t.Fatal("没找到地址时要说明")
	}
}

// 素材编号也接受 BOOTH 商品号（「发送素材 9006622 咒语」）；对上好几个时 409；被拒的请求记下来给设置页看
func TestBotBoothIDAndRejects(t *testing.T) {
	b := newBotTest(t)
	findItem(t, b.lib, "Maya Dress").Booth = "9006622"
	tok := b.token("kid", "catalog:read", "spell:create")
	body := func(id, key string) string {
		return fmt.Sprintf(`{"itemId":%q,"idempotencyKey":%q,"audience":{"channel":"qq","conversation":"private:1"}}`, id, idemKey(key))
	}
	w, out := b.do("POST", "/api/coopanion/v1/spells", tok, body("9006622", "x"))
	if w.Code != 200 || out["itemId"] != "9006622" {
		t.Fatalf("商品号应找到唯一的素材，itemId 原样给回：%d %v", w.Code, out)
	}
	if w, out := b.do("GET", "/api/coopanion/v1/items/9006622", tok, ""); w.Code != 200 || out["title"] != "Maya Dress" {
		t.Fatalf("详情也认商品号：%d %v", w.Code, out)
	}
	findItem(t, b.lib, "Two Files").Booth = "9006622"
	if w, out := b.do("POST", "/api/coopanion/v1/spells", tok, body("9006622", "y")); w.Code != 409 || out["code"] != "ambiguous" {
		t.Fatalf("对上两个素材应 409：%d %v", w.Code, out)
	}
	// 没勾「生成魔法咒语」的 Token：403，并记进最近被拒绝的请求
	botRejects.Lock()
	botRejects.list = nil
	botRejects.Unlock()
	readOnly := b.token("kid", "catalog:read")
	if w, _ := b.do("POST", "/api/coopanion/v1/spells", readOnly, body("9006622", "z")); w.Code != 403 {
		t.Fatalf("没有 spell:create 应 403：%d", w.Code)
	}
	botRejects.Lock()
	got := append([]botReject{}, botRejects.list...)
	botRejects.Unlock()
	if len(got) != 1 || got[0].Status != 403 || got[0].Code != "forbidden" || got[0].Token != "肥鱼" || !strings.Contains(got[0].Error, "spell:create") {
		t.Fatalf("被拒的请求应记下来：%+v", got)
	}
}
