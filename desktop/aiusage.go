package main

import (
	"time"
)

type aiUsageRecord struct {
	At     int64         `json:"at,omitempty"`
	Model  string        `json:"model,omitempty"`
	Tokens *aiTokenUsage `json:"tokens,omitempty"`
	Price  *aiUnitPrice  `json:"price,omitempty"`
	Failed bool          `json:"failed,omitempty"`
}

type aiUsageTotal struct {
	Calls    int                    `json:"calls"`
	Failed   int                    `json:"failed"`
	Missing  int                    `json:"missing"`
	Unpriced int                    `json:"unpriced"`
	Legacy   int                    `json:"legacy,omitempty"`
	Input    int64                  `json:"input"`
	Output   int64                  `json:"output"`
	Cached   int64                  `json:"cached"`
	Costs    map[string]float64     `json:"costs"`
	Parts    map[string]aiCostParts `json:"parts"`
	Days     []aiUsageDay           `json:"days"`
}

type aiCostParts struct {
	Input  float64 `json:"input"`
	Cached float64 `json:"cached"`
	Output float64 `json:"output"`
}

type aiUsageDay struct {
	Day    string             `json:"day"`
	Tokens int64              `json:"tokens"`
	Calls  int                `json:"calls"`
	Costs  map[string]float64 `json:"costs"`
}

func (j *aiJob) recordUsage(at time.Time, model string, price *aiUnitPrice, tokens *aiTokenUsage, failed bool) {
	if price != nil {
		snapshot := *price
		price = &snapshot
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.usage = append(j.usage, aiUsageRecord{At: at.Unix(), Model: model, Price: price, Tokens: tokens, Failed: failed})
}

func summarizeAIUsage(records []aiUsageRecord) aiUsageTotal {
	out := aiUsageTotal{Costs: map[string]float64{}, Parts: map[string]aiCostParts{}}
	days := map[string]*aiUsageDay{}
	now := time.Now()
	for i := 6; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		out.Days = append(out.Days, aiUsageDay{Day: day, Costs: map[string]float64{}})
	}
	for i := range out.Days {
		days[out.Days[i].Day] = &out.Days[i]
	}
	for _, rec := range records {
		out.Calls++
		if rec.Failed {
			out.Failed++
		}
		day := days[time.Unix(rec.At, 0).Format("2006-01-02")]
		if day != nil && rec.At > 0 {
			day.Calls++
		}
		if rec.Tokens == nil {
			out.Missing++
			out.Unpriced++
			continue
		}
		input, output := int64(max(rec.Tokens.Input, 0)), int64(max(rec.Tokens.Output, 0))
		cached := int64(max(0, min(rec.Tokens.Cached, rec.Tokens.Input)))
		out.Input += input
		out.Output += output
		out.Cached += cached
		if day != nil && rec.At > 0 {
			day.Tokens += input + output
		}
		if rec.Price == nil || rec.Tokens.CacheUnknown {
			out.Unpriced++
			continue
		}
		p := rec.Price
		if p.Source == "" {
			out.Legacy++
		}
		inputCost := float64(input-cached) * p.Input / 1e6
		cachedCost := float64(cached) * p.Cached / 1e6
		outputCost := float64(output) * p.Output / 1e6
		parts := out.Parts[p.Currency]
		parts.Input += inputCost
		parts.Cached += cachedCost
		parts.Output += outputCost
		out.Parts[p.Currency] = parts
		cost := inputCost + cachedCost + outputCost
		out.Costs[p.Currency] += cost
		if day != nil && rec.At > 0 {
			day.Costs[p.Currency] += cost
		}
	}
	return out
}
