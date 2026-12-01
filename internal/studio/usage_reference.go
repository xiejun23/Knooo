package studio

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Standard text generation rates in USD per million tokens from https://models.dev/api.json (2026-11-30).
// Only exact model IDs with a published rate are included. Context tiers apply per request.
//
//go:embed usage_reference.json
var referenceJSON []byte

type referenceRate struct {
	Input  float64  `json:"input"`
	Output float64  `json:"output"`
	Read   *float64 `json:"cache_read"`
	Write  *float64 `json:"cache_write"`
}

type modelRate struct {
	referenceRate
	Vendor string
	Tiers  []struct {
		Over int64
		referenceRate
	}
}

var referenceRates = func() map[string]modelRate {
	var rates map[string]modelRate
	if err := json.Unmarshal(referenceJSON, &rates); err != nil {
		panic(fmt.Errorf("invalid bundled model prices: %w", err))
	}
	return rates
}()

type referenceEstimate struct {
	Currency string  `json:"currency"`
	Source   string  `json:"source"`
	Amount   float64 `json:"amount"`
	Count    int64   `json:"count"`
}

func pricingMarket(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || (u.Port() != "" && u.Port() != "443") {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "api.minimaxi.com", "api.minimax.cn":
		return "minimax-cn"
	case "api.minimax.io":
		return "minimax"
	case "api.kimi.com", "api.moonshot.cn", "api.moonshot.ai":
		return "kimi"
	}
	return ""
}

func referenceCost(market, model string, input, output, read, write int64) (referenceEstimate, bool) {
	model = strings.ToLower(model)
	prefix, bare, qualified := strings.Cut(model, "/")
	if qualified {
		model = bare
	}
	if market == "kimi" && model == "k3.1-pro" {
		model = "kimi-k3.1-pro"
	}
	entry, ok := referenceRates[model]
	if !ok || (qualified && prefix != entry.Vendor && !(prefix == "minimax-cn" && entry.Vendor == "minimax")) {
		return referenceEstimate{}, false
	}
	rate := entry.referenceRate
	contextSize := input + read + write
	for _, tier := range entry.Tiers {
		if contextSize > tier.Over {
			rate = tier.referenceRate
		}
	}
	estimate := referenceEstimate{Currency: "USD", Source: "模型公开参考价"}
	if entry.Vendor == "deepseek" {
		estimate.Source = "低峰模型参考价"
	}
	// Standard MiniMax rates from https://platform.minimax.cn/docs/pricing/overview
	// and https://platform.minimax.io/docs/pricing/overview (2026-11-30).
	if (market == "minimax-cn" || market == "minimax") && (model == "minimax-m3.1-flash" || model == "minimax-m3") {
		estimate.Source = "MiniMax 官方价"
		if market == "minimax-cn" {
			estimate.Currency = "CNY"
			in, out, hit := 1., 4., .1
			if model == "minimax-m3" {
				in, out, hit = 2.1, 8.4, .42
				if contextSize > 512000 {
					in, out, hit = 4.2, 16.8, .84
				}
			}
			rate = referenceRate{Input: in, Output: out, Read: &hit}
		}
	}
	estimate.Amount = float64(input)*rate.Input + float64(output)*rate.Output
	for _, cache := range []struct {
		tokens int64
		price  *float64
	}{{read, rate.Read}, {write, rate.Write}} {
		if cache.tokens > 0 {
			if cache.price == nil {
				return referenceEstimate{}, false
			}
			estimate.Amount += float64(cache.tokens) * *cache.price
		}
	}
	estimate.Amount /= 1_000_000
	return estimate, true
}

// Legacy usage keeps the endpoint-bound connection hash. Match it without reading API keys.
func (a *app) restoreUsageMarkets() error {
	rows, err := a.db.Query(`SELECT content FROM settings WHERE name LIKE 'model:%'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	markets := make(map[string]string)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		var profile modelConnection
		if json.Unmarshal([]byte(raw), &profile) != nil {
			continue
		}
		profile = profile.normalize()
		config, err := profile.validatedConfig("")
		if err == nil {
			if market := pricingMarket(config.BaseURL); market != "" {
				markets[usageConnectionID(profile, config)] = market
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for id, market := range markets {
		if err := a.rememberUsageMarket(id, market); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) rememberUsageMarket(id, market string) error {
	_, err := a.db.Exec(`INSERT OR IGNORE INTO model_usage_markets(connection_id, market) VALUES (?, ?)`, id, market)
	return err
}

// Historical token splits are sufficient to apply this release's price list offline.
func addReferenceEstimates(ctx context.Context, tx *sql.Tx, from, until int64, result []usageRow) error {
	pending := make(map[[2]string]*usageRow)
	for i := range result {
		row := &result[i]
		if row.Unknown > 0 && row.Metered > 0 && row.Price == nil {
			pending[[2]string{row.ConnectionID, row.Model}] = row
		}
	}
	if len(pending) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT u.connection_id, u.model, coalesce(b.market,''), u.input, u.output, u.cache_read, u.cache_write
 FROM model_usage u LEFT JOIN model_usage_markets b USING(connection_id)
 WHERE u.external_id IS NULL AND u.metered AND u.reported_usd IS NULL AND u.catalog_usd IS NULL AND occurred_at >= ? AND occurred_at < ?`, from, until)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, model, market string
		var input, output, read, write int64
		if err := rows.Scan(&id, &model, &market, &input, &output, &read, &write); err != nil {
			return err
		}
		row := pending[[2]string{id, model}]
		if row == nil {
			continue
		}
		estimate, ok := referenceCost(market, model, input, output, read, write)
		if !ok {
			continue
		}
		if row.Reference == nil {
			row.Reference = &referenceEstimate{Currency: estimate.Currency, Source: estimate.Source}
		}
		row.Reference.Count++
		row.Reference.Amount += estimate.Amount
		row.Unknown--
	}
	return rows.Err()
}
