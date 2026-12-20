package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// 浏览器通过原有 HTTP(S) 端口连接。仅转发 YouTube 的 TLS 字节流，
// 不解密浏览器和 YouTube 之间的内容，也不把节点配置交给扩展。
const youtubeLeaseTTL = 3 * time.Minute

type youtubeLease struct {
	session string
	expires time.Time
	active  int
	used    bool
}

type youtubeLeases struct {
	mu     sync.Mutex
	leases map[string]*youtubeLease
}

func youtubeTarget(authority string) bool {
	host, port, err := net.SplitHostPort(authority)
	if err != nil || port != "443" || len(host) > 253 || !validSourceHost(host) || authority != host+":443" {
		return false
	}
	for _, domain := range []string{"youtube.com", "youtube-nocookie.com", "googlevideo.com", "ytimg.com", "youtu.be"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	switch host {
	case "youtubei.googleapis.com", "youtube.googleapis.com", "yt3.ggpht.com", "yt3.googleusercontent.com":
		return true
	}
	return false
}

func (lib *library) youtubeNode() *url.URL {
	a := lib.boothAccelerator
	if a == nil || !a.network.managedOn.Load() || extensionSettings.get().Disabled {
		return nil
	}
	_, u := a.route.transport()
	if u == nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User == nil {
		return nil
	}
	return u
}

func (lib *library) handleYouTubeLease(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var b struct{ Action, Token, User string }
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&b) != nil {
		writeJSON(w, 400, map[string]string{"error": "需要有效的播放请求"})
		return
	}
	cookie, err := r.Cookie(instanceCookieName(sessionCookie))
	a := currentUser(r)
	if err != nil || lib.accounts == nil || !a.can(permBooth) || a.Name != b.User {
		writeJSON(w, 403, map[string]string{"error": "请在浏览器中登录原素材库账号，并检查商品来源权限"})
		return
	}
	session := tokenKey(cookie.Value)
	if b.Action != "stop" && lib.youtubeNode() == nil {
		writeJSON(w, 409, map[string]string{"error": "请先在飞牛或 Docker 素材库启用内置商店加速，并确认节点可用"})
		return
	}
	q := &lib.youtube
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.leases == nil {
		q.leases = make(map[string]*youtubeLease)
	}
	now := time.Now()
	count := 0
	for key, v := range q.leases {
		if !now.Before(v.expires) {
			delete(q.leases, key)
			continue
		}
		if v.session == session {
			count++
		}
	}
	switch b.Action {
	case "start":
		if count >= 4 || len(q.leases) >= 256 {
			writeJSON(w, 429, map[string]string{"error": "播放连接过多，请稍后重试"})
			return
		}
		b.Token = randomHex(32)
		q.leases[tokenKey(b.Token)] = &youtubeLease{session: session, expires: now.Add(youtubeLeaseTTL)}
	case "renew", "check", "stop":
		key := tokenKey(b.Token)
		v := q.leases[key]
		if v == nil || v.session != session {
			writeJSON(w, 403, map[string]string{"error": "YouTube 加速已过期，请重新开启"})
			return
		}
		if b.Action == "check" {
			writeJSON(w, 200, map[string]bool{"connected": v.used})
			return
		}
		if b.Action == "stop" {
			delete(q.leases, key)
		} else {
			v.expires = now.Add(youtubeLeaseTTL)
		}
	default:
		writeJSON(w, 400, map[string]string{"error": "未知操作"})
		return
	}
	writeJSON(w, 200, map[string]string{"token": b.Token})
}

func (lib *library) validYouTubeLease(key string, take bool) *youtubeLease {
	q := &lib.youtube
	q.mu.Lock()
	defer q.mu.Unlock()
	v := q.leases[key]
	if v == nil || !time.Now().Before(v.expires) || lib.accounts == nil {
		return nil
	}
	s := lib.accounts
	s.mu.Lock()
	defer s.mu.Unlock()
	session := s.sessions[v.session]
	if session == nil || session.Expires <= time.Now().Unix() {
		return nil
	}
	user := s.findLocked(session.User)
	if user == nil || user.Disabled || !user.can(permBooth) {
		return nil
	}
	if take {
		if v.active >= 32 {
			return nil
		}
		v.active++
	}
	return v
}

func (lib *library) youtubeHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			next.ServeHTTP(w, r)
			return
		}
		target := strings.ToLower(r.Host)
		node := lib.youtubeNode()
		if node == nil || !youtubeTarget(target) || r.URL.Path != "" || r.URL.RawQuery != "" || r.URL.User != nil || r.ProtoMajor != 1 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		raw, basic := strings.CutPrefix(r.Header.Get("Proxy-Authorization"), "Basic ")
		auth, err := base64.StdEncoding.DecodeString(raw)
		token, ok := strings.CutPrefix(string(auth), "vrc-video:")
		var lease *youtubeLease
		key := tokenKey(token)
		if basic && err == nil && ok && len(token) == 64 {
			lease = lib.validYouTubeLease(key, true)
		}
		if lease == nil {
			w.Header().Set("Proxy-Authenticate", `Basic realm="VRC-YouTube"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		defer func() { lib.youtube.mu.Lock(); lease.active--; lib.youtube.mu.Unlock() }()
		upstream, err := dialYouTubeNode(r.Context(), node, target)
		if err != nil {
			http.Error(w, "YouTube node unavailable", http.StatusBadGateway)
			return
		}
		defer upstream.Close()
		if lib.youtubeNode() != node || lib.validYouTubeLease(key, false) != lease {
			http.Error(w, "Video session ended", http.StatusForbidden)
			return
		}
		lib.youtube.mu.Lock()
		lease.used = true
		lib.youtube.mu.Unlock()
		client, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer client.Close()
		_ = client.SetDeadline(time.Time{})
		if _, err = rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil || rw.Flush() != nil {
			return
		}
		done := make(chan struct{}, 2)
		go func() { io.Copy(upstream, rw.Reader); done <- struct{}{} }()
		go func() { io.Copy(client, upstream); done <- struct{}{} }()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-r.Context().Done():
				return
			case <-ticker.C:
				if lib.youtubeNode() != node || lib.validYouTubeLease(key, false) != lease {
					return
				}
			}
		}
	})
}

func dialYouTubeNode(ctx context.Context, node *url.URL, target string) (net.Conn, error) {
	if !youtubeTarget(target) {
		return nil, errors.New("unsupported video host")
	}
	conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", node.Host)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: target}, Host: target, Header: make(http.Header)}
	password, _ := node.User.Password()
	req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(node.User.Username()+":"+password)))
	if err = req.Write(conn); err != nil {
		conn.Close()
		return nil, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil || resp.StatusCode != 200 {
		conn.Close()
		return nil, errors.New("video node unavailable")
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}
