package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 商店网络代理：设置代理地址后，受支持的商店请求先走代理。
// 代理连不上、超时或返回 502/503/504 时只让当前主机暂时直连，避免图片超时牵连文件下载。
// 用于 BOOTH、Google 识图 API、名单里的图床和四家商店的公开页面。
// 自定义来源仍由 sourceHTTP 直连并校验公网地址。配置在数据目录 network.json。

const proxyCooldown = 5 * time.Minute

type proxyFailure struct {
	until  time.Time
	reason string
}

type proxyFallback struct {
	managed   *proxyFallback
	managedOn atomic.Bool
	mu        sync.Mutex
	path      string
	proxy     *url.URL
	via       *http.Transport // 经代理
	direct    *http.Transport
	cooldown  map[string]proxyFailure
	lastHost  string
	route     string // 最近一次请求走的路：proxy / direct / fallback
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
	p.proxy, p.via, p.cooldown, p.route = u, nil, nil, ""
	p.lastHost = ""
	p.lastAt = time.Time{}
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
	return p.forRequest(req).roundTrip(req, nil)
}

func (p *proxyFallback) forRequest(r *http.Request) *proxyFallback {
	if p.managedOn.Load() {
		host := strings.ToLower(r.URL.Hostname())
		if host == "booth.pm" || strings.HasSuffix(host, ".booth.pm") || host == "booth.pximg.net" || strings.HasSuffix(host, ".booth.pximg.net") {
			return p.managed
		}
	}
	return p
}

// 只有读取公开商品页面和图片的客户端使用这条线路。购买记录、密钥、
// 文件下载、AI 和用户填写的自定义地址仍使用各自原来的客户端。
type publicStoreTransport struct {
	network *proxyFallback
}

func (t publicStoreTransport) route(r *http.Request) *proxyFallback {
	p := t.network
	if p.managedOn.Load() && r.Method == http.MethodGet && publicStoreResource(r.URL.String()) {
		return p.managed
	}
	return p.forRequest(r)
}

func (t publicStoreTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return t.route(r).roundTrip(r, nil)
}

func publicStoreResource(raw string) bool {
	if storeHost(raw) != "" {
		return true
	}
	u, err := safeSourceURL(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range productImageDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func (p *proxyFallback) transport() (*http.Transport, *url.URL) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.via, p.proxy
}

// report 属于这一个请求，不能用共享的最近访问状态推断文件正在走哪条线路。
func (p *proxyFallback) roundTrip(req *http.Request, report func(route, reason string)) (*http.Response, error) {
	if report == nil {
		report = func(string, string) {}
	}
	host := strings.ToLower(req.URL.Hostname())
	p.mu.Lock()
	via, down := p.via, time.Now().Before(p.cooldown[host].until)
	p.mu.Unlock()
	if via == nil || down {
		if down {
			report("direct", "cooldown")
		} else {
			report("direct", "no-proxy")
		}
		p.note(via, host, "direct", "")
		return p.direct.RoundTrip(req)
	}
	// 有请求体的要能重放才能回退（BOOTH 的请求都是 GET，这里只是保险）
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		report("proxy", "")
		return via.RoundTrip(req)
	}
	report("proxy", "")
	resp, err := via.RoundTrip(req)
	if !proxyFailed(resp, err) {
		p.note(via, host, "proxy", "")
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
	p.note(via, host, "fallback", reason)
	again := req.Clone(req.Context())
	if req.GetBody != nil {
		if again.Body, err = req.GetBody(); err != nil {
			return nil, err
		}
	}
	report("direct", "fallback")
	return p.direct.RoundTrip(again)
}

func (p *proxyFallback) note(via *http.Transport, host, route, reason string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.via != via {
		return
	}
	p.route, p.lastAt, p.lastHost = route, time.Now(), host
	if reason != "" {
		if p.cooldown == nil {
			p.cooldown = make(map[string]proxyFailure)
		}
		for key, failure := range p.cooldown {
			if !p.lastAt.Before(failure.until) {
				delete(p.cooldown, key)
			}
		}
		p.cooldown[host] = proxyFailure{p.lastAt.Add(proxyCooldown), reason}
	} else if route == "proxy" {
		delete(p.cooldown, host)
	}
}

func (p *proxyFallback) state() map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]any{"proxy": "", "route": p.route, "lastError": ""}
	if p.proxy != nil {
		out["proxy"] = p.proxy.String()
	}
	if !p.lastAt.IsZero() {
		out["lastAt"] = p.lastAt.Unix()
	}
	if failure := p.cooldown[p.lastHost]; time.Now().Before(failure.until) {
		out["downUntil"] = failure.until.Unix()
		out["lastError"] = failure.reason
	}
	return out
}

// Both routes fetch the same public BOOTH item and its full-size image.
const boothProbeItem = "https://booth.pm/ja/items/7997763.json"
const boothProbeImage = "https://booth.pximg.net/9cebbdd0-e990-4276-b6ea-dc4e15a063f1/i/7997763/28d100d3-9259-4128-bdf8-4deb2b5e3ba1_base_resized.jpg"

func probeBooth(ctx context.Context, t http.RoundTripper) map[string]any {
	return probeBoothResource(ctx, t, boothProbeItem, "application/json")
}

func probeBoothResource(ctx context.Context, t http.RoundTripper, target, contentType string) map[string]any {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	req.Header.Set("User-Agent", boothUserAgent)
	if contentType != "text/html" {
		req.Header.Set("Referer", "https://booth.pm/")
	}
	start := time.Now()
	resp, err := t.RoundTrip(req)
	if err != nil {
		return map[string]any{"ok": false, "ms": time.Since(start).Milliseconds(), "error": err.Error()}
	}
	defer resp.Body.Close()
	result := map[string]any{"ok": false, "ms": time.Since(start).Milliseconds(), "status": resp.StatusCode}
	if contentType == "text/html" && resp.StatusCode >= 300 && resp.StatusCode < 400 && resp.Header.Get("Location") != "" {
		result["redirect"] = true
		return result
	}
	if resp.StatusCode != http.StatusOK {
		return result
	}
	if kind := resp.Header.Get("Content-Type"); !strings.HasPrefix(kind, contentType) {
		result["error"] = "商店返回了意外的内容类型"
		return result
	}
	const maxSample = 8 << 20
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, maxSample+1))
	result["ms"] = time.Since(start).Milliseconds()
	if err != nil || n == 0 || n > maxSample {
		result["error"] = "未能完整读取测速样本"
		return result
	}
	result["ok"], result["bytes"] = true, n
	return result
}

// 用新连接测已保存的 HTTP 代理，避免连接池掩盖 CONNECT 握手失败。
func probeBoothProxy(ctx context.Context, via *http.Transport, scheme string) map[string]any {
	return probeBoothProxyResource(ctx, via, scheme, boothProbeItem, "application/json")
}

func probeBoothProxyResource(ctx context.Context, via *http.Transport, scheme, target, contentType string) map[string]any {
	t := via.Clone()
	defer t.CloseIdleConnections()
	if scheme != "http" && scheme != "https" {
		return probeBoothResource(ctx, t, target, contentType)
	}
	u, _ := url.Parse(target)
	host := u.Hostname()
	var connectStatus atomic.Int32
	t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, req *http.Request, resp *http.Response) error {
		if req.Host == host+":443" {
			connectStatus.Store(int32(resp.StatusCode))
		}
		return nil
	}
	result := probeBoothResource(ctx, t, target, contentType)
	if reason, failed := result["error"].(string); failed {
		if status := connectStatus.Load(); status != 0 {
			result["error"] = fmt.Sprintf("%s 的代理 CONNECT 返回 HTTP %d。%s", host, status, reason)
		} else {
			result["error"] = fmt.Sprintf("未收到 %s 的代理 CONNECT 响应。%s", host, reason)
		}
	}
	return result
}

func (lib *library) networkState() map[string]any {
	out := boothNet.state()
	a := lib.boothAccelerator
	if a == nil && deployment == "docker" {
		out["acceleratorDocker"] = true
	}
	if a != nil {
		status := a.status()
		out["accelerator"] = status
		if status.Enabled {
			managed := a.route.state()
			for _, key := range []string{"route", "lastError", "lastAt", "downUntil"} {
				delete(out, key)
				if value, ok := managed[key]; ok {
					out[key] = value
				}
			}
		}
	}
	return out
}

func (lib *library) compareBoothRoutes(ctx context.Context) map[string]any {
	out := lib.networkState()
	network := boothNet
	if a := lib.boothAccelerator; a != nil && boothNet.managedOn.Load() {
		network = a.route
	}
	via, proxy := network.transport()
	direct := network.direct.Clone()
	defer direct.CloseIdleConnections()
	type sample struct {
		key, target, contentType string
	}
	samples := []sample{
		{"item", boothProbeItem, "application/json"}, {"image", boothProbeImage, "image/"},
		{"gumroad", "https://gumroad.com/", "text/html"}, {"payhip", "https://payhip.com/", "text/html"},
		{"itch", "https://itch.io/", "text/html"}, {"jinxxy", "https://jinxxy.com/", "text/html"},
	}
	type result struct {
		key  string
		data map[string]any
	}
	results := make(chan result, len(samples)*2)
	for _, s := range samples {
		go func() {
			results <- result{s.key + "Direct", probeBoothResource(ctx, direct, s.target, s.contentType)}
		}()
		go func() {
			var data map[string]any
			if via != nil {
				data = probeBoothProxyResource(ctx, via, proxy.Scheme, s.target, s.contentType)
			}
			results <- result{s.key + "Proxy", data}
		}()
	}
	for range len(samples) * 2 {
		r := <-results
		if r.data != nil {
			out[r.key] = r.data
		}
	}
	out["viaDirect"] = out["itemDirect"]
	if itemProxy, ok := out["itemProxy"]; ok {
		out["viaProxy"] = itemProxy
	}
	return out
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
			writeJSON(w, 200, lib.compareBoothRoutes(r.Context()))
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
				lib.note(r, "settings", "设置商店外部代理："+u.String())
			} else {
				lib.note(r, "settings", "关闭商店外部代理")
			}
		}
	}
	writeJSON(w, 200, lib.networkState())
}
