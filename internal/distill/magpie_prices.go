package distill

import (
	"encoding/json"
	"math"
	"strings"
	"sync/atomic"
)

// MagpiePrices keeps the last complete catalog fetched for this connection/run.
type MagpiePrices struct {
	rates atomic.Pointer[map[string]magpieRate]
}

// Magpie's /v1/models catalog quotes USD per token, including cache classes.
type magpieRate struct {
	Input      json.Number `json:"prompt"`
	Output     json.Number `json:"completion"`
	CacheRead  json.Number `json:"input_cache_read"`
	CacheWrite json.Number `json:"input_cache_write"`
}

func (p *MagpiePrices) snapshot() map[string]magpieRate {
	if p != nil {
		if rates := p.rates.Load(); rates != nil {
			return *rates
		}
	}
	return nil
}

func (rate magpieRate) estimate(u Usage) *float64 {
	if !u.Known || u.ReportedUSD != nil || rate.Input == "" || rate.Output == "" {
		return nil
	}
	var amount float64
	for _, part := range []struct {
		tokens int64
		rate   json.Number
	}{{u.Input, rate.Input}, {u.Output, rate.Output}, {u.CacheRead, rate.CacheRead}, {u.CacheWrite, rate.CacheWrite}} {
		if part.tokens == 0 {
			continue
		}
		price, err := part.rate.Float64()
		if err != nil || price < 0 || price > 1_000_000 || math.IsNaN(price) {
			return nil
		}
		amount += float64(part.tokens) * price
	}
	return &amount
}

func (p *MagpiePrices) responseEstimate(requested string, u Usage) *float64 {
	rates := p.snapshot()
	if len(rates) == 0 || !u.Known || u.ReportedUSD != nil {
		return nil
	}
	if rate, ok := rates[u.Model]; ok {
		return rate.estimate(u)
	}
	_, bare, ok := strings.Cut(requested, "/")
	if !ok || bare != u.Model {
		return nil
	}
	// A vendor may echo its bare model ID. Relays with conflicting prices are ambiguous.
	for id, candidate := range rates {
		if _, model, ok := strings.Cut(id, "/"); ok && model == bare && candidate != rates[requested] {
			return nil
		}
	}
	return rates[requested].estimate(u)
}
