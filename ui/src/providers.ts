export type Preset = { id: string; name: string; baseUrl: string; defaultModel?: string };

export const protocolLabels = {
 chat: 'OpenAI Chat Completions',
 responses: 'OpenAI Responses',
 anthropic: 'Anthropic Messages',
 gemini: 'Gemini API',
} as const;

export type APIProtocol = keyof typeof protocolLabels;
export type EndpointAddresses = Partial<Record<APIProtocol, string>>;
export const endpointProtocols: APIProtocol[] = ['chat', 'responses', 'anthropic', 'gemini'];

export type ReasoningEffort = '' | 'none' | 'low' | 'medium' | 'high';

export type Model = {
 id: string;
 display_name?: string;
 owned_by?: string;
 context_window?: number;
 max_output_tokens?: number;
};

export const reasoningOptions: { id: ReasoningEffort; label: string; badge: string }[] = [
 { id: '', label: '默认', badge: '' },
 { id: 'none', label: '关闭', badge: '关闭思考' },
 { id: 'low', label: '低', badge: '思考：低' },
 { id: 'medium', label: '中', badge: '思考：中' },
 { id: 'high', label: '高', badge: '思考：高' },
];

export function reasoningBadgeLabel(effort?: ReasoningEffort): string {
 return reasoningOptions.find(option => option.id === (effort ?? ''))?.badge ?? '';
}

export function billingBadgeInfo(profile: Profile): { label: string; kind: 'free' | 'subscription' | 'payg' } {
 const mode = profile.billingMode;
 if (mode === 'free' || (!mode && profile.preset === 'gateway' && (profile.icon === 'ollama' || profile.icon === 'lmstudio' || /^http:\/\/(?:localhost|127\.0\.0\.1|\[::1\]):(?:11434|1234)(?:\/|$)/i.test(profile.baseUrl)))) {
  return { label: '本地免费', kind: 'free' };
 }
 if (mode === 'subscription') {
  const sym = profile.planCurrency === 'USD' ? '$' : '¥';
  if (profile.planName && profile.planPrice && profile.planPrice > 0) {
   return { label: `${profile.planName} · ${sym}${profile.planPrice}/月`, kind: 'subscription' };
  }
  if (profile.planName) return { label: profile.planName, kind: 'subscription' };
  if (profile.planPrice && profile.planPrice > 0) return { label: `套餐 ${sym}${profile.planPrice}/月`, kind: 'subscription' };
  return { label: '订阅', kind: 'subscription' };
 }
 return { label: '按量付费', kind: 'payg' };
}

export type BillingMode = '' | 'payg' | 'subscription' | 'free';

export const billingModeOptions: { id: BillingMode; label: string; hint: string }[] = [
 { id: 'payg', label: '按量 API Key', hint: '按实际 Token 用量估算费用，受费用护栏上限保护。' },
 { id: 'subscription', label: '包月 / 套餐', hint: '适用于中转月卡或第三方包月套餐，可记录月费参考。' },
 { id: 'free', label: '本地免费', hint: '适用于 Ollama、LM Studio 或免费额度，不计入费用上限。' },
];

export type Profile = {
 id: string;
 preset: string;
 name: string;
 baseUrl: string;
 otherEndpoints?: EndpointAddresses;
 model: string;
 selectedModels?: Model[];
 ready: boolean;
 hasKey?: boolean;
 keyHint?: string;
 catalogSize?: number;
 subscription?: string;
 disabled?: boolean;
 billingMode?: BillingMode;
 planName?: string;
 planPrice?: number;
 planCurrency?: 'CNY' | 'USD';
 reasoningEffort?: ReasoningEffort;
 inputBudget: number;
 outputBudget: number;
 icon?: string;
 iconOverride?: string;
 gatewayApi?: APIProtocol;
 apiProtocol?: APIProtocol;
};

export type GatewayExample = {
 name: string;
 baseUrl: string;
 api: APIProtocol;
 icon: string;
};

export type Connections = {
 profiles: Profile[];
 presets: Preset[];
 gatewayExamples: GatewayExample[];
 subscriptions?: (Omit<GatewayExample, 'baseUrl'> & { id: string })[];
};

export type ProviderStatus = 'ready' | 'needs-model' | 'needs-key' | 'disabled';

export type QuickInputAction = {
 kind: 'url' | 'key';
 label: string;
 detail: string;
 profile: Profile;
 apiKey?: string;
};

const relayPresets = new Set([
 'openrouter', 'vercel', 'gmicloud', 'nebius', 'synthetic', 'opencode', 'fireworks',
 'siliconflow', 'groq', 'together', 'deepinfra', 'cerebras', 'nvidia', 'modelscope',
 'aihubmix', 'ai302', 'cherryin', 'oneapi', 'compatible',
]);
const planPresets = new Set(['kimi-code', 'zai-coding']);

export const presetIcons: Readonly<Partial<Record<string, string>>> = {
 anthropic: 'claude',
 dashscope: 'qwen',
 moonshot: 'kimi',
 'kimi-code': 'kimi',
 'zai-coding': 'zai',
 'ollama-cloud': 'ollama',
 grok: 'xai',
 oneapi: 'newapi',
 compatible: 'generic',
 gateway: 'generic',
};

const presetKeywords: Readonly<Partial<Record<string, string>>> = {
 openai: 'openai gpt chatgpt',
 anthropic: 'anthropic claude sonnet opus',
 gemini: 'google gemini',
 vertexai: 'google cloud vertex express 谷歌',
 deepseek: 'deepseek 深度求索',
 dashscope: 'qwen 通义 阿里 百炼 dashscope',
 volcengine: 'volcengine doubao 豆包 火山 字节 ark',
 moonshot: 'kimi moonshot 月之暗面',
 'kimi-code': 'kimi moonshot 月之暗面 套餐 订阅 coding',
 minimax: 'minimax minimaxi 海螺',
 zhipu: 'zhipu glm 智谱 bigmodel',
 zai: 'zai glm 智谱',
 'zai-coding': 'zai glm 智谱 套餐 订阅 coding',
 grok: 'grok xai 马斯克',
 meta: 'llama meta',
 stepfun: 'step 阶跃星辰',
 tencentcloud: '混元 hunyuan 腾讯云',
 baiducloud: '文心一言 ernie 百度千帆',
 modelscope: '魔搭 阿里',
 vercel: 'ai gateway',
 opencode: 'zen',
 mistral: 'mistral codestral',
 openrouter: 'openrouter 聚合 中转',
 siliconflow: 'siliconflow 硅基流动 中转',
 groq: 'groq llama 极速 推理',
 together: 'together ai 开源',
 oneapi: 'oneapi newapi 自建 中转 聚合',
 compatible: 'custom openai compatible 自定义 中转',
 gateway: 'local gateway 本机 网关 ollama lmstudio vllm magpie ccswitch',
};

function presetEndpoints({ id, baseUrl }: Preset): EndpointAddresses | undefined {
 if (!baseUrl) return;
 switch (id) {
  case 'openai':
  case 'grok':
  case 'meta':
  case 'groq':
  case 'vercel':
   return { responses: baseUrl };
  case 'deepseek':
   return { responses: baseUrl, anthropic: `${baseUrl}/anthropic/v1` };
  case 'kimi-code':
   return { responses: baseUrl, anthropic: baseUrl };
  case 'gemini':
   return { chat: `${baseUrl}/openai` };
  case 'moonshot':
  case 'minimax':
   return { anthropic: new URL('/anthropic/v1', baseUrl).href };
  case 'zhipu':
  case 'zai':
   return { anthropic: new URL('/api/anthropic/v1', baseUrl).href };
 }
}

export function emptyProfile(preset: Preset): Profile {
 return {
  id: '',
  preset: preset.id,
  name: preset.name,
  baseUrl: preset.baseUrl,
  otherEndpoints: presetEndpoints(preset),
  model: preset.defaultModel ?? '',
  billingMode: planPresets.has(preset.id) ? 'subscription' : undefined,
  ready: false,
  inputBudget: 24000,
  outputBudget: 4096,
 };
}

export function resolveIcon(profile: Pick<Profile, 'icon' | 'iconOverride' | 'preset'>): string {
 return profile.iconOverride || profile.icon || presetIcons[profile.preset] || profile.preset;
}

export function resolveProtocol(profile: Pick<Profile, 'preset' | 'gatewayApi' | 'apiProtocol'>): APIProtocol {
 if (profile.preset === 'gateway') return profile.gatewayApi || 'chat';
 if (profile.apiProtocol) return profile.apiProtocol;
 if (profile.preset === 'vertexai') return 'gemini';
 if (profile.preset === 'anthropic' || profile.preset === 'gemini') return profile.preset;
 return 'chat';
}

export function endpointAddresses(profile: Profile): EndpointAddresses {
 return { ...profile.otherEndpoints, [resolveProtocol(profile)]: profile.baseUrl };
}

function isLoopback(url: URL) {
 return url.protocol === 'http:' && ['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname);
}

export function withEndpoint(profile: Profile, protocol: APIProtocol, address: string, makeDefault = false): Profile {
 const selected = makeDefault ? protocol : resolveProtocol(profile);
 const addresses = endpointAddresses(profile);
 addresses[protocol] = address;
 const baseUrl = addresses[selected] ?? '';
 let preset = profile.preset;
 if (preset === 'compatible' || (preset === 'gateway' && !profile.subscription && !profile.icon)) {
  if (URL.canParse(baseUrl)) preset = isLoopback(new URL(baseUrl)) ? 'gateway' : 'compatible';
 }
 delete addresses[selected];
 for (const option of endpointProtocols) {
  if (!addresses[option]?.trim()) delete addresses[option];
 }
 return {
  ...profile,
  preset,
  baseUrl,
  otherEndpoints: addresses,
  gatewayApi: preset === 'gateway' ? selected : undefined,
  apiProtocol: preset === 'gateway' ? undefined : selected,
  ...(protocol === selected ? { catalogSize: undefined, ready: false } : {}),
 };
}

export function providerCategoryLabel(profile: Pick<Profile, 'preset' | 'subscription'>): string {
 if (profile.subscription) return 'Magpie 本机网关';
 if (profile.preset === 'gateway') return '本机服务';
 if (planPresets.has(profile.preset)) return 'API 套餐';
 if (relayPresets.has(profile.preset)) return '中转聚合';
 return '官方直连';
}

export function providerStatus(profile: Profile): { kind: ProviderStatus; label: string } {
 if (profile.disabled) return { kind: 'disabled', label: '已停用' };
 if (profile.preset !== 'gateway' && !profile.hasKey && !profile.ready) {
  return { kind: 'needs-key', label: '待填密钥' };
 }
 if (!profile.model.trim()) return { kind: 'needs-model', label: '待设模型' };
 return { kind: 'ready', label: '已就绪' };
}

export function displayEndpoint(baseUrl: string): string {
 const trimmed = baseUrl.trim();
 if (!trimmed) return '未填写地址';
 try {
  const parsed = new URL(trimmed);
  const path = parsed.pathname.replace(/\/+$/, '');
  if (!path || path === '/v1' || path === '/v1beta') return parsed.host;
  return `${parsed.host}${path}`;
 } catch {
  return trimmed;
 }
}

export function serviceDisplayName(profile: Profile, connections: Connections): string {
 if (profile.subscription) return connections.subscriptions?.find(item => item.id === profile.subscription)?.name ?? '订阅';
 if (profile.preset === 'gateway') {
  return connections.gatewayExamples.find(example => example.icon === profile.icon && example.icon !== 'generic')?.name ||
   connections.gatewayExamples.find(example => example.baseUrl === profile.baseUrl)?.name || '自定义本机服务';
 }
 if (profile.preset === 'compatible') return '自定义供应商';
 return connections.presets.find(preset => preset.id === profile.preset)?.name || profile.preset;
}

export function buildDirectoryGroups(connections: Connections) {
 const gateway = connections.presets.find(preset => preset.id === 'gateway');
 const magpie = connections.gatewayExamples.find(example => example.icon === 'magpie');
 const choices = connections.presets
  .filter(preset => preset.id !== 'gateway' && preset.id !== 'compatible')
  .map(preset => ({
   key: preset.id,
   profile: emptyProfile(preset),
   keywords: `${preset.name} ${preset.id} ${preset.baseUrl} ${preset.defaultModel ?? ''} ${presetKeywords[preset.id] ?? ''}`,
  }));
 return [
  {
   id: 'subscription',
   name: '订阅',
   hint: '通过本机 Magpie 使用已登录的账号',
   choices: gateway && magpie ? (connections.subscriptions ?? []).map(sub => ({
    key: `subscription:${sub.id}`,
    profile: {
     ...emptyProfile(gateway),
     subscription: sub.id,
     name: sub.name,
     icon: sub.icon,
     baseUrl: magpie.baseUrl,
     gatewayApi: sub.api,
     billingMode: 'subscription' as const,
    },
    keywords: `${sub.name} ${sub.id} ${sub.icon} 订阅 账号 Magpie`,
   })) : [],
  },
  {
   id: 'direct',
   name: '供应商',
   hint: '模型厂商的 API',
   choices: choices.filter(({ key }) => !relayPresets.has(key)),
  },
  {
   id: 'relay',
   name: '中转',
   hint: '一个密钥，接入多家模型',
   choices: choices.filter(({ key }) => relayPresets.has(key)),
  },
  {
   id: 'local',
   name: '本机',
   hint: '在这台电脑上运行',
   choices: gateway ? connections.gatewayExamples.map(example => ({
     key: `gateway:${example.name}`,
     profile: {
      ...emptyProfile(gateway),
      name: example.name,
      baseUrl: example.baseUrl,
      gatewayApi: example.api,
      icon: example.icon,
     },
     keywords: `${example.name} ${example.icon} ${example.baseUrl} 本机 网关`,
    })) : [],
  },
 ].filter(group => group.choices.length > 0);
}

export function matchesConfiguredChoice(choice: Profile, profiles: Profile[]): boolean {
 return profiles.some(profile => {
  if (profile.disabled) return false;
  if (choice.preset === 'gateway') {
   if (profile.preset !== 'gateway') return false;
   if (choice.subscription || profile.subscription) return choice.subscription === profile.subscription;
   if (profile.icon && profile.icon !== 'generic') return profile.icon === choice.icon;
   return !!choice.baseUrl && displayEndpoint(profile.baseUrl) === displayEndpoint(choice.baseUrl);
  }
  return profile.preset === choice.preset ||
   (profile.preset === 'compatible' && !!choice.baseUrl && displayEndpoint(profile.baseUrl) === displayEndpoint(choice.baseUrl));
 });
}

function deriveHostName(url: URL): string {
 const host = url.hostname.replace(/^www\./, '').replace(/^api\./, '');
 const label = host.split('.')[0] || host;
 return label.charAt(0).toUpperCase() + label.slice(1);
}

export function analyzeQuickInput(raw: string, connections: Connections): QuickInputAction | null {
 const text = raw.trim();
 const address = /https?:\/\/[^\s"'<>]+/i.exec(text)?.[0].replace(/[),，。；]+$/, '');
 const keyToken = /(?:^|\s)(?:api[-_ ]?key|密钥)\s*[:=：]\s*["']?([^\s"'<>]+)/i.exec(text)?.[1] ??
  text.split(/\s+/).find(token => /^(?:sk-[A-Za-z0-9_-]{8,}|AIza[A-Za-z0-9_-]{12,}|[A-Za-z0-9_-]{24,}\.[A-Za-z0-9_-]{8,})$/.test(token));

 if (address) {
  if (!URL.canParse(address)) return null;
  const url = new URL(address);
  if (url.username || url.password || url.search || url.hash) return null;
  const path = url.pathname.replace(/\/+$/, '');
  const endpoint = /\/(chat\/completions|messages|responses|models(?:\/[^/]+:generateContent)?)$/.exec(path);
  const basePath = endpoint ? path.slice(0, endpoint.index) : path;
  const protocol: APIProtocol | undefined = endpoint?.[1] === 'messages' ? 'anthropic' :
   endpoint?.[1] === 'responses' ? 'responses' :
   endpoint?.[1] === 'chat/completions' ? 'chat' :
   endpoint?.[1].endsWith(':generateContent') ? 'gemini' : undefined;
  if (isLoopback(url)) {
   const gateway = connections.presets.find(preset => preset.id === 'gateway');
   if (!gateway) return null;
   const example = connections.gatewayExamples.find(item => new URL(item.baseUrl).port === url.port);
   const profile: Profile = {
    ...emptyProfile(gateway),
    name: example?.name ?? '自定义本机服务',
    baseUrl: url.origin + (basePath || (protocol === 'gemini' ? '/v1beta' : '/v1')),
    gatewayApi: protocol ?? example?.api ?? 'chat',
    icon: example?.icon,
   };
   return {
    kind: 'url',
    label: example ? `识别为本机 ${example.name}` : '使用此地址创建本机服务',
    detail: displayEndpoint(profile.baseUrl),
    profile,
    apiKey: keyToken,
   };
  }

  const matches = connections.presets.filter(preset => {
   if (!preset.baseUrl) return false;
   const presetURL = new URL(preset.baseUrl);
   const presetPath = presetURL.pathname.replace(/\/+$/, '');
   const miniMaxAlias = preset.id === 'minimax' && ['https://api.minimax.io', 'https://api.minimax.chat'].includes(url.origin);
   return (presetURL.origin === url.origin || miniMaxAlias) &&
    (!basePath || !presetPath || basePath === presetPath || basePath.startsWith(presetPath + '/'));
  });
  // Prefer the exact path when multiple products share an origin. A bare shared host is ambiguous.
  const matched = matches.find(preset => new URL(preset.baseUrl).pathname.replace(/\/+$/, '') === basePath) ??
   (matches.length === 1 ? matches[0] : undefined);
  const preset = matched ?? connections.presets.find(item => item.id === 'compatible');
  if (!preset) return null;
  const profile: Profile = {
   ...emptyProfile(preset),
   otherEndpoints: undefined,
   name: matched?.name ?? deriveHostName(url),
   baseUrl: url.origin + (basePath || (matched ? new URL(matched.baseUrl).pathname.replace(/\/+$/, '') : '')),
   apiProtocol: protocol,
  };
  return {
   kind: 'url',
   label: matched ? `识别为 ${matched.name}` : '使用此地址创建自定义供应商',
   detail: displayEndpoint(profile.baseUrl),
   profile,
   apiKey: keyToken,
  };
 }

 if (!keyToken) return null;
 const keyProviders = [
  { prefix: 'sk-ant-', id: 'anthropic' },
  { prefix: 'sk-or-', id: 'openrouter' },
  { prefix: 'AIza', id: 'gemini' },
  { prefix: 'sk-proj-', id: 'openai' },
 ];
 const id = keyProviders.find(({ prefix }) => keyToken.startsWith(prefix))?.id;
 const match = connections.presets.find(preset => preset.id === id);
 const preset = match ?? connections.presets.find(item => item.id === 'compatible');
 if (!preset) return null;
 return {
  kind: 'key',
  label: match ? `识别到 ${match.name} 密钥` : '已识别 API 密钥',
  detail: match ? '配置此供应商，或选择下方其他模板带入密钥。' : '选择一个供应商，或创建自定义配置。',
  profile: emptyProfile(preset),
  apiKey: keyToken,
 };
}
