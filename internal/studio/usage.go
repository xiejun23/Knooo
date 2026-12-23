package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
)

const usageSchema = `
CREATE TABLE IF NOT EXISTS model_usage (
 id INTEGER PRIMARY KEY, occurred_at INTEGER NOT NULL, connection_id TEXT NOT NULL, connection_name TEXT NOT NULL, model TEXT NOT NULL,
 metered INTEGER NOT NULL, input INTEGER NOT NULL, output INTEGER NOT NULL, cache_read INTEGER NOT NULL, cache_write INTEGER NOT NULL, total INTEGER, reported_usd REAL, catalog_usd REAL, external_id TEXT UNIQUE, purpose TEXT NOT NULL DEFAULT 'legacy', is_free INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_model_usage_time ON model_usage(occurred_at);
CREATE INDEX IF NOT EXISTS idx_model_usage_key ON model_usage(connection_id, model);
CREATE TABLE IF NOT EXISTS model_usage_markets (connection_id TEXT PRIMARY KEY, market TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS model_usage_prices (
 connection_id TEXT NOT NULL, model TEXT NOT NULL, currency TEXT NOT NULL, input REAL NOT NULL, output REAL NOT NULL, cache_read REAL, cache_write REAL,
 PRIMARY KEY(connection_id, model)
);`

type usagePurpose string

const (
	usageReview   usagePurpose = "review"
	usageObserver usagePurpose = "observer"
	usageOther    usagePurpose = "other"
	usageLegacy   usagePurpose = "legacy"
)

// Existing requests cannot be assigned from the model name: both tasks may use the same one.
func migrateUsagePurpose(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var purpose, free bool
	if err := tx.QueryRow(`SELECT count(*) FILTER (WHERE name='purpose'),count(*) FILTER (WHERE name='is_free') FROM pragma_table_info('model_usage')`).Scan(&purpose, &free); err != nil {
		return err
	}
	if !purpose {
		if _, err := tx.Exec(`ALTER TABLE model_usage ADD COLUMN purpose TEXT NOT NULL DEFAULT 'legacy'`); err != nil {
			return err
		}
		// Only one existing limit can be inherited. Keep it with the sole configured task.
		s, err := readUsageSettings(context.Background(), tx)
		if err != nil {
			return err
		}
		if s.BudgetAmount > 0 {
			var review, observer bool
			if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM settings WHERE name='review_model' AND content!=''),
    EXISTS(SELECT 1 FROM settings WHERE name='observer' AND json_valid(content) AND json_extract(content,'$.model')!='')`).Scan(&review, &observer); err != nil {
				return err
			}
			if observer && !review {
				s.ObserverBudgetAmount, s.ObserverBudgetCurrency, s.ObserverBudgetPeriod = s.BudgetAmount, s.BudgetCurrency, s.BudgetPeriod
				s.BudgetAmount = 0
			}
			s.ObserverBudgetPending = review && observer
			if err := writeUsageSettings(context.Background(), tx, s); err != nil {
				return err
			}
		}
	}
	if !free {
		if _, err := tx.Exec(`ALTER TABLE model_usage ADD COLUMN is_free INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_model_usage_purpose_time ON model_usage(purpose,occurred_at)`); err != nil {
		return err
	}
	return tx.Commit()
}

const insertUsage = `INSERT INTO model_usage(purpose, is_free, occurred_at, connection_id, connection_name, model, metered, input, output, cache_read, cache_write, total, reported_usd, catalog_usd)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const (
	usageSettingsKey = "usage:settings"
	defaultUSDToCNY  = 7.2
	minUSDToCNY      = 0.01
	maxUSDToCNY      = 1000.0
)

type usageSettings struct {
	DisplayCurrency        string  `json:"displayCurrency"`
	USDToCNY               float64 `json:"usdToCny"`
	BudgetAmount           float64 `json:"budgetAmount"`
	BudgetCurrency         string  `json:"budgetCurrency"`
	BudgetPeriod           string  `json:"budgetPeriod"`
	ObserverBudgetAmount   float64 `json:"observerBudgetAmount"`
	ObserverBudgetCurrency string  `json:"observerBudgetCurrency"`
	ObserverBudgetPeriod   string  `json:"observerBudgetPeriod"`
	ObserverBudgetPending  bool    `json:"observerBudgetPending,omitempty"`
}

func defaultUsageSettings() usageSettings {
	return usageSettings{DisplayCurrency: "auto", USDToCNY: defaultUSDToCNY,
		BudgetCurrency: "CNY", BudgetPeriod: "monthly", ObserverBudgetCurrency: "CNY", ObserverBudgetPeriod: "monthly"}
}

func validLimit(amount float64, currency, period string) bool {
	return amount >= 0 && amount <= 1_000_000 && (currency == "CNY" || currency == "USD") && (period == "monthly" || period == "daily")
}

func (s usageSettings) valid() bool {
	return (s.DisplayCurrency == "auto" || s.DisplayCurrency == "CNY" || s.DisplayCurrency == "USD") &&
		s.USDToCNY >= minUSDToCNY && s.USDToCNY <= maxUSDToCNY &&
		validLimit(s.BudgetAmount, s.BudgetCurrency, s.BudgetPeriod) &&
		validLimit(s.ObserverBudgetAmount, s.ObserverBudgetCurrency, s.ObserverBudgetPeriod)
}

func readUsageSettings(ctx context.Context, tx *sql.Tx) (usageSettings, error) {
	var raw string
	s := defaultUsageSettings()
	err := tx.QueryRowContext(ctx, `SELECT content FROM settings WHERE name=?`, usageSettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return s, err
	}
	if !s.valid() {
		return s, errors.New("费用额度配置无效")
	}
	return s, nil
}

func (a *app) setUsageSettings(w http.ResponseWriter, r *http.Request) {
	var patch struct {
		DisplayCurrency        *string  `json:"displayCurrency"`
		USDToCNY               *float64 `json:"usdToCny"`
		BudgetAmount           *float64 `json:"budgetAmount"`
		BudgetCurrency         *string  `json:"budgetCurrency"`
		BudgetPeriod           *string  `json:"budgetPeriod"`
		ObserverBudgetAmount   *float64 `json:"observerBudgetAmount"`
		ObserverBudgetCurrency *string  `json:"observerBudgetCurrency"`
		ObserverBudgetPeriod   *string  `json:"observerBudgetPeriod"`
	}
	if !decode(w, r, &patch) {
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "无法保存用量设置", 500)
		return
	}
	defer tx.Rollback()
	body, err := readUsageSettings(ctx, tx)
	if err != nil {
		http.Error(w, "无法读取用量设置", 500)
		return
	}
	if patch.DisplayCurrency != nil {
		body.DisplayCurrency = *patch.DisplayCurrency
	}
	if patch.USDToCNY != nil {
		body.USDToCNY = *patch.USDToCNY
	}
	if patch.BudgetAmount != nil {
		body.BudgetAmount = *patch.BudgetAmount
	}
	if patch.BudgetCurrency != nil {
		body.BudgetCurrency = *patch.BudgetCurrency
	}
	if patch.BudgetPeriod != nil {
		body.BudgetPeriod = *patch.BudgetPeriod
	}
	if patch.ObserverBudgetAmount != nil {
		body.ObserverBudgetAmount = *patch.ObserverBudgetAmount
		body.ObserverBudgetPending = false
	}
	if patch.ObserverBudgetCurrency != nil {
		body.ObserverBudgetCurrency = *patch.ObserverBudgetCurrency
	}
	if patch.ObserverBudgetPeriod != nil {
		body.ObserverBudgetPeriod = *patch.ObserverBudgetPeriod
	}
	if !body.valid() {
		http.Error(w, "请填写有效的展示币种、汇率（0.01 至 1000）以及费用额度配置。", 400)
		return
	}
	if err := writeUsageSettings(ctx, tx, body); err != nil || tx.Commit() != nil {
		http.Error(w, "无法保存用量设置", 500)
		return
	}
	jsonReply(w, body)
}

func writeUsageSettings(ctx context.Context, tx *sql.Tx, s usageSettings) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings(name,content) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET content=excluded.content`, usageSettingsKey, string(raw))
	return err
}

const validUsageCond = `(metered != 0 OR total IS NOT NULL OR reported_usd IS NOT NULL OR catalog_usd IS NOT NULL)`

func (a *app) recordUsage(purpose usagePurpose, connectionID, connectionName string, free bool, u distill.Usage) {
	if !u.Known && !u.TotalKnown && u.ReportedUSD == nil && u.CatalogUSD == nil {
		return
	}
	var total *int64
	if u.Known {
		sum := u.Input + u.Output + u.CacheRead + u.CacheWrite
		total = &sum
	} else {
		u.Input, u.Output, u.CacheRead, u.CacheWrite = 0, 0, 0, 0
		if u.TotalKnown {
			total = &u.Total
		}
	}
	_, err := a.db.Exec(insertUsage, purpose, free, time.Now().Unix(), connectionID, connectionName, u.Model,
		u.Known, u.Input, u.Output, u.CacheRead, u.CacheWrite, total, u.ReportedUSD, u.CatalogUSD)
	if err != nil {
		log.Print("Knooo 无法保存本次用量")
		a.recordEvent(platformEvent{Area: "model", Level: "error", Action: "用量记录失败", Message: "本次请求未计入用量账本，请检查本地存储空间和权限。"})
	}
}

type usagePrice struct {
	Currency   string   `json:"currency"`
	Input      *float64 `json:"input"`
	Output     *float64 `json:"output"`
	CacheRead  *float64 `json:"cacheRead"`
	CacheWrite *float64 `json:"cacheWrite"`
}

func (p usagePrice) valid() bool {
	if (p.Currency != "USD" && p.Currency != "CNY") || p.Input == nil || p.Output == nil {
		return false
	}
	for _, value := range []*float64{p.Input, p.Output, p.CacheRead, p.CacheWrite} {
		if value == nil {
			continue
		}
		if !(0 <= *value && *value <= 1_000_000) {
			return false
		}
		_, fraction, _ := strings.Cut(strconv.FormatFloat(*value, 'f', -1, 64), ".")
		if len(fraction) > 8 {
			return false
		}
	}
	return true
}

type usageConnectionOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type usageRow struct {
	Total          int64              `json:"total"`
	TotalCount     int64              `json:"totalCount"`
	ConnectionID   string             `json:"connectionId"`
	ConnectionName string             `json:"connectionName"`
	Model          string             `json:"model"`
	Requests       int64              `json:"requests"`
	Metered        int64              `json:"metered"`
	Input          int64              `json:"input"`
	Output         int64              `json:"output"`
	CacheRead      int64              `json:"cacheRead"`
	CacheWrite     int64              `json:"cacheWrite"`
	ReportedCount  int64              `json:"reportedCount"`
	ReportedUSD    float64            `json:"reportedUsd"`
	EstimatedCount int64              `json:"estimatedCount"`
	Estimated      float64            `json:"estimated"`
	Unknown        int64              `json:"unknown"`
	Reference      *referenceEstimate `json:"reference,omitempty"`
	ReferencePrice *usagePrice        `json:"referencePrice,omitempty"`
	Price          *usagePrice        `json:"price"`
}

type usageTrendPoint struct {
	Label      string  `json:"label"`
	Period     string  `json:"period"`
	Total      int64   `json:"total"`
	TotalCount int64   `json:"totalCount"`
	Requests   int64   `json:"requests"`
	CostUSD    float64 `json:"costUsd"`
	CostCNY    float64 `json:"costCny"`
	CostCount  int64   `json:"costCount"`
}

type usageFilter struct {
	connection string
	purpose    usagePurpose
}

func (f usageFilter) apply(query string, args []any) (string, []any) {
	if f.connection != "" {
		query += " AND u.connection_id = ?"
		args = append(args, f.connection)
	}
	if f.purpose != "" {
		query += " AND u.purpose = ?"
		args = append(args, f.purpose)
	}
	return query, args
}

func (a *app) usageDashboard(w http.ResponseWriter, r *http.Request) {
	from, until := int64(math.MinInt64), int64(math.MaxInt64)
	now := time.Now()
	days := r.URL.Query().Get("days")
	if days == "" {
		days = "7"
	}
	switch days {
	case "1", "7", "30":
		n, _ := strconv.Atoi(days)
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		from, until = midnight.AddDate(0, 0, 1-n).Unix(), midnight.AddDate(0, 0, 1).Unix()
	case "0":
	default:
		http.Error(w, "无效的用量统计时间范围", http.StatusBadRequest)
		return
	}
	filter := usageFilter{connection: strings.TrimSpace(r.URL.Query().Get("connectionId")), purpose: usagePurpose(r.URL.Query().Get("purpose"))}
	switch filter.purpose {
	case "", usageReview, usageObserver, usageOther, usageLegacy:
	default:
		http.Error(w, "无效的用量用途", 400)
		return
	}

	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		http.Error(w, "无法读取用量", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	settings, err := readUsageSettings(ctx, tx)
	if err != nil {
		http.Error(w, "无法读取用量设置", 500)
		return
	}
	connections, err := usageConnections(ctx, tx, from, until, filter.purpose)
	var rows []usageRow
	if err == nil {
		rows, err = usageRows(ctx, tx, from, until, filter)
	}
	trend := []usageTrendPoint{}
	if err == nil && len(rows) > 0 {
		trend, err = usageTrendFiltered(ctx, tx, days, from, until, filter, now.Location())
	}
	if err != nil || tx.Commit() != nil {
		http.Error(w, "无法读取用量", http.StatusInternalServerError)
		return
	}
	jsonReply(w, map[string]any{
		"rows":        rows,
		"trend":       trend,
		"connections": connections,
		"settings":    settings,
	})
}

type usageBudget struct {
	Pending        bool    `json:"pending,omitempty"`
	Unknown        int64   `json:"unknown"`
	Configured     bool    `json:"configured"`
	ConnectionID   string  `json:"connectionId,omitempty"`
	ConnectionName string  `json:"connectionName,omitempty"`
	Model          string  `json:"model,omitempty"`
	Free           bool    `json:"free"`
	BudgetAmount   float64 `json:"budgetAmount"`
	BudgetCurrency string  `json:"budgetCurrency"`
	BudgetPeriod   string  `json:"budgetPeriod"`
	SpentAmount    float64 `json:"spentAmount"`
	SpentCurrency  string  `json:"spentCurrency"`
	Percent        float64 `json:"percent"`
	Health         string  `json:"health"`
	Exceeded       bool    `json:"exceeded"`
	Requests       int64   `json:"requests"`
	USDToCNY       float64 `json:"usdToCny"`
}

func convertCurrency(amount float64, fromCurrency, toCurrency string, usdToCny float64) float64 {
	if fromCurrency == toCurrency || amount == 0 {
		return amount
	}
	if fromCurrency == "USD" && toCurrency == "CNY" {
		return amount * usdToCny
	}
	if fromCurrency == "CNY" && toCurrency == "USD" && usdToCny > 0 {
		return amount / usdToCny
	}
	return amount
}

func isLocalFreeConnection(profile modelConnection) bool {
	if profile.BillingMode != "" {
		return profile.BillingMode == "free"
	}
	return profile.Preset == "gateway" && (profile.Icon == "ollama" || profile.Icon == "lmstudio" || pricingMarket(profile.BaseURL) == "local-free")
}

func budgetExceededMessage(b usageBudget) string {
	period := "本月"
	if b.BudgetPeriod == "daily" {
		period = "今日"
	}
	sym := "¥"
	if b.BudgetCurrency == "USD" {
		sym = "$"
	}
	return fmt.Sprintf("已达到%s费用额度上限（%s%.2f / %s%.2f），已自动暂停后台回顾。可在用量或供应商设置中调整额度。", period, sym, b.SpentAmount, sym, b.BudgetAmount)
}

func (a *app) usageSpending(ctx context.Context, now time.Time, purpose usagePurpose, guard bool) (usageBudget, error) {
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return usageBudget{}, err
	}
	defer tx.Rollback()
	s, err := readUsageSettings(ctx, tx)
	if err != nil {
		return usageBudget{}, err
	}
	b := usageBudget{USDToCNY: s.USDToCNY}
	switch purpose {
	case usageReview:
		b.BudgetAmount, b.BudgetCurrency, b.BudgetPeriod = s.BudgetAmount, s.BudgetCurrency, s.BudgetPeriod
	case usageObserver:
		b.BudgetAmount, b.BudgetCurrency, b.BudgetPeriod = s.ObserverBudgetAmount, s.ObserverBudgetCurrency, s.ObserverBudgetPeriod
		b.Pending = s.ObserverBudgetPending
	default:
		return b, errors.New("无效的额度用途")
	}
	if guard && (b.Pending || b.BudgetAmount == 0) {
		return b, nil
	}
	b.SpentCurrency = b.BudgetCurrency
	if b.BudgetAmount <= 0 && s.DisplayCurrency == "USD" {
		b.SpentCurrency = "USD"
	}
	from := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	until := from.AddDate(0, 1, 0)
	if b.BudgetPeriod == "daily" {
		from = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		until = from.AddDate(0, 0, 1)
	}
	rows, err := usageRows(ctx, tx, from.Unix(), until.Unix(), usageFilter{purpose: purpose})
	if err != nil {
		return b, err
	}
	if err := tx.Commit(); err != nil {
		return b, err
	}
	for _, row := range rows {
		b.Requests += row.Requests
		b.Unknown += row.Unknown
		b.SpentAmount += convertCurrency(row.ReportedUSD, "USD", b.SpentCurrency, s.USDToCNY)
		cur := "USD"
		if row.Price != nil {
			cur = row.Price.Currency
		}
		b.SpentAmount += convertCurrency(row.Estimated, cur, b.SpentCurrency, s.USDToCNY)
		if row.Reference != nil {
			b.SpentAmount += convertCurrency(row.Reference.Amount, row.Reference.Currency, b.SpentCurrency, s.USDToCNY)
		}
	}
	if b.BudgetAmount > 0 {
		b.Percent = b.SpentAmount / b.BudgetAmount * 100
		// Currency conversion and addition can leave an exact limit a few ULPs below 100%.
		nearest := math.Round(b.Percent)
		if math.Abs(b.Percent-nearest) <= 8*(math.Nextafter(b.Percent, math.Inf(1))-b.Percent) {
			b.Percent = nearest
		}
		b.Exceeded = b.Percent >= 100
	}
	return b, nil
}

func (a *app) usageBudgetStatus(ctx context.Context, now time.Time, purpose usagePurpose) (usageBudget, error) {
	b, err := a.usageSpending(ctx, now, purpose, false)
	if err != nil {
		return b, err
	}
	var profile modelConnection
	if a.demo {
		profiles := demoProfiles()
		profile = profiles[0]
		if purpose == usageObserver {
			profile = profiles[1]
		}
		b.Configured = true
	} else {
		var id, model string
		if purpose == usageObserver {
			s, err := a.observerSettings(ctx)
			if err != nil {
				return b, err
			}
			if s.Model != "" {
				id, model = s.ConnectionID, s.Model
			}
		} else {
			id, model, _, err = a.reviewSettings(ctx)
			if err != nil && !errors.Is(err, errReviewWindowInvalid) {
				return b, err
			}
		}
		if id != "" {
			profile, err = a.readSavedModelConnection(id)
			if err == nil && !profile.Disabled {
				config, err := a.connectionModelConfig(id, model)
				if err == nil && config.Model != "" {
					profile.Model = config.Model
					b.Configured = true
				}
			}
		}
	}
	if b.Configured {
		b.ConnectionID, b.ConnectionName, b.Model = profile.ID, profile.Name, profile.Model
		b.Free = isLocalFreeConnection(profile)
	}
	switch {
	case !b.Configured:
		b.Health = "idle"
	case b.Free:
		b.Health = "free"
		b.Exceeded = false
	case b.Pending:
		b.Health = "idle"
	case b.BudgetAmount <= 0:
		b.Health = "unbounded"
	case b.Percent >= 85:
		b.Health = "red"
	case b.Percent >= 60:
		b.Health = "yellow"
	default:
		b.Health = "green"
	}
	return b, nil
}

func (a *app) usageBudget(w http.ResponseWriter, r *http.Request) {
	purpose := usagePurpose(r.URL.Query().Get("purpose"))
	if purpose == "" {
		purpose = usageReview
	}
	if purpose != usageReview && purpose != usageObserver && purpose != "both" {
		http.Error(w, "无效的额度用途", 400)
		return
	}
	now := time.Now()
	result := map[usagePurpose]usageBudget{}
	for _, p := range []usagePurpose{usageReview, usageObserver} {
		if p != purpose && purpose != "both" {
			continue
		}
		b, err := a.usageBudgetStatus(r.Context(), now, p)
		if err != nil {
			http.Error(w, "无法读取费用额度状态", 500)
			return
		}
		if p == purpose {
			jsonReply(w, b)
			return
		}
		result[p] = b
	}
	jsonReply(w, result)
}

func usageConnections(ctx context.Context, tx *sql.Tx, from, until int64, purpose usagePurpose) ([]usageConnectionOption, error) {
	query, args := (usageFilter{purpose: purpose}).apply(`SELECT connection_id, connection_name, max(id) FROM model_usage u
 WHERE external_id IS NULL AND `+validUsageCond+` AND occurred_at >= ? AND occurred_at < ?`, []any{from, until})
	rows, err := tx.QueryContext(ctx, query+" GROUP BY connection_id ORDER BY connection_name, connection_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []usageConnectionOption{}
	for rows.Next() {
		var opt usageConnectionOption
		var lastID int64
		if err := rows.Scan(&opt.ID, &opt.Name, &lastID); err != nil {
			return nil, err
		}
		result = append(result, opt)
	}
	return result, rows.Err()
}

func usageRows(ctx context.Context, tx *sql.Tx, from, until int64, filter usageFilter) ([]usageRow, error) {
	// SQLite selects the connection name from the row with the unique maximum id.
	query := `WITH priced AS (
 SELECT u.*, p.currency, p.input AS input_price, p.output AS output_price, p.cache_read AS read_price, p.cache_write AS write_price,
 CASE WHEN u.reported_usd IS NOT NULL THEN NULL
      WHEN u.is_free THEN 0.0
      WHEN p.currency IS NULL THEN u.catalog_usd
      WHEN u.metered
       AND (u.cache_read = 0 OR p.cache_read IS NOT NULL) AND (u.cache_write = 0 OR p.cache_write IS NOT NULL)
      THEN (u.input * p.input + u.output * p.output + u.cache_read * coalesce(p.cache_read, 0) + u.cache_write * coalesce(p.cache_write, 0)) / 1000000.0 END AS estimate
 FROM model_usage u LEFT JOIN model_usage_prices p USING(connection_id, model)
 WHERE u.external_id IS NULL AND (u.metered != 0 OR u.total IS NOT NULL OR u.reported_usd IS NOT NULL OR u.catalog_usd IS NOT NULL) AND occurred_at >= ? AND occurred_at < ?`
	args := []any{from, until}
	query, args = filter.apply(query, args)
	query += `
)
SELECT connection_id, connection_name, model, max(id), count(*), sum(metered), coalesce(sum(total),0), count(total), sum(input), sum(output), sum(cache_read), sum(cache_write),
 count(reported_usd), total(reported_usd), count(estimate), total(estimate), coalesce(currency, ''), input_price, output_price, read_price, write_price
FROM priced GROUP BY connection_id, model ORDER BY connection_id, model`

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []usageRow{}
	for rows.Next() {
		var row usageRow
		var price usagePrice
		var lastID int64
		err := rows.Scan(&row.ConnectionID, &row.ConnectionName, &row.Model, &lastID, &row.Requests, &row.Metered, &row.Total, &row.TotalCount, &row.Input,
			&row.Output, &row.CacheRead, &row.CacheWrite, &row.ReportedCount, &row.ReportedUSD,
			&row.EstimatedCount, &row.Estimated, &price.Currency, &price.Input, &price.Output, &price.CacheRead, &price.CacheWrite)
		if err != nil {
			return nil, err
		}
		if price.Currency != "" {
			row.Price = &price
		}
		row.Unknown = row.Requests - row.ReportedCount - row.EstimatedCount
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := addReferenceEstimates(ctx, tx, from, until, filter, result); err != nil {
		return nil, err
	}
	return result, nil
}

func usageTrend(ctx context.Context, tx *sql.Tx, days string, from, until int64, loc *time.Location) ([]usageTrendPoint, error) {
	return usageTrendFiltered(ctx, tx, days, from, until, usageFilter{}, loc)
}

func usageTrendFiltered(ctx context.Context, tx *sql.Tx, days string, from, until int64, filter usageFilter, loc *time.Location) ([]usageTrendPoint, error) {
	start := time.Unix(from, 0).In(loc)
	end := time.Unix(until, 0).In(loc)
	short, full := "01/02", "2006年1月2日"
	next := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	if days == "0" {
		var first, last int64
		boundQuery := `SELECT min(occurred_at), max(occurred_at) FROM model_usage u WHERE external_id IS NULL AND ` + validUsageCond
		var boundArgs []any
		boundQuery, boundArgs = filter.apply(boundQuery, boundArgs)
		err := tx.QueryRowContext(ctx, boundQuery, boundArgs...).Scan(&first, &last)
		if err != nil {
			return nil, err
		}
		firstDay, lastDay := time.Unix(first, 0).In(loc), time.Unix(last, 0).In(loc)
		start = time.Date(firstDay.Year(), firstDay.Month(), firstDay.Day(), 0, 0, 0, 0, loc)
		end = time.Date(lastDay.Year(), lastDay.Month(), lastDay.Day()+1, 0, 0, 0, 0, loc)
		switch {
		case end.Equal(next(start)):
			days = "1"
		case end.After(start.AddDate(2, 0, 0)):
			start = time.Date(start.Year(), 1, 1, 0, 0, 0, 0, loc)
			short, full = "2006", "2006年"
			next = func(t time.Time) time.Time { return t.AddDate(1, 0, 0) }
		case end.After(start.AddDate(0, 0, 31)):
			start = time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, loc)
			short, full = "2006/01", "2006年1月"
			next = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
		}
	}
	if days == "1" {
		short, full = "15:04", "1月2日 15:04"
		if end.Sub(start) > 24*time.Hour {
			full += " -07:00"
		}
		next = func(t time.Time) time.Time { return t.Add(time.Hour) }
	}

	type bucket struct {
		start int64
		stop  int64
		point usageTrendPoint
	}
	buckets := []bucket{}
	cur := start
	for cur.Before(end) {
		stop := next(cur)
		if stop.After(end) {
			stop = end
		}
		buckets = append(buckets, bucket{
			start: cur.Unix(),
			stop:  stop.Unix(),
			point: usageTrendPoint{Label: cur.Format(short), Period: cur.Format(full)},
		})
		cur = stop
	}
	if len(buckets) == 0 {
		return []usageTrendPoint{}, nil
	}

	// Single scan over the window to populate requests, tokens, and costs (reported + custom/catalog + reference).
	scanQuery := `SELECT u.occurred_at, u.model, ` + usageMarketSQL + `, u.is_free, u.metered, u.input, u.output, u.cache_read, u.cache_write,
 u.total, u.reported_usd, u.catalog_usd, coalesce(p.currency, ''), p.input, p.output, p.cache_read, p.cache_write
 FROM model_usage u
 LEFT JOIN model_usage_prices p USING(connection_id, model)
 LEFT JOIN model_usage_markets b USING(connection_id)
 WHERE u.external_id IS NULL AND (u.metered != 0 OR u.total IS NOT NULL OR u.reported_usd IS NOT NULL OR u.catalog_usd IS NOT NULL) AND u.occurred_at >= ? AND u.occurred_at < ?`
	scanArgs := []any{buckets[0].start, buckets[len(buckets)-1].stop}
	scanQuery, scanArgs = filter.apply(scanQuery, scanArgs)
	scanQuery += ` ORDER BY u.occurred_at`

	rows, err := tx.QueryContext(ctx, scanQuery, scanArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	idx := 0
	for rows.Next() {
		var occurredAt int64
		var model, market, priceCurrency string
		var free, metered bool
		var input, output, read, write int64
		var total sql.NullInt64
		var reportedUSD, catalogUSD sql.NullFloat64
		var priceIn, priceOut, priceRead, priceWrite sql.NullFloat64
		if err := rows.Scan(&occurredAt, &model, &market, &free, &metered, &input, &output, &read, &write,
			&total, &reportedUSD, &catalogUSD, &priceCurrency, &priceIn, &priceOut, &priceRead, &priceWrite); err != nil {
			return nil, err
		}
		for idx < len(buckets) && occurredAt >= buckets[idx].stop {
			idx++
		}
		if idx >= len(buckets) || occurredAt < buckets[idx].start {
			continue
		}
		pt := &buckets[idx].point
		pt.Requests++
		if total.Valid {
			pt.TotalCount++
			pt.Total += total.Int64
		}
		switch {
		case reportedUSD.Valid:
			pt.CostUSD += reportedUSD.Float64
			pt.CostCount++
		case free:
			pt.CostCount++
		case priceCurrency != "":
			if metered && (read == 0 || priceRead.Valid) && (write == 0 || priceWrite.Valid) {
				amount := (float64(input)*priceIn.Float64 + float64(output)*priceOut.Float64 +
					float64(read)*priceRead.Float64 + float64(write)*priceWrite.Float64) / 1_000_000.0
				if priceCurrency == "CNY" {
					pt.CostCNY += amount
				} else {
					pt.CostUSD += amount
				}
				pt.CostCount++
			}
		case catalogUSD.Valid:
			pt.CostUSD += catalogUSD.Float64
			pt.CostCount++
		case metered:
			if est, ok := referenceCost(market, model, input, output, read, write); ok {
				if est.Currency == "CNY" {
					pt.CostCNY += est.Amount
				} else {
					pt.CostUSD += est.Amount
				}
				pt.CostCount++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	points := make([]usageTrendPoint, len(buckets))
	for i := range buckets {
		points[i] = buckets[i].point
	}
	return points, nil
}

func (a *app) setUsagePrice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ConnectionID string      `json:"connectionId"`
		Model        string      `json:"model"`
		Price        *usagePrice `json:"price"`
	}
	// Only an explicit JSON null clears a price. An omitted price fails validation.
	body.Price = &usagePrice{}
	if !decode(w, r, &body) {
		return
	}
	if body.ConnectionID == "" || body.Model == "" {
		http.Error(w, "请选择已有用量的连接与模型", http.StatusBadRequest)
		return
	}
	if body.Price != nil && !body.Price.valid() {
		http.Error(w, "请选择 USD 或 CNY 并填写输入、输出单价。单价范围为 0 至 1000000，最多保留八位小数。", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	var exists bool
	err := a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM model_usage WHERE connection_id=? AND model=? AND external_id IS NULL AND `+validUsageCond+`)`, body.ConnectionID, body.Model).Scan(&exists)
	if err == nil && !exists {
		http.Error(w, "未找到该连接与模型的用量", http.StatusNotFound)
		return
	}
	if err == nil {
		if p := body.Price; p != nil {
			_, err = a.db.ExecContext(ctx, `INSERT INTO model_usage_prices(connection_id, model, currency, input, output, cache_read, cache_write)
VALUES(?,?,?,?,?,?,?) ON CONFLICT(connection_id, model) DO UPDATE SET currency=excluded.currency, input=excluded.input, output=excluded.output,
cache_read=excluded.cache_read, cache_write=excluded.cache_write`, body.ConnectionID, body.Model, p.Currency, p.Input, p.Output, p.CacheRead, p.CacheWrite)
		} else {
			_, err = a.db.ExecContext(ctx, `DELETE FROM model_usage_prices WHERE connection_id=? AND model=?`, body.ConnectionID, body.Model)
		}
	}
	if err != nil {
		http.Error(w, "无法保存模型单价", http.StatusInternalServerError)
		return
	}
	jsonReply(w, map[string]bool{"ok": true})
}

func (a *app) demoUsage(now time.Time) error {
	_, err := a.db.Exec(`INSERT INTO model_usage(occurred_at, connection_id, connection_name, model, metered, input, output, cache_read, cache_write, total, reported_usd, purpose) VALUES
(?, 'demo-router', 'OpenRouter · 演示', 'claude-sonnet-4-6', 1, 54400, 7900, 28000, 0, 90300, 0.2748, 'review'),
(?, 'demo-router', 'OpenRouter · 演示', 'claude-sonnet-4-6', 1, 32400, 5100, 14000, 0, 51500, 0.1834, 'review'),
(?, 'demo-router', 'OpenRouter · 演示', 'claude-sonnet-4-6', 1, 41200, 6200, 19500, 0, 66900, 0.2140, 'review'),
(?, 'demo-gateway', 'DeepSeek · 演示', 'deepseek-chat', 1, 24800, 3200, 16000, 0, 44000, NULL, 'observer'),
(?, 'demo-gateway', 'DeepSeek · 演示', 'deepseek-chat', 1, 18200, 2500, 11500, 0, 32200, NULL, 'observer'),
(?, 'demo-gateway', 'DeepSeek · 演示', 'deepseek-chat', 1, 31500, 4400, 22000, 0, 57900, NULL, 'observer'),
(?, 'demo-custom', 'GPT 网关 · 演示', 'gpt-5-mini', 1, 22000, 3800, 9000, 0, 34800, 0.0840, 'other'),
(?, 'demo-custom', 'GPT 网关 · 演示', 'gpt-5-mini', 1, 16400, 2900, 6200, 0, 25500, 0.0620, 'other'),
(?, 'demo-other', '自建兼容 · 演示', 'custom-internal-v1', 1, 12000, 2400, 0, 0, 14400, NULL, 'other');
INSERT INTO model_usage_prices(connection_id, model, currency, input, output, cache_read) VALUES ('demo-gateway', 'deepseek-chat', 'CNY', 2, 8, 0.5);
INSERT INTO settings(name, content) VALUES ('usage:settings', '{"displayCurrency":"auto","usdToCny":7.2,"budgetAmount":15,"budgetCurrency":"CNY","budgetPeriod":"monthly","observerBudgetAmount":1,"observerBudgetCurrency":"CNY","observerBudgetPeriod":"daily"}') ON CONFLICT(name) DO NOTHING;`,
		now.Unix(), now.AddDate(0, 0, -1).Unix(), now.AddDate(0, 0, -3).Unix(),
		now.Unix(), now.AddDate(0, 0, -2).Unix(), now.AddDate(0, 0, -4).Unix(),
		now.AddDate(0, 0, -1).Unix(), now.AddDate(0, 0, -5).Unix(), now.Unix())
	return err
}
