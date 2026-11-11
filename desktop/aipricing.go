package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const deepSeekPriceDoc = "https://api-docs.deepseek.com"

type aiUnitPrice struct {
	Currency string  `json:"currency"`
	Input    float64 `json:"input"`
	Cached   float64 `json:"cached"`
	Output   float64 `json:"output"`
	Source   string  `json:"source,omitempty"`
	Tier     string  `json:"tier,omitempty"`
	AsOf     string  `json:"asOf,omitempty"`
	Snapshot bool    `json:"snapshot,omitempty"`
}

type deepSeekRates struct {
	OffPeak, Peak aiUnitPrice
}

type deepSeekPriceTable struct {
	rates   map[string]deepSeekRates
	refresh time.Time
	stale   bool
}

type aiPricingCache struct {
	mu           sync.Mutex
	refreshMu    sync.Mutex
	tables       map[string]deepSeekPriceTable
	balanceKey   [32]byte
	currency     string
	balanceUntil time.Time
}

func (a *desktopApp) aiPrice(ctx context.Context, p aiProviderRuntime, model string, at time.Time) *aiUnitPrice {
	if p.id != "deepseek" || ctx.Err() != nil {
		return nil
	}
	cache := &a.aiPricing
	cache.refreshMu.Lock()
	defer cache.refreshMu.Unlock()
	if ctx.Err() != nil {
		return nil
	}
	currency := cache.deepSeekCurrency(ctx, p.key)
	cache.mu.Lock()
	table := cache.tables[currency]
	cache.mu.Unlock()
	now := time.Now()
	if !now.Before(table.refresh) {
		doc := deepSeekPriceDoc + "/quick_start/pricing"
		if currency == "CNY" {
			doc = deepSeekPriceDoc + "/zh-cn/quick_start/pricing"
		}
		table.refresh, table.stale = now.Add(10*time.Minute), true
		if response := getAIPriceData(ctx, doc+".md", ""); response != nil {
			rates := parseDeepSeekRates(string(response), currency, doc+"/", now.Format("2006-01-02"))
			if len(rates) > 0 {
				table.rates, table.refresh, table.stale = rates, now.Add(6*time.Hour), false
			}
		}
		if ctx.Err() == nil {
			cache.mu.Lock()
			if cache.tables == nil {
				cache.tables = make(map[string]deepSeekPriceTable)
			}
			cache.tables[currency] = table
			cache.mu.Unlock()
		}
	}
	return a.cachedAIPrice(p, model, at)
}

// 计费快照只读缓存，公开文档和余额查询不会挡住模型请求。
func (a *desktopApp) cachedAIPrice(p aiProviderRuntime, model string, at time.Time) *aiUnitPrice {
	if p.id != "deepseek" {
		return nil
	}
	switch model {
	case "deepseek-v4-flash", "deepseek-v4-flash-vision-exp":
		model = "deepseek-flash"
	}
	cache := &a.aiPricing
	currency := "CNY"
	cache.mu.Lock()
	if p.key != "" && sha256.Sum256([]byte(p.key)) == cache.balanceKey && cache.currency != "" {
		currency = cache.currency
	}
	table := cache.tables[currency]
	cache.mu.Unlock()
	rates, ok := table.rates[model]
	if table.rates == nil {
		rates, ok = deepSeekSnapshot(currency, model)
	}
	if !ok {
		return nil
	}
	if at.IsZero() {
		at = time.Now()
	}
	price := rates.OffPeak
	if deepSeekPeak(at) {
		price = rates.Peak
	}
	price.Snapshot = price.Snapshot || table.stale || time.Now().After(table.refresh)
	return &price
}

// 有余额接口返回的单一币种时沿用账户币种。尚未配置 Key 或未返回币种时，使用公开人民币报价。
func (c *aiPricingCache) deepSeekCurrency(ctx context.Context, key string) string {
	if key == "" {
		return "CNY"
	}
	hash := sha256.Sum256([]byte(key))
	c.mu.Lock()
	if hash == c.balanceKey && time.Now().Before(c.balanceUntil) {
		currency := c.currency
		c.mu.Unlock()
		return currency
	}
	c.mu.Unlock()
	data := getAIPriceData(ctx, aiDeepSeekBase+"/user/balance", key)
	if ctx.Err() != nil {
		return "CNY"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.balanceKey, c.currency = hash, "CNY"
	c.balanceUntil = time.Now().Add(10 * time.Minute)
	var body struct {
		Balance []struct{ Currency string } `json:"balance_infos"`
	}
	if json.Unmarshal(data, &body) == nil {
		var currency string
		for _, b := range body.Balance {
			if b.Currency != "CNY" && b.Currency != "USD" {
				continue
			}
			if currency != "" && currency != b.Currency {
				return c.currency
			}
			currency = b.Currency
		}
		if currency != "" {
			c.currency = currency
			c.balanceUntil = time.Now().Add(6 * time.Hour)
		}
	}
	return c.currency
}

func getAIPriceData(ctx context.Context, url, key string) []byte {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := aiClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err != nil {
		return nil
	}
	return data
}

// 官方 Markdown 展开了表格合并单元格，每个费率行按项目、计费时段、模型价格排列。
func parseDeepSeekRates(doc, currency, source, date string) map[string]deepSeekRates {
	var models []string
	amounts := map[string][6]*float64{}
	for _, line := range strings.Split(doc, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) < 4 {
			continue
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if cells[0] == "模型" || cells[0] == "MODEL" {
			models = cells[3:]
			continue
		}
		if len(models) == 0 || len(cells) != len(models)+3 {
			continue
		}
		var index int
		switch {
		case strings.Contains(cells[1], "缓存命中") || strings.Contains(cells[1], "CACHE HIT"):
			index = 0
		case strings.Contains(cells[1], "缓存未命中") || strings.Contains(cells[1], "CACHE MISS"):
			index = 1
		case strings.Contains(cells[1], "tokens输出") || strings.Contains(cells[1], "OUTPUT TOKENS"):
			index = 2
		default:
			continue
		}
		switch cells[2] {
		case "高峰时段", "PEAK":
			index += 3
		case "空闲时段", "OFF-PEAK":
		default:
			continue
		}
		for i, name := range models {
			model, _, _ := strings.Cut(name, "(")
			model = strings.Trim(strings.TrimSpace(model), "`")
			if !aiModelName.MatchString(model) {
				continue
			}
			value := cells[i+3]
			if currency == "CNY" && strings.HasSuffix(value, "元") {
				value = strings.TrimSuffix(value, "元")
			} else if currency == "USD" && strings.HasPrefix(value, "$") {
				value = strings.TrimPrefix(value, "$")
			} else {
				continue
			}
			amount, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil || amount < 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
				continue
			}
			row := amounts[model]
			row[index] = &amount
			amounts[model] = row
		}
	}
	rates := map[string]deepSeekRates{}
	for model, values := range amounts {
		complete := true
		for _, value := range values {
			complete = complete && value != nil
		}
		if complete {
			rates[model] = deepSeekRates{
				OffPeak: aiUnitPrice{Currency: currency, Cached: *values[0], Input: *values[1], Output: *values[2], Source: source, Tier: "空闲时段", AsOf: date},
				Peak:    aiUnitPrice{Currency: currency, Cached: *values[3], Input: *values[4], Output: *values[5], Source: source, Tier: "高峰时段", AsOf: date},
			}
		}
	}
	return rates
}

func deepSeekSnapshot(currency, model string) (deepSeekRates, bool) {
	// 2026-11-11 DeepSeek 官方报价快照。联网可读时使用官方现行表格。
	rates := map[string][3]float64{
		"CNY/deepseek-flash": {0.02, 1, 4}, "CNY/deepseek-v4-pro": {0.15, 4.5, 13.5},
		"USD/deepseek-flash": {0.003, 0.15, 0.6}, "USD/deepseek-v4-pro": {0.022, 0.66, 1.98},
	}
	v, ok := rates[currency+"/"+model]
	if !ok {
		return deepSeekRates{}, false
	}
	source := deepSeekPriceDoc + "/quick_start/pricing/"
	if currency == "CNY" {
		source = deepSeekPriceDoc + "/zh-cn/quick_start/pricing/"
	}
	offPeak := aiUnitPrice{Currency: currency, Cached: v[0], Input: v[1], Output: v[2],
		Source: source, Tier: "空闲时段", AsOf: "2026-11-11", Snapshot: true}
	peak := offPeak
	peak.Cached, peak.Input, peak.Output, peak.Tier = 2*v[0], 2*v[1], 2*v[2], "高峰时段"
	return deepSeekRates{OffPeak: offPeak, Peak: peak}, true
}

func deepSeekPeak(at time.Time) bool {
	beijing := at.In(time.FixedZone("UTC+8", 8*60*60))
	hour := beijing.Hour()
	if beijing.Weekday() == time.Saturday || beijing.Weekday() == time.Sunday ||
		!(hour >= 9 && hour < 12 || hour >= 14 && hour < 18) {
		return false
	}
	// 国办发明电〔2025〕7 号、国办发明电〔2026〕10 号。
	holidays := map[int][][2]int{
		2026: {{101, 103}, {215, 223}, {404, 406}, {501, 505}, {619, 621}, {925, 927}, {1001, 1007}},
		2027: {{101, 103}, {205, 213}, {403, 405}, {501, 505}, {609, 609}, {915, 915}, {1001, 1007}},
	}
	day := int(beijing.Month())*100 + beijing.Day()
	for _, holiday := range holidays[beijing.Year()] {
		if day >= holiday[0] && day <= holiday[1] {
			return false
		}
	}
	return true
}
