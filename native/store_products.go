package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// 只有固定商店域名的公开目录和商品页可经商店代理。任意来源仍须走公网 IP 校验。
func storeHost(raw string) string {
	u, err := safeSourceURL(raw)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"gumroad.com", "payhip.com", "itch.io", "jinxxy.com"} {
		if host == domain || host == "www."+domain {
			return domain
		}
		if (domain == "gumroad.com" || domain == "itch.io") && strings.Count(host, ".") == 2 && strings.HasSuffix(host, "."+domain) {
			return domain
		}
	}
	return ""
}

var storeHTTP = &http.Client{Timeout: 18 * time.Second, Transport: publicStoreTransport{boothNet}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) >= 4 || storeHost(r.URL.String()) != storeHost(via[0].URL.String()) {
		return errors.New("商品页跳转到了其他站点")
	}
	return nil
}}

func fetchStorePage(ctx context.Context, raw string, limit int64) ([]byte, string, error) {
	if storeHost(raw) == "" {
		return fetchSource(ctx, raw, limit)
	}
	return fetchSourceWith(ctx, storeHTTP, raw, limit)
}
