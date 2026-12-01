package distill

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
)

func TestResponseUsage(t *testing.T) {
	const router = "https://openrouter.ai/api/v1"
	known := func(model string, in, out, read, write int64) Usage {
		return Usage{Model: model, Input: in, Output: out, CacheRead: read, CacheWrite: write, Known: true, Total: in + out + read + write, TotalKnown: true}
	}
	cost := 0.005616
	free := 0.0
	for _, tt := range []struct {
		name, protocol, base, body string
		want                       Usage
		cost                       *float64
	}{
		{"chat includes cached and reasoning", "compatible", router, `{"model":"vendor/routed","usage":{"prompt_tokens":150,"completion_tokens":80,"prompt_tokens_details":{"cached_tokens":50,"cache_write_tokens":40},"completion_tokens_details":{"reasoning_tokens":20},"total_tokens":230,"cost":0.005616}}`, known("vendor/routed", 60, 80, 50, 40), &cost},
		{"responses", "gateway-responses", "", `{"usage":{"input_tokens":100,"input_tokens_details":{"cached_tokens":20,"cache_write_tokens":5},"output_tokens":30,"output_tokens_details":{"reasoning_tokens":10}}}`, known("alias", 75, 30, 20, 5), nil},
		{"anthropic has exclusive input", "anthropic", "", `{"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":20}}`, known("alias", 10, 5, 100, 20), nil},
		{"gemini cached input and thought output", "gemini", "", `{"modelVersion":"resolved","usageMetadata":{"promptTokenCount":100,"cachedContentTokenCount":30,"candidatesTokenCount":10,"thoughtsTokenCount":20,"toolUsePromptTokenCount":5,"totalTokenCount":135}}`, known("resolved", 75, 30, 30, 0), nil},
		{"gemini output from total", "gemini", "", `{"usageMetadata":{"promptTokenCount":100,"thoughtsTokenCount":60,"totalTokenCount":160}}`, known("alias", 100, 60, 0, 0), nil},
		{"deepseek hit and miss", "compatible", "", `{"usage":{"prompt_tokens":400,"completion_tokens":20,"prompt_cache_hit_tokens":175,"prompt_cache_miss_tokens":225}}`, known("alias", 225, 20, 175, 0), nil},
		{"known zero and explicit zero cost", "compatible", router, `{"usage":{"prompt_tokens":0,"completion_tokens":0,"cost":0}}`, known("alias", 0, 0, 0, 0), &free},
		{"unknown cost units", "compatible", "https://openrouter.ai.unrelated.test/api/v1", `{"usage":{"prompt_tokens":2,"completion_tokens":4,"cost":0.005616}}`, known("alias", 2, 4, 0, 0), nil},
		{"cost independent of counts", "responses", router, `{"usage":{"input_tokens":"bad","output_tokens":2,"cost":0.005616}}`, Usage{Model: "alias"}, &cost},
		{"counts independent of cost", "responses", router, `{"usage":{"input_tokens":2,"output_tokens":3,"cost":{"amount":7}}}`, known("alias", 2, 3, 0, 0), nil},
		{"only total", "openai", "", `{"usage":{"total_tokens":99}}`, Usage{Model: "alias", Total: 99, TotalKnown: true}, nil},
		{"unknown missing output", "openai", "", `{"usage":{"prompt_tokens":23}}`, Usage{Model: "alias"}, nil},
		{"invalid cached subset", "gateway", "", `{"usage":{"prompt_tokens":3,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":4},"total_tokens":4}}`, Usage{Model: "alias", Total: 4, TotalKnown: true}, nil},
		{"invalid negative", "gateway", "", `{"usage":{"prompt_tokens":-23,"completion_tokens":5}}`, Usage{Model: "alias"}, nil},
		{"invalid standalone total", "gateway", "", `{"usage":{"total_tokens":9223372036854775807}}`, Usage{Model: "alias"}, nil},
		{"invalid aggregate overflow", "anthropic", "", `{"usage":{"input_tokens":9223372036854775807,"output_tokens":5}}`, Usage{Model: "alias"}, nil},
		{"missing", "anthropic", "", `{"content":[]}`, Usage{Model: "alias"}, nil},
		{"inconsistent billed total", "gemini", "", `{"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":2,"totalTokenCount":28}}`, Usage{Model: "alias", Total: 28, TotalKnown: true}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.ReportedUSD = tt.cost
			if got := responseUsage(tt.protocol, tt.base, "alias", []byte(tt.body)); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMagpieBareModelRequiresUnambiguousPrice(t *testing.T) {
	rate := magpieRate{Input: "0.000001", Output: "0.000004"}
	rates := map[string]magpieRate{"auto/m": rate, "vendor/m": rate}
	p := &MagpiePrices{}
	p.rates.Store(&rates)
	u := Usage{Model: "m", Known: true, Input: 4, Output: 1}
	if got := p.responseEstimate("auto/m", u); got == nil || *got != 0.000008 {
		t.Fatalf("unambiguous price: %v", got)
	}
	rates["relay/m"] = magpieRate{}
	if p.responseEstimate("auto/m", u) != nil || p.responseEstimate("vendor/different", u) != nil {
		t.Fatal("attributed a price to an ambiguous or mismatched routing result")
	}
	u.CacheRead = 1
	u.Model = "vendor/m"
	if p.responseEstimate(u.Model, u) != nil {
		t.Fatal("counted an unpriced cache read as free")
	}
}

func TestUsageEmittedOncePerGenerationAttempt(t *testing.T) {
	var attempts []Usage
	config := Config{Provider: "gateway", BaseURL: "http://localhost:12345/v1", Model: "alias", OnUsage: func(u Usage) { attempts = append(attempts, u) }}
	response := `{"model":"served","usage":{"prompt_tokens":21,"completion_tokens":1},"choices":[{"finish_reason":"length"}]}`
	for _, tt := range []struct {
		name     string
		status   int
		body     string
		recorded bool
	}{
		{"truncated completion", 200, response, true},
		{"billed error response", 429, response, true},
		{"connection failure", 0, "", false},
		{"unbilled error response", 500, `{"error":"internal"}`, false},
		{"malformed response", 200, "{", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := len(attempts)
			transport := testTransport(func(req *http.Request) (*http.Response, error) {
				if tt.status == 0 {
					return nil, errors.New("network failed")
				}
				return mockResponse(tt.status, tt.body), nil
			})
			if _, err := requestText(context.Background(), config, "system", "input", 256, transport); err == nil {
				t.Fatal("expected generation error")
			}
			if !tt.recorded {
				if len(attempts) != before {
					t.Fatalf("failed/unmetered attempt should not be recorded: got %+v", attempts[before:])
				}
				return
			}
			if len(attempts) != before+1 {
				t.Fatalf("attempts=%d want %d", len(attempts), before+1)
			}
			got := attempts[before]
			if !got.Known || got.Total != 22 || got.Model != "served" {
				t.Fatalf("attempt = %+v", got)
			}
		})
	}
	before := len(attempts)
	if _, err := listModels(context.Background(), config, testTransport(func(req *http.Request) (*http.Response, error) { return mockResponse(200, `{"data":[]}`), nil })); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := requestText(ctx, config, "system", "input", 256, nil); err == nil {
		t.Fatal("expected cancellation")
	}
	config.Model = ""
	if err := TestModel(context.Background(), config); err == nil {
		t.Fatal("expected validation failure")
	}
	if len(attempts) != before {
		t.Fatal("catalog, pre-cancelled, or invalid request was recorded")
	}
}
