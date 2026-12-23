package studio

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
)

func TestUsagePurposeSameProviderAndModel(t *testing.T) {
	item := reviewTestSession()
	var calls atomic.Int32
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, b []distill.Input) {
		calls.Add(1)
		observerReply(w, b)
	})
	ctx := t.Context()
	s, err := a.observerSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	setReviewTestModel(t, a, s.ConnectionID)
	usageRequest(t, a, "POST", "/api/usage/settings", `{"budgetAmount":1,"budgetCurrency":"USD","budgetPeriod":"monthly","observerBudgetAmount":4,"observerBudgetCurrency":"CNY","observerBudgetPeriod":"daily","usdToCny":8}`, 200)
	budget := func(purpose string, want float64, count int64, exceeded bool) {
		t.Helper()
		var b usageBudget
		raw := usageRequest(t, a, "GET", "/api/usage/budget?purpose="+purpose, "", 200)
		if err := json.Unmarshal(raw, &b); err != nil || math.Abs(b.SpentAmount-want) > 0.000001 || b.Requests != count || b.Exceeded != exceeded {
			t.Fatalf("budget %s: %s %v", purpose, raw, err)
		}
	}
	// Both accounts use the same pricing key, even when the task selects the default model.
	review, err := a.taskModelConfig(s.ConnectionID, s.Model, usageReview)
	if err != nil {
		t.Fatal(err)
	}
	observer, err := a.observerConfig(s)
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.connectionModelConfig(s.ConnectionID, s.Model)
	if err != nil {
		t.Fatal(err)
	}
	bill := func(cfg distill.Config, amount float64) {
		cfg.OnUsage(distill.Usage{Model: s.Model, Known: true, Input: 10, ReportedUSD: &amount})
	}
	bill(other, 15)
	bill(review, 1)
	bill(observer, .25)
	budget("review", 1, 1, true)
	budget("observer", 2, 1, false)
	if err := a.processObservations(ctx, item.ID); err != nil || calls.Load() != 1 {
		t.Fatalf("review limit blocked observer: %v calls=%d", err, calls.Load())
	}
	bill(observer, .25)
	budget("observer", 4, 3, true)
	usageRequest(t, a, "POST", "/api/usage/settings", `{"budgetAmount":5}`, 200)
	budget("observer", 4, 3, true)
	budget("review", 1, 1, false)
	if err := a.checkObserverBudget(ctx, false); !errors.Is(err, errObservationBudget) {
		t.Fatalf("memory quota not enforced: %v", err)
	}
	if err := a.checkObserverBudget(ctx, true); err != nil {
		t.Fatalf("free observer blocked: %v", err)
	}
	var pair struct{ Review, Observer usageBudget }
	raw := usageRequest(t, a, "GET", "/api/usage/budget?purpose=both", "", 200)
	if err := json.Unmarshal(raw, &pair); err != nil || pair.Review.Model != "large" || pair.Observer.Model != "small" || pair.Observer.BudgetPeriod != "daily" || pair.Review.BudgetPeriod != "monthly" {
		t.Fatalf("different model selection: %s", raw)
	}
	for purpose, want := range map[string]int64{"review": 1, "observer": 3, "other": 1, "legacy": 0, "": 5} {
		var view struct {
			Rows  []usageRow
			Trend []usageTrendPoint
		}
		raw := usageRequest(t, a, "GET", "/api/usage?days=0&purpose="+purpose, "", 200)
		if err := json.Unmarshal(raw, &view); err != nil {
			t.Fatal(err)
		}
		var rc, tc int64
		for _, r := range view.Rows {
			rc += r.Requests
		}
		for _, r := range view.Trend {
			tc += r.Requests
		}
		if rc != want || tc != want {
			t.Fatalf("purpose %q rows=%d trend=%d want=%d", purpose, rc, tc, want)
		}
	}
	usageRequest(t, a, "GET", "/api/usage?purpose=bad", "", 400)
	usageRequest(t, a, "GET", "/api/usage/budget?purpose=bad", "", 400)
	usageRequest(t, a, "POST", "/api/usage/settings", `{"observerBudgetCurrency":"EUR"}`, 400)
}

func TestUsagePurposeUpgrade(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "studio.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE model_usage (
 id INTEGER PRIMARY KEY, occurred_at INTEGER NOT NULL, connection_id TEXT NOT NULL, connection_name TEXT NOT NULL, model TEXT NOT NULL,
 metered INTEGER NOT NULL, input INTEGER NOT NULL, output INTEGER NOT NULL, cache_read INTEGER NOT NULL, cache_write INTEGER NOT NULL, total INTEGER, reported_usd REAL, catalog_usd REAL, external_id TEXT UNIQUE);
 INSERT INTO model_usage VALUES(1,unixepoch(),'old','old','shared',1,50,10,0,0,60,0.9,NULL,NULL);
 CREATE TABLE settings (name TEXT PRIMARY KEY, content TEXT NOT NULL);
 INSERT INTO settings VALUES('usage:settings','{"displayCurrency":"auto","usdToCny":7.2,"budgetAmount":2,"budgetCurrency":"USD","budgetPeriod":"daily"}');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		a, err := New(nil, dir, false)
		if err != nil {
			t.Fatal(err)
		}
		var legacy struct{ Rows []usageRow }
		raw := usageRequest(t, a, "GET", "/api/usage?days=0&purpose=legacy", "", 200)
		if err := json.Unmarshal(raw, &legacy); err != nil || len(legacy.Rows) != 1 || legacy.Rows[0].ReportedUSD != .9 {
			t.Fatalf("legacy lost: %s", raw)
		}
		for _, purpose := range []string{"review", "observer"} {
			raw := usageRequest(t, a, "GET", "/api/usage/budget?purpose="+purpose, "", 200)
			var b usageBudget
			if err := json.Unmarshal(raw, &b); err != nil || b.Requests != 0 || b.SpentAmount != 0 {
				t.Fatalf("legacy misattributed: %s", raw)
			}
		}
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUsageBudgetStopsCorrectionButNotOtherTask(t *testing.T) {
	item := reviewTestSession()
	var calls atomic.Int32
	a := newObserverTest(t, item, func(w http.ResponseWriter, r *http.Request, b []distill.Input) {
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"{}"}}],"usage":{"prompt_tokens":20,"completion_tokens":10}}`)
			return
		}
		observerReply(w, b)
	})
	ctx := t.Context()
	s, err := a.observerSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	setReviewTestModel(t, a, s.ConnectionID)
	if _, err := a.db.Exec(`INSERT INTO settings(name,content) VALUES('review_model_id','small')`); err != nil {
		t.Fatal(err)
	}
	cfg, err := a.observerConfig(s)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := a.readSavedModelConnection(s.ConnectionID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO model_usage_prices(connection_id,model,currency,input,output) VALUES(?,'small','USD',50000,0)`, usageConnectionID(profile, cfg)); err != nil {
		t.Fatal(err)
	}
	usageRequest(t, a, "POST", "/api/usage/settings", `{"budgetAmount":1,"budgetCurrency":"USD","observerBudgetAmount":1,"observerBudgetCurrency":"USD"}`, 200)
	a.processReviews(ctx, false)
	if !strings.Contains(a.review.message, "费用额度上限") || len(a.review.rejected) != 0 {
		t.Fatalf("quota treated as session failure: %q", a.review.message)
	}
	if err := a.processObservations(ctx, item.ID); err != nil || calls.Load() != 2 {
		t.Fatalf("observer stopped by review spend: %v calls %d", err, calls.Load())
	}
	for _, p := range []usagePurpose{usageReview, usageObserver} {
		b, err := a.usageBudgetStatus(ctx, time.Now(), p)
		if err != nil || b.SpentAmount != 1 || b.Requests != 1 || !b.Exceeded {
			t.Fatalf("purpose %s budget %+v %v", p, b, err)
		}
	}
	usageRequest(t, a, "POST", "/api/usage/settings", `{"budgetAmount":3}`, 200)
	a.processReviews(ctx, false)
	if calls.Load() != 3 || readReviewTestEntry(t, a).State != "ready" {
		t.Fatalf("review did not resume after raising its own limit, calls=%d", calls.Load())
	}
}

func TestUsagePurposeMigratesOnlyConfiguredLimit(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		review, observer           bool
		reviewLimit, observerLimit float64
		pending                    bool
	}{
		{"review", true, false, 15, 0, false},
		{"observer", false, true, 0, 15, false},
		{"both", true, true, 15, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
			if _, err := a.db.Exec(`DROP INDEX idx_model_usage_purpose_time;
    ALTER TABLE model_usage DROP COLUMN purpose;
    INSERT INTO settings VALUES('usage:settings','{"displayCurrency":"auto","usdToCny":7.2,"budgetAmount":15,"budgetCurrency":"USD","budgetPeriod":"daily"}')`); err != nil {
				t.Fatal(err)
			}
			if tc.review {
				setReviewTestModel(t, a, "AAAAAAAAAAAAAAAAAAAAAAAAAA")
			}
			if tc.observer {
				if _, err := a.db.Exec(`INSERT INTO settings VALUES('observer','{"connectionId":"BBBBBBBBBBBBBBBBBBBBBBBBBB","model":"small"}')`); err != nil {
					t.Fatal(err)
				}
			}
			if err := migrateUsagePurpose(a.db); err != nil {
				t.Fatal(err)
			}
			if err := migrateUsagePurpose(a.db); err != nil {
				t.Fatal(err)
			}
			var settings usageSettings
			raw := usageRequest(t, a, "POST", "/api/usage/settings", `{"usdToCny":7.1}`, 200)
			if err := json.Unmarshal(raw, &settings); err != nil || settings.BudgetAmount != tc.reviewLimit || settings.ObserverBudgetAmount != tc.observerLimit || settings.ObserverBudgetPending != tc.pending {
				t.Fatalf("wrong migration %s", raw)
			}
			if tc.pending {
				if a.checkObserverBudget(t.Context(), false) == nil {
					t.Fatal("duplicated old paid limit")
				}
				usageRequest(t, a, "POST", "/api/usage/settings", `{"observerBudgetAmount":0}`, 200)
				if err := a.checkObserverBudget(t.Context(), false); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestUsagePurposeReferencePricing(t *testing.T) {
	a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
	for task, million := range map[usagePurpose]int64{usageReview: 1, usageObserver: 2, usageOther: 4} {
		a.recordUsage(task, "same", "local", false, distill.Usage{Model: "gpt-4o", Input: million * 1000000, Known: true})
	}
	if err := a.rememberUsageMarket("same", "local-free"); err != nil {
		t.Fatal(err)
	}
	for task, want := range map[usagePurpose]float64{usageReview: 2.5, usageObserver: 5, usageOther: 10} {
		var view struct {
			Rows  []usageRow
			Trend []usageTrendPoint
		}
		raw := usageRequest(t, a, "GET", "/api/usage?days=1&connectionId=same&purpose="+string(task), "", 200)
		if err := json.Unmarshal(raw, &view); err != nil {
			t.Fatal(err)
		}
		sum := 0.0
		for _, point := range view.Trend {
			sum += point.CostUSD
		}
		if len(view.Rows) != 1 || view.Rows[0].Reference == nil || view.Rows[0].Reference.Amount != want || sum != want {
			t.Fatalf("mixed reference prices for %s: %+v %v", task, view.Rows, sum)
		}
	}
}

func TestUsageBudgetFractionAndPeriodBoundaries(t *testing.T) {
	a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
	ctx := t.Context()
	now := time.Date(2026, 4, 15, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	day := time.Date(2026, 4, 15, 0, 0, 0, 0, now.Location())
	month := day.AddDate(0, 0, -14)
	usageRequest(t, a, "POST", "/api/usage/settings", `{"budgetAmount":0.8,"budgetCurrency":"USD","budgetPeriod":"monthly","observerBudgetAmount":8,"observerBudgetCurrency":"CNY","observerBudgetPeriod":"daily","usdToCny":8}`, 200)
	add := func(p usagePurpose, at time.Time, model string, usd float64) {
		t.Helper()
		if _, err := a.db.Exec(insertUsage, p, false, at.Unix(), "same", "same", model, true, 1, 0, 0, 0, 1, usd, nil); err != nil {
			t.Fatal(err)
		}
	}
	add(usageReview, month.Add(-time.Second), "a", 1)
	add(usageReview, month, "a", 0.1)
	add(usageReview, day, "b", 0.7)
	add(usageReview, month.AddDate(0, 1, 0), "b", 1)
	add(usageObserver, day.Add(-time.Second), "a", 1)
	add(usageObserver, day, "a", 0.29)
	add(usageObserver, day.AddDate(0, 0, 1), "a", 1)
	check := func(p usagePurpose, percent float64, exceeded bool, requests int64) {
		t.Helper()
		b, err := a.usageSpending(ctx, now, p, true)
		if err != nil || b.Percent != percent || b.Exceeded != exceeded || b.Requests != requests {
			t.Errorf("%s: got %.17g%% exceeded=%v requests=%d err=%v, want %v%% exceeded=%v requests=%d", p, b.Percent, b.Exceeded, b.Requests, err, percent, exceeded, requests)
		}
	}
	check(usageReview, 100, true, 2)
	check(usageObserver, 29, false, 1)
	add(usageObserver, now, "b", 0.70999)
	check(usageObserver, 99.999, false, 2)
	add(usageObserver, now, "c", 0.00001)
	check(usageObserver, 100, true, 3)
	add(usageObserver, now, "d", 0.1)
	check(usageObserver, 110, true, 4)
}
