package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestProbeBoothHTTPStatus(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusForbidden, http.StatusTooManyRequests, http.StatusBadGateway} {
		transport := sourceRoundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		})
		result := probeBooth(context.Background(), transport)
		if result["ok"] != (status == http.StatusOK) || result["status"] != status {
			t.Errorf("BOOTH HTTP %d: %v", status, result)
		}
	}
}

func TestProbeBoothProxyEOF(t *testing.T) {
	for _, tc := range []struct{ name, reply, want string }{
		{"before CONNECT response", "", "未收到 booth.pm 的代理 CONNECT 响应"},
		{"after CONNECT response", "HTTP/1.1 200 Connection Established\r\n\r\n", "CONNECT 返回 HTTP 200"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodConnect || r.Host != "booth.pm:443" {
					t.Errorf("unexpected proxy request %s %s", r.Method, r.Host)
				}
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				io.WriteString(conn, tc.reply)
			}))
			defer proxy.Close()
			u, _ := url.Parse(proxy.URL)
			result := probeBoothProxy(context.Background(), newProxyTransport(u), u.Scheme)
			reason, _ := result["error"].(string)
			if result["ok"] != false || !strings.Contains(reason, tc.want) {
				t.Errorf("expected %q, got %v", tc.want, result)
			}
		})
	}
}

// 访问 BOOTH 的代理：能用时走代理；连不上或代理回 502 时回退直连，冷却期内直接直连；不填就一直直连。
func TestProxyFallback(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "direct") }))
	defer target.Close()
	goodProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "proxy") }))
	defer goodProxy.Close()
	badProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer badProxy.Close()
	// 一个没人监听的端口
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	deadAddr := ln.Addr().String()
	ln.Close()

	get := func(p *proxyFallback) string {
		t.Helper()
		resp, err := (&http.Client{Transport: p, Timeout: 10 * time.Second}).Get(target.URL + "/x")
		if err != nil {
			t.Fatalf("请求失败：%v", err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	newP := func(raw string) *proxyFallback {
		p := &proxyFallback{direct: newDirectTransport()}
		if raw != "" {
			u, err := parseProxyURL(raw)
			if err != nil {
				t.Fatal(err)
			}
			p.set(u)
		}
		return p
	}

	if got := get(newP("")); got != "direct" {
		t.Fatalf("没设代理应直连：%s", got)
	}
	p := newP(goodProxy.URL)
	if got := get(p); got != "proxy" || p.state()["route"] != "proxy" {
		t.Fatalf("代理可用时应走代理：%s %v", got, p.state())
	}
	for _, raw := range []string{"http://" + deadAddr, badProxy.URL} {
		p := newP(raw)
		if got := get(p); got != "direct" {
			t.Fatalf("%s 不可用应回退直连：%s", raw, got)
		}
		st := p.state()
		if st["route"] != "fallback" || st["lastError"] == "" || st["downUntil"] == nil {
			t.Fatalf("应记下回退和原因：%v", st)
		}
		if get(p); p.state()["route"] != "direct" {
			t.Fatalf("冷却期内应直接直连：%v", p.state())
		}
	}
	// 换了代理地址就清掉冷却
	p = newP("http://" + deadAddr)
	get(p)
	u, _ := url.Parse(goodProxy.URL)
	p.set(u)
	if got := get(p); got != "proxy" {
		t.Fatalf("换成可用的代理后应马上走代理：%s", got)
	}
}

func TestParseProxyURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"":                          true,
		"http://127.0.0.1:7890":     true,
		" socks5://127.0.0.1:7891 ": true,
		"http://user:pw@1.2.3.4:80": false,
		"ftp://127.0.0.1:21":        false,
		"127.0.0.1:7890":            false,
		"http://127.0.0.1:7890/x":   false,
	} {
		if _, err := parseProxyURL(raw); (err == nil) != ok {
			t.Errorf("%q：期望 ok=%v，得到 %v", raw, ok, err)
		}
	}
}
