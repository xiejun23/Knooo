package distill

import (
	"encoding/json"
	"math"
	"strings"
	"unicode"
)

// A bogus gateway counter must not overflow later SQLite sums across requests.
const maxUsageTokens = math.MaxInt32

// Usage describes one generation attempt. Known marks a complete set of mutually
// exclusive token counts. Some gateways supply only a total or a charge.
type Usage struct {
	Model       string
	Input       int64
	Output      int64
	CacheRead   int64
	CacheWrite  int64
	Known       bool
	Total       int64
	TotalKnown  bool
	ReportedUSD *float64
	CatalogUSD  *float64
}

type tokenDetails struct {
	Read  int64 `json:"cached_tokens"`
	Write int64 `json:"cache_write_tokens"`
}

func responseUsage(provider, base, requested string, data []byte) Usage {
	result := Usage{Model: requested}
	var response struct {
		Model         string          `json:"model"`
		ModelVersion  string          `json:"modelVersion"`
		Usage         json.RawMessage `json:"usage"`
		UsageMetadata json.RawMessage `json:"usageMetadata"`
	}
	if json.Unmarshal(data, &response) != nil {
		return result
	}
	model, raw := response.Model, response.Usage
	if provider == "gemini" {
		model, raw = response.ModelVersion, response.UsageMetadata
	}
	if model = strings.TrimSpace(model); model != "" && len(model) <= 240 && strings.IndexFunc(model, unicode.IsControl) < 0 {
		result.Model = model
	}

	var receipt struct {
		Cost            json.RawMessage `json:"cost"`
		TotalTokens     json.RawMessage `json:"total_tokens"`
		TotalTokenCount json.RawMessage `json:"totalTokenCount"`
	}
	if json.Unmarshal(raw, &receipt) != nil {
		return result
	}
	if strings.EqualFold(base, "https://openrouter.ai/api/v1") || strings.EqualFold(base, "https://openrouter.ai:443/api/v1") {
		var cost *float64
		if json.Unmarshal(receipt.Cost, &cost) == nil && cost != nil && *cost >= 0 {
			result.ReportedUSD = cost
		}
	}
	total := receipt.TotalTokens
	if provider == "gemini" {
		total = receipt.TotalTokenCount
	}
	if len(total) > 0 {
		var n *int64
		if json.Unmarshal(total, &n) != nil || (n != nil && (*n < 0 || *n > maxUsageTokens)) {
			return result
		}
		if n != nil {
			result.Total, result.TotalKnown = *n, true
		}
	}

	var input, output *int64
	var read, write int64
	switch provider {
	case "openai", "compatible", "gateway":
		var usage struct {
			Input   *int64       `json:"prompt_tokens"`
			Output  *int64       `json:"completion_tokens"`
			Details tokenDetails `json:"prompt_tokens_details"`
			Hit     *int64       `json:"prompt_cache_hit_tokens"`
			Miss    *int64       `json:"prompt_cache_miss_tokens"`
		}
		if json.Unmarshal(raw, &usage) != nil {
			return result
		}
		input, output, read, write = usage.Input, usage.Output, usage.Details.Read, usage.Details.Write
		if usage.Hit != nil {
			if read != 0 && read != *usage.Hit {
				return result
			}
			read = *usage.Hit
		}
		if usage.Miss != nil && (input == nil || *usage.Miss < 0 || read < 0 || *input < read || *usage.Miss != *input-read) {
			return result
		}
	case "responses", "gateway-responses":
		var usage struct {
			Input   *int64       `json:"input_tokens"`
			Output  *int64       `json:"output_tokens"`
			Details tokenDetails `json:"input_tokens_details"`
		}
		if json.Unmarshal(raw, &usage) != nil {
			return result
		}
		input, output, read, write = usage.Input, usage.Output, usage.Details.Read, usage.Details.Write
	case "anthropic":
		var usage struct {
			Input  *int64 `json:"input_tokens"`
			Output *int64 `json:"output_tokens"`
			Read   int64  `json:"cache_read_input_tokens"`
			Write  int64  `json:"cache_creation_input_tokens"`
		}
		if json.Unmarshal(raw, &usage) != nil {
			return result
		}
		input, output, read, write = usage.Input, usage.Output, usage.Read, usage.Write
	case "gemini":
		var usage struct {
			Prompt     *int64 `json:"promptTokenCount"`
			Candidates *int64 `json:"candidatesTokenCount"`
			Cached     int64  `json:"cachedContentTokenCount"`
			Thoughts   int64  `json:"thoughtsTokenCount"`
			ToolPrompt int64  `json:"toolUsePromptTokenCount"`
		}
		if json.Unmarshal(raw, &usage) != nil || usage.Prompt == nil || usage.Cached > *usage.Prompt {
			return result
		}
		in, ok := tokenSum(*usage.Prompt, usage.ToolPrompt)
		if !ok || usage.Thoughts < 0 {
			return result
		}
		input, read = &in, usage.Cached
		if usage.Candidates != nil {
			out, ok := tokenSum(*usage.Candidates, usage.Thoughts)
			if !ok {
				return result
			}
			output = &out
		} else if result.TotalKnown && result.Total >= in && result.Total-in >= usage.Thoughts {
			out := result.Total - in
			output = &out
		}
	default:
		return result
	}

	if input == nil || output == nil {
		return result
	}
	fresh := *input
	if provider != "anthropic" {
		// Chat, Responses and Gemini include cached tokens in their input total.
		cache, ok := tokenSum(read, write)
		if !ok || cache > fresh {
			return result
		}
		fresh -= cache
	}
	sum, ok := tokenSum(fresh, *output, read, write)
	if !ok || (result.TotalKnown && result.Total != sum) {
		return result
	}
	result.Input, result.Output, result.CacheRead, result.CacheWrite = fresh, *output, read, write
	result.Known, result.Total, result.TotalKnown = true, sum, true
	return result
}

func tokenSum(values ...int64) (int64, bool) {
	var sum int64
	for _, n := range values {
		if n < 0 || n > maxUsageTokens-sum {
			return 0, false
		}
		sum += n
	}
	return sum, true
}
