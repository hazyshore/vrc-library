package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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
		return nil, "", productHTTPStatus(res.StatusCode)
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
	platform, ref, err := canonicalSource(b.URL)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	page, final, err := fetchStorePage(r.Context(), ref, 3<<20)
	var c sourceCandidate
	if err == nil {
		if platform == "payhip" {
			c = parseProduct(string(page), final)
		} else {
			c = parseSourceMeta(string(page), final)
		}
		if blockedProductName(c.Name) || c.Name == "" && c.Thumb == "" {
			err = errors.New("未读到商品")
		}
	}
	if err != nil {
		if fresh, notice := lib.productFallback(r.Context(), currentUser(r), ref); notice == "" {
			c, err = fresh, nil
		}
	}
	if err != nil {
		message := "暂时无法读取商店资料，可手动填写名称和封面，或打开商品页核对。"
		if strings.Contains(err.Error(), "非公网") {
			message = "当前网络将商店域名解析到非公网地址，暂时不能读取资料。可手动填写候选并打开商品页核对。"
		}
		writeJSON(w, 502, map[string]string{"error": message})
		return
	}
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
	shot := r.URL.Query().Get("image")
	inline := r.URL.Query().Get("inline")
	gallery := false
	importedCover := false
	var local archiveTarget
	key, cid := "", r.URL.Query().Get("candidate")
	if item != nil && vis.allows(lib, item) {
		key = bindKey(item)
		for _, c := range lib.settings.SourceReviews[bindKey(item)].Candidates {
			if c.ID == r.URL.Query().Get("candidate") && vis.streamBoothVisible(lib, parseBoothRef(c.URL), c.Name+" "+c.Evidence) {
				src, preview = c.Thumb, c.Preview
				importedCover = c.Details != nil && c.Details.Imported && preview != "" && inline == "" && (shot == "" || shot == "0")
				if inline != "" {
					src, preview = "", ""
					idx, err := strconv.Atoi(inline)
					if err == nil && idx >= 0 && c.Details != nil && c.Details.Body != nil && idx < len(c.Details.Body.Images) && !c.Rejected && lib.settings.SourceReviews[key].Confirmed == cid {
						src = productImage(c.Details.Body.Images[idx])
					}
				} else if shot != "" {
					idx, err := strconv.Atoi(shot)
					if err != nil || idx < 0 || c.Details == nil || idx >= len(c.Details.Images) || c.Rejected || lib.settings.SourceReviews[key].Confirmed != cid {
						src, preview = "", ""
					} else {
						src = c.Details.Images[idx]
						gallery = true
						if src != c.Thumb || preview == "" {
							preview = fmt.Sprintf("%x", sha256.Sum256([]byte("product-image\x00"+src)))
						}
					}
				}
				break
			}
		}
	}
	if src != "" && item != nil && item.Source != nil && item.Source.ID == cid {
		local, _ = lib.archiveTargetLocked(item)
	}
	lib.mu.RUnlock()
	if !importedCover && src != "" && local.serveImage(w, r, src) {
		return
	}
	if inline != "" {
		if src == "" {
			http.NotFound(w, r)
			return
		}
		lib.serveProductMedia(w, r, src, true)
		return
	}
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
	if gallery {
		dir := lib.dataPath("source-previews")
		if os.MkdirAll(dir, 0700) == nil {
			hash := fmt.Sprintf("%x", sha256.Sum256([]byte("product-image\x00"+src)))
			_ = writeBytesAtomic(filepath.Join(dir, hash), data)
			lib.products.scheduleClean()
		}
	} else {
		lib.cacheSourcePreview(key, cid, src, data)
	}
	w.Header().Set("Content-Type", types[format])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
}

// cacheSourcePreview：候选商品图读到一次就存进 source-previews，下次直接给，不再联网（也不怕图床过期）。
func (lib *library) cacheSourcePreview(key, cid, src string, data []byte) {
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
			if ok && rev.Candidates[i].ID == cid && rev.Candidates[i].Thumb == src && rev.Candidates[i].Preview == "" {
				rev.Candidates[i].Preview = hash
				rows[key] = rev
				return nil
			}
		}
		return errSourceSkip
	})
}

// 只把可操作的失败原因传给页面，避免带出代理凭据、请求参数或本地地址。
func productReadNotice(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.As(err, &dns):
		return "服务端无法解析商店域名，请检查 DNS。"
	case errors.As(err, &cert):
		return "服务端无法验证商店的 HTTPS 证书。"
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout():
		return "服务端连接商店超时。"
	case strings.HasPrefix(err.Error(), "商店返回 HTTP "):
		return err.Error() + "。"
	case err.Error() == "响应过大":
		return "商品页超过读取大小限制。"
	default:
		return "服务端未能连接商店，请检查网络。"
	}
}

// readSourceMeta：读商品页的名称、作者、封面（测试里换掉，不联网）。
var readSourceMeta = func(ctx context.Context, ref string) (sourceCandidate, string) {
	page, final, err := fetchStorePage(ctx, ref, 6<<20)
	if err != nil {
		var status productHTTPStatus
		if errors.As(err, &status) && (status == http.StatusAccepted || status == http.StatusForbidden) && storeProductURL("payhip", ref) != "" {
			return sourceCandidate{}, productReadNotice(err) + "请在浏览器打开 Payhip 商品页，完成验证后重试。"
		}
		return sourceCandidate{gone: errors.As(err, &status) && status.gone()}, productReadNotice(err)
	}
	c := parseProduct(string(page), final)
	if blockedProductName(c.Name) {
		return sourceCandidate{}, "商店返回了验证页或错误页。"
	}
	d := c.Details
	if (c.Name == "" && c.Thumb == "") || (d != nil && c.Thumb == "" && d.Price == "" && d.Desc == "" && d.Body == nil && len(d.Images) == 0) {
		return sourceCandidate{}, "已连接商店，但页面中没有可用的商品资料。"
	}
	return c, ""
}

// resolveProduct 只信任用户填写的商品地址。资料暂时读不到时仍可保存链接。
func resolveProduct(ctx context.Context, ref, evidence string) (sourceCandidate, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	meta, notice := readSourceMeta(ctx, ref)
	if notice == "" {
		meta.URL, meta.Evidence = ref, evidence
		if normalized, err := normalizeSource(meta); err == nil {
			normalized.Details = meta.Details
			return normalized, "", nil
		}
		notice = "商品页返回的资料格式无效。"
	}
	c, err := normalizeSource(sourceCandidate{URL: ref, Evidence: evidence})
	c.gone = meta.gone
	return c, notice, err
}

// 合并时沿用候选身份、人工填写的证据和本地预览，商店资料独立于主来源选择。
func mergeProduct(old, fresh sourceCandidate) sourceCandidate {
	previous := old
	if old.Details == fresh.Details && fresh.Details != nil {
		previous.Details = nil
	}
	old.Rejected = false
	if fresh.Details != nil {
		fresh.Thumb = productCover(fresh)
		if old.Evidence == "上传时关联" || old.Evidence == "手动关联商品" || old.Evidence == "从商品资料恢复" || old.Evidence == "从下载说明识别" || old.Name == old.URL {
			old.Name = firstNonEmpty(fresh.Name, old.Name)
			old.Shop = firstNonEmpty(fresh.Shop, old.Shop)
		}
		if fresh.Thumb != "" && fresh.Thumb != old.Thumb {
			old.Thumb = fresh.Thumb
			old.Preview = ""
		}
		details := *fresh.Details
		if prev := old.Details; prev != nil {
			if details.Body == nil && prev.Body != nil && (!details.Imported || details.Desc == "" || details.Desc == prev.Desc) {
				details.Body = prev.Body
				details.Desc = prev.Desc
			}
			details.Desc = firstNonEmpty(details.Desc, prev.Desc)
			details.Price = firstNonEmpty(details.Price, prev.Price)
			if len(details.Images) == 0 {
				details.Images = prev.Images
			}
			if len(details.Tags) == 0 {
				details.Tags = prev.Tags
			}
		}
		old.Details = &details
	}
	old.Name = firstNonEmpty(old.Name, fresh.Name)
	old.Shop = firstNonEmpty(old.Shop, fresh.Shop)
	old.Thumb = firstNonEmpty(old.Thumb, fresh.Thumb)
	if fresh.Details != nil {
		updateProductChange(previous, &old)
	}
	return old
}

func confirmProduct(s *settings, key string, c sourceCandidate) error {
	if err := addSourceCandidate(s.SourceReviews, key, c); err != nil {
		return err
	}
	rev := s.SourceReviews[key]
	for i, old := range rev.Candidates {
		if old.ID == c.ID {
			rev.Candidates[i] = mergeProduct(old, c)
			break
		}
	}
	rev.Confirmed = c.ID
	rev.Updated = time.Now().UnixMilli()
	s.SourceReviews[key] = rev
	delete(s.NoSource, key)
	return nil
}

// 仅接收公开商品字段，忽略网页中的链接身份、下载地址和 HTML。
func browserProduct(ref string, card catalogCard) (sourceCandidate, error) {
	c, err := normalizeSource(sourceCandidate{URL: ref, Name: sourceGPTClip(card.Name, 450), Shop: sourceGPTClip(card.Shop, 150)})
	if err != nil {
		return c, err
	}
	d := &productDetails{BodyVersion: 1, Fetched: time.Now().Unix(), ViaBrowser: true, Desc: sourceGPTClip(card.Desc, 24000), Price: sourceGPTClip(card.Price, 80)}
	if base, err := safeSourceURL(ref); err == nil {
		d.readDescription(base, card.BodyHTML)
		d.Desc = sourceGPTClip(d.Desc, 24000)
	}
	for _, src := range append([]string{card.Thumb}, card.Images...) {
		if src = productImage(src); src != "" && !containsString(d.Images, src) && len(d.Images) < 12 {
			d.Images = append(d.Images, src)
		}
	}
	if len(d.Images) > 0 {
		c.Thumb = d.Images[0]
	}
	for _, tag := range card.Tags {
		d.addTags(tag)
	}
	if c.Name == "" || blockedProductName(c.Name) || d.Body == nil && d.Desc == "" && c.Thumb == "" && d.Price == "" {
		return c, errors.New("没有读到完整的商品资料，请先打开公开商品页")
	}
	c.Details = d
	return c, nil
}

// 预览、上传和手动刷新使用相同的补全顺序。专用浏览器也必须返回同一店铺的同一件商品。
func (lib *library) productFallback(ctx context.Context, a *account, ref string) (sourceCandidate, string) {
	c, notice := lib.assists.read(ctx, a, ref)
	if notice != "" && a != nil && a.can(permBooth) && storeProductURL("payhip", ref) != "" {
		var out catalogResult
		lib.payhipFallback(ctx, a, ref, "", &out)
		if len(out.Cards) == 1 {
			if fresh, err := browserProduct(ref, out.Cards[0]); err == nil {
				fresh.Details.ViaBrowser = false // 此标记仅用于页面上的「由扩展补全」
				return fresh, ""
			}
		}
	}
	return c, notice
}

func (lib *library) handleSourceDirect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		ID     string      `json:"id"`
		URL    string      `json:"url"`
		Action string      `json:"action"`
		Card   catalogCard `json:"card"`
		Cover  []byte      `json:"cover"`
	}
	limit := int64(256 << 10)
	if r.URL.Query().Get("import") == "payhip" {
		limit = 3 << 20
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(&b) != nil {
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
	var c sourceCandidate
	var before *productDetails
	var notice string
	assisted := false
	importing := b.Action == "import-payhip"
	switch b.Action {
	case "import-payhip":
		c, err = importedPayhipProduct(ref, b.Card, b.Cover)
	case "supplement":
		if storeBrowseURL(platform, "", 1) == "" || extensionSettings.get().Disabled {
			writeJSON(w, 403, map[string]string{"error": "未开放扩展补全"})
			return
		}
		c, err = browserProduct(ref, b.Card)
	case "unlink":
		c, err = normalizeSource(sourceCandidate{URL: ref})
	case "", "link", "refresh":
		c, notice, err = resolveProduct(r.Context(), ref, "手动关联商品")
		if err == nil && c.Details == nil && storeBrowseURL(platform, "", 1) != "" {
			lib.mu.RLock()
			item := lib.item(b.ID)
			allowed := item != nil && lib.visibilityFor(r).allows(lib, item)
			if allowed && b.Action == "refresh" {
				allowed = false
				rev := lib.settings.SourceReviews[bindKey(item)]
				for _, old := range rev.Candidates {
					if old.ID == c.ID && !old.Rejected && old.ID == rev.Confirmed && item.Booth == "" {
						allowed, before = true, old.Details
						break
					}
				}
			}
			lib.mu.RUnlock()
			if allowed {
				fresh, status := lib.productFallback(r.Context(), currentUser(r), ref)
				if status == "" {
					fresh.Evidence = c.Evidence
					c, assisted = fresh, true
				} else {
					notice += status
				}
			}
		}
		if b.Action == "refresh" && c.Details == nil && !c.gone {
			writeJSON(w, 502, map[string]string{"error": notice})
			return
		}
	default:
		err = errors.New("不支持的操作")
	}
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	key, title := "", ""
	err = lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		item := lib.item(b.ID)
		if item == nil || !lib.visibilityFor(r).allows(lib, item) {
			return errors.New("素材已不存在，请刷新")
		}
		if item.Booth != "" && b.Action == "" {
			return errors.New("这个素材已绑定 BOOTH 商品号，请先在详情里更换或解除")
		}
		key, title = bindKey(item), item.Title
		for id, other := range lib.byID {
			if id != item.ID && bindKey(other) == key {
				return errors.New("存在同名同大小的素材，无法唯一关联；请先处理重复素材")
			}
		}
		rev := rows[key]
		if b.Action == "unlink" {
			for _, old := range rev.Candidates {
				if old.ID == c.ID && old.ID == rev.Confirmed && item.Booth == "" {
					rev.Confirmed = ""
					rev.Updated = time.Now().UnixMilli()
					rows[key] = rev
					return nil
				}
			}
			return errors.New("关联已变更，请刷新")
		}
		if b.Action == "refresh" || b.Action == "supplement" || importing {
			for i, old := range rev.Candidates {
				if old.ID == c.ID && !old.Rejected && old.ID == rev.Confirmed && item.Booth == "" {
					if c.gone && c.Details == nil {
						if old.Details == nil {
							return errors.New(notice)
						}
						d := *old.Details
						d.Gone = true
						d.Fetched = time.Now().Unix()
						c = old
						c.Details = &d
						rev.Candidates[i] = c
						rev.Updated = time.Now().UnixMilli()
						rows[key] = rev
						return nil
					}
					if assisted && old.Details != before {
						return errors.New("资料已更新，请重新打开详情")
					}
					fresh := c
					c = mergeProduct(old, fresh)
					if importing {
						c.Name, c.Shop = fresh.Name, firstNonEmpty(fresh.Shop, old.Shop)
						if len(b.Cover) > 0 {
							dir := lib.dataPath("source-previews")
							if os.MkdirAll(dir, 0700) != nil || archiveDirOK(dir) != nil || writeBytesAtomic(filepath.Join(dir, fresh.Preview), b.Cover) != nil {
								return errors.New("无法保存导入的封面，请检查数据目录")
							}
							c.Preview = fresh.Preview
						}
					} else {
						c.Preview = ""
					}
					if old.Details != nil && c.Details != nil && c.Details.Fetched == old.Details.Fetched {
						c.Details.Fetched++
					}
					rev.Candidates[i] = c
					rev.Updated = time.Now().UnixMilli()
					rows[key] = rev
					return nil
				}
			}
			return errors.New("商品关联已变化，请刷新后重试")
		}
		if b.Action == "link" {
			delete(s.BoothBinds, key)
			// 保留迁入原件的标记，只移除商品号。先复制，避免写盘失败修改原设置。
			if imported := importBindingKey(item); s.ImportBindings[imported] != "" {
				s.ImportBindings = maps.Clone(s.ImportBindings)
				s.ImportBindings[imported] = ""
			}
		}
		if err := confirmProduct(s, key, c); err != nil {
			return err
		}
		for _, stored := range rows[key].Candidates {
			if stored.ID == c.ID {
				c = stored
				break
			}
		}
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
	lib.products.scheduleClean()
	lib.buildUpdates()
	if b.Action == "unlink" {
		lib.detachProductArchive(b.ID, c.ID)
		lib.note(r, "bind", "解除商品来源："+name)
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if b.Action == "refresh" || b.Action == "supplement" || importing {
		lib.note(r, "bind", "刷新「"+title+"」的 "+platform+" 商品资料")
	} else {
		lib.note(r, "bind", "给「"+title+"」记录 "+platform+" 来源："+name)
		lib.contrib(r, "bind", "给「"+title+"」确认商品来源", lib.contribs.pts("bind"), []string{"bind:" + key}, nil)
		lib.touchMatch(key)
	}
	lib.buildTagIndex()
	if c.Details != nil && !c.Details.Gone {
		force := b.Action == "refresh" || b.Action == "supplement"
		if force {
			for _, src := range productImageURLs(c) {
				lib.clearProductCacheFile(src)
			}
		}
		lib.queueProduct(b.ID, force || importing)
		notice = ""
	}
	writeJSON(w, 200, map[string]any{"ok": true, "source": c, "notice": notice})
}

func (lib *library) refreshProduct(key, ref, owner string) {
	c, _, err := resolveProduct(context.Background(), ref, "上传时关联")
	if err == nil && c.Details == nil && lib.accounts != nil && owner != "" {
		if fresh, notice := lib.productFallback(context.Background(), lib.accounts.userByName(owner), ref); notice == "" {
			fresh.Evidence = c.Evidence
			c = fresh
		}
	}
	if err != nil || (c.Name == "" && c.Thumb == "") {
		return
	}
	err = lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		if rows[key].Confirmed != c.ID || s.BoothBinds[key] != "" {
			return errSourceSkip
		}
		for _, old := range rows[key].Candidates {
			if old.ID == c.ID && old.Details != nil {
				return errSourceSkip
			}
		}
		return confirmProduct(s, key, c)
	})
	if err == nil {
		lib.buildTagIndex()
		if owner != "" {
			lib.mu.RLock()
			var id string
			for _, it := range lib.byID {
				if bindKey(it) == key {
					id = it.ID
					break
				}
			}
			lib.mu.RUnlock()
			if id != "" {
				lib.queueProduct(id, false)
			}
		}
	}
}
