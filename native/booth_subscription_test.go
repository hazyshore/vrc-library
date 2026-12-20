package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClashSubscription(t *testing.T) {
	ctx := context.Background()
	const link = "https://sub.example.com:8443/download?token=private"
	const yaml = "proxies: [{name: Tokyo, type: http, server: a.example.com, port: 443}, {name: Osaka, type: http, server: b.example.com, port: 443}]"
	network := &proxyFallback{direct: newDirectTransport()}
	engine := &testBoothEngine{}
	a := &boothAccelerator{path: filepath.Join(t.TempDir(), "config.json"), engine: engine, route: &proxyFallback{direct: network.direct}, network: network}
	old := subscriptionHTTP
	defer func() { subscriptionHTTP = old }()
	calls := 0
	data := yaml
	subscriptionHTTP = &http.Client{CheckRedirect: old.CheckRedirect, Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != link || r.UserAgent() != "clash.meta" {
			t.Fatal("unexpected subscription request")
		}
		if data == "" {
			return nil, errors.New("private")
		}
		header := http.Header{}
		header.Set("Subscription-Userinfo", "upload=25; download=10; total=100; expire=1893456000")
		return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	for _, raw := range []string{"http://example.com", "https://127.0.0.1/", "https://user:pass@sub.example.com/"} {
		if a.fetchSubscription(ctx, "subscribe", raw) == nil {
			t.Fatal("unsafe subscription accepted")
		}
	}
	if err := a.fetchSubscription(ctx, "subscribe", link); err != nil {
		t.Fatal(err)
	}
	status := a.status()
	serialized, _ := json.Marshal(status)
	info := status.Subscription
	if info == nil || !info.Auto || info.Remaining == nil || *info.Remaining != 65 || info.Expire != 1893456000 || strings.Contains(string(serialized), "private") {
		t.Fatalf("unexpected status %s", serialized)
	}
	if err := a.update(ctx, "select", "Osaka", false, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.update(ctx, "enable", "", true, nil); err != nil {
		t.Fatal(err)
	}
	if ms, err := a.testNode(ctx, "Tokyo", status.Revision); err != nil || ms != 42 || engine.node != "b.example.com" {
		t.Fatal("probe changed active node")
	}
	if err := a.fetchSubscription(ctx, "scheduled", ""); err != nil || calls != 1 {
		t.Fatal("refreshed too early")
	}
	a.config.Subscription.Info.Updated = time.Now().Add(-25 * time.Hour).Unix()
	data = strings.Replace(yaml, "b.example.com", "new.example.com", 1)
	if err := a.fetchSubscription(ctx, "scheduled", ""); err != nil || calls != 2 || engine.node != "new.example.com" {
		t.Fatalf("update failed: %v", err)
	}
	if _, err := a.testNode(ctx, "Tokyo", status.Revision); err == nil {
		t.Fatal("accepted stale node list")
	}
	if err := a.update(ctx, "auto", "", false, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(a.path)
	var saved boothAcceleratorConfig
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Subscription.URL != link || saved.Subscription.Info.Auto || saved.Node != "Osaka" {
		t.Fatal("bad saved settings")
	}
	a.config.Subscription.Info.Updated = 0
	if err := a.fetchSubscription(ctx, "scheduled", ""); err != nil || calls != 2 {
		t.Fatal("disabled refresh ran")
	}
	for _, data = range []string{"", "proxies: []", strings.Repeat("x", clashConfigLimit+1), strings.Replace(yaml, "b.example.com", "bad.example.com", 1)} {
		err := a.fetchSubscription(ctx, "refresh", "")
		if err == nil || strings.Contains(err.Error(), "private") || a.status().Subscription.Error == "" || engine.node != "new.example.com" {
			t.Fatalf("failed refresh changed route or exposed URL: %v", err)
		}
	}
	data = yaml
	if err := a.fetchSubscription(ctx, "refresh", ""); err != nil || a.status().Subscription.Auto || a.status().Subscription.Error != "" {
		t.Fatal("manual refresh failed")
	}
	subscriptionHTTP.Transport = sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if err := a.update(ctx, "import", "", false, []clashNode{{"Local", map[string]any{"server": "local.example.com"}}}); err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(yaml))}, nil
	})
	if a.fetchSubscription(ctx, "refresh", "") == nil || a.status().Subscription != nil || a.status().Node != "Local" {
		t.Fatal("stale refresh overwrote YAML import")
	}
}

func TestClashSubscriptionMetadata(t *testing.T) {
	if parseSubscriptionInfo("total=100; download=oops").Remaining != nil {
		t.Fatal("missing usage should not imply a full balance")
	}
	info := parseSubscriptionInfo("Upload=10; download=100; total=100; expire=invalid")
	if info.Remaining == nil || *info.Remaining != 0 || info.Expire != 0 {
		t.Fatal("invalid exhausted balance")
	}
}

func TestClashSubscriptionRedirect(t *testing.T) {
	for _, target := range []string{"https://cdn.example.com/profile", "http://example.com", "https://127.0.0.1", "https://nas.local"} {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Referer", "https://sub.example.com/private")
		err = subscriptionHTTP.CheckRedirect(req, nil)
		if (err == nil) != (target == "https://cdn.example.com/profile") || req.Referer() != "" {
			t.Fatalf("unexpected redirect handling for %s", target)
		}
	}
}
