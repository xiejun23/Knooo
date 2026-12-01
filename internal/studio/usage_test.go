package studio

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
)

func usageRequest(t *testing.T, a *app, method, path, body string, status int) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	a.routes(http.NotFoundHandler(), "", "").ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	if w.Code != status {
		t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, status, w.Body)
	}
	return w.Body.Bytes()
}

func dashboardRows(t *testing.T, a *app, days string) []usageRow {
	t.Helper()
	var payload struct {
		Rows []usageRow `json:"rows"`
	}
	raw := usageRequest(t, a, http.MethodGet, "/api/usage?days="+days, "", http.StatusOK)
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Rows == nil {
		t.Fatalf("invalid dashboard: %s (%v)", raw, err)
	}
	return payload.Rows
}

func TestUsageIncludesOnlyKnoooCalls(t *testing.T) {
	a, err := New(nil, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.recordUsage("local", "当前连接", distill.Usage{Model: "m", Known: true, Input: 8, Output: 2})
	_, err = a.db.Exec(`INSERT INTO model_usage(occurred_at, connection_id, connection_name, model, metered, input, output, cache_read, cache_write, total, external_id)
VALUES(unixepoch(), 'magpie-history-old', '旧导入记录', 'm', 1, 100, 20, 0, 0, 120, 'imported')`)
	if err != nil {
		t.Fatal(err)
	}
	rows := dashboardRows(t, a, "0")
	if len(rows) != 1 || rows[0].ConnectionID != "local" || rows[0].Requests != 1 || rows[0].Total != 10 {
		t.Fatalf("expected only the 10 tokens from Knooo's call: %+v", rows)
	}
	usageRequest(t, a, "POST", "/api/usage/price", `{"connectionId":"magpie-history-old","model":"m","price":null}`, http.StatusNotFound)
	usageRequest(t, a, "POST", "/api/usage/import-magpie", "{}", http.StatusMethodNotAllowed)
}

func TestUsageTrendMatchesLedger(t *testing.T) {
	a, err := New(nil, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	today := time.Now()
	midnight := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	add := func(at time.Time, total any) {
		t.Helper()
		if _, err := a.db.Exec(insertUsage, at.Unix(), "a", "A", "m", false, 0, 0, 0, 0, total, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	trend := func(days string) []usageTrendPoint {
		t.Helper()
		raw := usageRequest(t, a, "GET", "/api/usage?days="+days, "", 200)
		var result struct{ Trend []usageTrendPoint }
		if err := json.Unmarshal(raw, &result); err != nil || result.Trend == nil {
			t.Fatalf("missing trend: %s", raw)
		}
		return result.Trend
	}
	if got := trend("0"); len(got) != 0 {
		t.Fatalf("empty ledger: %+v", got)
	}
	add(midnight, 0)
	add(midnight.Add(time.Hour), 9)
	add(midnight.Add(time.Hour), nil)
	add(midnight.Add(2*time.Hour), nil)
	if got := trend("1"); len(got) != int(midnight.AddDate(0, 0, 1).Sub(midnight).Hours()) ||
		got[0].Requests != 1 || got[0].TotalCount != 1 || got[0].Total != 0 ||
		got[1].Total != 9 || got[1].Requests != 2 || got[1].TotalCount != 1 ||
		got[2].Requests != 1 || got[2].TotalCount != 0 || got[3].Requests != 0 {
		t.Fatalf("unexpected hourly coverage: %+v", got)
	}
	add(midnight.AddDate(0, 0, -2).Add(-time.Second), 11)
	add(midnight, 800)
	if _, err := a.db.Exec(`UPDATE model_usage SET external_id='imported' WHERE total=800`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		days string
		size int
	}{{"7", 7}, {"30", 30}, {"0", 4}} {
		got := trend(tc.days)
		if len(got) != tc.size || got[tc.size-4].Total != 11 || got[tc.size-3].Requests != 0 ||
			got[tc.size-1].Total != 9 || got[tc.size-1].Requests != 4 || got[tc.size-1].TotalCount != 2 {
			t.Fatalf("days=%s: %+v", tc.days, got)
		}
	}
	add(time.Date(midnight.Year(), midnight.Month()-2, 1, 0, 0, 0, 0, midnight.Location()), 7)
	if got := trend("0"); len(got) != 3 || got[0].Total != 7 || got[2].Requests < 4 {
		t.Fatalf("monthly trend: %+v", got)
	}
	add(midnight.AddDate(-3, 0, 0), 15)
	if got := trend("0"); len(got) != 4 || got[0].Total != 15 {
		t.Fatalf("yearly trend: %+v", got)
	}
}

func TestUsageTrendEndsAtLocalMidnight(t *testing.T) {
	loc, err := time.LoadLocation("Australia/Lord_Howe")
	if err != nil {
		t.Skip("zoneinfo unavailable")
	}
	a, err := New(nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	start := time.Date(2026, 4, 5, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1) // Clocks moved back by 30 minutes.
	for _, at := range []time.Time{end.Add(-time.Second), end} {
		if _, err := a.db.Exec(insertUsage, at.Unix(), "a", "A", "m", false, 0, 0, 0, 0, 1, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := a.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	got, err := usageTrend(t.Context(), tx, "1", start.Unix(), end.Unix(), loc)
	if err != nil || len(got) != 25 || got[24].Requests != 1 || got[24].Total != 1 {
		t.Fatalf("last bucket must end at local midnight: %+v, %v", got, err)
	}
}

func TestUsagePricingAndPersistence(t *testing.T) {
	dir := t.TempDir()
	a, err := New(nil, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	zero, billed, catalog := 0.0, 0.23, 0.013
	a.recordUsage("a", "旧连接名", distill.Usage{Model: "same", Known: true, Input: 100, Output: 30, CacheRead: 20, CacheWrite: 10, CatalogUSD: &catalog})
	a.recordUsage("a", "连接 A", distill.Usage{Model: "same", Known: true, Input: 10, Output: 1})
	a.recordUsage("a", "连接 A", distill.Usage{Model: "same", Known: true, Input: 999, ReportedUSD: &billed, CatalogUSD: &catalog})
	a.recordUsage("a", "连接 A", distill.Usage{Model: "same", ReportedUSD: &zero})
	a.recordUsage("a", "连接 A", distill.Usage{Model: "same", TotalKnown: true, Total: 7})
	a.recordUsage("b", "连接 B", distill.Usage{Model: "same", Known: true, Input: 7, Output: 3})
	const pricePath = "/api/usage/price"
	const fullCNY = `{"connectionId":"a","model":"same","price":{"currency":"CNY","input":2,"output":3,"cacheRead":0.5,"cacheWrite":5}}`
	usageRequest(t, a, "POST", pricePath, fullCNY, 200)
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = New(nil, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	rows := dashboardRows(t, a, "7")
	if len(rows) != 2 {
		t.Fatalf("expected independent connections: %+v", rows)
	}
	first := rows[0]
	if first.ConnectionID != "a" || first.ConnectionName != "连接 A" || first.Model != "same" || first.Requests != 5 ||
		first.TotalCount != 4 || first.Metered != 3 || first.Total != 1177 || first.Input != 1109 || first.Output != 31 || first.CacheRead != 20 || first.CacheWrite != 10 ||
		first.Price == nil || first.Price.Currency != "CNY" || first.ReportedCount != 2 || first.ReportedUSD != billed ||
		first.EstimatedCount != 2 || math.Abs(first.Estimated-373e-6) > 1e-12 || first.Unknown != 1 {
		t.Fatalf("unexpected pricing or token coverage: %+v", first)
	}
	if second := rows[1]; second.Price != nil || second.Unknown != 1 || second.Input != 7 {
		t.Fatalf("price leaked to same model on different connection: %+v", second)
	}
	usageRequest(t, a, "POST", pricePath, `{"connectionId":"a","model":"same","price":{"currency":"USD","input":0,"output":0,"cacheRead":null}}`, 200)
	first = dashboardRows(t, a, "7")[0]
	if first.EstimatedCount != 1 || first.Estimated != 0 || first.Unknown != 2 || first.ReportedUSD != billed {
		t.Fatalf("null cache price or explicit zero handled incorrectly: %+v", first)
	}
	for _, invalid := range []string{
		`{"connectionId":"a","model":"same"}`,
		`{"connectionId":"a","model":"same","price":{"currency":"USD","input":2}}`,
		`{"connectionId":"a","model":"same","price":{"currency":"EUR","input":0,"output":1}}`,
		`{"connectionId":"a","model":"same","price":{"currency":"CNY","input":-0.1,"output":0}}`,
		`{"connectionId":"a","model":"same","price":{"currency":"CNY","input":0,"output":1,"cacheRead":1e20}}`,
		`{"connectionId":"a","model":"same","price":{"currency":"CNY","input":0,"output":1,"cacheRead":0.000000001}}`,
	} {
		usageRequest(t, a, "POST", pricePath, invalid, 400)
	}
	if got := dashboardRows(t, a, "7")[0]; got.Price == nil || got.Price.Currency != "USD" {
		t.Fatalf("bad body changed current prices: %+v", got)
	}
	usageRequest(t, a, "POST", pricePath, `{"connectionId":"missing","model":"same","price":null}`, 404)
	usageRequest(t, a, "POST", pricePath, `{"connectionId":"a","model":"same","price":null}`, 200)
	if got := dashboardRows(t, a, "0")[0]; got.Price != nil || got.EstimatedCount != 1 || got.Estimated != catalog || got.Unknown != 2 || got.ReportedUSD != billed {
		t.Fatalf("clear price lost billed history: %+v", got)
	}
}

func TestUsageCalendarWindowsAndParallelRequests(t *testing.T) {
	a, err := New(nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if got := dashboardRows(t, a, "0"); len(got) != 0 {
		t.Fatalf("new ledger should be empty: %+v", got)
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, date := range []time.Time{today.Add(-time.Second), today.AddDate(0, 0, -6), today.AddDate(0, 0, -6).Add(-time.Second), today.AddDate(0, 0, -30)} {
		if _, err := a.db.Exec(insertUsage, date.Unix(), "a", "A", "m", false, 0, 0, 0, 0, nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	var writes sync.WaitGroup
	for range 12 {
		writes.Add(1)
		go func() {
			defer writes.Done()
			a.recordUsage("a", "A", distill.Usage{Model: "m", Known: true, Input: 1, Output: 2})
		}()
	}
	writes.Wait()
	for days, want := range map[string]int64{"1": 12, "7": 14, "": 14, "30": 15, "0": 16} {
		if rows := dashboardRows(t, a, days); len(rows) != 1 || rows[0].Requests != want || rows[0].Total != 36 {
			t.Errorf("days %q: got %+v, want %d requests", days, rows, want)
		}
	}
	usageRequest(t, a, "GET", "/api/usage?days=-1", "", 400)
}

func TestDemoUsageIsIsolated(t *testing.T) {
	a, err := New(nil, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	rows := dashboardRows(t, a, "7")
	if len(rows) < 3 {
		t.Fatalf("demo missing examples: %+v", rows)
	}
	var reported, estimated, unknown int64
	for _, row := range rows {
		reported += row.ReportedCount
		estimated += row.EstimatedCount
		unknown += row.Unknown
	}
	if reported == 0 || estimated == 0 || unknown == 0 {
		t.Fatalf("demo missing distinct cost sources: %+v", rows)
	}
}

func TestUsageReferencePricing(t *testing.T) {
	for _, tc := range []struct {
		name, market, model, currency string
		input, output, read, write    int64
		want                          float64
	}{
		{"domestic Flash", "minimax-cn", "MiniMax-M3.1-Flash", "CNY", 96786, 112223, 18536, 0, .5475316},
		{"international Flash", "minimax", "MiniMax-M3.1-Flash", "USD", 1000000, 0, 0, 0, .15},
		{"standard tier limit", "minimax-cn", "MiniMax-M3", "CNY", 500000, 1, 12000, 0, 1.0550484},
		{"long context includes cache", "minimax-cn", "MiniMax-M3", "CNY", 500000, 1, 12001, 0, 2.11009764},
		{"unspecified cache write", "minimax-cn", "MiniMax-M3.1-Flash", "", 100, 100, 0, 1, 0},
		{"relay reference", "", "deepseek/deepseek-flash", "USD", 1000000, 0, 0, 0, .15},
		{"foreign namespace", "", "unknown/deepseek-flash", "", 1000000, 0, 0, 0, 0},
		{"Kimi endpoint alias", "kimi", "k3.1-pro", "USD", 1000, 300, 500, 400, .0059},
		{"arbitrary alias", "", "k3.1-pro", "", 1000, 0, 0, 0, 0},
		{"unknown model", "", "my-custom-model", "", 1000, 0, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, ok := referenceCost(tc.market, tc.model, tc.input, tc.output, tc.read, tc.write)
			if ok != (tc.currency != "") || e.Currency != tc.currency || math.Abs(e.Amount-tc.want) > 1e-10 {
				t.Fatalf("got %+v, %v, want %s %v", e, ok, tc.currency, tc.want)
			}
		})
	}
}

func TestUsageAutomaticPricesForExistingLedger(t *testing.T) {
	dir := t.TempDir()
	a, err := New(nil, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { a.Close() }()
	profile := modelConnection{ID: "M", Name: "直连", Preset: "compatible", BaseURL: "https://api.minimaxi.com/v1", Model: "MiniMax-M3.1-Flash"}
	config, err := profile.validatedConfig("")
	if err != nil {
		t.Fatal(err)
	}
	id := usageConnectionID(profile, config)
	if err := a.writeModelConnection(profile, nil, false, false); err != nil {
		t.Fatal(err)
	}
	u := distill.Usage{Model: profile.Model, Known: true, Input: 1000000, Output: 100000, CacheRead: 100000}
	a.recordUsage(id, profile.Name, u)
	a.recordUsage(id, profile.Name, distill.Usage{Model: profile.Model, TotalKnown: true, Total: 7})
	// Two connections to the same model must retain their own prices and currency.
	relay := profile
	relay.BaseURL = "https://api.minimaxi.com.example/v1"
	relayConfig, err := relay.validatedConfig("")
	if err != nil {
		t.Fatal(err)
	}
	a.meterConnection(relay, &relayConfig)
	relayConfig.OnUsage(u)
	billed, catalog := .31, .29
	u.ReportedUSD = &billed
	relayConfig.OnUsage(u)
	u.ReportedUSD, u.CatalogUSD = nil, &catalog
	relayConfig.OnUsage(u)

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a, err = New(nil, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.writeModelConnection(profile, nil, true, false); err != nil {
		t.Fatal(err)
	}
	rows := dashboardRows(t, a, "0")
	if len(rows) != 2 {
		t.Fatalf("expected 2 independent connections, got %+v", rows)
	}
	for _, row := range rows {
		e := row.Reference
		if e == nil || e.Count != 1 {
			t.Fatalf("missing reference: %+v", row)
		}
		if row.ConnectionID == id {
			if e.Currency != "CNY" || math.Abs(e.Amount-1.41) > 1e-10 || row.Unknown != 1 || row.Price != nil {
				t.Fatalf("direct: %+v %+v", row, e)
			}
		} else if e.Currency != "USD" || math.Abs(e.Amount-.2115) > 1e-10 || row.ReportedUSD != billed || row.Estimated != catalog || row.Unknown != 0 {
			t.Fatalf("relay: %+v %+v", row, e)
		}
	}
	const endpoint = "/api/usage/price"
	body := `{"connectionId":"` + id + `","model":"MiniMax-M3.1-Flash","price":`
	usageRequest(t, a, "POST", endpoint, body+`{"currency":"CNY","input":0,"output":0,"cacheRead":0}}`, 200)
	for _, row := range dashboardRows(t, a, "0") {
		if row.ConnectionID == id && (row.Reference != nil || row.EstimatedCount != 1 || row.Estimated != 0 || row.Unknown != 1) {
			t.Fatalf("override: %+v", row)
		}
	}
	usageRequest(t, a, "POST", endpoint, body+`null}`, 200)
	for _, row := range dashboardRows(t, a, "0") {
		if row.ConnectionID == id && (row.Reference == nil || row.Reference.Currency != "CNY" || row.Unknown != 1) {
			t.Fatalf("reset: %+v", row)
		}
	}
}
