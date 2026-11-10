package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 魔法咒语：有下载权限的人给素材念咒语，访客念对后能下载这个素材（其他素材照样不能）；
// 看不到的素材咒语不起作用；念错太多次要等一会儿；访客自己不能念咒语给别人。
func TestSpellUnlocksDownload(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣服/Twin.zip", "衣服/Twin.png", "衣服/Other.zip", "衣服/Other.png", "衣服/情趣/Lace.zip", "衣服/情趣/Lace.png")
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	lib.accounts.adminAction("boss", "create", "visitor", "visitor-password", "guest")
	lib.mu.Lock()
	lib.settings.AdultDirs = []string{"0/衣服/情趣"}
	lib.mu.Unlock()
	twin, other, lace := findItem(t, lib, "Twin"), findItem(t, lib, "Other"), findItem(t, lib, "Lace")

	h := lib.routes()
	do := func(method, path, body, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	kid, _, _ := lib.accounts.login("kid", "kid-password", "1.1.1.1")
	boss, _, _ := lib.accounts.login("boss", "boss-password", "1.1.1.2")
	guest, _, _ := lib.accounts.login("visitor", "visitor-password", "1.1.1.3")
	spellFor := func(cookie, id string) string {
		w := do("POST", "/api/spell", `{"id":"`+id+`"}`, cookie)
		var out struct {
			Spell string `json:"spell"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != 200 || len(strings.Split(out.Spell, "·")) != 4 {
			t.Fatalf("念咒语失败：%d %s", w.Code, w.Body.String())
		}
		return out.Spell
	}
	raw := func(cookie string, item *Item, name string) int {
		return do("GET", "/raw?id="+item.ID+"&n="+name+"&dl=1", "", cookie).Code
	}

	if raw(guest, twin, "Twin.zip") != 403 {
		t.Fatal("访客没有下载权限时不能下载")
	}
	fileTicketBody := `{"id":"`+twin.ID+`","file":"Twin.zip"}`
	if w := do("POST", "/api/desktop-ticket", fileTicketBody, guest); w.Code != 403 {
		t.Fatalf("未解锁不能领取文件票据：%d", w.Code)
	}
	if w := do("POST", "/api/spell", `{"id":"`+twin.ID+`"}`, guest); w.Code != 403 {
		t.Fatalf("访客不能念咒语给别人：%d", w.Code)
	}
	words := spellFor(kid, twin.ID)
	// 粘贴整段（带说明文字）也认得出来
	pasted := "✨ VRC 素材库魔法咒语：" + words + " ✨（7 天内有效）"
	if w := do("POST", "/api/spell/cast", `{"text":"`+pasted+`"}`, guest); w.Code != 200 || !strings.Contains(w.Body.String(), twin.ID) {
		t.Fatalf("念对咒语应解锁：%d %s", w.Code, w.Body.String())
	}
	if raw(guest, twin, "Twin.zip") != 200 {
		t.Fatal("解锁后应能下载这个素材")
	}
	w := do("POST", "/api/desktop-ticket", fileTicketBody, guest)
	var ticket struct{ Ticket, File string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ticket) != nil || ticket.File != "Twin.zip" || ticket.Ticket == "" {
		t.Fatalf("解锁后应能领取单文件票据：%d %s", w.Code, w.Body.String())
	}
	if w := do("GET", "/desktop-dl/file?n=Twin.zip&t="+ticket.Ticket, "", ""); w.Code != 200 {
		t.Fatalf("单文件票据下载失败：%d", w.Code)
	}
	for _, path := range []string{"/desktop-dl/contents?", "/desktop-dl/file?n=Other.zip&", "/desktop-dl/file?n=Twin.zip&entry=A.unitypackage&"} {
		if w := do("GET", path+"t="+ticket.Ticket, "", ""); w.Code != 404 {
			t.Fatalf("单文件票据不能扩大范围：%d %s", w.Code, path)
		}
	}
	if raw(guest, other, "Other.zip") != 403 {
		t.Fatal("别的素材照样不能下载")
	}
	var list struct {
		Items []struct {
			ID       string `json:"id"`
			Unlocked bool   `json:"unlocked"`
		} `json:"items"`
	}
	json.Unmarshal(do("GET", "/api/items?limit=50", "", guest).Body.Bytes(), &list)
	for _, it := range list.Items {
		if it.Unlocked != (it.ID == twin.ID) {
			t.Fatalf("列表里只有解锁的素材带 unlocked：%+v", list.Items)
		}
	}
	// 访客看不到的素材：咒语不起作用
	adultSpell := spellFor(boss, lace.ID)
	if w := do("POST", "/api/spell/cast", `{"text":"`+adultSpell+`"}`, guest); w.Code != 403 {
		t.Fatalf("看不到的素材咒语不应起作用：%d", w.Code)
	}
	// 念错太多次要等一会儿
	for i := 0; i < maxSpellFails; i++ {
		do("POST", "/api/spell/cast", `{"text":"星光·月亮·彩虹·流星"}`, guest)
	}
	if w := do("POST", "/api/spell/cast", `{"text":"`+spellFor(kid, other.ID)+`"}`, guest); w.Code != 429 {
		t.Fatalf("念错太多次后应暂时锁住：%d", w.Code)
	}
	// 成员没有下载权限时同样可以靠咒语下载；有权限的照常下载
	lib.accounts.update("kid", func(a *account) error { a.Perms = map[string]bool{permDownload: false}; return nil })
	if raw(kid, other, "Other.zip") != 403 || raw(boss, other, "Other.zip") != 200 {
		t.Fatal("下载权限检查不对")
	}
}

func TestSpellWords(t *testing.T) {
	if len(spellWords) != 256 {
		t.Fatalf("咒语词表应有 256 个词：%d", len(spellWords))
	}
	seen := map[string]bool{}
	for _, w := range spellWords {
		if seen[w] || strings.Contains("魔法咒语素材库有效天内", w) {
			t.Fatalf("词表里有重复或和提示文字冲突的词：%s", w)
		}
		seen[w] = true
	}
	text := newSpellText()
	if c := spellCandidates("咒语：" + text + "。"); len(c) != 1 || c[0] != text {
		t.Fatalf("认不出咒语：%v", c)
	}
}
