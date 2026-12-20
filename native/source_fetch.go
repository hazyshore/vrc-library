package main

import (
	"bytes"
	"context"
	"crypto/sha256"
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
			return dialPublicHost(ctx, network, host, port)
		},
	},
}

func dialPublicHost(ctx context.Context, network, host, port string) (net.Conn, error) {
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
}

var sourceFetchSlots = make(chan struct{}, 4)

func fetchSource(ctx context.Context, raw string, maxBytes int64) ([]byte, string, error) {
	return fetchSourceWith(ctx, sourceHTTP, raw, maxBytes)
}

func fetchSourceWith(ctx context.Context, client *http.Client, raw string, maxBytes int64) ([]byte, string, error) {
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
	res, err := client.Do(req)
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

// 图搜缩略图和商店图床：Google 的 gstatic、Jinxxy / Gumroad 的图床在国内直连常常连不上，
// 这些固定的公网图床域名走商店代理（代理不可用时照样直连）。
// 只认这张名单（跳转也要留在名单里），所以不用像任意商品页那样先查 IP 防内网。
var productImageDomains = []string{"jinxxy-cdn.com", "jinxxy.com", "gumroad.com", "gumroadusercontent.com", "itch.zone", "payhip.com"}
var sourceImageCDN = append([]string{"gstatic.com", "googleusercontent.com", "ggpht.com", "pximg.net", "bing.net", "bing.com"}, productImageDomains...)

func proxiedImageURL(raw string) bool {
	u, err := safeSourceURL(raw)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, d := range sourceImageCDN {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

var sourceImageHTTP = &http.Client{Timeout: 30 * time.Second, Transport: publicStoreTransport{boothNet},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 4 || !proxiedImageURL(r.URL.String()) {
			return errors.New("不支持的图片跳转")
		}
		return nil
	}}

// fetchSourceImage：名单里的图床经代理取，其他地址仍走 fetchSource（直连、拦内网）。
func fetchSourceImage(ctx context.Context, raw string, maxBytes int64) ([]byte, error) {
	if !proxiedImageURL(raw) {
		data, _, err := fetchSource(ctx, raw, maxBytes)
		return data, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", boothUserAgent)
	res, err := sourceImageHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("图床返回 HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("响应过大")
	}
	return data, nil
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
	page, final, err := fetchStorePage(r.Context(), ref, 3<<20)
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
	lib.mu.RLock()
	visible := lib.visibilityFor(r).streamBoothVisible(lib, parseBoothRef(c.URL), c.Name+" "+c.Evidence)
	lib.mu.RUnlock()
	if !visible {
		writeJSON(w, 404, map[string]string{"error": "这个商品当前不可见"})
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
	vis := lib.visibilityFor(r)
	item := lib.item(r.URL.Query().Get("id"))
	src := ""
	preview := ""
	key, cid := "", r.URL.Query().Get("candidate")
	if item != nil && vis.allows(lib, item) {
		key = bindKey(item)
		for _, c := range lib.settings.SourceReviews[bindKey(item)].Candidates {
			if c.ID == r.URL.Query().Get("candidate") && vis.streamBoothVisible(lib, parseBoothRef(c.URL), c.Name+" "+c.Evidence) {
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
	data, err := fetchSourceImage(r.Context(), src, 8<<20)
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
	lib.cacheSourcePreview(key, cid, data)
	w.Header().Set("Content-Type", types[format])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
}

// cacheSourcePreview：候选商品图读到一次就存进 source-previews，下次直接给，不再联网（也不怕图床过期）。
func (lib *library) cacheSourcePreview(key, cid string, data []byte) {
	if key == "" || cid == "" || len(data) > 2<<20 {
		return
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	dir := lib.dataPath("source-previews")
	if os.MkdirAll(dir, 0700) != nil || writeBytesAtomic(filepath.Join(dir, hash), data) != nil {
		return
	}
	lib.updateSources(func(rows map[string]sourceReview, _ *settings) error {
		rev, ok := rows[key]
		for i := range rev.Candidates {
			if ok && rev.Candidates[i].ID == cid && rev.Candidates[i].Preview == "" {
				rev.Candidates[i].Preview = hash
				rows[key] = rev
				return nil
			}
		}
		return errSourceSkip
	})
}

// readSourceMeta：读商品页的名称、作者、封面（测试里换掉，不联网）。
var readSourceMeta = func(ctx context.Context, ref string) (sourceCandidate, bool) {
	page, final, err := fetchStorePage(ctx, ref, 6<<20)
	if err != nil {
		return sourceCandidate{}, false
	}
	return parseSourceMeta(string(page), final), true
}

// handleSourceDirect：POST /api/source-direct {id, url}。「在 BOOTH 上找」窗口里直接填其他商店（Payhip、Gumroad、
// Jinxxy、itch.io 等）的商品链接：保存为候选并立即确认，一步记成已确认来源。
// 能读到商品页时顺便记下商品名、作者和封面地址（读不到也照样保存）。非 BOOTH 来源只记链接和名称，
// 不抓商品图、不写下载说明，也不参与标签整理（标签只来自 BOOTH 商品资料）。BOOTH 链接请用上面的「绑定」。
func (lib *library) handleSourceDirect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&b) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	platform, ref, err := canonicalSource(b.URL)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if platform == "booth" {
		writeJSON(w, 400, map[string]string{"error": "这是 BOOTH 商品链接，请粘贴到上面的「BOOTH 商品链接 / 商品号」再点「绑定」"})
		return
	}
	c := sourceCandidate{URL: ref, Evidence: "在「在 BOOTH 上找」窗口里手动填写"}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	if meta, ok := readSourceMeta(ctx, ref); ok {
		c.Name, c.Shop, c.Thumb = meta.Name, meta.Shop, meta.Thumb
	}
	cancel()
	if c, err = normalizeSource(c); err != nil {
		c, err = normalizeSource(sourceCandidate{URL: ref, Evidence: c.Evidence}) // 读到的资料有问题时只存链接
	}
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	key, title := "", ""
	err = lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		item := lib.item(b.ID)
		if item == nil {
			return errors.New("素材已不存在，请刷新")
		}
		if item.Booth != "" {
			return errors.New("这个素材已绑定 BOOTH 商品号，请先在详情里更换或解除")
		}
		key, title = bindKey(item), item.Title
		for id, other := range lib.byID {
			if id != item.ID && bindKey(other) == key {
				return errors.New("存在同名同大小的素材，无法唯一关联；请先处理重复素材")
			}
		}
		rev := rows[key]
		found := false
		for i, old := range rev.Candidates {
			if old.ID == c.ID {
				rev.Candidates[i].Rejected = false
				if rev.Candidates[i].Name == "" {
					rev.Candidates[i].Name = c.Name
				}
				found = true
			}
		}
		if !found {
			if len(rev.Candidates) >= 30 {
				return errors.New("这个素材的候选已满 30 个，请先在「来源核对」里清理")
			}
			rev.Candidates = append(rev.Candidates, c)
		}
		rev.Confirmed = c.ID
		rev.Updated = time.Now().UnixMilli()
		rows[key] = rev
		delete(s.NoSource, key) // 有来源了，就不再是「无公开来源」
		return nil
	})
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	name := c.Name
	if name == "" {
		name = c.URL
	}
	lib.note(r, "bind", "给「"+title+"」记录 "+platform+" 来源："+name)
	lib.contrib(r, "bind", "给「"+title+"」确认商品来源", lib.contribs.pts("bind"), []string{"bind:" + key}, nil)
	lib.touchMatch(key)
	writeJSON(w, 200, map[string]any{"ok": true, "source": c})
}
