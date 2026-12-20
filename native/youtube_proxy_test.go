package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestYouTubeTargets(t *testing.T) {
	for _, s := range []string{"www.youtube.com:443", "www.youtube-nocookie.com:443", "i.ytimg.com:443", "rr3---video.googlevideo.com:443", "youtubei.googleapis.com:443", "youtu.be:443"} {
		if !youtubeTarget(s) {
			t.Error(s)
		}
	}
	for _, s := range []string{"localhost:443", "127.0.0.1:443", "youtube.com:80", "youtube.com:444", "notyoutube.com:443", "youtube.com.net:443", "[::1]:443", "a..youtube.com:443", "attacker@youtube.com:443", "googleapis.com:443", "[youtube.com]:443", "other.googleusercontent.com:443"} {
		if youtubeTarget(s) {
			t.Error(s)
		}
	}
}

func TestYouTubeLease(t *testing.T) {
	lib := extensionFixture(t)
	token, _, err := lib.accounts.login("boss", "boss-password", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	route := &proxyFallback{}
	network := &proxyFallback{managed: route}
	lib.boothAccelerator = &boothAccelerator{network: network, route: route}
	node, _ := url.Parse("http://local:secret@127.0.0.1:1")
	route.set(node)
	handler := lib.routes()
	request := func(action, ticket string, code int) string {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"action": action, "token": ticket, "user": "boss"})
		r := httptest.NewRequest("POST", "/api/youtube-lease", strings.NewReader(string(b)))
		r.Header.Set(csrfHeader, "1")
		r.AddCookie(&http.Cookie{Name: instanceCookieName(sessionCookie), Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != code || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("lease %s: %d", action, w.Code)
		}
		var result struct{ Token string }
		json.Unmarshal(w.Body.Bytes(), &result)
		return result.Token
	}
	request("start", "", 409)
	network.managedOn.Store(true)
	for _, tc := range []struct {
		host string
		code int
	}{{"www.youtube.com:443", 407}, {"example.org:443", 403}} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("CONNECT", tc.host, nil))
		if w.Code != tc.code {
			t.Fatalf("%s: %d", tc.host, w.Code)
		}
	}
	ticket := request("start", "", 200)
	key := tokenKey(ticket)
	if len(ticket) != 64 || lib.validYouTubeLease(key, false) == nil {
		t.Fatal("lease not issued")
	}
	request("renew", ticket, 200)
	request("stop", ticket, 200)
	if lib.validYouTubeLease(key, false) != nil {
		t.Fatal("revocation failed")
	}
	request("renew", ticket, 403)
	ticket = request("start", "", 200)
	key = tokenKey(ticket)
	lib.youtube.leases[key].expires = time.Now().Add(-time.Minute)
	if lib.validYouTubeLease(key, false) != nil {
		t.Fatal("expired lease")
	}
	ticket = request("start", "", 200)
	lib.accounts.logout(token)
	if lib.validYouTubeLease(tokenKey(ticket), false) != nil {
		t.Fatal("logged-out lease")
	}
}

func TestYouTubeNodeHandshake(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "www.youtube-nocookie.com:443" || r.Header.Get("Proxy-Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("test:node-password")) || r.Header.Get("Cookie") != "" {
			t.Error("unexpected node request")
		}
		c, b, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		fmt.Fprint(b, "HTTP/1.1 200 Connection Established\r\n\r\n")
		b.Flush()
		line, err := b.ReadString('\n')
		if err != nil {
			return
		}
		io.WriteString(c, line)
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	u.User = url.UserPassword("test", "node-password")
	c, err := dialYouTubeNode(context.Background(), u, "www.youtube-nocookie.com:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	fmt.Fprint(c, "hello\n")
	if line, err := bufio.NewReader(c).ReadString('\n'); err != nil || line != "hello\n" {
		t.Fatal(line, err)
	}
}

func TestYouTubePosterRequiresPublicID(t *testing.T) {
	lib := &library{}
	for _, url := range []string{"/api/youtube-poster?id=../../test", "/api/youtube-poster?id=short", "/api/youtube-poster?id=https://example.org"} {
		r := httptest.NewRequest("GET", url, nil)
		w := httptest.NewRecorder()
		lib.handleYouTubePoster(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, &account{Name: "admin", Role: roleAdmin})))
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
	}
}
