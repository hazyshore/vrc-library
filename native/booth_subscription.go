package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Only Info is returned to the browser. The URL can contain a bearer token.
type clashSubscription struct {
	URL  string           `json:"url"`
	Info subscriptionInfo `json:"info"`
}

type subscriptionInfo struct {
	Updated   int64  `json:"updated"`
	Auto      bool   `json:"auto"`
	Remaining *int64 `json:"remaining,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Expire    int64  `json:"expire,omitempty"`
	Error     string `json:"error,omitempty"`
}

func parseSubscriptionInfo(header string) subscriptionInfo {
	values := make(map[string]int64)
	for _, part := range strings.Split(header, ";") {
		key, value, ok := strings.Cut(part, "=")
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if ok && err == nil && n >= 0 {
			values[strings.ToLower(strings.TrimSpace(key))] = n
		}
	}
	info := subscriptionInfo{Total: values["total"], Expire: values["expire"]}
	upload, hasUpload := values["upload"]
	download, hasDownload := values["download"]
	if info.Total > 0 && hasUpload && hasDownload {
		remaining := max(0, max(0, info.Total-upload)-download)
		info.Remaining = &remaining
	}
	return info
}

func validateSubscriptionURL(u *url.URL) error {
	if u.Scheme != "https" || u.User != nil || !validSourceHost(strings.ToLower(u.Hostname())) || len(u.String()) > 4096 {
		return errors.New("请填写公网 HTTPS Clash 订阅链接")
	}
	return nil
}

// Some providers use non-standard HTTPS ports. Validate every redirect and
// dial the verified public IP directly, without sending tokens to a proxy.
var subscriptionHTTP = &http.Client{
	Timeout: 18 * time.Second,
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		r.Header.Del("Referer")
		if len(via) >= 4 {
			return errors.New("订阅跳转次数过多")
		}
		return validateSubscriptionURL(r.URL)
	},
	Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			return dialPublicHost(ctx, network, host, port)
		},
	},
}

func downloadSubscription(ctx context.Context, raw string) ([]clashNode, subscriptionInfo, error) {
	var info subscriptionInfo
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, info, errors.New("订阅链接格式无效")
	}
	if err := validateSubscriptionURL(req.URL); err != nil {
		return nil, info, err
	}
	req.Header.Set("User-Agent", "clash.meta")
	res, err := subscriptionHTTP.Do(req)
	if err != nil {
		return nil, info, errors.New("订阅下载失败，请检查地址和服务端网络")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, info, fmt.Errorf("订阅服务返回 HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, clashConfigLimit+1))
	if err != nil || len(data) > clashConfigLimit {
		return nil, info, errors.New("订阅读取失败或超过 2 MB")
	}
	nodes, err := parseClashNodes(bytes.NewReader(data))
	if err != nil {
		return nil, info, fmt.Errorf("请使用含 proxies 节点列表的 Clash 订阅。%w", err)
	}
	info = parseSubscriptionInfo(res.Header.Get("Subscription-Userinfo"))
	info.Updated = time.Now().Unix()
	return nodes, info, nil
}

func (a *boothAccelerator) scheduleSubscription(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		_ = a.fetchSubscription(ctx, "scheduled", "")
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *boothAccelerator) fetchSubscription(ctx context.Context, action, raw string) error {
	a.mu.Lock()
	sub, revision := a.config.Subscription, a.revision
	if action == "scheduled" && (sub == nil || !sub.Info.Auto || time.Since(time.Unix(sub.Info.Updated, 0)) < 24*time.Hour || time.Now().Before(a.retryAt)) {
		a.mu.Unlock()
		return nil
	}
	if a.refreshing {
		a.mu.Unlock()
		return errors.New("订阅正在更新，请稍后再试")
	}
	auto := true
	if action != "subscribe" {
		if sub == nil {
			a.mu.Unlock()
			return errors.New("请先导入订阅链接")
		}
		raw, auto = sub.URL, sub.Info.Auto
	}
	a.refreshing = true
	a.mu.Unlock()

	nodes, info, err := downloadSubscription(ctx, raw)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.refreshing = false
	// Removing or replacing a source while its download is in flight takes precedence.
	if revision != a.revision || sub != a.config.Subscription {
		return errors.New("加速配置已变更，请重新操作")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		info.Auto = auto
		err = a.replaceNodesLocked(ctx, nodes, &clashSubscription{URL: raw, Info: info})
	}
	if err != nil && action != "subscribe" {
		a.refreshError = err.Error()
		a.retryAt = time.Now().Add(time.Hour)
	}
	return err
}
