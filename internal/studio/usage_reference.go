package studio

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Standard text generation rates in USD (and optional CNY domestic rates) per million tokens.
// Context tiers apply per request.
//
//go:embed usage_reference.json
var referenceJSON []byte

type referenceRate struct {
	Input  float64  `json:"input"`
	Output float64  `json:"output"`
	Read   *float64 `json:"cache_read"`
	Write  *float64 `json:"cache_write"`
}

type referenceTier struct {
	Over int64 `json:"over"`
	referenceRate
}

type marketRate struct {
	referenceRate
	Tiers []referenceTier `json:"tiers"`
}

type modelRate struct {
	referenceRate
	Vendor string          `json:"vendor"`
	Tiers  []referenceTier `json:"tiers"`
	CNY    *marketRate     `json:"cny"`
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

var (
	dateSuffixDash    = regexp.MustCompile(`-\d{4}-\d{2}-\d{2}$`)
	dateSuffixCompact = regexp.MustCompile(`-\d{8}$`)
	dateSuffixMMDD    = regexp.MustCompile(`-\d{4}-preview$`)
)

func pricingMarket(base string) string {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1") {
		switch port {
		case "11434", "1234":
			return "local-free"
		}
		return ""
	}
	if u.Scheme != "https" || (port != "" && port != "443") {
		return ""
	}
	switch host {
	case "api.minimaxi.com", "api.minimax.cn":
		return "minimax-cn"
	case "api.minimax.io":
		return "minimax"
	case "api.moonshot.cn":
		return "kimi-cn"
	case "api.kimi.com", "api.moonshot.ai":
		return "kimi"
	case "api.deepseek.com":
		return "deepseek-cn"
	case "dashscope.aliyuncs.com":
		return "dashscope-cn"
	case "dashscope-intl.aliyuncs.com":
		return "dashscope"
	case "open.bigmodel.cn", "bigmodel.cn":
		return "zhipu-cn"
	case "api.z.ai":
		return "zhipu"
	case "api.siliconflow.cn":
		return "siliconflow-cn"
	}
	return ""
}

func normalizeVendorPrefix(prefix string) string {
	switch prefix {
	case "minimax-cn":
		return "minimax"
	case "z-ai", "zhipuai", "bigmodel", "thudm", "zai-org":
		return "zhipu"
	case "alibaba", "dashscope", "tongyi":
		return "qwen"
	case "x-ai":
		return "xai"
	case "moonshot", "kimi":
		return "moonshotai"
	case "mistralai":
		return "mistral"
	case "deepseek-ai":
		return "deepseek"
	case "google-ai", "gemini":
		return "google"
	case "claude":
		return "anthropic"
	default:
		return prefix
	}
}

func isDomesticMarket(market string) bool {
	return strings.HasSuffix(market, "-cn")
}

func lookupReferenceEntry(market, rawModel string) (string, modelRate, bool) {
	model := strings.ToLower(strings.TrimSpace(rawModel))
	model = strings.TrimPrefix(model, "models/")
	if strings.HasPrefix(model, "pro/") {
		model = strings.TrimPrefix(model, "pro/")
	}
	prefix, bare, qualified := strings.Cut(model, "/")
	if qualified {
		model = bare
	}
	if (market == "kimi" || market == "kimi-cn") && model == "k3.1-pro" {
		model = "kimi-k3.1-pro"
	}
	candidates := []string{model}
	if trimmed := strings.TrimSuffix(model, "-latest"); trimmed != model {
		candidates = append(candidates, trimmed)
	}
	if trimmed := dateSuffixDash.ReplaceAllString(model, ""); trimmed != model {
		candidates = append(candidates, trimmed)
	}
	if trimmed := dateSuffixCompact.ReplaceAllString(model, ""); trimmed != model {
		candidates = append(candidates, trimmed)
	}
	if trimmed := dateSuffixMMDD.ReplaceAllString(model, ""); trimmed != model {
		candidates = append(candidates, trimmed)
	}
	normPrefix := normalizeVendorPrefix(prefix)
	for _, candidate := range candidates {
		entry, ok := referenceRates[candidate]
		if !ok {
			continue
		}
		if qualified && normPrefix != entry.Vendor {
			return "", modelRate{}, false
		}
		return candidate, entry, true
	}
	return "", modelRate{}, false
}

func selectReferenceRate(market, matched string, entry modelRate, contextSize int64) (string, string, referenceRate) {
	currency := "USD"
	source := "模型公开参考价"
	rate := entry.referenceRate
	tiers := entry.Tiers

	if isDomesticMarket(market) && entry.CNY != nil {
		currency = "CNY"
		rate = entry.CNY.referenceRate
		tiers = entry.CNY.Tiers
	}
	for _, tier := range tiers {
		if contextSize > tier.Over {
			rate = tier.referenceRate
		}
	}

	switch {
	case (market == "minimax-cn" || market == "minimax") && (matched == "minimax-m3.1-flash" || matched == "minimax-m3"):
		source = "MiniMax 官方价"
	case market == "deepseek-cn" && entry.Vendor == "deepseek":
		source = "DeepSeek 国内价"
	case market == "dashscope-cn" && entry.Vendor == "qwen":
		source = "百炼官方参考价"
	case market == "zhipu-cn" && entry.Vendor == "zhipu":
		source = "智谱官方参考价"
	case market == "kimi-cn" && entry.Vendor == "moonshotai":
		source = "Kimi 国内参考价"
	case market == "siliconflow-cn" && currency == "CNY":
		source = "国内公开参考价"
	case entry.Vendor == "deepseek":
		source = "低峰模型参考价"
	}
	return currency, source, rate
}

func toUsagePrice(currency string, rate referenceRate) *usagePrice {
	in, out := rate.Input, rate.Output
	price := &usagePrice{Currency: currency, Input: &in, Output: &out}
	if rate.Read != nil {
		v := *rate.Read
		price.CacheRead = &v
	}
	if rate.Write != nil {
		v := *rate.Write
		price.CacheWrite = &v
	}
	return price
}

func referenceCost(market, model string, input, output, read, write int64) (referenceEstimate, bool) {
	est, _, ok := referenceCostWithPrice(market, model, input, output, read, write)
	return est, ok
}

func referenceCostWithPrice(market, model string, input, output, read, write int64) (referenceEstimate, *usagePrice, bool) {
	lower := strings.ToLower(strings.TrimSpace(model))
	if market == "local-free" {
		zero := 0.0
		return referenceEstimate{Currency: "CNY", Source: "本地免费", Amount: 0}, &usagePrice{Currency: "CNY", Input: &zero, Output: &zero, CacheRead: &zero, CacheWrite: &zero}, true
	}
	if strings.HasSuffix(lower, ":free") {
		zero := 0.0
		return referenceEstimate{Currency: "USD", Source: "免费模型", Amount: 0}, &usagePrice{Currency: "USD", Input: &zero, Output: &zero, CacheRead: &zero, CacheWrite: &zero}, true
	}
	matched, entry, ok := lookupReferenceEntry(market, model)
	if !ok {
		return referenceEstimate{}, nil, false
	}
	contextSize := input + read + write
	currency, source, rate := selectReferenceRate(market, matched, entry, contextSize)
	estimate := referenceEstimate{Currency: currency, Source: source}
	estimate.Amount = float64(input)*rate.Input + float64(output)*rate.Output
	for _, cache := range []struct {
		tokens int64
		price  *float64
	}{{read, rate.Read}, {write, rate.Write}} {
		if cache.tokens > 0 {
			if cache.price == nil {
				return referenceEstimate{}, nil, false
			}
			estimate.Amount += float64(cache.tokens) * *cache.price
		}
	}
	estimate.Amount /= 1_000_000
	return estimate, toUsagePrice(currency, rate), true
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

// New rows snapshot free billing at request time, so a paid gateway may use a local port.
const usageMarketSQL = `CASE WHEN b.market='local-free' AND u.purpose!='legacy' AND NOT u.is_free THEN '' ELSE coalesce(b.market,'') END`

// Historical token splits are sufficient to apply this release's price list offline.
func addReferenceEstimates(ctx context.Context, tx *sql.Tx, from, until int64, filter usageFilter, result []usageRow) error {
	pending := make(map[[2]string]*usageRow)
	allRows := make(map[[2]string]*usageRow)
	for i := range result {
		row := &result[i]
		key := [2]string{row.ConnectionID, row.Model}
		allRows[key] = row
		if row.Unknown > 0 && row.Metered > 0 && row.Price == nil {
			pending[key] = row
		}
	}
	if len(allRows) == 0 {
		return nil
	}
	// Populate referencePrice even for rows with custom overrides so users can inspect or reset to reference rates.
	marketRows, err := tx.QueryContext(ctx, `SELECT connection_id, market FROM model_usage_markets`)
	if err != nil {
		return err
	}
	markets := make(map[string]string)
	for marketRows.Next() {
		var id, market string
		if err := marketRows.Scan(&id, &market); err != nil {
			marketRows.Close()
			return err
		}
		markets[id] = market
	}
	if err := marketRows.Err(); err != nil {
		marketRows.Close()
		return err
	}
	marketRows.Close()

	for key, row := range allRows {
		if _, refPrice, ok := referenceCostWithPrice(markets[key[0]], key[1], 0, 0, 0, 0); ok {
			row.ReferencePrice = refPrice
		}
	}

	if len(pending) == 0 {
		return nil
	}
	query := `SELECT u.connection_id, u.model, ` + usageMarketSQL + `, u.input, u.output, u.cache_read, u.cache_write
 FROM model_usage u LEFT JOIN model_usage_markets b USING(connection_id)
 WHERE u.external_id IS NULL AND NOT u.is_free AND u.metered AND u.reported_usd IS NULL AND u.catalog_usd IS NULL AND occurred_at >= ? AND occurred_at < ?`
	args := []any{from, until}
	query, args = filter.apply(query, args)
	rows, err := tx.QueryContext(ctx, query, args...)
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
		estimate, refPrice, ok := referenceCostWithPrice(market, model, input, output, read, write)
		if !ok {
			continue
		}
		if row.Reference == nil {
			row.Reference = &referenceEstimate{Currency: estimate.Currency, Source: estimate.Source}
		}
		if refPrice != nil && (row.ReferencePrice == nil || markets[id] != market) {
			row.ReferencePrice = refPrice
		}
		row.Reference.Count++
		row.Reference.Amount += estimate.Amount
		row.Unknown--
	}
	return rows.Err()
}
