import { lazy, Suspense, useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react';
import {
 ArrowLeft, Check, ChevronRight, CirclePlus, Cpu, Database,
 Download, Eye, EyeOff, Lock, Plus, Plug, RefreshCw, Save, Search, ShieldCheck, Sparkles, Trash2, Upload, X,
} from 'lucide-react';
import { formatMoney } from './usage-trend';
import { ReportFolder } from './report-folder';
import type { AgentGroups } from './agents';
import { McpMemoryPanel } from './mcp-memory';
import { EagleMark } from './eagle';
import { dateValue } from './date-range';
import {
 analyzeQuickInput,
 billingBadgeInfo,
 billingModeOptions,
 buildDirectoryGroups,
 displayEndpoint,
 emptyProfile,
 endpointAddresses,
 endpointProtocols,
 matchesConfiguredChoice,
 protocolLabels,
 providerCategoryLabel,
 providerStatus,
 reasoningBadgeLabel,
 reasoningOptions,
 resolveIcon,
 resolveProtocol,
 serviceDisplayName,
 withEndpoint,
 type APIProtocol,
 type Connections,
 type Model,
 type Profile,
 type QuickInputAction,
} from './providers';
import { ConnectionIcon, ProviderIconPicker } from './provider-icons';
import { ModelCatalog, selectedModels } from './model-catalog';
import type { UsageBudget, UsageBudgets } from './budget-ring';

const ObserverProviderSettings = lazy(() => import('./observer').then(m => ({default: m.ObserverProviderSettings})));

export type { Connections, Preset, Profile } from './providers';

type DiscoveredConnection = { id: string; source: string; profile: Profile };
const discoverySourceNames: Readonly<Partial<Record<string, string>>> = {
 ollama: 'Ollama · 本地免费',
 lmstudio: 'LM Studio · 本地免费',
 magpie: 'Magpie',
 'cc-switch': 'CC Switch',
 'claude-code': 'Claude Code',
 codex: 'Codex CLI',
 opencode: 'OpenCode',
 env: '环境变量',
};
type Discovery =
 | { kind: 'loading' }
 | { kind: 'ready'; items: DiscoveredConnection[] }
 | { kind: 'error'; message: string };
type EndpointTest = { kind: 'pending' } | { kind: 'success'; ms: number } | { kind: 'error'; message: string };
const endpointPaths = {
 chat: '/chat/completions',
 responses: '/responses',
 anthropic: '/messages',
 gemini: '/models/{model}:generateContent',
} satisfies Record<APIProtocol, string>;
type API = <T>(path: string, data?: unknown, signal?: AbortSignal) => Promise<T>;
type ReviewSettings = {connectionId:string; model:string; maxAgeDays?:number; settingsError?:string};

function useReviewSettings(api:API,demo:boolean,budget?:UsageBudget) {
 const [review,setReview] = useState<ReviewSettings>();
 const [reviewLoadError, setReviewLoadError] = useState('');

 useEffect(() => {
  if (demo) return;
  const controller = new AbortController();
  api<ReviewSettings>('review-settings', undefined, controller.signal).then(value => {
   if (!controller.signal.aborted) setReview(value);
  }).catch(err => {
   if (!controller.signal.aborted) setReviewLoadError(err instanceof Error ? err.message : String(err));
  });
  return () => controller.abort();
 }, [api, demo]);
 const saved = demo ? {connectionId:budget?.connectionId ?? '',model:budget?.model ?? '',maxAgeDays:30} : review;

 return {saved,setReview,reviewLoadError};
}

export function ReviewSettingsDialog({api,profiles,demo,budget,close,manage,changed}:{
 api:API;profiles:Profile[];demo:boolean;budget?:UsageBudget;close:()=>void;manage:()=>void;changed:()=>void;
}) {
 const {saved,setReview,reviewLoadError}=useReviewSettings(api,demo,budget);
 const dialog=useRef<HTMLDialogElement>(null);
 useEffect(()=>{
  const node=dialog.current!;
  node.showModal();
  return ()=>node.close();
 },[]);
 return <dialog className="review-settings-dialog" aria-label="工作回顾设置" ref={dialog}
  onCancel={event=>{event.preventDefault();if(!dialog.current?.querySelector('[aria-busy=true]'))close();}}>
  <AutomaticReviewSettings profiles={profiles} api={api} demo={demo} saved={saved} loadError={reviewLoadError} budget={budget}
   onSaved={setReview} budgetChanged={changed} close={close} manage={manage}/>
 </dialog>;
}

export function SettingsWorkspace({ agentGroups, section, connections, api, onChange, budget, onBudgetChange, demo, downloadBackup, onRestore }: {
 agentGroups:AgentGroups; section:'providers'|'system'; connections: Connections; api: API; onChange: () => Promise<void>; budget?: UsageBudgets; onBudgetChange?: () => void; demo: boolean;
 downloadBackup: () => Promise<Blob>; onRestore: () => void;
}) {
 const {saved,setReview,reviewLoadError}=useReviewSettings(api,demo,budget?.review);
 return <div className="settings-stack">
  {section==='providers' ? <ModelSettings
   connections={connections}
   api={api}
   onChange={onChange}
   demo={demo}
   budget={budget}
   reviewConnectionId={saved?.connectionId}
  >
  <AutomaticReviewSettings
   profiles={connections.profiles} api={api} demo={demo} saved={saved} loadError={reviewLoadError}
   budget={budget?.review} onSaved={setReview} budgetChanged={onBudgetChange}
  />
  <Suspense fallback={null}><ObserverProviderSettings profiles={connections.profiles} api={api} demo={demo} budget={budget?.observer} budgetChanged={onBudgetChange}/></Suspense>
  </ModelSettings> : <div className="system-preferences">
  <DesktopStartupSettings api={api}/>
  <McpMemoryPanel api={api} agentGroups={agentGroups}/>
  {!demo && <ReportFolder api={api}/>}
  {!demo && <WorkspaceBackup api={api} download={downloadBackup} onRestore={onRestore}/>}
  </div>}
 </div>;
}

function WorkspaceBackup({ api, download, onRestore }: {
 api: API; download: () => Promise<Blob>; onRestore: () => void;
}) {
 const fileInput = useRef<HTMLInputElement>(null);
 const [pending, setPending] = useState<'export' | 'import'>();
 const [feedback, setFeedback] = useState<{ message: string; error?: boolean }>();

 async function exportBackup() {
  setPending('export');
  setFeedback(undefined);
  try {
   const url = URL.createObjectURL(await download());
   const link = document.createElement('a');
   link.href = url;
   link.download = `Knooo-backup-${dateValue(new Date())}.json`;
   link.click();
   setTimeout(() => URL.revokeObjectURL(url), 1000);
   setFeedback({ message: '已生成备份文件。' });
  } catch (err) {
   setFeedback({ message: err instanceof Error ? err.message : String(err), error: true });
  } finally {
   setPending(undefined);
  }
 }

 async function importBackup(file: File) {
  setPending('import');
  setFeedback(undefined);
  try {
   const result = await api<{ added: number; skipped: number }>('backup', file);
   setFeedback({ message: `导入完成，新增 ${result.added} 项，跳过 ${result.skipped} 项。` });
   if (result.added > 0) onRestore();
  } catch (err) {
   setFeedback({ message: err instanceof Error ? err.message : String(err), error: true });
  } finally {
   setPending(undefined);
  }
 }

 return <section className="settings-box workspace-backup">
  <h2>工作区备份</h2>
  <p>备份主题、知识条目、会话归档状态、工作回顾和报告。模型连接和 Agent 原始会话需另行迁移。</p>
  <p>导入会补入缺失条目，已有条目会跳过。</p>
  <div className="settings-actions">
   <button type="button" className="button secondary" disabled={!!pending} onClick={() => void exportBackup()}>
    <Download size={15}/>{pending === 'export' ? '正在导出…' : '导出备份'}
   </button>
   <button type="button" className="button secondary" disabled={!!pending} onClick={() => fileInput.current?.click()}>
    <Upload size={15}/>{pending === 'import' ? '正在导入…' : '导入备份'}
   </button>
   <input ref={fileInput} type="file" accept=".json,application/json" hidden onChange={event => {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    if (file) void importBackup(file);
   }}/>
  </div>
  {feedback && <p className={feedback.error ? 'inline-error' : 'inline-note'} role={feedback.error ? 'alert' : 'status'}>{feedback.message}</p>}
 </section>;
}

type DesktopStartupState = 'unavailable' | 'off' | 'on' | 'blocked';

function readDesktopStartupState(response: unknown): DesktopStartupState {
 if (response !== null && typeof response === 'object' && 'state' in response) {
  const { state } = response;
  if (state === 'unavailable' || state === 'off' || state === 'on' || state === 'blocked') return state;
 }
 throw new Error('无法读取登录启动设置。');
}

function DesktopStartupSettings({ api }: { api: API }) {
 const [state, setState] = useState<DesktopStartupState>();
 const [error, setError] = useState('');
 const [saving, setSaving] = useState(false);

 useEffect(() => {
  const controller = new AbortController();
  api<unknown>('desktop-startup', undefined, controller.signal).then(readDesktopStartupState).then(value => {
   if (!controller.signal.aborted) setState(value);
  }).catch(err => {
   if (!controller.signal.aborted) setError(err instanceof Error ? err.message : String(err));
  });
  return () => controller.abort();
 }, [api]);

 const enabled = state === 'on' || state === 'blocked';

 async function toggle() {
  setSaving(true);
  setError('');
  try {
   const response = await api<unknown>('desktop-startup', { enabled: !enabled });
   setState(readDesktopStartupState(response));
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  } finally {
   setSaving(false);
  }
 }

 return <section className="settings-box desktop-startup">
  <div className="desktop-startup-row">
   <div>
    <h2 id="desktop-startup-title">开机自启动</h2>
    <p id="desktop-startup-description">{state==='unavailable' ? 'Windows 安装版支持登录后自动在托盘运行。' : '登录 Windows 后，让 Knooo 在系统托盘运行。'}</p>
   </div>
   <button
    type="button"
    role="switch"
    aria-checked={enabled}
    aria-labelledby="desktop-startup-title"
    aria-describedby={state === 'blocked' ? 'desktop-startup-description desktop-startup-blocked' : 'desktop-startup-description'}
    className="provider-switch"
    disabled={saving || state===undefined || state==='unavailable'}
    onClick={() => void toggle()}
   />
  </div>
  {state === 'blocked' && <p id="desktop-startup-blocked" role="status">Windows 已禁用此启动项，可在系统的「启动应用」设置中启用。</p>}
  {error && <p className="inline-error" role="alert">{error}</p>}
 </section>;
}

const reviewScopeOptions = [
 { days: 1, label: '今天' },
 { days: 3, label: '最近 3 天' },
 { days: 7, label: '最近 7 天' },
 { days: 30, label: '最近 30 天（推荐）' },
 { days: 90, label: '最近 90 天' },
 { days: 0, label: '全部历史' },
] as const;

type SpendingLimit = {
 period: UsageBudget['budgetPeriod'];
 currency: UsageBudget['budgetCurrency'];
 amount: string;
};

export function budgetSummary(budget: UsageBudget) {
 const period = budget.budgetPeriod === 'daily' ? '今日' : '本月';
 const spent = formatMoney(budget.spentAmount, budget.spentCurrency);
 const cap = budget.pending ? '待设置' : budget.budgetAmount ? formatMoney(budget.budgetAmount, budget.budgetCurrency) : '不限';
 return period + '已用 ' + spent + ' / ' + cap;
}

export function useTaskBudget(api: API, purpose: keyof UsageBudgets, budget?: UsageBudget) {
 const [draft, setDraft] = useState<SpendingLimit>();
 const limit = draft ?? {
  period: budget?.budgetPeriod ?? 'monthly',
  currency: budget?.budgetCurrency ?? 'CNY',
  amount: budget?.budgetAmount ? String(budget.budgetAmount) : '',
 };
 const amount = Number(limit.amount);
 const dirty = !!draft && !!budget && (budget.pending ? limit.amount !== '' :
  amount !== budget.budgetAmount || limit.currency !== budget.budgetCurrency || limit.period !== budget.budgetPeriod);
 async function save() {
  if (!dirty) return;
  if (!Number.isFinite(amount) || amount < 0 || amount > 1_000_000) {
   throw new Error('额度应在 0 到 1,000,000 之间，留空表示不限。');
  }
  await api('usage/settings', purpose === 'review'
   ? { budgetAmount:amount, budgetPeriod:limit.period, budgetCurrency:limit.currency }
   : { observerBudgetAmount:amount, observerBudgetPeriod:limit.period, observerBudgetCurrency:limit.currency });
  setDraft(undefined);
 }
 return {budget, purpose, limit, setDraft, dirty, save};
}

export function TaskBudgetFields({ edit, busy, onChange }: {
 edit: ReturnType<typeof useTaskBudget>; busy:boolean; onChange?:()=>void;
}) {
 const {budget, purpose, limit} = edit;
 const task = purpose === 'review' ? '工作回顾' : 'AI 记忆';
 if (!budget) return <p className="review-guard-note">暂未读取到{task}额度，请在用量页面检查。</p>;
 const tone = budget.pending ? 'yellow' : budget.health === 'red' || budget.health === 'yellow' ? budget.health : 'green';
 function change(value:SpendingLimit) {edit.setDraft(value);onChange?.();}
 return <div className="task-budget" role="group" aria-label={task+'费用额度'}>
  <div className="review-guard-col-head">
   <ShieldCheck size={14} aria-hidden="true"/>
   <h3>{task}额度</h3>
   <span className={`review-guard-meter-val tone-${tone}`}>{budgetSummary(budget)}</span>
  </div>
  {budget.budgetAmount > 0 && <div className="review-guard-meter" aria-hidden="true">
   <span className={`review-guard-meter-fill tone-${tone}`} style={{ transform:'scaleX('+Math.min(1,budget.percent/100)+')' }}/>
  </div>}
  <div className="review-guard-budget-controls">
   <div className="segments review-guard-period" role="group" aria-label={task+'额度周期'}>
    <button type="button" aria-pressed={limit.period === 'monthly'} disabled={busy} onClick={() => change({...limit,period:'monthly'})}>每月上限</button>
    <button type="button" aria-pressed={limit.period === 'daily'} disabled={busy} onClick={() => change({...limit,period:'daily'})}>每日上限</button>
   </div>
   <div className="budget-input-group">
    <select value={limit.currency} disabled={busy} aria-label={task+'额度币种'}
     onChange={e=>change({...limit,currency:e.target.value === 'USD' ? 'USD' : 'CNY'})}>
     <option value="CNY">¥ CNY</option>
     <option value="USD">$ USD</option>
    </select>
    <input type="number" min="0" max="1000000" step="any" placeholder={budget.pending?'请设置金额':'留空不限'} aria-label={task+'额度金额'} value={limit.amount} disabled={busy}
     onChange={e=>change({...limit,amount:e.target.value})}/>
   </div>
  </div>
  <div className="budget-presets" role="group" aria-label={task+'常用额度'}>
   {([
    {label:'¥5', amount:'5', currency:'CNY'},
    {label:'¥10', amount:'10', currency:'CNY'},
    {label:'¥30', amount:'30', currency:'CNY'},
    {label:'$5', amount:'5', currency:'USD'},
    {label:'不限', amount:budget.pending?'0':'', currency:limit.currency},
   ] satisfies (Omit<SpendingLimit,'period'> & {label:string})[]).map(({label,amount,currency})=>
    <button key={label} type="button" className="budget-preset-btn" disabled={busy}
     aria-pressed={(!budget.pending || edit.dirty) && Number(limit.amount) === Number(amount) && limit.currency === currency}
     onClick={()=>change({...limit,amount,currency})}>{label}</button>)}
  </div>
  <p className="review-guard-note">{budget.pending ? '请单独设置额度或选择不限，设置前暂停付费调用。' :
   budget.exceeded && !budget.free ? '额度已用完，'+task+'的付费调用已暂停。' : '达到上限后仅暂停'+task+'的付费调用。'}{budget.unknown>0 && ' 另有 '+budget.unknown+' 次请求费用未知。'}</p>
 </div>;
}

function AutomaticReviewSettings({ profiles, api, demo, saved, loadError, onSaved, budget, budgetChanged, close, manage }: {
 profiles:Profile[]; api:API; demo:boolean; saved?:ReviewSettings; loadError:string;
 onSaved:(s:ReviewSettings)=>void; budget?:UsageBudget; budgetChanged?:()=>void;close?:()=>void;manage?:()=>void;
}) {
 const [selected,setSelected] = useState('');
 const [model,setModel] = useState('');
 const [maxAgeDays,setMaxAgeDays] = useState(30);
 const [busy,setBusy] = useState(false);
 const [error,setError] = useState('');
 const [status,setStatus] = useState('');
 const edit = useTaskBudget(api,'review',budget);
 const savedId = saved?.connectionId;
 const savedModel = saved?.model ?? '';
 const savedDays = saved?.maxAgeDays;
 const windowError = saved?.settingsError;

 useEffect(()=>{
  setSelected(savedId ?? '');
  setModel(savedModel);
  setMaxAgeDays(windowError ? 30 : savedId ? savedDays ?? 0 : savedDays || 30);
 },[savedId,savedModel,savedDays,windowError]);

 const chosen = profiles.find(p=>p.id===selected);
 const choices = chosen ? selectedModels(chosen) : [];
 const savedProfile = profiles.find(p=>p.id===savedId);
 const available = !!chosen?.ready && !chosen.disabled && !!chosen.model;
 const validChoice = !model || choices.some(m=>m.id===model);
 const active = !!savedProfile?.ready && !savedProfile.disabled && !!savedProfile.model &&
  (!savedModel || selectedModels(savedProfile).some(m=>m.id===savedModel));
 const blocked = !!budget && !budget.free && (budget.exceeded || budget.pending);
 const statusLabel = windowError ? '配置异常' : !savedId ? '未启用' : !active ? '模型不可用' : blocked ? '额度暂停' : '已启用';
 const statusKind = windowError || savedId && (!active || blocked) ? 'needs-key' : active ? 'ready' : 'disabled';
 const settingChanged = !!windowError || selected!==savedId || model!==savedModel || (!!selected && maxAgeDays!==savedDays);
 const disabled = busy || demo || !saved;
 const canSave = !disabled && (settingChanged || edit.dirty) && (!settingChanged || !selected || (available && validChoice));

 async function save(event:FormEvent) {
  event.preventDefault();
  if (!canSave) return;
  setBusy(true);setError('');setStatus('');
  let applied=false;
  try {
   if (edit.dirty) {
    await edit.save();
    applied=true;
   }
   if (settingChanged) {
    const next = await api<ReviewSettings>('review-settings',{connectionId:selected,model,maxAgeDays});
    onSaved(next);
   }
   setStatus(!settingChanged ? '工作回顾额度已保存。' : selected ? '工作回顾设置已保存。' : '自动工作回顾已关闭。');
   budgetChanged?.();
   close?.();
  } catch (err) {
   if (applied) budgetChanged?.();
   setError((applied?'工作回顾额度已保存，模型设置未保存。':'') + (err instanceof Error ? err.message : String(err)));
  } finally {
   setBusy(false);
  }
 }

 const displayError = error || windowError || loadError;
 return <form className="settings-box review-guard-panel" aria-busy={busy} onSubmit={save}>
  <div className="review-guard-head">
   <div className="review-guard-title"><h2>{close?'工作回顾设置':'工作回顾'}</h2></div>
   <span className="provider-status-pill" data-status={statusKind}><span className="provider-status-dot" aria-hidden="true"/>{statusLabel}</span>
   {close&&<button type="button" className="icon-button" aria-label="关闭工作回顾设置" disabled={busy} onClick={close}><X size={17}/></button>}
  </div>
  <div className="review-guard-grid">
   <div className="review-guard-col">
    <div className="review-guard-col-head"><Cpu size={14} aria-hidden="true"/><h3>自动回顾模型</h3></div>
    <label className="review-guard-field">
     <span>回顾供应商</span>
     <select aria-label="回顾供应商" value={selected} disabled={disabled} onChange={e=>{setSelected(e.target.value);setModel(e.target.value===savedId?savedModel:'');setStatus('');}}>
      <option value="">关闭自动回顾</option>
      {selected && !chosen && <option value={selected}>原供应商已删除</option>}
      {profiles.filter(p=>!p.disabled||p.id===selected).map(p=><option key={p.id} value={p.id}>
       {p.name}{p.disabled?'（已停用）':!p.ready?'（待填密钥）':!p.model?'（未选模型）':''}
      </option>)}
     </select>
    </label>
    {chosen && <label className="review-guard-field">
     <span>回顾模型</span>
     <select aria-label="回顾模型" value={model} disabled={disabled||!available} onChange={e=>{setModel(e.target.value);setStatus('');}}>
      <option value="">跟随供应商默认{chosen.model && '（'+chosen.model+'）'}</option>
      {!validChoice && <option value={model}>{model}（已移除）</option>}
      {choices.map(m=><option key={m.id} value={m.id}>{m.id}</option>)}
     </select>
    </label>}
    <label className="review-guard-field">
     <span>自动提炼范围</span>
     <select value={maxAgeDays} disabled={disabled||!selected} aria-label="自动提炼范围" onChange={e=>{setMaxAgeDays(Number(e.target.value));setStatus('');}}>
      {reviewScopeOptions.map(option => <option key={option.days} value={option.days}>{option.label}</option>)}
     </select>
    </label>
    <p className="review-guard-note">静默 2 小时后增量提炼。{selected && maxAgeDays===1 && '含昨晚跨日会话。'}变更回顾模型不会修改供应商默认模型或 AI 记忆。</p>
   </div>
   <div className="review-guard-col"><TaskBudgetFields edit={edit} busy={disabled} onChange={()=>setStatus('')}/></div>
  </div>
  {selected && (!available || !validChoice) && <p className="provider-hint">{!validChoice?'原回顾模型已不在供应商的已选模型中，请重新选择。':'请选用已启用的供应商并补全默认模型和所需密钥。'}</p>}
  {displayError && <p className="inline-error" role="alert">{displayError}</p>}
  {status && <p className="inline-note" role="status"><Check size={15}/>{status}</p>}
  <div className="review-guard-foot">
   {manage?<button className="button text-button" type="button" disabled={busy} onClick={manage}>管理供应商<ChevronRight size={14}/></button>:
   <span className="review-guard-trust"><Lock size={13} aria-hidden="true"/>密钥仅加密存于本机</span>}
   <button type="submit" className="button primary" disabled={!canSave}>
    {busy ? <EagleMark flying/> : <Save size={15}/>} {selected && !savedId ? '启用自动回顾' : '保存设置'}
   </button>
  </div>
 </form>;
}

function ProviderDirectory({
 connections,
 onChoose,
 onToggleImport,
 importPanel,
 discoveredCount = 0,
 onClose,
 disabled,
 title = '添加供应商',
}: {
 connections: Connections;
 onChoose: (profile: Profile, apiKey?: string) => void;
 onToggleImport?: () => void;
 importPanel?: ReactNode;
 discoveredCount?: number;
 onClose?: () => void;
 disabled?: boolean;
 title?: string;
}) {
 const [query, setQuery] = useState('');
 const [pasted, setPasted] = useState<QuickInputAction | null>(null);
 const inputRef = useRef<HTMLInputElement>(null);
 const groups = useMemo(() => buildDirectoryGroups(connections), [connections]);
 const quickAction = pasted ?? analyzeQuickInput(query, connections);
 const search = query.trim().toLowerCase();
 const words = search.split(/\s+/);
 const filteredGroups = !search || quickAction ? groups : groups
  .map(group => ({
   ...group,
   choices: group.choices.filter(choice => words.every(word => `${group.name} ${choice.keywords}`.toLowerCase().includes(word))),
  }))
  .filter(group => group.choices.length > 0);
 const compatible = connections.presets.find(preset => preset.id === 'compatible');
 const keyForTemplate = quickAction?.kind === 'key' ? quickAction.apiKey : undefined;

 function addCustom() {
  if (!compatible) return;
  if (quickAction?.kind === 'url') {
   const { profile, apiKey } = quickAction;
   if (profile.preset === 'gateway') {
    onChoose(profile, apiKey);
   } else {
    onChoose({ ...profile, preset: 'compatible', icon: resolveIcon(profile), apiProtocol: resolveProtocol(profile) }, apiKey);
   }
   return;
  }
  onChoose(emptyProfile({ ...compatible, name: '' }), keyForTemplate);
 }

 function clearSearch() {
  setQuery('');
  setPasted(null);
 }

 return <section className="provider-directory" aria-label={title}>
  <div className="provider-directory-bar">
   <h2>{title}</h2>
   <div className="provider-directory-tools">
    <div className="provider-quick-input">
     <Search size={15} aria-hidden="true"/>
     <input
      ref={inputRef}
      type={quickAction?.apiKey && !pasted ? 'password' : 'text'}
      value={query}
      autoComplete="off"
      spellCheck={false}
      disabled={disabled || !!importPanel}
      onChange={e => { setPasted(null); setQuery(e.target.value); }}
      onPaste={e => {
       const action = analyzeQuickInput(e.clipboardData.getData('text'), connections);
       if (!action) return;
       e.preventDefault();
       setQuery('');
       setPasted(action);
      }}
      onKeyDown={e => {
       if (e.nativeEvent.isComposing) return;
       if (e.key === 'Escape') clearSearch();
       if (e.key === 'Enter' && quickAction) onChoose(quickAction.profile, quickAction.apiKey);
      }}
      placeholder="查找供应商，或粘贴地址、密钥"
      aria-label="查找供应商，或粘贴 API 地址或密钥"
     />
     {(query || pasted) && <button type="button" className="provider-clear-btn" disabled={disabled} aria-label="清空搜索" onClick={() => {
      clearSearch();
      inputRef.current?.focus();
     }}><X size={14}/></button>}
    </div>
    {compatible && <button type="button" className="button text-button provider-directory-custom" disabled={disabled} onClick={addCustom}>
     <Plus size={14}/>自定义供应商
    </button>}
    {onToggleImport && <button type="button" className="button text-button" disabled={disabled} aria-expanded={!!importPanel} onClick={onToggleImport}>
     {importPanel ? '返回目录' : discoveredCount > 0 ? `导入（${discoveredCount}）` : '导入…'}
    </button>}
    {onClose && <button type="button" className="button text-button" disabled={disabled} onClick={onClose}>关闭</button>}
   </div>
  </div>

  {importPanel || <>
   {quickAction && <div className="provider-quick-banner" role="status">
    <Sparkles size={16} aria-hidden="true"/>
    <div>
     <strong>{quickAction.label}</strong>
     <small>{quickAction.detail}{quickAction.kind === 'url' && quickAction.apiKey ? ' · 已提取 API 密钥' : ''}</small>
    </div>
    <button type="button" className="button primary" disabled={disabled} onClick={() => onChoose(quickAction.profile, quickAction.apiKey)}>
     立即配置
    </button>
   </div>}

   {filteredGroups.length > 0 ? <div className="provider-directory-groups">
    {filteredGroups.map(group => <section key={group.id} className="provider-dir-group" aria-labelledby={`provider-dir-${group.id}`}>
     <div className="provider-dir-group-head">
      <h3 id={`provider-dir-${group.id}`}>{group.name}</h3>
      <span>{group.hint}</span>
     </div>
     <div className="provider-dir-grid">
      {group.choices.map(choice => {
       const configured = matchesConfiguredChoice(choice.profile, connections.profiles);
       return <button key={choice.key} type="button" className="provider-dir-tile" disabled={disabled}
        title={choice.profile.subscription ? `通过 Magpie 使用 ${choice.profile.name} 订阅` : choice.profile.baseUrl || choice.profile.name}
        onClick={() => onChoose(choice.profile, choice.profile.subscription ? undefined : keyForTemplate)}>
        <ConnectionIcon id={resolveIcon(choice.profile)} size={20}/>
        <span className="provider-dir-name">{choice.profile.name}</span>
        {configured && <span className="provider-configured-dot" title="已添加" aria-label="已添加"/>}
       </button>;
      })}
     </div>
    </section>)}
   </div> : <p className="provider-empty-inline" role="status">没有匹配的供应商。可尝试其他关键词，或添加自定义供应商。</p>}
  </>}
 </section>;
}

export function ModelSettings({
 connections,
 api,
 onChange,
 demo,
 reviewConnectionId = '',
 budget,
 children,
}: {
 connections: Connections;
 api: API;
 onChange: () => Promise<void>;
 demo: boolean;
 reviewConnectionId?: string;
 budget?: UsageBudgets;
 children?: ReactNode;
}) {
 const [draft, setDraft] = useState<Profile>();
 const [switchingTemplate, setSwitchingTemplate] = useState(false);
 const [showDirectory, setShowDirectory] = useState(true);
 const [showImport, setShowImport] = useState(false);
 const [rosterQuery, setRosterQuery] = useState('');
 const [key, setKey] = useState('');
 const [showKey, setShowKey] = useState(false);
 const [clearKey, setClearKey] = useState(false);
 const [models, setModels] = useState<Model[]>([]);
 const [tests, setTests] = useState<Partial<Record<APIProtocol, EndpointTest>>>({});
 const [pending, setPending] = useState<'' | 'save' | 'models' | 'test' | 'remove' | 'import' | 'toggle'>('');
 const [togglingId, setTogglingId] = useState('');
 const [error, setError] = useState('');
 const [status, setStatus] = useState('');
 const [confirmDelete, setConfirmDelete] = useState(false);
 const [discovery, setDiscovery] = useState<Discovery>({ kind: 'loading' });
 const [scan, setScan] = useState(0);

 const savedProfiles = connections.profiles;

 useEffect(() => {
  if (demo) return;
  const controller = new AbortController();
  api<DiscoveredConnection[]>('connections/discovery', undefined, controller.signal).then(items => {
   if (!controller.signal.aborted) setDiscovery({ kind: 'ready', items });
  }).catch((err: unknown) => {
   if (!controller.signal.aborted) {
    setDiscovery({ kind: 'error', message: err instanceof Error ? err.message : String(err) });
   }
  });
  return () => controller.abort();
 }, [api, demo, scan, savedProfiles]);

 function clearFeedback() { setError(''); setStatus(''); }

 function refreshDiscovery() {
  setDiscovery({ kind: 'loading' });
  setScan(value => value + 1);
 }

 function openEditor(profile: Profile, initialKey = '') {
  setDraft(profile);
  setTests({});
  setSwitchingTemplate(false);
  setShowImport(false);
  setKey(initialKey);
  setShowKey(false);
  setClearKey(false);
  setModels([]);
  setConfirmDelete(false);
  clearFeedback();
 }

 function closeEditor(keepStatus = false) {
  setDraft(undefined);
  setSwitchingTemplate(false);
  setKey('');
  setShowKey(false);
  setClearKey(false);
  setModels([]);
  setConfirmDelete(false);
  setError('');
  if (!keepStatus) setStatus('');
 }

 async function toggleProvider(profile: Profile) {
  if (demo || pending) return;
  setPending('toggle');
  setTogglingId(profile.id);
  clearFeedback();
  try {
   const nextDisabled = !profile.disabled;
   await api<Profile>('connections', { ...profile, disabled: nextDisabled });
   await onChange();
   setStatus(nextDisabled ? `已停用 ${profile.name}` : `已启用 ${profile.name}`);
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  } finally {
   setPending('');
   setTogglingId('');
  }
 }

 async function importConnection(id: string) {
  setPending('import');
  clearFeedback();
  try {
   const profile = await api<Profile>('connections/discovery', { id });
   await onChange();
   setStatus(`已导入 ${profile.name}`);
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
   refreshDiscovery();
  } finally {
   setPending('');
  }
 }

 async function importAllDiscovered(items: DiscoveredConnection[]) {
  if (!items.length) return;
  setPending('import');
  clearFeedback();
  let imported = 0;
  try {
   for (const item of items) {
    await api<Profile>('connections/discovery', { id: item.id });
    imported++;
   }
   await onChange();
   setShowImport(false);
   setStatus(`已导入 ${imported} 个本机配置`);
  } catch (err) {
   await onChange();
   setError(err instanceof Error ? err.message : String(err));
   refreshDiscovery();
  } finally {
   setPending('');
  }
 }

 async function save(event: FormEvent) {
  event.preventDefault();
  if (!draft) return;
  setPending('save');
  clearFeedback();
  try {
   const profile = await api<Profile>('connections', { ...draft, apiKey: key, clearKey });
   setDraft(profile);
   setKey('');
   setClearKey(false);
   await onChange();
   setStatus(`已保存 ${profile.name}`);
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  } finally {
   setPending('');
  }
 }

 async function testEndpoint(protocol: APIProtocol, address: string) {
  if (!draft || pending || demo || clearKey || !draft.model.trim() || !address.trim()) return;
  const endpoint = withEndpoint(draft, protocol, address, true);
  setPending('test');
  setTests(previous => ({ ...previous, [protocol]: { kind: 'pending' } }));
  clearFeedback();
  const started = performance.now();
  try {
   await api('models', { ...endpoint, otherEndpoints: undefined, selectedModels: undefined, apiKey: key, test: true });
   const ms = Math.round(performance.now() - started);
   setTests(previous => ({ ...previous, [protocol]: { kind: 'success', ms } }));
  } catch (err) {
   const message = err instanceof Error ? err.message : String(err);
   setTests(previous => ({ ...previous, [protocol]: { kind: 'error', message } }));
  } finally {
   setPending('');
  }
 }

 async function readModels() {
  if (!draft || pending || demo || clearKey) return;
  setPending('models');
  clearFeedback();
  try {
   const next = await api<Model[]>('models', { ...draft, otherEndpoints: undefined, selectedModels: undefined, apiKey: key });
   setModels(next);
   const current = selectedModels(draft);
   const byId = new Map(next.map(item => [item.id, item]));
   const selected = !current.length && next.length === 1 ? next : current.map(item => byId.get(item.id) ?? item);
   setDraft({ ...draft, catalogSize: next.length, selectedModels: selected, model: draft.model || selected[0]?.id || '' });
   if (draft.subscription && !next.length) {
    setStatus(`未找到 ${serviceDisplayName(draft, connections)} 的模型，请在 Magpie 中登录并启用该订阅后重新读取。`);
   } else {
    setStatus(next.length ? `模型目录可访问，已读取 ${next.length} 个模型` : '模型目录可访问。可手动填写模型 ID 后测试连接。');
   }
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  } finally {
   setPending('');
  }
 }

 async function remove() {
  if (!draft?.id) return;
  setPending('remove');
  clearFeedback();
  try {
   const name = draft.name;
   await api('connections', { id: draft.id, remove: true });
   await onChange();
   closeEditor(true);
   setStatus(`已移除 ${name}`);
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  } finally {
   setPending('');
  }
 }

 const discoveredItems = discovery.kind === 'ready' ? discovery.items : [];
 const matchesRoster = (profile: Profile) => {
  const q = rosterQuery.trim().toLowerCase();
  if (!q) return true;
  const addresses = endpointAddresses(profile);
  return profile.name.toLowerCase().includes(q) || selectedModels(profile).some(item => item.id.toLowerCase().includes(q)) ||
   endpointProtocols.some(option => addresses[option] &&
    (addresses[option].toLowerCase().includes(q) || protocolLabels[option].toLowerCase().includes(q)));
 };

 const visibleProfiles = savedProfiles.filter(matchesRoster);

 // Detail / Editor view
 if (draft) {
  const gateway = draft.preset === 'gateway';
  const serviceName = serviceDisplayName(draft, connections);
  const protocol = resolveProtocol(draft);
  const addresses = endpointAddresses(draft);
  const saved = savedProfiles.find(profile => profile.id === draft.id);
  const savedAddresses = saved && endpointAddresses(saved);
  const needsNewKey = draft.hasKey && !key && !clearKey && endpointProtocols.some(option =>
   addresses[option] && addresses[option] !== savedAddresses?.[option]);
  const currentStatus = draft.id ? providerStatus(draft) : null;

  return <section className="provider-shell" aria-label={draft.id ? `配置 ${draft.name}` : '新建供应商'}>
   <div className="provider-breadcrumb">
    <button type="button" className="button secondary provider-back-btn" disabled={!!pending} onClick={() => closeEditor()}>
     <ArrowLeft size={15}/>供应商
    </button>
    <span className="provider-breadcrumb-sep" aria-hidden="true">/</span>
    <span className="provider-breadcrumb-current">{draft.id ? (draft.name || '编辑供应商') : `新建 · ${serviceName}`}</span>
    <div className="provider-breadcrumb-actions">
     {currentStatus && <span className="provider-status" data-status={currentStatus.kind}>
      <span className="provider-status-dot" aria-hidden="true"/>
      <span>{currentStatus.label}</span>
     </span>}
     <button type="button" className="button text-button" disabled={!!pending} onClick={() => setSwitchingTemplate(v => !v)}>
      {switchingTemplate ? '返回表单' : '更换服务模板'}
     </button>
    </div>
   </div>

   {demo && <p className="inline-note">演示工作区可预览配置表单，正式工作区支持保存、加密密钥和连通测试。</p>}

   {switchingTemplate ? <div className="settings-box provider-editor-card">
    <ProviderDirectory
     connections={connections}
     title="更换服务模板"
     onClose={() => setSwitchingTemplate(false)}
     onChoose={(next, pastedKey) => {
      const sameConnection = draft.preset === next.preset && draft.baseUrl === next.baseUrl && draft.subscription === next.subscription && protocol === resolveProtocol(next);
      setDraft({
       ...next,
       id: draft.id,
       disabled: draft.disabled,
       hasKey: sameConnection ? draft.hasKey : undefined,
       reasoningEffort: draft.reasoningEffort,
       inputBudget: draft.inputBudget,
       outputBudget: draft.outputBudget,
      });
      setKey(pastedKey ?? (sameConnection ? key : ''));
      if (!sameConnection || pastedKey) setClearKey(false);
      setSwitchingTemplate(false);
      setModels([]);
      setTests({});
      clearFeedback();
     }}
    />
   </div> : <form className="settings-box provider-editor-card" onSubmit={save}>
    <fieldset disabled={!!pending}>
     <div className="provider-editor-hero">
      <ConnectionIcon id={resolveIcon(draft)} size={20}/>
      <div className="provider-editor-hero-copy">
       <h2>{draft.name.trim() || serviceName}</h2>
       <p>{serviceName} · {providerCategoryLabel(draft)}</p>
      </div>
      {draft.id && !demo && <label className="provider-editor-switch">
       <span>{draft.disabled ? '已停用' : '已启用'}</span>
       <button
        type="button"
        role="switch"
        aria-checked={!draft.disabled}
        aria-label={draft.disabled ? '启用供应商' : '停用供应商'}
        className="provider-switch"
        onClick={() => { setDraft({ ...draft, disabled: !draft.disabled }); clearFeedback(); }}
       />
      </label>}
     </div>

     <div className="provider-form-section">
      <h3>基础连接</h3>
      {draft.subscription && <p className="provider-subscription-note">在 Magpie 中登录 {serviceName} 并启用模型，再点击「读取模型」。如果本机网关开启了鉴权，请填写网关密钥。</p>}
      {draft.preset === 'vertexai' && <p className="provider-subscription-note">使用 Vertex AI 快速模式的 API 密钥，并填写已开通的 Gemini 模型 ID。</p>}
      <div className="connection-fields">
       <label>供应商名称
        <input autoFocus required maxLength={60} placeholder="输入供应商名称" value={draft.name} onChange={e => setDraft({ ...draft, name: e.target.value })}/>
       </label>
       <div className="provider-field-block">
        <div className="provider-field-label-row">
         <label htmlFor="provider-api-key">{gateway ? '网关密钥（可选）' : 'API 密钥'}</label>
         {draft.hasKey && !clearKey && !needsNewKey && <span className="provider-key-badge">已加密保存在本机</span>}
        </div>
        <div className="provider-secret-field">
         <input
          id="provider-api-key"
          type={showKey ? 'text' : 'password'}
          autoComplete="off"
          maxLength={4096}
          placeholder={needsNewKey ? '新增或更改端点后，请重新填写密钥' : draft.hasKey ? '已保存，留空将沿用现有密钥' : gateway ? '本机网关未开启鉴权时可留空' : '输入供应商提供的 API 密钥'}
          value={key}
          disabled={clearKey}
          onChange={e => { setKey(e.target.value); setDraft({ ...draft, catalogSize: undefined }); setModels([]); setTests({}); clearFeedback(); }}
         />
         <button type="button" className="icon-button" aria-label={showKey ? '隐藏密钥' : '显示密钥'} onClick={() => setShowKey(v => !v)}>
          {showKey ? <EyeOff size={15}/> : <Eye size={15}/>}
         </button>
        </div>
        {draft.id && draft.hasKey && <label className="connection-clear-key">
         <input type="checkbox" checked={clearKey} onChange={e => { setClearKey(e.target.checked); setDraft({ ...draft, catalogSize: undefined }); setModels([]); setTests({}); clearFeedback(); }}/>
         保存时清除已存密钥
        </label>}
       </div>
      </div>
      <ProviderIconPicker profile={draft} connections={connections} onChange={iconOverride => setDraft({ ...draft, iconOverride })}/>
     </div>

     <div className="provider-form-section">
      <h3>API 端点</h3>
      <div className="provider-endpoints" role="group" aria-label="API 端点">
       <div className="provider-endpoint-head" aria-hidden="true">
        <span>默认</span><span>协议与请求路径</span><span>API 基础地址</span><span>连通性</span>
       </div>
       {endpointProtocols.map(option => {
        const active = option === protocol;
        const address = addresses[option] ?? '';
        const label = protocolLabels[option];
        const result = tests[option];
        const path = endpointPaths[option].replace('{model}', draft.model.trim().replace(/^models\//, '') || '{model}');
        return <div className="provider-endpoint-row" key={option} data-active={active}>
         <input type="radio" name="default-endpoint" aria-label={`默认端点：${label}`} checked={active} disabled={!active && !address.trim()}
          onChange={() => {
           setDraft(withEndpoint(draft, option, address, true));
           setModels([]);
           clearFeedback();
          }}/>
         <label className="provider-endpoint-label" htmlFor={`endpoint-${option}`}>
          <span>{label}</span>
          <code title={path}>{path}</code>
         </label>
         <div className="provider-endpoint-address">
          <input
           id={`endpoint-${option}`}
           aria-label={`${label} 地址`}
           type="url"
           autoComplete="off"
           spellCheck={false}
           required={active}
           maxLength={500}
           placeholder={active ? (gateway ? 'http://127.0.0.1:3425/v1' : 'https://api.example.com/v1') : '可选，留空停用'}
           value={address}
           onChange={e => {
            setDraft(withEndpoint(draft, option, e.target.value));
            if (active) setModels([]);
            setTests(previous => ({ ...previous, [option]: undefined }));
            clearFeedback();
           }}
           onBlur={() => {
            if (!active || draft.id || draft.name.trim() || !URL.canParse(address)) return;
            const url = new URL(address);
            if (url.host) setDraft({ ...draft, name: gateway ? `本机网关 · ${url.host}` : url.host });
           }}
          />
          {!active && !address && draft.baseUrl.trim() && <button type="button" className="button text-button" aria-label={`${label} 复用默认地址`}
           onClick={() => { setDraft(withEndpoint(draft, option, draft.baseUrl)); clearFeedback(); }}>复用地址</button>}
         </div>
         <button type="button" className="button secondary provider-endpoint-test" aria-label={`测试 ${label}`}
          disabled={demo || clearKey || !address.trim() || !draft.model.trim()}
          onClick={() => void testEndpoint(option, address)}>
          {result?.kind === 'pending' ? <EagleMark flying/> : <Plug size={14}/>}
          {result?.kind === 'pending' ? '测试中' : '测试'}
         </button>
         {result && result.kind !== 'pending' && <span className={`provider-test-result is-${result.kind}`} role="status">
          {result.kind === 'success' ? `测试通过 · ${result.ms} ms` : result.message}
         </span>}
        </div>;
       })}
      </div>
      <p className="provider-hint">
       {draft.model ? '测试使用默认模型，可能产生费用。' : '选择或添加模型后即可测试。'}
       {gateway ? '本机 HTTP 回环地址支持免密钥连接。' : draft.preset === 'compatible' ? '支持 HTTPS 和本机 HTTP 地址，如 http://127.0.0.1:8788/v1。' : ''}
      </p>
     </div>

     <div className="provider-form-section provider-model-section">
      <h3>模型</h3>
      <ModelCatalog
       catalog={models}
       selected={selectedModels(draft)}
       value={draft.model}
       disabled={!!pending}
       editor={{
        canRead: !demo && !clearKey && !!draft.baseUrl.trim(),
        loading: pending === 'models',
        onRead: () => void readModels(),
        budget: budget ? <div className="model-spend">
         <strong>工作回顾　{budgetSummary(budget.review)}</strong>
         <strong>AI 记忆　{budgetSummary(budget.observer)}</strong>
         <p className="provider-hint">两项额度分别计算。可在供应商列表下方或用量页面调整。</p>
        </div> : <p className="provider-hint">暂未读取到费用额度。</p>,
       }}
       onChange={(selectedModels, model) => {
        if (model !== draft.model) setTests({});
        setDraft({ ...draft, selectedModels, model });
        clearFeedback();
       }}
      />
     </div>

     <details className="provider-form-section provider-advanced">
      <summary>计费方式与思考等级</summary>
      <div className="provider-field-block">
       <span className="provider-field-label">计费与接入模式</span>
       <div className="provider-protocol-bar" role="group" aria-label="计费与接入模式">
        {billingModeOptions.map(option => {
         const activeMode = billingBadgeInfo(draft).kind;
         return <button
          key={option.id}
          type="button"
          aria-pressed={activeMode === option.id}
          onClick={() => { setDraft({ ...draft, billingMode: option.id }); clearFeedback(); }}
         >{option.label}</button>;
        })}
       </div>
       {draft.billingMode === 'subscription' && <div className="provider-plan-row">
        <label>
         <span>套餐名称</span>
         <input value={draft.planName ?? ''} placeholder="如包月套餐 / 中转月卡" onChange={e => setDraft({ ...draft, planName: e.target.value })}/>
        </label>
        <label>
         <span>月费参考（可选）</span>
         <div className="budget-input-group">
          <select aria-label="套餐币种" value={draft.planCurrency ?? 'CNY'} onChange={e => setDraft({ ...draft, planCurrency: e.target.value as 'CNY' | 'USD' })}>
           <option value="CNY">¥ CNY</option>
           <option value="USD">$ USD</option>
          </select>
          <input type="number" min="0" max="1000000" step="1" placeholder="0" value={draft.planPrice ? String(draft.planPrice) : ''} onChange={e => setDraft({ ...draft, planPrice: e.target.value ? Number(e.target.value) : 0 })}/>
         </div>
        </label>
       </div>}
       <p className="provider-hint">
        {billingModeOptions.find(opt => opt.id === billingBadgeInfo(draft).kind)?.hint}
       </p>
      </div>

      <div className="provider-field-block">
       <span className="provider-field-label">思考等级（Reasoning Effort）</span>
       <div className="provider-protocol-bar" role="group" aria-label="模型思考等级">
        {reasoningOptions.map(option => <button
         key={option.id || 'default'}
         type="button"
         aria-pressed={(draft.reasoningEffort ?? '') === option.id}
         onClick={() => { setDraft({ ...draft, reasoningEffort: option.id }); setTests({}); clearFeedback(); }}
        >{option.label}</button>)}
       </div>
       <p className="provider-hint">
        控制推理模型的思考深度与 Token 开销。日常提炼选「关闭」或「低」更省 Token；选「默认」则不传参数，交由模型或网关决定。
       </p>
      </div>

     </details>
    </fieldset>

    {error && <p className="inline-error provider-feedback" role="alert">{error}</p>}
    {status && <p className="inline-note provider-feedback" role="status"><Check size={15}/>{status}</p>}

    <div className="provider-editor-footer">
     <button type="submit" className="button primary" disabled={demo || !!pending}>
      {pending === 'save' ? <EagleMark flying/> : <Save size={15}/>} {pending === 'save' ? '正在保存…' : '保存配置'}
     </button>
     <button type="button" className="button secondary" disabled={!!pending} onClick={() => closeEditor()}>
      返回列表
     </button>
     {draft.id && <button type="button" className="button text-button delete-connection" disabled={!!pending} onClick={() => confirmDelete ? void remove() : setConfirmDelete(true)}>
      {pending === 'remove' ? <EagleMark flying/> : <Trash2 size={15}/>} {pending === 'remove' ? '正在移除…' : confirmDelete ? '再次点击确认移除' : '移除供应商'}
     </button>}
    </div>
   </form>}
  </section>;
 }

 const directoryOpen = showDirectory || savedProfiles.length === 0;
 return <section className="provider-shell provider-overview" aria-labelledby="providers-heading">
  <h1 id="providers-heading" className="visually-hidden">供应商</h1>
  {error && <p className="inline-error provider-feedback" role="alert">{error}</p>}
  {status && <p className="inline-note provider-feedback" role="status"><Check size={15}/>{status}</p>}

  {savedProfiles.length > 0 && <section className="provider-roster-block" aria-labelledby="provider-roster-title">
   <div className="provider-toolbar">
    <h2 id="provider-roster-title">已添加的供应商</h2>
    {demo && <span className="provider-preview-note">演示配置，仅供预览</span>}
    {(savedProfiles.length > 3 || rosterQuery) && <div className="provider-search">
     <Search size={15} aria-hidden="true"/>
     <input
      value={rosterQuery}
      onChange={e => setRosterQuery(e.target.value)}
      placeholder="查找名称、地址或模型"
      aria-label="查找已保存的供应商"
     />
     {rosterQuery && <button type="button" className="provider-clear-btn" aria-label="清空查找" onClick={() => setRosterQuery('')}><X size={13}/></button>}
    </div>}
    {!directoryOpen && <button type="button" className="button text-button" disabled={!!pending || !connections.presets.length}
     onClick={() => { setShowDirectory(true); clearFeedback(); }}>
     <CirclePlus size={15}/>添加供应商
    </button>}
   </div>

   {visibleProfiles.length > 0 ? <ul className="provider-roster">
    {visibleProfiles.map(profile => {
     const state = providerStatus(profile);
     const billing = billingBadgeInfo(profile);
     const reasoning = reasoningBadgeLabel(profile.reasoningEffort);
     const keyLabel = profile.hasKey ? profile.keyHint || '已存密钥'
      : profile.subscription ? 'Magpie' : profile.preset === 'gateway' ? '未设密钥' : '待填密钥';
     const modelCount = selectedModels(profile).length;
     const endpointCount = 1 + Object.keys(profile.otherEndpoints ?? {}).length;
     return <li key={profile.id} className="provider-row" data-disabled={!!profile.disabled}>
      <button type="button" className="provider-row-main" aria-label={`配置 ${profile.name}`} disabled={!!pending} onClick={() => openEditor(profile)}>
       <ConnectionIcon id={resolveIcon(profile)} size={24}/>
       <span className="provider-row-copy">
        <span className="provider-row-title">
         <strong title={profile.name}>{profile.name}</strong>
         {profile.disabled && <span className="provider-tag">已关闭</span>}
         {state.kind === 'needs-model' && <span className="provider-tag">待设模型</span>}
         <span className={`provider-billing-pill is-${billing.kind}`}>{billing.label}</span>
         {endpointCount > 1 && <span className="provider-tag">{endpointCount} 个端点 · 默认 {protocolLabels[resolveProtocol(profile)]}</span>}
         {reviewConnectionId === profile.id && <span className="provider-tag is-accent">工作回顾</span>}
         {budget?.observer.connectionId === profile.id && <span className="provider-tag is-accent">AI 记忆</span>}
         {budget?.observer.connectionId === profile.id && <span className="provider-tag is-accent">AI 记忆</span>}
         {reasoning && <span className="provider-tag">{reasoning}</span>}
        </span>
        <small className="provider-row-sub" title={profile.baseUrl}>
         {displayEndpoint(profile.baseUrl)}
         <span> · {modelCount} 个已选模型</span>
         {profile.model && <span> · {profile.model}</span>}
        </small>
       </span>
      </button>
      <div className="provider-row-right">
       <span className="provider-status provider-row-key" data-status={state.kind} title={state.label}>
        <span className="provider-status-dot" aria-hidden="true"/>
        {keyLabel}
       </span>
       <button
        type="button"
        role="switch"
        aria-checked={!profile.disabled}
        aria-label={`${profile.disabled ? '启用' : '停用'} ${profile.name}`}
        title={demo ? '演示模式不可修改' : undefined}
        className="provider-switch"
        disabled={demo || !!pending}
        onClick={() => void toggleProvider(profile)}
       >
        {togglingId === profile.id && <span className="visually-hidden">正在更新</span>}
       </button>
       <button type="button" className="icon-button provider-row-chevron" aria-label={`打开 ${profile.name} 配置`} disabled={!!pending} onClick={() => openEditor(profile)}>
        <ChevronRight size={13}/>
       </button>
      </div>
     </li>;
    })}
   </ul> : <p className="provider-empty-inline" role="status">没有匹配的已保存供应商。</p>}
  </section>}

  {directoryOpen && <ProviderDirectory
   connections={connections}
   disabled={!!pending}
   discoveredCount={discoveredItems.length}
   onClose={savedProfiles.length > 0 ? () => { setShowDirectory(false); setShowImport(false); } : undefined}
   onToggleImport={demo ? undefined : () => { setShowImport(value => !value); clearFeedback(); }}
   onChoose={openEditor}
   importPanel={!demo && showImport ? <section className="provider-import-panel" aria-labelledby="provider-import-title">
    <div className="provider-import-head">
     <div>
      <h3 id="provider-import-title">从本机工具导入</h3>
      <p>扫描本机工具和环境变量中的 API 配置。</p>
     </div>
     <div className="provider-import-actions">
      {discoveredItems.length > 1 && <button type="button" className="button primary" disabled={!!pending} onClick={() => void importAllDiscovered(discoveredItems)}>
       {pending === 'import' ? '正在导入…' : `全部导入（${discoveredItems.length}）`}
      </button>}
      <button type="button" className="button secondary" disabled={!!pending || discovery.kind === 'loading'} onClick={refreshDiscovery}>
       <RefreshCw size={14}/>重新扫描
      </button>
     </div>
    </div>
    {discovery.kind === 'loading' && <p className="provider-empty-inline" role="status">正在扫描本机配置…</p>}
    {discovery.kind === 'error' && <p className="inline-error provider-empty-inline" role="alert">{discovery.message}</p>}
    {discovery.kind === 'ready' && (discoveredItems.length ? <ul className="provider-import-list">
     {discoveredItems.map(({ id, source, profile }) => <li key={id}>
      <ConnectionIcon id={resolveIcon(profile)} size={18}/>
      <div className="provider-import-copy">
       <div className="provider-row-title">
        <strong>{profile.name}</strong>
        <span className="provider-tag">{discoverySourceNames[source] ?? source}</span>
       </div>
       <small>{displayEndpoint(profile.baseUrl)}{profile.model ? ` · ${profile.model}` : ''} · {protocolLabels[resolveProtocol(profile)]}</small>
      </div>
      <button type="button" className="button secondary" disabled={!!pending} aria-label={`导入 ${profile.name}`} onClick={() => void importConnection(id)}>
       导入
      </button>
     </li>)}
    </ul> : <p className="provider-empty-inline">当前没有未导入的本机配置。</p>)}
   </section> : undefined}
  />}
  {children}
 </section>;
}

export function ModelPicker({ profiles, profileId, model, onSelect, onModel, api, onSettings, demo, disabled }: {
 profiles: Profile[]; profileId: string; model: string; onSelect: (id: string) => void; onModel: (id: string) => void;
 api: API; onSettings: () => void; demo: boolean; disabled: boolean;
}) {
 const [models, setModels] = useState<Model[]>([]);
 const [loading, setLoading] = useState(false);
 const [error, setError] = useState('');
 const profile = profiles.find(p => p.id === profileId);
 const selectable = profiles.filter(p => !p.disabled || p.id === profileId);

 async function load() {
  setLoading(true);
  setError('');
  try { setModels(await api<Model[]>('models', { id: profileId })); }
  catch (err) { setError(`${(err as Error).message}。可手动填写模型 ID。`); }
  finally { setLoading(false); }
 }

 return <div className="reader-model">
  <div className="reader-model-heading"><Cpu size={15}/><strong>处理模型</strong><button className="button text-button" onClick={onSettings}>管理供应商</button></div>
  <label className="reader-model-field">
   <span className="visually-hidden">处理供应商</span>
   {profile && <ConnectionIcon id={resolveIcon(profile)} size={16}/>}
   <select value={profileId} aria-label="处理供应商" onChange={e => onSelect(e.target.value)} disabled={disabled || loading}>
    <option value="">本地摘录</option>
    {selectable.map(p => <option key={p.id} value={p.id}>
     {p.name}{p.disabled ? '（已停用）' : !p.ready ? '（待填密钥）' : ''}
    </option>)}
   </select>
  </label>
  {profile && <div className="model-catalog">
   <label><span className="visually-hidden">处理模型 ID</span><input aria-label="处理模型 ID" placeholder="输入模型 ID" value={model} onChange={e => onModel(e.target.value)} disabled={disabled}/></label>
   <button className="button secondary" disabled={disabled || loading || !profile.ready} onClick={() => void load()}>{loading && <EagleMark flying/>}{loading ? '读取中' : '读取模型'}</button>
  </div>}
  {error && <p className="inline-error" role="alert">{error}</p>}
  {profile && (models.length > 0 || selectedModels(profile).length > 0) && <ModelCatalog
   catalog={models.length ? models : selectedModels(profile)}
   selected={model ? [{ id: model }] : []}
   value={model}
   disabled={disabled || loading}
   onChange={(_, id) => onModel(id)}
  />}
  {profile && reasoningBadgeLabel(profile.reasoningEffort) && <small className="muted">{reasoningBadgeLabel(profile.reasoningEffort)}</small>}
  {!demo && !profileId && selectable.length === 0 && <p className="muted"><Database size={13}/>添加供应商后，可用它提炼当前会话。</p>}
 </div>;
}
