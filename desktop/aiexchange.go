package main

import (
	"context"
	"encoding/xml"
	"math"
	"sync"
	"time"
)

const ecbRatesURL = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml"
const ecbRatesSource = "https://www.ecb.europa.eu/stats/policy_and_exchange_rates/euro_reference_exchange_rates/html/index.en.html"

type aiExchangeRates struct {
	Date   string             `json:"date"`
	Rates  map[string]float64 `json:"rates"` // 1 EUR 对应的各币种数量。
	Source string             `json:"source"`
}

type aiExchangeCache struct {
	mu      sync.Mutex
	table   *aiExchangeRates
	refresh time.Time
}

func (c *aiExchangeCache) rates(ctx context.Context) *aiExchangeRates {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if ctx.Err() != nil || now.Before(c.refresh) {
		return c.table
	}
	table := parseECBExchangeRates(getAIPriceData(ctx, ecbRatesURL, ""))
	if ctx.Err() != nil {
		return c.table
	}
	c.refresh = now.Add(10 * time.Minute)
	if table != nil {
		c.table = table
		c.refresh = now.Add(2 * time.Hour)
	}
	return c.table
}

func parseECBExchangeRates(data []byte) *aiExchangeRates {
	var feed struct {
		Day struct {
			Date  string `xml:"time,attr"`
			Rates []struct {
				Currency string  `xml:"currency,attr"`
				Rate     float64 `xml:"rate,attr"`
			} `xml:"Cube"`
		} `xml:"Cube>Cube"`
	}
	if xml.Unmarshal(data, &feed) != nil {
		return nil
	}
	if _, err := time.Parse("2006-01-02", feed.Day.Date); err != nil {
		return nil
	}
	rates := map[string]float64{"EUR": 1}
	for _, row := range feed.Day.Rates {
		switch row.Currency {
		case "CNY", "JPY", "USD", "SGD":
			if row.Rate > 0 && !math.IsInf(row.Rate, 0) {
				rates[row.Currency] = row.Rate
			}
		}
	}
	if len(rates) != 5 {
		return nil
	}
	return &aiExchangeRates{Date: feed.Day.Date, Rates: rates, Source: ecbRatesSource}
}
