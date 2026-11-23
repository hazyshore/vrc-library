package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 访问 BOOTH 的代理：填了代理地址（比如 NAS 上 Mihomo 的 http://127.0.0.1:7890）时 BOOTH 的请求先走代理，
// 代理连不上、超时或代理自己回 502/503/504 时改为直连，并在 proxyCooldown 内都直连（免得每个请求都先卡一下）。
// 只管 boothClient（商品资料、搜索、商品图）、Google 识图 API（source_vision.go）和名单里的图床（sourceImageCDN，候选商品图 / 图搜缩略图）；其他商店的商品页（sourceHTTP）要先自己解析域名、拦住内网地址，
// 走代理就检查不了，所以仍然直连。配置在数据目录 network.json。

const proxyCooldown = 5 * time.Minute

type proxyFallback struct {
	mu        sync.Mutex
	path      string
	proxy     *url.URL
	via       *http.Transport // 经代理
	direct    *http.Transport
	downUntil time.Time
	route     string // 最近一次请求走的路：proxy / direct / fallback
	lastErr   string // 最近一次代理出错的原因
	lastAt    time.Time
}

var boothNet = &proxyFallback{direct: newDirectTransport()}

func newDirectTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil // 不跟环境变量里的代理走，免得和这里的设置打架
	return t
}

func newProxyTransport(u *url.URL) *http.Transport {
	return &http.Transport{
		Proxy:                 http.ProxyURL(u),
		DialContext:           (&net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
}

// parseProxyURL：只接受 http / https / socks5，不带账号密码（地址会显示在设置页）。
func parseProxyURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, errors.New("代理地址格式不对，例如 http://127.0.0.1:7890")
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, errors.New("代理只支持 http、https、socks5")
	}
	if u.User != nil {
		return nil, errors.New("代理地址里不要带账号密码")
	}
	if u.Path != "" && u.Path != "/" || u.RawQuery != "" {
		return nil, errors.New("代理地址只填协议、主机和端口，例如 http://127.0.0.1:7890")
	}
	u.Path = ""
	return u, nil
}

func (p *proxyFallback) load(path string) {
	p.path = path
	var conf struct {
		Proxy string `json:"proxy"`
	}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &conf) == nil {
		if u, err := parseProxyURL(conf.Proxy); err == nil {
			p.set(u)
		}
	}
}

func (p *proxyFallback) set(u *url.URL) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.via != nil {
		p.via.CloseIdleConnections()
	}
	p.proxy, p.via, p.downUntil, p.lastErr, p.route = u, nil, time.Time{}, "", ""
	if u != nil {
		p.via = newProxyTransport(u)
	}
}

func (p *proxyFallback) save() error {
	p.mu.Lock()
	raw := ""
	if p.proxy != nil {
		raw = p.proxy.String()
	}
	path := p.path
	p.mu.Unlock()
	if path == "" {
		return nil
	}
	data, _ := json.MarshalIndent(map[string]string{"proxy": raw}, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// proxyFailed：这次经代理的结果算不算「代理不可用」（要回退直连）。
func proxyFailed(resp *http.Response, err error) bool {
	if err != nil {
		return true
	}
	switch resp.StatusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func (p *proxyFallback) RoundTrip(req *http.Request) (*http.Response, error) {
	return p.roundTrip(req, nil)
}

// report 属于这一个请求，不能用共享的最近访问状态推断文件正在走哪条线路。
func (p *proxyFallback) roundTrip(req *http.Request, report func(string)) (*http.Response, error) {
	if report == nil {
		report = func(string) {}
	}
	p.mu.Lock()
	via, down := p.via, time.Now().Before(p.downUntil)
	p.mu.Unlock()
	if via == nil || down {
		report("direct")
		p.note("direct", "")
		return p.direct.RoundTrip(req)
	}
	// 有请求体的要能重放才能回退（BOOTH 的请求都是 GET，这里只是保险）
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		report("proxy")
		return via.RoundTrip(req)
	}
	report("proxy")
	resp, err := via.RoundTrip(req)
	if !proxyFailed(resp, err) {
		p.note("proxy", "")
		return resp, nil
	}
	if req.Context().Err() != nil { // 调用方自己取消或超时：不算代理坏了
		if err == nil {
			return resp, nil
		}
		return nil, err
	}
	reason := ""
	if err != nil {
		reason = err.Error()
	} else {
		reason = fmt.Sprintf("代理返回 HTTP %d", resp.StatusCode)
		resp.Body.Close()
	}
	p.mu.Lock()
	if p.via == via {
		p.downUntil = time.Now().Add(proxyCooldown)
	}
	p.mu.Unlock()
	p.note("fallback", reason)
	again := req.Clone(req.Context())
	if req.GetBody != nil {
		if again.Body, err = req.GetBody(); err != nil {
			return nil, err
		}
	}
	report("direct")
	return p.direct.RoundTrip(again)
}

func (p *proxyFallback) note(route, reason string) {
	p.mu.Lock()
	p.route, p.lastAt = route, time.Now()
	if reason != "" {
		p.lastErr = reason
	}
	p.mu.Unlock()
}

func (p *proxyFallback) state() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]any{"proxy": "", "route": p.route, "lastError": p.lastErr}
	if p.proxy != nil {
		out["proxy"] = p.proxy.String()
	}
	if !p.lastAt.IsZero() {
		out["lastAt"] = p.lastAt.Unix()
	}
	if time.Now().Before(p.downUntil) {
		out["downUntil"] = p.downUntil.Unix()
	}
	return out
}

// probe：分别经代理和直连访问一次 BOOTH 首页，测连通和耗时（不影响回退状态）。
func probeBooth(ctx context.Context, t http.RoundTripper) map[string]any {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://booth.pm/ja", nil)
	req.Header.Set("User-Agent", boothUserAgent)
	start := time.Now()
	resp, err := (&http.Client{Transport: t, Timeout: 15 * time.Second}).Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return map[string]any{"ok": false, "ms": ms, "error": err.Error()}
	}
	resp.Body.Close()
	return map[string]any{"ok": resp.StatusCode >= 200 && resp.StatusCode < 300, "ms": ms, "status": resp.StatusCode}
}

// 用新连接测已保存的 HTTP 代理，避免连接池掩盖 CONNECT 握手失败。
func probeBoothProxy(ctx context.Context, via *http.Transport, scheme string) map[string]any {
	t := via.Clone()
	defer t.CloseIdleConnections()
	if scheme != "http" && scheme != "https" {
		return probeBooth(ctx, t)
	}
	var connectStatus atomic.Int32
	t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, req *http.Request, resp *http.Response) error {
		if req.Host == "booth.pm:443" {
			connectStatus.Store(int32(resp.StatusCode))
		}
		return nil
	}
	result := probeBooth(ctx, t)
	if reason, failed := result["error"].(string); failed {
		if status := connectStatus.Load(); status != 0 {
			result["error"] = fmt.Sprintf("booth.pm 的代理 CONNECT 返回 HTTP %d。%s", status, reason)
		} else {
			result["error"] = "未收到 booth.pm 的代理 CONNECT 响应。" + reason
		}
	}
	return result
}

// handleNetwork：GET /api/network 看状态；POST {proxy} 保存（空 = 不用代理），POST {action:"test"} 测速。只有管理员。
func (lib *library) handleNetwork(w http.ResponseWriter, r *http.Request) {
	p := boothNet
	if r.Method == http.MethodPost {
		var body struct {
			Proxy  *string `json:"proxy"`
			Action string  `json:"action"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		if body.Action == "test" {
			out := p.state()
			p.mu.Lock()
			via, proxy := p.via, p.proxy
			p.mu.Unlock()
			if via != nil {
				out["viaProxy"] = probeBoothProxy(r.Context(), via, proxy.Scheme)
			}
			out["viaDirect"] = probeBooth(r.Context(), p.direct)
			writeJSON(w, 200, out)
			return
		}
		if body.Proxy != nil {
			u, err := parseProxyURL(*body.Proxy)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			p.set(u)
			if err := p.save(); err != nil {
				writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
				return
			}
			if u != nil {
				lib.note(r, "settings", "设置访问 BOOTH 的代理："+u.String())
			} else {
				lib.note(r, "settings", "关闭访问 BOOTH 的代理")
			}
		}
	}
	writeJSON(w, 200, p.state())
}
