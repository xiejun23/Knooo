package studio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xiejun23/Knooo/internal/distill"
)

const maxConnectionRequestBytes = 1 << 20

type modelConnection struct {
	ID              string            `json:"id"`
	Preset          string            `json:"preset"`
	Icon            string            `json:"icon,omitempty"`
	IconOverride    string            `json:"iconOverride,omitempty"`
	Subscription    string            `json:"subscription,omitempty"`
	GatewayAPI      string            `json:"gatewayApi,omitempty"`
	APIProtocol     string            `json:"apiProtocol,omitempty"`
	Name            string            `json:"name"`
	BaseURL         string            `json:"baseUrl"`
	OtherEndpoints  map[string]string `json:"otherEndpoints,omitempty"`
	Model           string            `json:"model"`
	SelectedModels  []distill.Model   `json:"selectedModels,omitempty"`
	CatalogSize     *int              `json:"catalogSize,omitempty"`
	Ready           bool              `json:"ready"`
	HasKey          bool              `json:"hasKey,omitempty"`
	KeyHint         string            `json:"keyHint,omitempty"`
	Disabled        bool              `json:"disabled,omitempty"`
	ReasoningEffort string            `json:"reasoningEffort,omitempty"`
	InputBudget     int               `json:"inputBudget"`
	OutputBudget    int               `json:"outputBudget"`
	BillingMode     string            `json:"billingMode,omitempty"`
	PlanName        string            `json:"planName,omitempty"`
	PlanPrice       float64           `json:"planPrice,omitempty"`
	PlanCurrency    string            `json:"planCurrency,omitempty"`
}

type connectionPreset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	BaseURL      string `json:"baseUrl"`
	Protocol     string `json:"-"`
	DefaultModel string `json:"defaultModel,omitempty"`
}

const magpieBase = "http://127.0.0.1:3425/v1"
const ccSwitchBase = "http://127.0.0.1:15721/v1"

var connectionPresets = []connectionPreset{
	{"gateway", "本地网关", "", "gateway", ""},
	{"anthropic", "Anthropic", "https://api.anthropic.com/v1", "anthropic", "claude-haiku-4-5"},
	{"openai", "OpenAI", "https://api.openai.com/v1", "openai", "gpt-4.1-mini"},
	{"gemini", "Google Gemini", "https://generativelanguage.googleapis.com/v1beta", "gemini", "gemini-flash-latest"},
	{"vertexai", "Vertex AI", "https://aiplatform.googleapis.com/v1/publishers/google", "gemini", ""},
	{"deepseek", "DeepSeek", "https://api.deepseek.com", "compatible", "deepseek-flash"},
	{"grok", "xAI", "https://api.x.ai/v1", "compatible", ""},
	{"meta", "Meta", "https://api.meta.ai/v1", "compatible", ""},
	{"moonshot", "Kimi", "https://api.moonshot.cn/v1", "compatible", ""},
	{"kimi-code", "Kimi Code", "https://api.kimi.com/coding/v1", "compatible", "k3.1-pro"},
	{"zhipu", "智谱 GLM", "https://open.bigmodel.cn/api/paas/v4", "compatible", ""},
	{"zai", "Z.ai", "https://api.z.ai/api/paas/v4", "compatible", "glm-5.4"},
	{"minimax", "MiniMax", "https://api.minimaxi.com/v1", "compatible", ""},
	{"zai-coding", "GLM Coding Plan", "https://api.z.ai/api/coding/paas/v4", "compatible", "glm-4.7"},
	{"stepfun", "阶跃星辰", "https://api.stepfun.com/v1", "compatible", ""},
	{"xiaomimimo", "小米 MiMo", "https://api.xiaomimimo.com/v1", "compatible", ""},
	{"longcat", "美团 LongCat", "https://api.longcat.chat/openai/v1", "compatible", ""},
	{"baiducloud", "百度千帆", "https://qianfan.baidubce.com/v2", "compatible", ""},
	{"tencentcloud", "腾讯云 TokenHub", "https://tokenhub.tencentmaas.com/v1", "compatible", ""},
	{"huaweicloud", "华为云 MaaS", "https://api.modelarts-maas.com/openai/v1", "compatible", ""},
	{"volcengine", "火山引擎豆包", "https://ark.cn-beijing.volces.com/api/v3", "compatible", ""},
	{"dashscope", "阿里云百炼", "https://dashscope.aliyuncs.com/compatible-mode/v1", "compatible", "qwen-plus"},
	{"mistral", "Mistral", "https://api.mistral.ai/v1", "compatible", "mistral-small-latest"},
	{"ollama-cloud", "Ollama Cloud", "https://ollama.com/v1", "compatible", ""},
	{"nousresearch", "Nous Research", "https://inference-api.nousresearch.com/v1", "compatible", ""},
	{"openrouter", "OpenRouter", "https://openrouter.ai/api/v1", "compatible", ""},
	{"vercel", "Vercel AI Gateway", "https://ai-gateway.vercel.sh/v1", "compatible", ""},
	{"gmicloud", "GMI Cloud", "https://api.gmi-serving.com/v1", "compatible", ""},
	{"nebius", "Nebius", "https://api.tokenfactory.nebius.com/v1", "compatible", ""},
	{"synthetic", "Synthetic", "https://api.synthetic.new/openai/v1", "compatible", ""},
	{"opencode", "OpenCode Zen", "https://opencode.ai/zen/v1", "compatible", ""},
	{"fireworks", "Fireworks AI", "https://api.fireworks.ai/inference/v1", "compatible", ""},
	{"siliconflow", "硅基流动", "https://api.siliconflow.cn/v1", "compatible", ""},
	{"groq", "Groq", "https://api.groq.com/openai/v1", "compatible", ""},
	{"together", "Together AI", "https://api.together.xyz/v1", "compatible", ""},
	{"deepinfra", "DeepInfra", "https://api.deepinfra.com/v1/openai", "compatible", ""},
	{"cerebras", "Cerebras", "https://api.cerebras.ai/v1", "compatible", "qwen-3.8-27b"},
	{"nvidia", "NVIDIA NIM", "https://integrate.api.nvidia.com/v1", "compatible", ""},
	{"modelscope", "魔搭 ModelScope", "https://api-inference.modelscope.cn/v1", "compatible", ""},
	{"aihubmix", "AiHubMix", "https://aihubmix.com/v1", "compatible", ""},
	{"ai302", "302.AI", "https://api.302.ai/v1", "compatible", ""},
	{"cherryin", "CherryIN", "https://open.cherryin.ai/v1", "compatible", ""},
	{"oneapi", "OneAPI / NewAPI", "", "compatible", ""},
	{"compatible", "OpenAI 兼容服务", "", "compatible", ""},
}

var connectionID = regexp.MustCompile(`^[A-Z2-7]{26}$`)
var connectionIcons = strings.Fields(`
	ai21 ai302 ai360 aiand aigocode aihubmix alibaba alibabacloud anthropic antigravity anyscale aws
	azure azureai baichuan baidu baiducloud bailian baseten bedrock burncloud bytedance ccswitch
	cerebras chatglm cherryin chutes claude claudecode cline cloudflare codebuddy codex cohere cometapi
	commandcode copilot coze cursor deepinfra deepmind deepseek doubao featherless fireworks friendli
	gemini geminicli gemma generic giteeai github githubcopilot glama gmicloud google gpustack grok groq
	huawei huaweicloud huggingface hunyuan hyperbolic iflytekcloud inference infinigence internlm jina
	kilo kilocode kimi kling lambda leptonai liquid llamacpp llmapi lmstudio longcat magnitude magpie
	meta metaai microsoft mimocode minimax mistral mlx-serve modelscope monica moonshot morph nebius
	newapi nousresearch nova novita nvidia ollama omlx openai opencode openrouter openwebui parasail
	perplexity phala pipellm poe ppio qiniu qwen reka replicate roocode sambanova sensenova siliconflow
	snowflake sophnet spark stepfun straico strata submodel synthetic targon teleai tencent tencentcloud
	tiangong together typesafe upstage venice vercel vertexai vllm volcengine voyage wenxin windsurf
	workersai xai xiaomimimo xinference yi yuanbao yylx zai zenmux zeroone zhipu
`)
var validReasoningEffort = regexp.MustCompile(`^(|none|low|medium|high)$`)

// Magpie exposes each signed-in provider as the owner of its gateway models.
type gatewaySubscription struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
	API  string `json:"api"`
}

var gatewaySubscriptions = []gatewaySubscription{
	{"claude", "Claude", "claude", "chat"},
	{"codex", "ChatGPT", "openai", "responses"},
	{"chatgpt-api", "ChatGPT API", "openai", "responses"},
	{"copilot", "Copilot", "githubcopilot", "chat"},
	{"gemini", "Gemini CLI", "geminicli", "chat"},
	{"cursor", "Cursor", "cursor", "chat"},
}

type connectionKeys struct {
	sync.Mutex
	values map[string]string
}

func (profile modelConnection) config(key string) (distill.Config, bool) {
	profile = profile.normalize()
	for _, preset := range connectionPresets {
		if profile.Preset == preset.ID {
			base := profile.BaseURL
			if strings.TrimSpace(base) == "" {
				base = preset.BaseURL
			}
			protocol := preset.Protocol
			if preset.ID == "gateway" && profile.GatewayAPI != "chat" {
				protocol = "gateway-" + profile.GatewayAPI
			}
			if preset.ID != "gateway" {
				switch profile.APIProtocol {
				case "":
				case "chat":
					if preset.Protocol != "openai" {
						protocol = "compatible"
					}
				case "responses", "anthropic", "gemini":
					protocol = profile.APIProtocol
				default:
					return distill.Config{}, false
				}
			}
			return distill.Config{
				Provider: protocol, Model: profile.Model, BaseURL: base, APIKey: key,
				ReasoningEffort: profile.ReasoningEffort,
				InputBudget:     profile.InputBudget, OutputBudget: profile.OutputBudget,
			}, true
		}
	}
	return distill.Config{}, false
}

// Only an explicitly entered custom address can opt into local gateway handling.
func (profile modelConnection) normalizeDraft() modelConnection {
	if profile.Preset == "compatible" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(profile.BaseURL)), "http://") {
		profile.Preset, profile.GatewayAPI, profile.APIProtocol = "gateway", profile.APIProtocol, ""
	}
	return profile.normalize()
}

func (profile modelConnection) normalize() modelConnection {
	if profile.Preset == "magpie" {
		profile.Preset, profile.Icon = "gateway", "magpie"
		if profile.BaseURL == "" {
			profile.BaseURL = magpieBase
		}
	}
	if profile.Preset == "gateway" && profile.GatewayAPI == "" {
		profile.GatewayAPI = "chat"
	}
	return profile
}

func (profile modelConnection) validatedConfig(key string) (distill.Config, error) {
	profile = profile.normalize()
	if profile.Subscription != "" {
		known := slices.ContainsFunc(gatewaySubscriptions, func(sub gatewaySubscription) bool {
			return sub.ID == profile.Subscription
		})
		if !known || profile.Preset != "gateway" {
			return distill.Config{}, errors.New("请选择有效的本机网关订阅")
		}
	}
	if profile.Preset == "gateway" && !validEndpointProtocol(profile.GatewayAPI) {
		return distill.Config{}, errors.New("请选择网关 API 协议")
	}
	if !validReasoningEffort.MatchString(profile.ReasoningEffort) {
		return distill.Config{}, errors.New("请选择有效的思考等级")
	}
	config, ok := profile.config(key)
	if !ok {
		return distill.Config{}, errors.New("未知模型服务商或 API 协议")
	}
	input, output, err := distill.Budgets(config.InputBudget, config.OutputBudget)
	if err != nil {
		return distill.Config{}, err
	}
	config.InputBudget, config.OutputBudget = input, output
	if key == "" && !config.IsGateway() {
		config.APIKey = "validate-settings"
	}
	base, err := distill.ConnectionBase(config)
	config.BaseURL, config.APIKey = base, key
	return config, err
}

func (profile *modelConnection) normalizeSelectedModels() error {
	if len(profile.SelectedModels) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(profile.SelectedModels))
	models := profile.SelectedModels[:0]
	for _, model := range profile.SelectedModels {
		model.ID = strings.TrimSpace(model.ID)
		if model.ID == "" || len(model.ID) > 240 || strings.ContainsAny(model.ID, "\r\n") {
			return errors.New("请检查已选模型 ID")
		}
		if model.ContextWindow < 0 || model.MaxOutputTokens < 0 {
			return errors.New("请检查模型上下文和输出上限")
		}
		if !seen[model.ID] {
			seen[model.ID] = true
			models = append(models, model)
		}
	}
	if !seen[profile.Model] {
		return errors.New("请从已选模型中指定默认模型")
	}
	profile.SelectedModels = models
	return nil
}

func magpieDefaultBase() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return magpieBase
		}
		dir = filepath.Join(home, ".config")
	}
	var settings struct {
		Port int `json:"port"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "magpie", "settings.json"))
	if err == nil && json.Unmarshal(data, &settings) == nil && settings.Port > 0 && settings.Port <= 65535 {
		return "http://127.0.0.1:" + strconv.Itoa(settings.Port) + "/v1"
	}
	return magpieBase
}

func (a *app) modelConnections(w http.ResponseWriter, _ *http.Request) {
	a.keys.Lock()
	defer a.keys.Unlock()
	rows, err := a.db.Query(`SELECT settings.content, model_keys.secret FROM settings LEFT JOIN model_keys ON 'model:' || model_keys.id = settings.name WHERE settings.name LIKE 'model:%' ORDER BY settings.rowid`)
	if err != nil {
		http.Error(w, "无法读取模型连接", 500)
		return
	}
	defer rows.Close()
	profiles := []modelConnection{}
	for rows.Next() {
		var profile modelConnection
		var content string
		var secret []byte
		if rows.Scan(&content, &secret) != nil || json.Unmarshal([]byte(content), &profile) != nil {
			http.Error(w, "无法读取模型连接", 500)
			return
		}
		profile = profile.normalize()
		config, configErr := profile.validatedConfig("")
		key := a.keys.values[profile.ID]
		if key == "" && configErr == nil {
			key = a.unlockModelKey(profile, config, secret)
		}
		profile.HasKey = key != ""
		profile.KeyHint = ""
		if chars := []rune(key); len(chars) >= 16 {
			profile.KeyHint = string(chars[:3]) + "…" + string(chars[len(chars)-4:])
		}
		profile.Ready = !profile.Disabled && (profile.Preset == "gateway" || profile.HasKey)
		profile.InputBudget, profile.OutputBudget, _ = distill.Budgets(profile.InputBudget, profile.OutputBudget)
		profiles = append(profiles, profile)
	}
	if rows.Err() != nil {
		http.Error(w, "无法读取模型连接", 500)
		return
	}
	if a.demo && len(profiles) == 0 {
		profiles = demoProfiles()
	}
	jsonReply(w, map[string]any{
		"profiles": profiles, "presets": connectionPresets, "subscriptions": gatewaySubscriptions,
		"gatewayExamples": []map[string]string{
			{"name": "Ollama", "baseUrl": "http://127.0.0.1:11434/v1", "api": "chat", "icon": "ollama"},
			{"name": "LM Studio", "baseUrl": "http://127.0.0.1:1234/v1", "api": "chat", "icon": "lmstudio"},
			{"name": "vLLM", "baseUrl": "http://127.0.0.1:8000/v1", "api": "chat", "icon": "vllm"},
			{"name": "llama.cpp", "baseUrl": "http://127.0.0.1:8080/v1", "api": "chat", "icon": "llamacpp"},
			{"name": "MLX Serve", "baseUrl": "http://127.0.0.1:11234/v1", "api": "chat", "icon": "mlx-serve"},
			{"name": "GPUStack", "baseUrl": "http://127.0.0.1/v1", "api": "chat", "icon": "gpustack"},
			{"name": "Magpie", "baseUrl": magpieDefaultBase(), "api": "chat", "icon": "magpie"},
			{"name": "CC Switch", "baseUrl": ccSwitchBase, "api": "responses", "icon": "ccswitch"},
		},
	})
}

// The caller holds a.keys.
func (a *app) loadSavedModelConnection(id string) (modelConnection, bool) {
	profile, err := a.readSavedModelConnection(id)
	return profile, err == nil
}

func (a *app) readSavedModelConnection(id string) (modelConnection, error) {
	var profile modelConnection
	var content string
	if err := a.db.QueryRow(`SELECT content FROM settings WHERE name=?`, "model:"+id).Scan(&content); err != nil {
		return modelConnection{}, err
	}
	if err := json.Unmarshal([]byte(content), &profile); err != nil {
		return modelConnection{}, err
	}
	return profile.normalize(), nil
}

func (a *app) modelConnectionChanged(id string) {
	if current, err := a.reviewModel(); err != nil || current == id {
		a.wakeReview(true)
	}
	a.observerConnectionChanged(id)
}

func (a *app) setModelConnection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		modelConnection
		APIKey   string `json:"apiKey"`
		Remove   bool   `json:"remove"`
		ClearKey bool   `json:"clearKey"`
	}
	if !decodeLimited(w, r, &body, maxConnectionRequestBytes) {
		return
	}
	if a.demo {
		http.Error(w, "演示工作区无法保存模型连接", 400)
		return
	}
	profile := body.modelConnection.normalizeDraft()
	if profile.ID != "" && !connectionID.MatchString(profile.ID) {
		http.Error(w, "模型连接 ID 无效", 400)
		return
	}
	a.keys.Lock()
	defer a.keys.Unlock()
	if profile.ID == "" {
		profile.ID = rand.Text()
	}
	if body.Remove {
		existing, found := a.loadSavedModelConnection(profile.ID)
		if err := a.writeModelConnection(profile, nil, true, false); err != nil {
			http.Error(w, "无法删除模型连接", 500)
			return
		}
		delete(a.keys.values, profile.ID)
		a.modelConnectionChanged(profile.ID)
		target := profile
		if found {
			target = existing
		}
		config, _ := target.validatedConfig("")
		a.recordEvent(platformEvent{
			Area:    "model",
			Level:   "info",
			Action:  "删除模型连接",
			Message: formatModelConnectionDetail(target, config, false, "操作：已从本机设置中移除该模型连接"),
		})
		jsonReply(w, map[string]bool{"ok": true})
		return
	}
	profile, status, err := a.saveModelConnection(profile, body.APIKey, body.ClearKey, "")
	if err != nil {
		http.Error(w, err.Error(), status)
		return
	}
	jsonReply(w, profile)
}

// The caller holds a.keys for a consistent profile and key update.
func (a *app) saveModelConnection(profile modelConnection, apiKey string, clearKey bool, importSource string) (modelConnection, int, error) {
	profile.KeyHint = ""
	if profile.CatalogSize != nil && *profile.CatalogSize < 0 {
		return profile, 400, errors.New("模型数量无效")
	}
	profile.Name = strings.TrimSpace(profile.Name)
	profile.Model = strings.TrimSpace(profile.Model)
	profile.BaseURL = strings.TrimRight(strings.TrimSpace(profile.BaseURL), "/")
	profile.ReasoningEffort = strings.ToLower(strings.TrimSpace(profile.ReasoningEffort))
	switch profile.BillingMode {
	case "payg", "subscription", "free":
	default:
		profile.BillingMode = ""
	}
	profile.PlanName = strings.TrimSpace(profile.PlanName)
	if len(profile.PlanName) > 80 {
		profile.PlanName = profile.PlanName[:80]
	}
	if profile.PlanPrice < 0 || profile.PlanPrice > 1_000_000 {
		profile.PlanPrice = 0
	}
	if profile.PlanCurrency != "CNY" && profile.PlanCurrency != "USD" {
		if profile.PlanPrice > 0 {
			profile.PlanCurrency = "CNY"
		} else {
			profile.PlanCurrency = ""
		}
	}
	if profile.BillingMode != "subscription" {
		profile.PlanName, profile.PlanPrice, profile.PlanCurrency = "", 0, ""
	}
	if profile.Preset != "gateway" {
		profile.GatewayAPI = ""
	} else {
		profile.APIProtocol = ""
	}
	if (profile.Icon != "" && !slices.Contains(connectionIcons, profile.Icon)) ||
		(profile.IconOverride != "" && !slices.Contains(connectionIcons, profile.IconOverride)) {
		return profile, 400, errors.New("请选择有效的连接图标")
	}
	if profile.Name == "" || len(profile.Name) > 200 || len(profile.Model) > 240 || len(profile.BaseURL) > 500 || len(apiKey) > 4096 {
		return profile, 400, errors.New("请检查连接名称、模型 ID、API 地址和密钥")
	}
	if err := profile.normalizeSelectedModels(); err != nil {
		return profile, 400, err
	}
	keyInput := strings.TrimSpace(apiKey)
	key := keyInput
	config, err := profile.validatedConfig(key)
	if err == nil {
		err = profile.normalizeOtherEndpoints(config)
	}
	if err != nil {
		a.recordEvent(platformEvent{
			Area:    "model",
			Level:   "error",
			Action:  "模型连接配置校验失败",
			Message: formatModelConnectionDetail(profile, config, key != "", "原因："+err.Error()),
		})
		return profile, 400, err
	}
	previous, err := a.readSavedModelConnection(profile.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return profile, 500, errors.New("无法读取已保存的模型连接")
	}
	existed := err == nil
	keepKey := false
	if clearKey {
		key = ""
	} else if key == "" && existed && previous.Preset == profile.Preset {
		key, keepKey, err = a.keyForEndpointEdit(previous, profile, config)
		if err != nil {
			return profile, 400, err
		}
	}
	profile.BaseURL, profile.Ready, profile.HasKey = config.BaseURL, false, false
	profile.InputBudget, profile.OutputBudget = config.InputBudget, config.OutputBudget
	var secret []byte
	if a.data != "" && key != "" {
		secret, err = protectModelKey(a.data, []byte(key), modelSecretBinding(profile, config), false)
		if err != nil {
			return profile, 500, errors.New("无法加密保存 API 密钥")
		}
	}
	if err := a.writeModelConnection(profile, secret, false, keepKey); err != nil {
		return profile, 500, errors.New("无法保存模型连接")
	}
	if keepKey {
		key = a.savedModelKey(profile, config)
	} else if a.data == "" {
		a.keys.values[profile.ID] = key
	}
	a.modelConnectionChanged(profile.ID)
	profile.HasKey = key != ""
	profile.Ready = !profile.Disabled && (profile.Preset == "gateway" || profile.HasKey)

	switch {
	case importSource != "":
		a.recordEvent(platformEvent{
			Area:    "model",
			Level:   "info",
			Action:  "导入本机模型连接",
			Message: formatModelConnectionDetail(profile, config, profile.HasKey, "导入来源："+importSource),
		})
	case !existed:
		a.recordEvent(platformEvent{
			Area:    "model",
			Level:   "info",
			Action:  "新建模型连接",
			Message: formatModelConnectionDetail(profile, config, profile.HasKey),
		})
	default:
		onlyToggle := previous.Disabled != profile.Disabled &&
			previous.Name == profile.Name &&
			previous.Preset == profile.Preset &&
			previous.APIProtocol == profile.APIProtocol &&
			previous.GatewayAPI == profile.GatewayAPI &&
			previous.BaseURL == profile.BaseURL &&
			maps.Equal(previous.OtherEndpoints, profile.OtherEndpoints) &&
			previous.Model == profile.Model &&
			slices.Equal(previous.SelectedModels, profile.SelectedModels) &&
			previous.InputBudget == profile.InputBudget &&
			previous.OutputBudget == profile.OutputBudget &&
			keyInput == "" && !clearKey
		action := "更新模型连接"
		extra := formatModelConnectionChanges(previous, profile, keyInput != "", clearKey)
		if onlyToggle {
			if profile.Disabled {
				action = "停用模型连接"
				extra = "操作：已停用该供应商"
			} else {
				action = "启用模型连接"
				extra = "操作：已重新启用该供应商"
			}
		}
		a.recordEvent(platformEvent{
			Area:    "model",
			Level:   "info",
			Action:  action,
			Message: formatModelConnectionDetail(profile, config, profile.HasKey, extra),
		})
	}
	return profile, 200, nil
}

func (a *app) connectionConfig(id string) (distill.Config, error) {
	return a.connectionModelConfig(id, "")
}

func (a *app) connectionModelConfig(id, model string) (distill.Config, error) {
	return a.taskModelConfig(id, model, usageOther)
}

func (a *app) taskModelConfig(id, model string, purpose usagePurpose) (distill.Config, error) {
	if !connectionID.MatchString(id) {
		return distill.Config{}, errors.New("模型连接 ID 无效")
	}
	a.keys.Lock()
	defer a.keys.Unlock()
	var profile modelConnection
	var content string
	err := a.db.QueryRow(`SELECT content FROM settings WHERE name=?`, "model:"+id).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return distill.Config{}, errors.New("找不到模型连接")
	}
	if err != nil || json.Unmarshal([]byte(content), &profile) != nil {
		return distill.Config{}, errors.New("无法读取模型连接")
	}
	profile = profile.normalize()
	if profile.Disabled {
		return distill.Config{}, errors.New("该供应商已停用，请先在「本机设置」中启用")
	}
	if model != "" && model != profile.Model {
		if !slices.ContainsFunc(profile.SelectedModels, func(m distill.Model) bool { return m.ID == model }) {
			return distill.Config{}, errors.New("该模型已不在供应商的已选模型中，请重新选择模型")
		}
		profile.Model = model
	}
	config, err := profile.validatedConfig("")
	if err != nil {
		return distill.Config{}, err
	}
	key := a.savedModelKey(profile, config)
	if key == "" && profile.Preset != "gateway" {
		return distill.Config{}, errors.New("请在模型连接中填入 API 密钥")
	}
	config, err = profile.validatedConfig(key)
	if err != nil {
		return distill.Config{}, err
	}
	a.meterConnection(profile, &config, purpose)
	return config, nil
}

func usageConnectionID(profile modelConnection, config distill.Config) string {
	return fmt.Sprintf("%x", sha256.Sum256(modelKeyBinding(profile, config)))
}

func (a *app) meterConnection(profile modelConnection, config *distill.Config, purpose usagePurpose) {
	if config.IsGateway() {
		config.MagpiePrices = &distill.MagpiePrices{}
	}
	// Changing a connection's endpoint must not apply the old relay's rate to the new one.
	id := usageConnectionID(profile, *config)
	if market := pricingMarket(config.BaseURL); market != "" {
		if err := a.rememberUsageMarket(id, market); err != nil {
			log.Print("Knooo 无法保存模型计价地区")
		}
	}
	name := strings.TrimSpace(profile.Name)
	if name == "" {
		name = modelPresetLabel(profile.Preset)
	}
	if profile.ID == "" {
		name += "（未保存连接）"
	}
	free := isLocalFreeConnection(profile)
	config.OnUsage = func(usage distill.Usage) {
		a.recordUsage(purpose, id, name, free, usage)
	}
}

func selectedModel(ctx context.Context, config distill.Config) distill.Model {
	if config.IsGateway() {
		catalogCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		models, _ := distill.Models(catalogCtx, config)
		for _, model := range models {
			if model.ID == config.Model {
				return model
			}
		}
	}
	return distill.Model{}
}

func (a *app) providerModels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		modelConnection
		APIKey string `json:"apiKey"`
		Test   bool   `json:"test"`
	}
	if !decodeLimited(w, r, &body, maxConnectionRequestBytes) {
		return
	}
	if a.demo {
		http.Error(w, "演示工作区无法请求服务商", 400)
		return
	}
	var config distill.Config
	var err error
	logProfile := body.modelConnection.normalizeDraft()
	switch {
	case body.Preset == "":
		a.keys.Lock()
		if saved, ok := a.loadSavedModelConnection(body.ID); ok {
			logProfile = saved
		}
		a.keys.Unlock()
		config, err = a.connectionConfig(body.ID)
	case body.ID != "" && !connectionID.MatchString(body.ID):
		err = errors.New("模型连接 ID 无效")
	case len(body.Name) > 200 || len(body.Model) > 240 || len(body.BaseURL) > 500 || len(body.APIKey) > 4096:
		err = errors.New("请检查模型 ID、API 地址和密钥")
	default:
		config, err = logProfile.validatedConfig(strings.TrimSpace(body.APIKey))
		if err == nil && config.APIKey == "" {
			a.keys.Lock()
			config.APIKey = a.reusableKey(body.ID, logProfile.Preset, config)
			if logProfile.Name == "" {
				if saved, ok := a.loadSavedModelConnection(body.ID); ok {
					logProfile.Name = saved.Name
				}
			}
			a.keys.Unlock()
			if config.APIKey == "" && !config.IsGateway() {
				err = errors.New("请为当前 API 地址填入密钥")
			}
		}
	}
	if err != nil {
		a.recordEvent(platformEvent{
			Area:    "model",
			Level:   "error",
			Action:  "模型连接配置校验失败",
			Message: formatModelConnectionDetail(logProfile, config, strings.TrimSpace(body.APIKey) != "" || config.APIKey != "", "原因："+err.Error()),
		})
		http.Error(w, err.Error(), 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	started := time.Now()
	if body.Test && strings.TrimSpace(config.Model) != "" {
		if config.OnUsage == nil {
			a.meterConnection(logProfile, &config, usageOther)
		}
		if config.MagpiePrices != nil && (logProfile.Icon == "magpie" || logProfile.Subscription != "") {
			selectedModel(ctx, config)
		}
		if err := distill.TestModel(ctx, config); err != nil {
			a.recordEvent(platformEvent{
				Area:    "model",
				Level:   "error",
				Action:  "模型连接测试失败",
				Message: formatModelConnectionDetail(logProfile, config, config.APIKey != "", "耗时："+formatDurationBrief(time.Since(started)), "原因："+err.Error()),
			})
			http.Error(w, err.Error(), 422)
			return
		}
		a.recordEvent(platformEvent{
			Area:    "model",
			Level:   "info",
			Action:  "模型连接测试通过",
			Message: formatModelConnectionDetail(logProfile, config, config.APIKey != "", "结果：目标模型响应正常 · 耗时 "+formatDurationBrief(time.Since(started))),
		})
		jsonReply(w, []distill.Model{})
		return
	}
	models, err := distill.Models(ctx, config)
	if err != nil {
		a.recordEvent(platformEvent{
			Area:    "model",
			Level:   "error",
			Action:  "读取模型列表失败",
			Message: formatModelConnectionDetail(logProfile, config, config.APIKey != "", "耗时："+formatDurationBrief(time.Since(started)), "原因："+err.Error()),
		})
		http.Error(w, err.Error(), 422)
		return
	}
	if source := logProfile.Subscription; source != "" && config.IsGateway() {
		models = slices.DeleteFunc(models, func(model distill.Model) bool {
			if model.Owner != "" {
				return model.Owner != source
			}
			return !strings.HasPrefix(model.ID, source+"/")
		})
	}
	resultLine := fmt.Sprintf("结果：返回 %d 个可用模型 · 耗时 %s", len(models), formatDurationBrief(time.Since(started)))
	if len(models) > 0 {
		previewCount := min(len(models), 5)
		sample := make([]string, 0, previewCount)
		for i := range previewCount {
			sample = append(sample, models[i].ID)
		}
		suffix := ""
		if len(models) > previewCount {
			suffix = fmt.Sprintf(" 等 %d 个", len(models))
		}
		resultLine += "\n模型示例：" + strings.Join(sample, "、") + suffix
	}
	a.recordEvent(platformEvent{
		Area:    "model",
		Level:   "info",
		Action:  "读取模型列表",
		Message: formatModelConnectionDetail(logProfile, config, config.APIKey != "", resultLine),
	})
	jsonReply(w, models)
}
