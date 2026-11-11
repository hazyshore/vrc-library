package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const deepSeekPriceFixture = `
| MODEL | MODEL | MODEL | deepseek-flash(1) | deepseek-v4-pro |
| PRICING(2) | 1M INPUT TOKENS / (CACHE HIT) | OFF-PEAK | $0.003 | $0.022 |
| PRICING(2) | 1M INPUT TOKENS / (CACHE HIT) | PEAK | $0.006 | $0.044 |
| PRICING(2) | 1M INPUT TOKENS / (CACHE MISS) | OFF-PEAK | $0.15 | $0.66 |
| PRICING(2) | 1M INPUT TOKENS / (CACHE MISS) | PEAK | $0.3 | $1.32 |
| PRICING(2) | 1M OUTPUT TOKENS | OFF-PEAK | $0.6 | $1.98 |
| PRICING(2) | 1M OUTPUT TOKENS | PEAK | $1.2 | $3.96 |
`

type aiPriceTransport func(*http.Request) (*http.Response, error)

func (f aiPriceTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestDeepSeekQuotesOfficialPricesAndCurrency(t *testing.T) {
	original := aiClient
	t.Cleanup(func() { aiClient = original })
	var docs, balance int
	aiClient = &http.Client{Transport: aiPriceTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.String() {
		case aiDeepSeekBase + "/user/balance":
			balance++
			if req.Header.Get("Authorization") != "Bearer test-key" {
				return nil, fmt.Errorf("余额查询没有携带 DeepSeek Key")
			}
			body = `{"balance_infos":[{"currency":"USD","total_balance":"0.00"}]}`
		case deepSeekPriceDoc + "/quick_start/pricing.md":
			docs++
			if req.Header.Get("Authorization") != "" {
				return nil, fmt.Errorf("公开文档请求不应携带 Key")
			}
			body = deepSeekPriceFixture
		default:
			return nil, fmt.Errorf("意外请求：%s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	a := &desktopApp{}
	p := aiProviderRuntime{id: "deepseek", key: "test-key"}
	ctx := context.Background()
	at := time.Date(2026, 11, 11, 2, 0, 0, 0, time.UTC)
	peak := a.aiPrice(ctx, p, "deepseek-v4-flash", at)
	offPeak := a.aiPrice(ctx, p, "deepseek-flash", at.Add(10*time.Hour))
	if peak == nil || peak.Input != 0.3 || peak.Cached != 0.006 || peak.Output != 1.2 || peak.Currency != "USD" || peak.Snapshot {
		t.Fatalf("高峰报价错误：%+v", peak)
	}
	if offPeak == nil || offPeak.Input != 0.15 || offPeak.Output != 0.6 || balance != 1 || docs != 1 {
		t.Fatalf("空闲报价或缓存错误：%+v，余额 %d，文档 %d", offPeak, balance, docs)
	}
	if a.aiPrice(ctx, p, "unknown-deepseek-model", at) != nil || a.aiPrice(ctx, aiProviderRuntime{id: "gpt"}, "gpt", at) != nil {
		t.Fatal("未知模型和其他服务商不能套用 DeepSeek 报价")
	}
}

func TestDeepSeekPricePeriods(t *testing.T) {
	for value, want := range map[string]bool{
		"2026-11-11T01:00:00Z": true,
		"2026-11-11T04:00:00Z": false,
		"2026-11-11T06:00:00Z": true,
		"2026-11-11T10:00:00Z": false,
		"2026-11-14T02:00:00Z": false,
		"2026-10-01T02:00:00Z": false,
		"2027-06-09T07:00:00Z": false,
	} {
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			t.Fatal(err)
		}
		if deepSeekPeak(at) != want {
			t.Errorf("%s 高峰时段应为 %v", value, want)
		}
	}
}

func TestDeepSeekQuoteMatchesImageModel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var requested, recorded string
	p := aiProviderRuntime{
		id: "deepseek", model: "deepseek-v4-pro",
		quote: func(model string) *aiUnitPrice {
			requested = model
			return nil
		},
		onUsage: func(_ time.Time, model string, _ *aiUnitPrice, _ *aiTokenUsage, _ bool) { recorded = model },
	}
	reply, _ := aiTurn(ctx, p, []aiMsg{{Role: "user", Text: "图", Images: []string{"data:image/png;base64,AAA="}}})
	if requested != aiDeepSeekVision || recorded != requested || reply.Model != requested {
		t.Fatalf("实际模型、报价和用量不一致：%q %q %q", reply.Model, requested, recorded)
	}
}
