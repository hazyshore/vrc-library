package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var sourceHostPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?\.[a-z]{2,63}$`)

func validSourceHost(h string) bool {
	return sourceHostPattern.MatchString(h) && !strings.Contains(h, "..") && h != "localhost" && !strings.HasSuffix(h, ".localhost") && !strings.HasSuffix(h, ".local") && !strings.HasSuffix(h, ".internal") && !strings.HasSuffix(h, ".lan") && net.ParseIP(h) == nil
}
func safeSourceURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.Scheme != "https" || u.User != nil || u.Port() != "" || !validSourceHost(strings.ToLower(u.Hostname())) {
		return nil, errors.New("只允许公开 HTTPS 地址")
	}
	return u, nil
}
func sourcePublicIP(ip net.IP) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return false
	}
	for _, s := range []string{"100.64.0.0/10", "198.18.0.0/15", "192.0.0.0/24", "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32", "2001::/23", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16"} {
		_, n, _ := net.ParseCIDR(s)
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

// 固定到已经检查的 IP 建连；每次重定向重新校验，避免来源链接访问 NAS 内网。
var sourceHTTP = &http.Client{
	Timeout: 18 * time.Second,
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return errors.New("跳转次数过多")
		}
		_, err := safeSourceURL(r.URL.String())
		return err
	},
	Transport: &http.Transport{TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 12 * time.Second, MaxIdleConnsPerHost: 2,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil || port != "443" {
				return nil, errors.New("不允许此端口")
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, errors.New("域名没有可用地址")
			}
			for _, ip := range ips {
				if !sourcePublicIP(ip.IP) {
					return nil, errors.New("域名解析到非公网地址，无法读取；可以手动填写候选资料")
				}
			}
			d := net.Dialer{Timeout: 8 * time.Second}
			return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	},
}
var sourceFetchSlots = make(chan struct{}, 4)

func fetchSource(ctx context.Context, raw string, maxBytes int64) ([]byte, string, error) {
	if _, err := safeSourceURL(raw); err != nil {
		return nil, "", err
	}
	select {
	case sourceFetchSlots <- struct{}{}:
		defer func() { <-sourceFetchSlots }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", boothUserAgent)
	res, err := sourceHTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("商店返回 HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes {
		return nil, "", errors.New("响应过大")
	}
	return data, res.Request.URL.String(), nil
}

var sourceMetaTag = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
var sourceAttr = regexp.MustCompile(`(?is)([a-z_:][a-z0-9_:.-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
var sourceTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func parseSourceMeta(page, base string) sourceCandidate {
	c := sourceCandidate{URL: base}
	for _, tag := range sourceMetaTag.FindAllString(page, -1) {
		a := map[string]string{}
		for _, m := range sourceAttr.FindAllStringSubmatch(tag, -1) {
			a[strings.ToLower(m[1])] = html.UnescapeString(firstNonEmpty(m[2], m[3]))
		}
		switch strings.ToLower(firstNonEmpty(a["property"], a["name"])) {
		case "og:title":
			c.Name = a["content"]
		case "og:image":
			if c.Thumb == "" {
				c.Thumb = a["content"]
			}
		case "og:site_name":
			c.Shop = a["content"]
		}
	}
	if c.Name == "" {
		if m := sourceTitle.FindStringSubmatch(page); m != nil {
			c.Name = html.UnescapeString(strings.TrimSpace(m[1]))
		}
	}
	if c.Thumb != "" {
		u, _ := url.Parse(base)
		img, err := url.Parse(c.Thumb)
		if err == nil {
			c.Thumb = u.ResolveReference(img).String()
		}
		if _, err := safeSourceURL(c.Thumb); err != nil {
			c.Thumb = ""
		}
	}
	return c
}
func (lib *library) handleSourcePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		URL string `json:"url"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&b) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	_, ref, err := canonicalSource(b.URL)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	page, final, err := fetchSource(r.Context(), ref, 3<<20)
	if err != nil {
		message := "暂时无法读取商店资料，可手动填写名称和封面，或打开商品页核对。"
		if strings.Contains(err.Error(), "非公网") {
			message = "当前网络将商店域名解析到非公网地址，暂时不能读取资料。可手动填写候选并打开商品页核对。"
		}
		writeJSON(w, 502, map[string]string{"error": message})
		return
	}
	c := parseSourceMeta(string(page), final)
	// 保留用户提供的商品身份，不采信网页里的 canonical / og:url。
	c.URL = ref
	c, err = normalizeSource(c)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "无法解析商品资料"})
		return
	}
	writeJSON(w, 200, c)
}
func (lib *library) handleSourceImage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "需要 GET", 405)
		return
	}
	lib.mu.RLock()
	item := lib.byID[r.URL.Query().Get("id")]
	src := ""
	preview := ""
	if item != nil {
		for _, c := range lib.settings.SourceReviews[bindKey(item)].Candidates {
			if c.ID == r.URL.Query().Get("candidate") {
				src = c.Thumb
				preview = c.Preview
				break
			}
		}
	}
	lib.mu.RUnlock()
	if matched, _ := regexp.MatchString(`^[a-f0-9]{64}$`, preview); matched {
		if data, err := os.ReadFile(filepath.Join(lib.dataPath("source-previews"), preview)); err == nil {
			w.Header().Set("Content-Type", http.DetectContentType(data))
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=3600")
			w.Write(data)
			return
		}
	}
	if src == "" {
		http.NotFound(w, r)
		return
	}
	data, _, err := fetchSource(r.Context(), src, 8<<20)
	if err != nil {
		http.Error(w, "商品图暂时无法读取，请打开商品页核对", 502)
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels {
		http.Error(w, "不是可用的商品图片", 502)
		return
	}
	types := map[string]string{"jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp"}
	if types[format] == "" {
		http.Error(w, "不支持的图片格式", 502)
		return
	}
	w.Header().Set("Content-Type", types[format])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
}
