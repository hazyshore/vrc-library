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

// 机器人下载免费鸡蛋：预览只读；下载前重新确认免费；只下选中的免费文件；下完入库后返回真实素材编号；重放不重复下载
func TestBotFreeDownload(t *testing.T) {
	boothInterval = 0
	defer func() { boothInterval = boothIntervalDefault }()
	cookie := strings.Repeat("freecookie", 3)
	downloads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ja/items/7777.json":
			fmt.Fprint(w, `{"name":"Bat Earrings","price":"¥ 0","shop":{"name":"Shop"},"description":"期間限定無料",
				"images":[{"original":"https://booth.pximg.net/a.jpg","resized":"https://booth.pximg.net/c/72x72/a.jpg"}],
				"variations":[
					{"name":"Free","price":0,"downloadable":{"no_musics":[{"name":"Bat_Earrings.zip","file_size":"1 MB","url":"https://booth.pm/downloadables/8001?variation_id=55"}]}},
					{"name":"Support","price":500,"downloadable":null}]}`)
		case "/downloadables/8001":
			if !strings.Contains(r.Header.Get("Cookie"), cookie) {
				http.Redirect(w, r, "/users/sign_in", http.StatusFound)
				return
			}
			downloads++
			w.Header().Set("Content-Type", "application/zip")
			fmt.Fprint(w, "PK-bat-earrings")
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

	b := newBotTest(t)
	os.MkdirAll(filepath.Join(b.root, "未整理"), 0o755)
	b.lib.accounts.adminAction("boss", "perms", "kid", "", "")
	b.lib.accounts.setPerms("kid", map[string]bool{permUpload: true, permDownload: true})
	tok := b.token("kid", "freebies:read", "freebies:download")
	readOnly := b.token("kid", "freebies:read")

	// 预览：部分免费、账号还没连 BOOTH
	w, pv := b.do("GET", "/api/coopanion/v1/freebies/7777", tok, "")
	if w.Code != 200 || pv["freeStatus"] != "partial" || pv["downloadAccountReady"] != false || len(pv["variations"].([]any)) != 2 {
		t.Fatalf("预览：%d %v", w.Code, pv)
	}
	req := func(files, key string) string {
		return fmt.Sprintf(`{"boothId":"7777","fileIds":[%s],"idempotencyKey":%q,"audience":{"channel":"qq","conversation":"private:1","userId":"1","messageId":"5"}}`, files, idemKey(key))
	}
	if w, out := b.do("POST", "/api/coopanion/v1/freebies/downloads", tok, req(`"8001"`, "a")); w.Code != 409 || out["code"] != "account_not_ready" {
		t.Fatalf("没连 BOOTH 应 409 account_not_ready：%d %v", w.Code, out)
	}
	b.lib.setBoothAccount("kid", func(a *boothAccount) { a.Cookie, a.Target, a.OK, a.Checked = cookie, "0/未整理", true, time.Now().Unix() })
	if w, _ := b.do("POST", "/api/coopanion/v1/freebies/downloads", readOnly, req(`"8001"`, "b")); w.Code != 403 {
		t.Fatal("没有 freebies:download 应 403")
	}
	if w, out := b.do("POST", "/api/coopanion/v1/freebies/downloads", tok, req(``, "c")); w.Code != 400 {
		t.Fatalf("没选文件应 400（不默认下全套）：%d %v", w.Code, out)
	}
	if w, out := b.do("POST", "/api/coopanion/v1/freebies/downloads", tok, req(`"9999"`, "d")); w.Code != 409 || out["code"] != "no_longer_free" {
		t.Fatalf("不是免费的文件应 409：%d %v", w.Code, out)
	}
	telegramReq := strings.Replace(req(`"8001"`, "e"), `"channel":"qq"`, `"channel":"telegram"`, 1)
	w, job := b.do("POST", botPrefix+"freebies/downloads", tok, telegramReq)
	if w.Code != 200 || job["jobId"] == nil || job["category"] != "未整理" {
		t.Fatalf("应建好任务：%d %v", w.Code, job)
	}
	jobID := job["jobId"].(string)
	waitOwnedDownloads(t)
	_, st := b.do("GET", "/api/coopanion/v1/freebies/downloads/"+jobID, tok, "")
	if st["status"] != "indexing" {
		t.Fatalf("下完、还没扫描入库时应是 indexing：%v", st)
	}
	// 重新扫描入库：返回真实素材编号
	b.lib.install(scanLibrary([]string{b.root}, nil, nil))
	_, st = b.do("GET", "/api/coopanion/v1/freebies/downloads/"+jobID, tok, "")
	item := findItem(t, b.lib, "Bat Earrings")
	if st["status"] != "ready" || st["itemId"] != item.ID {
		t.Fatalf("入库后应 ready 并给出素材编号 %s：%v", item.ID, st)
	}
	// 重放：同一个任务，不重新下载
	_, again := b.do("POST", legacyBotPrefix+"freebies/downloads", tok, telegramReq)
	waitOwnedDownloads(t)
	if again["jobId"] != jobID || again["status"] != "ready" || downloads != 1 {
		t.Fatalf("重放应返回同一个任务、不重新下载：%v（下载 %d 次）", again, downloads)
	}
	// 别的账号看不到这个任务
	other := b.token("boss", "freebies:download")
	if w, _ := b.do("GET", "/api/coopanion/v1/freebies/downloads/"+jobID, other, ""); w.Code != 404 {
		t.Fatal("别的账号不能看这个任务")
	}
	// 结果里没有 Cookie、NAS 路径
	for _, body := range []map[string]any{pv, job, st} {
		text := fmt.Sprint(body)
		if strings.Contains(text, cookie) || strings.Contains(text, b.root) {
			t.Fatalf("结果里不能有 Cookie 或路径：%s", text)
		}
	}
}
