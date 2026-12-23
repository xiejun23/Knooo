package studio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xiejun23/Knooo/internal/distill"
)

func TestSelectedModelsRoundTrip(t *testing.T) {
	a := openReviewTestApp(t, t.TempDir(), reviewTestSession())
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer gateway.Close()
	draft := `{"preset":"gateway","name":"fixture","baseUrl":"` + gateway.URL + `","model":"second",
		"inputBudget":15000,"outputBudget":1500,"reasoningEffort":"none","selectedModels":[
		{"id":"first"},{"id":" second ","display_name":"Second","owned_by":"fixture","context_window":9000,"max_output_tokens":600}` +
		strings.Repeat(`,{"id":"second"}`, 4500) + `]}`
	reviewTestRequest(t, a, "POST", "/api/models", draft)
	reviewTestRequest(t, a, "POST", "/api/connections", draft)
	raw := reviewTestRequest(t, a, "GET", "/api/connections", "")
	var listing struct {
		Profiles []modelConnection
	}
	if err := json.Unmarshal([]byte(raw), &listing); err != nil || len(listing.Profiles) != 1 {
		t.Fatalf("invalid connection listing %s (%v)", raw, err)
	}
	saved := listing.Profiles[0]
	want := distill.Model{ID: "second", Name: "Second", Owner: "fixture", ContextWindow: 9000, MaxOutputTokens: 600}
	if len(saved.SelectedModels) != 2 || saved.SelectedModels[0].ID != "first" || saved.SelectedModels[1] != want {
		t.Fatalf("unexpected model selection %+v", saved.SelectedModels)
	}
	cfg, err := a.connectionConfig(saved.ID)
	if err != nil || cfg.Model != "second" || cfg.InputBudget != 15000 || cfg.OutputBudget != 1500 || cfg.ReasoningEffort != "none" {
		t.Fatalf("incorrect default model or connection settings (%v)", err)
	}
}

func TestSelectedModelsValidation(t *testing.T) {
	a := openReviewTestApp(t, "", reviewTestSession())
	const profile = `{"preset":"openai","name":"fixture","model":"first","selectedModels":[`
	for _, invalid := range []string{
		`{"id":"other"}`, `{"id":"first"},{"id":" "}`, `{"id":"first"},{"id":"` + strings.Repeat("字", 81) + `"}`,
		`{"id":"first","context_window":-1}`, `{"id":"first","max_output_tokens":-1}`,
	} {
		usageRequest(t, a, "POST", "/api/connections", profile+invalid+`]}`, 400)
	}
	reviewTestRequest(t, a, "POST", "/api/connections", `{"preset":"openai","name":"fixture","model":"","selectedModels":[]}`)
	usageRequest(t, a, "POST", "/api/connections", strings.Repeat(" ", maxConnectionRequestBytes)+profile+`]}`, 400)
}

func TestCustomProviderLoopback(t *testing.T) {
	a := openReviewTestApp(t, "", reviewTestSession())
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected local catalog request")
		}
		fmt.Fprint(w, `{"data":[{"id":"test"}]}`)
	}))
	defer gateway.Close()
	draft := `{"preset":"compatible","name":"Local","apiProtocol":"responses","baseUrl":"` + gateway.URL + `/v1"}`
	if got := reviewTestRequest(t, a, "POST", "/api/models", draft); !strings.Contains(got, `"id":"test"`) {
		t.Fatal("custom loopback address did not return models")
	}
	var saved modelConnection
	raw := reviewTestRequest(t, a, "POST", "/api/connections", draft)
	if err := json.Unmarshal([]byte(raw), &saved); err != nil || saved.Preset != "gateway" || saved.GatewayAPI != "responses" || !saved.Ready {
		t.Fatalf("unexpected local connection %s (%v)", raw, err)
	}
	usageRequest(t, a, "POST", "/api/connections", strings.Replace(draft, gateway.URL, "http://192.0.2.1:8788", 1), 400)
	usageRequest(t, a, "POST", "/api/connections", `{"preset":"compatible","name":"Mixed","baseUrl":"https://example.com/v1","otherEndpoints":{"responses":"http://127.0.0.1:8788/v1"}}`, 400)
}
