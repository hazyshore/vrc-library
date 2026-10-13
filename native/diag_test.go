package main

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiagMasking(t *testing.T) {
	if got := maskValue("abcdefgh"); got != "abc…（8 字）" {
		t.Fatalf("maskValue = %q", got)
	}
	if got := maskValue("彼岸"); got != "彼…（2 字）" {
		t.Fatalf("短值只留 1 个字：%q", got)
	}
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"uid":1000,"username":"higan"}`))
	token := "eyJhbGciOiJIUzI1NiJ9." + payload + ".signature-secret"
	r := httptest.NewRequest("GET", "/?code=secret123", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("User-Agent", "Test UA")
	r.Header.Set("Cookie", "entry-token="+token)
	d := diagSnapshot(r)
	var auth, ua *diagPair
	for i := range d.Headers {
		switch d.Headers[i].Name {
		case "Authorization":
			auth = &d.Headers[i]
		case "User-Agent":
			ua = &d.Headers[i]
		}
	}
	if ua == nil || ua.Value != "Test UA" {
		t.Fatal("User-Agent 应原样显示")
	}
	if auth == nil || strings.Contains(auth.Value, "signature") || len(auth.JWT) != 2 || auth.JWT[1].Name != "username" || auth.JWT[1].Value != "hig…（5 字）" {
		t.Fatalf("Authorization 应打码并解开声明：%+v", auth)
	}
	if len(d.Cookies) != 1 || d.Cookies[0].Name != "entry-token" || len(d.Cookies[0].JWT) != 2 || strings.Contains(d.Cookies[0].Value, "signature") {
		t.Fatalf("Cookie：%+v", d.Cookies)
	}
	if len(d.Query) != 1 || strings.Contains(d.Query[0].Value, "secret123") {
		t.Fatalf("地址参数应打码：%+v", d.Query)
	}
}
