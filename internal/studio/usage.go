package studio

import (
	"context"
	"database/sql"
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
 metered INTEGER NOT NULL, input INTEGER NOT NULL, output INTEGER NOT NULL, cache_read INTEGER NOT NULL, cache_write INTEGER NOT NULL, total INTEGER, reported_usd REAL, catalog_usd REAL, external_id TEXT UNIQUE
);
CREATE INDEX IF NOT EXISTS idx_model_usage_time ON model_usage(occurred_at);
CREATE INDEX IF NOT EXISTS idx_model_usage_key ON model_usage(connection_id, model);
CREATE TABLE IF NOT EXISTS model_usage_markets (connection_id TEXT PRIMARY KEY, market TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS model_usage_prices (
 connection_id TEXT NOT NULL, model TEXT NOT NULL, currency TEXT NOT NULL, input REAL NOT NULL, output REAL NOT NULL, cache_read REAL, cache_write REAL,
 PRIMARY KEY(connection_id, model)
);`

const insertUsage = `INSERT INTO model_usage(occurred_at, connection_id, connection_name, model, metered, input, output, cache_read, cache_write, total, reported_usd, catalog_usd)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func (a *app) recordUsage(connectionID, connectionName string, u distill.Usage) {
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
	_, err := a.db.Exec(insertUsage, time.Now().Unix(), connectionID, connectionName, u.Model,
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
	Price          *usagePrice        `json:"price"`
}

type usageTrendPoint struct {
	Label      string `json:"label"`
	Period     string `json:"period"`
	Total      int64  `json:"total"`
	TotalCount int64  `json:"totalCount"`
	Requests   int64  `json:"requests"`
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
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		http.Error(w, "无法读取用量", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()
	rows, err := usageRows(ctx, tx, from, until)
	trend := []usageTrendPoint{}
	if err == nil && len(rows) > 0 {
		trend, err = usageTrend(ctx, tx, days, from, until, now.Location())
	}
	if err != nil || tx.Commit() != nil {
		http.Error(w, "无法读取用量", http.StatusInternalServerError)
		return
	}
	jsonReply(w, map[string]any{"rows": rows, "trend": trend})
}

func usageRows(ctx context.Context, tx *sql.Tx, from, until int64) ([]usageRow, error) {
	// SQLite selects the connection name from the row with the unique maximum id.
	rows, err := tx.QueryContext(ctx, `WITH priced AS (
 SELECT u.*, p.currency, p.input AS input_price, p.output AS output_price, p.cache_read AS read_price, p.cache_write AS write_price,
 CASE WHEN u.reported_usd IS NOT NULL THEN NULL
      WHEN p.currency IS NULL THEN u.catalog_usd
      WHEN u.metered
       AND (u.cache_read = 0 OR p.cache_read IS NOT NULL) AND (u.cache_write = 0 OR p.cache_write IS NOT NULL)
      THEN (u.input * p.input + u.output * p.output + u.cache_read * coalesce(p.cache_read, 0) + u.cache_write * coalesce(p.cache_write, 0)) / 1000000.0 END AS estimate
 FROM model_usage u LEFT JOIN model_usage_prices p USING(connection_id, model)
 WHERE u.external_id IS NULL AND occurred_at >= ? AND occurred_at < ?
)
SELECT connection_id, connection_name, model, max(id), count(*), sum(metered), coalesce(sum(total),0), count(total), sum(input), sum(output), sum(cache_read), sum(cache_write),
 count(reported_usd), total(reported_usd), count(estimate), total(estimate), coalesce(currency, ''), input_price, output_price, read_price, write_price
FROM priced GROUP BY connection_id, model ORDER BY connection_id, model`, from, until)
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
	if err := addReferenceEstimates(ctx, tx, from, until, result); err != nil {
		return nil, err
	}
	return result, nil
}

func usageTrend(ctx context.Context, tx *sql.Tx, days string, from, until int64, loc *time.Location) ([]usageTrendPoint, error) {
	start := time.Unix(from, 0).In(loc)
	end := time.Unix(until, 0).In(loc)
	short, full := "01/02", "2006年1月2日"
	next := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	if days == "0" {
		var first, last int64
		err := tx.QueryRowContext(ctx, `SELECT min(occurred_at), max(occurred_at) FROM model_usage WHERE external_id IS NULL`).Scan(&first, &last)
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
	query, err := tx.PrepareContext(ctx, `SELECT count(*), count(total), coalesce(sum(total),0) FROM model_usage
 WHERE external_id IS NULL AND occurred_at >= ? AND occurred_at < ?`)
	if err != nil {
		return nil, err
	}
	defer query.Close()
	points := []usageTrendPoint{}
	for start.Before(end) {
		stop := next(start)
		if stop.After(end) {
			stop = end
		}
		point := usageTrendPoint{Label: start.Format(short), Period: start.Format(full)}
		if err := query.QueryRowContext(ctx, start.Unix(), stop.Unix()).Scan(&point.Requests, &point.TotalCount, &point.Total); err != nil {
			return nil, err
		}
		points = append(points, point)
		start = stop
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
	err := a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM model_usage WHERE connection_id=? AND model=? AND external_id IS NULL)`, body.ConnectionID, body.Model).Scan(&exists)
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
	_, err := a.db.Exec(`INSERT INTO model_usage(occurred_at, connection_id, connection_name, model, metered, input, output, cache_read, cache_write, total, reported_usd) VALUES
(?, 'demo-router', 'OpenRouter · 演示', '示例模型 A', 1, 54400, 7900, 28000, 0, 90300, 0.2748),
(?, 'demo-router', 'OpenRouter · 演示', '示例模型 A', 1, 32400, 5100, 8000, 0, 45500, 0.1834),
(?, 'demo-gateway', '本机网关 · 演示', '示例模型 B', 1, 24800, 3200, 1600, 0, 29600, NULL),
(?, 'demo-gateway', '本机网关 · 演示', '示例模型 B', 1, 18200, 2500, 7500, 0, 28200, NULL),
(?, 'demo-custom', '兼容服务 · 演示', '示例模型 C', 0, 0, 0, 0, 0, NULL, NULL);
INSERT INTO model_usage_prices(connection_id, model, currency, input, output, cache_read) VALUES ('demo-gateway', '示例模型 B', 'CNY', 6, 24, 1.5);`,
		now.Unix(), now.AddDate(0, 0, -2).Unix(), now.Unix(), now.AddDate(0, 0, -4).Unix(), now.Unix())
	return err
}
