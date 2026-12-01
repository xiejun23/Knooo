package distill

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
)

type Model struct {
	ID              string `json:"id"`
	Name            string `json:"display_name,omitempty"`
	Owner           string `json:"owned_by,omitempty"`
	ContextWindow   int    `json:"context_window,omitempty"`
	MaxOutputTokens int    `json:"max_output_tokens,omitempty"`
}

// Models lists the provider's models and any limits exposed by its catalog.
func Models(ctx context.Context, config Config) ([]Model, error) {
	return listModels(ctx, config, nil)
}

func listModels(ctx context.Context, config Config, transport http.RoundTripper) ([]Model, error) {
	provider, base, headers, err := connection(config)
	if err != nil {
		return nil, err
	}
	endpoint := base + "/models"
	models := []Model{}
	var prices map[string]magpieRate
	if config.MagpiePrices != nil {
		prices = make(map[string]magpieRate)
	}
	seen := map[string]bool{}
	add := func(model Model) {
		if model.ID != "" && !seen[model.ID] {
			models = append(models, model)
			seen[model.ID] = true
		}
	}
	for range 10 {
		data, err := request(ctx, http.MethodGet, endpoint, headers, nil, transport, nil)
		if err != nil {
			return nil, err
		}
		var page struct {
			Data []struct {
				Model
				Pricing json.RawMessage `json:"pricing"`
			} `json:"data"`
			Models []struct {
				Slug        string   `json:"slug"`
				CodexName   string   `json:"display_name"`
				Context     int      `json:"context_window"`
				Name        string   `json:"name"`
				DisplayName string   `json:"displayName"`
				OutputLimit int      `json:"outputTokenLimit"`
				Methods     []string `json:"supportedGenerationMethods"`
			} `json:"models"`
			NextToken string `json:"nextPageToken"`
			HasMore   bool   `json:"has_more"`
			LastID    string `json:"last_id"`
		}
		if json.Unmarshal(data, &page) != nil ||
			(page.Data == nil && !(page.Models != nil && (config.IsGateway() || provider == "gemini"))) {
			return nil, errors.New("服务商返回了无法识别的模型目录，请检查 API 地址，或手动填写模型 ID 后测试连接")
		}
		for _, item := range page.Data {
			if prices != nil && len(item.Pricing) != 0 && !seen[item.ID] {
				var rate magpieRate
				if json.Unmarshal(item.Pricing, &rate) == nil {
					prices[item.ID] = rate
				}
			}
			add(item.Model)
		}
		for _, model := range page.Models {
			if config.IsGateway() && model.Slug != "" {
				add(Model{ID: model.Slug, Name: model.CodexName, ContextWindow: model.Context})
			} else if provider == "gemini" && model.Name != "" && slices.Contains(model.Methods, "generateContent") {
				add(Model{ID: strings.TrimPrefix(model.Name, "models/"), Name: model.DisplayName, MaxOutputTokens: model.OutputLimit})
			}
		}
		switch {
		case provider == "gemini" && page.NextToken != "":
			endpoint = base + "/models?pageToken=" + url.QueryEscape(page.NextToken)
		case provider == "anthropic" && page.HasMore && page.LastID != "":
			endpoint = base + "/models?after_id=" + url.QueryEscape(page.LastID)
		default:
			if len(prices) != 0 {
				for _, m := range models {
					if _, exists := prices[m.ID]; !exists {
						prices[m.ID] = magpieRate{}
					}
				}
				// Magpie defines USD/token. Other compatible gateways can use different units.
				probeCtx, cancel := context.WithTimeout(ctx, time.Second)
				data, err := request(probeCtx, http.MethodGet, strings.TrimSuffix(base, "/v1")+"/api/hello", http.Header{"User-Agent": {"knooo"}}, nil, transport, nil)
				cancel()
				var service struct{ Name string }
				if err != nil || json.Unmarshal(data, &service) != nil || service.Name != "magpie" {
					prices = nil
				}
			}
			if config.MagpiePrices != nil {
				config.MagpiePrices.rates.Store(&prices)
			}
			sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
			return models, nil
		}
	}
	return nil, errors.New("模型列表分页过多，可手动输入模型 ID")
}
