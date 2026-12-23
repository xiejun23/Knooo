package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
	"github.com/xiejun23/Knooo/internal/sessions"
)

func TestUsageBudgetProviderIsolation(t *testing.T) {
	a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
	setReviewTestModel(t, a, "AAAAAAAAAAAAAAAAAAAAAAAAAA")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a.review.wake = make(chan struct{}, 1)
	a.review.cancelRun = cancel
	usageRequest(t, a, "POST", "/api/connections", `{"preset":"gateway","name":"For memory only","baseUrl":"http://127.0.0.1:8788/v1","model":"cheap"}`, 200)
	if ctx.Err() != nil {
		t.Errorf("saving unrelated provider halted review: %v", ctx.Err())
	}
}

func TestUsageBudgetPaying(t *testing.T) {
	if isLocalFreeConnection(modelConnection{Preset: "gateway", BaseURL: "http://127.0.0.1:12345/v1"}) {
		t.Fatal("prefix of a free port should not bypass budget")
	}
	for _, port := range []string{"12345", "11434", "1234"} {
		profile := modelConnection{Preset: "gateway", BaseURL: "http://127.0.0.1:" + port + "/v1", BillingMode: "payg"}
		if isLocalFreeConnection(profile) {
			t.Errorf("payg provider :%s is treated as free", port)
		}
	}
}

func TestUsageBudgetChangeDuringModelDiscovery(t *testing.T) {
	for _, task := range []usagePurpose{usageReview, usageObserver} {
		t.Run(string(task), func(t *testing.T) {
			item := reviewTestSession()
			a := openReviewTestApp(t, t.TempDir(), item)
			var calls atomic.Int32
			g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == "GET" {
					// Change the limit between initial admission and the first paid request.
					amount := 1.0
					settings := defaultUsageSettings()
					if task == usageReview {
						settings.BudgetAmount = amount
						settings.BudgetCurrency = "USD"
					} else {
						settings.ObserverBudgetAmount = amount
						settings.ObserverBudgetCurrency = "USD"
					}
					raw, _ := json.Marshal(settings)
					if _, err := a.db.Exec(`INSERT OR REPLACE INTO settings VALUES('usage:settings',?)`, string(raw)); err != nil {
						t.Error(err)
					}
					fmt.Fprint(w, `{"data":[{"id":"review-test"}]}`)
					return
				}
				calls.Add(1)
				fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"topics\":[]}"}}],"usage":{"prompt_tokens":20,"completion_tokens":10}}`)
			}))
			defer g.Close()
			p := configureReviewTest(t, a, g)
			ctx := t.Context()
			if task == usageObserver {
				if _, err := a.db.Exec(`DELETE FROM settings WHERE name='review_model'; INSERT INTO settings VALUES ('observer',json_object('connectionId',?,'model','review-test','windowDays',7))`, p.ID); err != nil {
					t.Fatal(err)
				}
				amount := 1.0
				a.recordUsage(usageObserver, "old", "old", false, distill.Usage{Model: "old", ReportedUSD: &amount})
				if err := a.processObservations(ctx, item.ID); !errors.Is(err, errObservationBudget) || calls.Load() != 0 {
					t.Fatalf("observer calls=%d err=%v", calls.Load(), err)
				}
				if progress, err := a.observationCheckpoints(ctx); err != nil || len(progress) != 0 {
					t.Fatalf("blocked before sending but recorded failure: %v %v", progress, err)
				}
				return
			}
			cfg, err := a.connectionConfig(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.db.Exec(`INSERT INTO model_usage_prices(connection_id,model,currency,input,output) VALUES(?,'review-test','USD',50000,0)`, usageConnectionID(p, cfg)); err != nil {
				t.Fatal(err)
			}
			a.sessions = []sessions.Session{item, item, item}
			for i := range a.sessions {
				a.sessions[i].ID = fmt.Sprintf("local-%d", i)
			}
			a.revisions = reviewRevisions(a.sessions)
			a.processReviews(ctx, false)
			a.processReviews(ctx, false)
			b, err := a.usageBudgetStatus(ctx, time.Now(), usageReview)
			if err != nil || b.SpentAmount != 1 || calls.Load() != 1 {
				t.Fatalf("review charges=%g, calls=%d, err=%v", b.SpentAmount, calls.Load(), err)
			}
		})
	}
}

func TestUsageBudgetFreeUsage(t *testing.T) {
	a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
	raw := usageRequest(t, a, "POST", "/api/connections", `{"preset":"gateway","billingMode":"free","name":"Local","baseUrl":"http://127.0.0.1:8788/v1","model":"gpt-4o"}`, 200)
	var p modelConnection
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	s := observerSettings{ConnectionID: p.ID, Model: p.Model, WindowDays: 1}
	config, err := a.observerConfig(s)
	if err != nil {
		t.Fatal(err)
	}
	config.OnUsage(distill.Usage{Model: p.Model, Input: 1000000, Output: 0, Known: true})
	usageRequest(t, a, "POST", "/api/usage/settings", `{"observerBudgetAmount":0.5,"observerBudgetCurrency":"USD"}`, 200)
	b, err := a.usageSpending(t.Context(), time.Now(), usageObserver, true)
	if err != nil || b.SpentAmount != 0 {
		t.Fatalf("free usage billed $%v; exceeded=%v", b.SpentAmount, b.Exceeded)
	}
}
