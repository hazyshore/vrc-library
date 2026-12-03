package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestRemoteNoticeConfiguration(t *testing.T) {
	raw := "https://raw.githubusercontent.com/example/notices/main/docs/news.md"
	for _, link := range []string{raw, "https://github.com/example/notices/blob/main/docs/news.md"} {
		if got, err := remoteNoticeURL(link); err != nil || got != raw {
			t.Errorf("远程公告地址 %q → %q，%v", link, got, err)
		}
	}
	for _, link := range []string{"http://raw.githubusercontent.com/example/notices/main/news.md",
		"https://raw.githubusercontent.com.evil.example/example/notices/main/news.md",
		"https://raw.githubusercontent.com:444/example/notices/main/news.md", "https://github.com/example/notices/issues/1",
		"https://example.com/news.md", raw + "?token=example", raw + "#section"} {
		if _, err := remoteNoticeURL(link); err == nil {
			t.Errorf("应拒绝地址 %q", link)
		}
	}
	lib := &library{dataDir: t.TempDir()}
	oldVersion := version
	version = "1.0.6"
	t.Cleanup(func() { version = oldVersion })
	t.Setenv("VRC_NOTICE_URL", "")
	if err := os.Unsetenv("VRC_NOTICE_URL"); err != nil {
		t.Fatal(err)
	}
	if source, err := lib.remoteNoticeSource(); err != nil || source != officialNoticeURL {
		t.Fatalf("正式版默认公告地址 = %q，%v", source, err)
	}
	if err := os.WriteFile(lib.dataPath("remote-notice.url"), []byte(raw+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if source, err := lib.remoteNoticeSource(); err != nil || source != raw {
		t.Fatalf("自定义公告地址 = %q，%v", source, err)
	}
	t.Setenv("VRC_NOTICE_URL", "")
	if source, err := lib.remoteNoticeSource(); err != nil || source != "" {
		t.Fatalf("空环境变量应关闭远程公告：%q，%v", source, err)
	}
}

func TestRemoteNoticeSync(t *testing.T) {
	const source = "https://raw.githubusercontent.com/example/notices/main/announcement.md"
	root := t.TempDir()
	lib := newTestLibrary(t, root)
	h := lib.routes()
	status, body := http.StatusOK, "\ufeff# 维护通知\r\n\r\n第一行\r\n第二行"
	contentType := "text/plain; charset=utf-8"
	client := &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != source || r.Method != http.MethodGet || r.Header.Get("Authorization") != "" {
			t.Fatalf("远程公告应匿名读取固定来源：%s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	sync := func(lib *library) error { return lib.syncRemoteNotice(context.Background(), client, source) }
	post := func(text string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/notices", strings.NewReader(text)))
		return w.Code
	}
	list := func() []notice {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/notices", nil))
		var out struct{ Notices []notice }
		if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != 200 || err != nil {
			t.Fatalf("读取公告：%d %s %v", w.Code, w.Body.String(), err)
		}
		return out.Notices
	}
	if code := post(`{"title":"本地公告","pinned":true}`); code != 200 {
		t.Fatalf("创建本地公告：%d", code)
	}
	if err := sync(lib); err != nil {
		t.Fatal(err)
	}
	got := list()
	if len(got) != 2 || got[0].Title != "本地公告" || !got[1].Remote || got[1].Title != "维护通知" || got[1].Body != "第一行\n第二行" || got[1].Created <= got[0].Created {
		t.Fatalf("远程公告附加到本地列表：%+v", got)
	}
	first := lib.noticeLatest()
	if err := sync(lib); err != nil || lib.noticeLatest() != first {
		t.Fatalf("相同内容不重复提醒：%v", err)
	}
	if edit, drop := post(`{"id":"github-remote","title":"改本地"}`), post(`{"delete":"github-remote"}`); edit != 404 || drop != 404 {
		t.Fatalf("远程公告只能从来源改动：%d %d", edit, drop)
	}
	body = "# 维护结束\n恢复使用"
	if err := sync(lib); err != nil || lib.noticeLatest() <= first {
		t.Fatalf("文字变化应提醒：%v", err)
	}
	second := lib.noticeLatest()
	restarted := &library{dataDir: lib.dataDir}
	restarted.loadRemoteNotice(source + ".txt")
	if restarted.noticeLatest() >= second {
		t.Fatal("另一来源的缓存不应显示")
	}
	restarted.loadRemoteNotice(source)
	if err := sync(restarted); err != nil || restarted.noticeLatest() != second {
		t.Fatalf("重启后沿用同步时间：%v", err)
	}
	for _, failure := range []struct {
		code              int
		contentType, body string
	}{
		{http.StatusBadGateway, "text/plain", "offline"},
		{http.StatusOK, "text/html", "<html>Unexpected</html>"},
		{http.StatusOK, "text/plain", strings.Repeat("a", remoteNoticeLimit+1)},
	} {
		status, contentType, body = failure.code, failure.contentType, failure.body
		if err := sync(restarted); err == nil || restarted.noticeLatest() != second {
			t.Fatalf("临时错误时保留已同步公告：%v", err)
		}
	}
	status, contentType, body = http.StatusOK, "text/plain", " \n"
	if err := sync(lib); err != nil || len(list()) != 1 {
		t.Fatalf("清空文件后仅显示本地公告：%v", err)
	}
	body = "远程再发布"
	if err := sync(lib); err != nil || len(list()) != 2 || lib.noticeLatest() <= second {
		t.Fatalf("远程公告可以再发布：%v", err)
	}
	status = http.StatusNotFound
	if err := sync(lib); err != nil || len(list()) != 1 {
		t.Fatalf("删除 GitHub 文件会撤下公告：%v", err)
	}
}
