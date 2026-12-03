package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOfficialAppUpdateFailureDetails(t *testing.T) {
	client := &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == officialUpdateEndpoint {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return nil, &net.DNSError{Err: "private resolver information", Name: r.URL.Host}
	})}
	_, err := fetchAppUpdateFeed(client, officialUpdateEndpoint)
	t.Setenv("VRC_UPDATE_FEED_URL", officialUpdateEndpoint)
	lib := &library{appUpdates: appUpdateCache{url: officialUpdateEndpoint, err: err, expires: time.Now().Add(time.Minute)}}
	for _, role := range []string{roleAdmin, roleMember} {
		req := httptest.NewRequest(http.MethodGet, "/api/about/update", nil)
		w := httptest.NewRecorder()
		lib.handleAppUpdate(w, req.WithContext(context.WithValue(req.Context(), ctxKey{}, &account{Role: role})))
		body := w.Body.String()
		if w.Code != http.StatusBadGateway || strings.Contains(body, "private resolver information") {
			t.Fatalf("%s: %d %s", role, w.Code, body)
		}
		for _, detail := range []string{officialUpdateEndpoint, githubUpdateEndpoint, "HTTP 404", "DNS 解析失败"} {
			if strings.Contains(body, detail) != (role == roleAdmin) {
				t.Errorf("%s: unexpected visibility for %q in %s", role, detail, body)
			}
		}
	}
}

func TestOfficialAppUpdateFallback(t *testing.T) {
	t.Setenv("VRC_UPDATE_FEED_TOKEN", "private-token")
	var requests []string
	client := &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		url := r.URL.String()
		requests = append(requests, url)
		if url == "https://updates.example.com/feed" {
			if r.Header.Get("Authorization") != "Bearer private-token" {
				t.Fatal("custom source did not receive its credentials")
			}
			return nil, errors.New("offline")
		}
		if r.Header.Get("Authorization") != "" {
			t.Fatal("official source received private credentials")
		}
		if len(requests) == 1 {
			return nil, errors.New("offline")
		}
		body := `{"fnos":{"version":"1.0.0"},"docker":{"version":"1.0.0"}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for _, sources := range [][2]string{{officialUpdateEndpoint, githubUpdateEndpoint}, {githubUpdateEndpoint, officialUpdateEndpoint}} {
		requests = nil
		feed, err := fetchAppUpdateFeed(client, sources[0])
		if err != nil || feed.FnOS == nil || feed.FnOS.Version != "1.0.0" || len(requests) != 2 || requests[0] != sources[0] || requests[1] != sources[1] {
			t.Fatalf("fallback requests %v: %+v, %v", requests, feed, err)
		}
	}
	requests = nil
	if _, err := fetchAppUpdateFeed(client, "https://updates.example.com/feed"); err == nil || len(requests) != 1 {
		t.Fatalf("custom feed must stay independent: %v, %v", requests, err)
	}
}

func TestAppUpdateFeed(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/feed":
			w.Write([]byte(`{"desktop":{"version":"0.160.0","url":"https://example.com/windows","changes":["改进启动页","修复下载进度"]},"docker":{"version":"0.159.1"}}`))
		case "/redirect":
			http.Redirect(w, r, "/feed", http.StatusFound)
		case "/invalid-version":
			w.Write([]byte(`{"fnos":{"version":"0.1.0-rc1"}}`))
		case "/invalid-url":
			w.Write([]byte(`{"docker":{"version":"0.160.0","url":"javascript:alert(1)"}}`))
		case "/large":
			w.Write([]byte(`{"docker":{"version":"0.160.0"}}` + strings.Repeat(" ", 16<<10)))
		}
	}))
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = appUpdateClient.CheckRedirect
	feed, err := readAppUpdateFeed(client, srv.URL+"/feed", "fixture-token")
	if err != nil || feed.Desktop == nil || feed.Desktop.Version != "0.160.0" || feed.Docker == nil || feed.Docker.URL != "" || feed.FnOS != nil {
		t.Fatalf("解析平台版本失败：%+v %v", feed, err)
	}
	if !slices.Equal(feed.Desktop.Changes, []string{"改进启动页", "修复下载进度"}) || len(feed.Docker.Changes) != 0 {
		t.Fatalf("更新内容应属于对应的平台和版本：%+v %+v", feed.Desktop, feed.Docker)
	}
	for _, path := range []string{"/redirect", "/invalid-version", "/invalid-url", "/large"} {
		if _, err := readAppUpdateFeed(client, srv.URL+path, "fixture-token"); err == nil {
			t.Errorf("应拒绝 %s", path)
		}
	}
	if _, err := readAppUpdateFeed(client, srv.URL+"/feed", ""); err == nil || !strings.Contains(err.Error(), "拒绝访问") {
		t.Fatalf("私有版本源应提示检查授权：%v", err)
	}
}

func TestAppUpdateEndpointConfiguration(t *testing.T) {
	lib := &library{dataDir: t.TempDir()}
	oldVersion, oldDeployment := version, deployment
	version, deployment = "0.165.0", "docker"
	t.Cleanup(func() { version, deployment = oldVersion, oldDeployment })
	t.Setenv("VRC_UPDATE_FEED_URL", "")
	t.Setenv("VRC_UPDATE_FEED_TOKEN", "fixture-token")
	if got := lib.appUpdateEndpoint(); got != officialUpdateEndpoint {
		t.Fatalf("正式版应使用官方版本源：%q", got)
	}
	if got := appUpdateToken(officialUpdateEndpoint); got != "" {
		t.Fatal("官方版本源不接收自定义 Token")
	}
	file := lib.dataPath("update-feed.url")
	if err := os.WriteFile(file, []byte("https://example.com/data.json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VRC_UPDATE_FEED_URL", "https://example.com/env.json")
	if got := lib.appUpdateEndpoint(); got != "https://example.com/env.json" {
		t.Fatalf("环境变量应优先：%q", got)
	}
	t.Setenv("VRC_UPDATE_FEED_URL", "")
	if got := lib.appUpdateEndpoint(); got != "https://example.com/data.json" {
		t.Fatalf("数据目录配置未生效：%q", got)
	}
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	lib.handleAppUpdate(w, httptest.NewRequest(http.MethodGet, "/api/about/update", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"configured":false`) {
		t.Fatalf("未配置版本源时应可照常运行：%d %s", w.Code, w.Body.String())
	}
}
