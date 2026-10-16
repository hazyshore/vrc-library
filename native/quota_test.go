package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 每日下载限量：没超就让整个文件下完（哪怕下完会超出），超了之后不能开始新的下载；
// 已经开始的文件续传照常；换一天清零；管理员不限量
func TestDailyDownloadQuota(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/big.zip", "A/big.png", "A/small.zip", "A/small.png", "A/third.zip", "A/third.png")
	if err := os.WriteFile(filepath.Join(root, "A", "big.zip"), make([]byte, 3000), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	if err := lib.accounts.setLimit("kid", 1000); err != nil {
		t.Fatal(err)
	}
	if err := lib.accounts.setLimit("boss", 1000); err == nil {
		t.Fatal("管理员不应能设限量")
	}
	h := lib.routes()
	kid, _, _ := lib.accounts.login("kid", "kid-password", "1.1.1.1")
	boss, _, _ := lib.accounts.login("boss", "boss-password", "1.1.1.1")
	get := func(token, path, rangeHeader string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		if rangeHeader != "" {
			r.Header.Set("Range", rangeHeader)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	raw := func(title string) string {
		return "/raw?id=" + findItem(t, lib, title).ID + "&n=" + title + ".zip"
	}
	// 用了 0 / 1000：3000 字节的大文件照样整个下完
	if w := get(kid, raw("big"), ""); w.Code != 200 || w.Body.Len() != 3000 {
		t.Fatalf("额度没用完时应整个下完：%d %d", w.Code, w.Body.Len())
	}
	// 超了：新的文件不能开始
	if w := get(kid, raw("small"), ""); w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "额度") {
		t.Fatalf("超了以后不能开始新的下载：%d", w.Code)
	}
	// 已经开始的文件：断点续传照常
	if w := get(kid, raw("big"), "bytes=1000-"); w.Code != http.StatusPartialContent {
		t.Fatalf("已经开始的下载续传应照常：%d", w.Code)
	}
	if q := lib.accounts.quota("kid"); q.Used != 3000 || q.Limit != 1000 {
		t.Fatalf("续传不重复计算：%+v", q)
	}
	// 页面检查接口
	r := httptest.NewRequest("GET", "/api/download-check?id="+findItem(t, lib, "third").ID+"&n=third.zip", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: kid})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"ok":false`) || !strings.Contains(w.Body.String(), "0 点") {
		t.Fatalf("检查接口应说明额度用完：%s", w.Body.String())
	}
	// 看图不算下载
	if w := get(kid, "/raw?id="+findItem(t, lib, "small").ID+"&n=small.png", ""); w.Code != 200 {
		t.Fatalf("看图不受限量：%d", w.Code)
	}
	// 管理员不限量
	if w := get(boss, raw("small"), ""); w.Code != 200 {
		t.Fatalf("管理员不限量：%d", w.Code)
	}
	// 换了一天：清零
	lib.accounts.mu.Lock()
	lib.accounts.findLocked("kid").DLDay = "2000-01-01"
	lib.accounts.mu.Unlock()
	if w := get(kid, raw("small"), ""); w.Code != 200 {
		t.Fatalf("第二天应恢复：%d", w.Code)
	}
	if q := lib.accounts.quota("kid"); q.Used != 1 {
		t.Fatalf("第二天重新计算：%+v", q)
	}
}
