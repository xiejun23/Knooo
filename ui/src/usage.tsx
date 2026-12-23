import { Fragment, useEffect, useRef, useState, type FormEvent } from 'react';
import {
 ChartNoAxesColumnIncreasing,
 ChevronDown,
 Filter,
 RefreshCw,
 SlidersHorizontal,
} from 'lucide-react';
import { EagleLoading } from './eagle';
import {
 UsageDonut,
 UsageTrend,
 convertCost,
 donutPalette,
 formatExactMoney,
 formatMoney,
 type DisplayCurrency,
 type DonutItem,
 type UsagePoint,
} from './usage-trend';
import { budgetTasks, BudgetSummary, type UsageBudgets } from './budget-ring';
import './usage.css';

type Currency = 'USD' | 'CNY';
type Price = { currency: Currency; input: number; output: number; cacheRead: number | null; cacheWrite: number | null };
type Estimate = { currency: Currency; source: string; count: number; amount: number };
type ConnectionOption = { id: string; name: string };
type BudgetPeriod = 'daily' | 'monthly';
type UsageSettings = {
 displayCurrency: DisplayCurrency;
 usdToCny: number;
 budgetAmount?: number;
 budgetCurrency?: Currency;
 budgetPeriod?: BudgetPeriod;
 observerBudgetAmount?: number;
 observerBudgetCurrency?: Currency;
 observerBudgetPeriod?: BudgetPeriod;
};
type UsageRow = {
 connectionId: string;
 connectionName: string;
 model: string;
 requests: number;
 metered: number;
 total: number;
 totalCount: number;
 input: number;
 output: number;
 cacheRead: number;
 cacheWrite: number;
 reportedCount: number;
 reportedUsd: number;
 estimatedCount: number;
 estimated: number;
 unknown: number;
 price: Price | null;
 reference?: Estimate;
 referencePrice?: Price;
};
type Api = <T>(path: string, data?: unknown, signal?: AbortSignal) => Promise<T>;
type Ranking = 'cost' | 'tokens' | 'requests';
type RowFilter = 'all' | 'unknown';
type UsageData = {
 rows: UsageRow[];
 trend: UsagePoint[];
 connections: ConnectionOption[];
 settings: UsageSettings;
};

const periods = [
 { days: 1, label: '今天' },
 { days: 7, label: '近 7 天' },
 { days: 30, label: '近 30 天' },
 { days: 0, label: '全部' },
] as const;

const tokenKinds = [
 { key: 'input', label: '普通输入' },
 { key: 'output', label: '输出' },
 { key: 'cacheRead', label: '缓存读取' },
 { key: 'cacheWrite', label: '缓存写入' },
] as const;

const integers = new Intl.NumberFormat('zh-CN');
const compactNumbers = new Intl.NumberFormat('zh-CN', { notation: 'compact', maximumFractionDigits: 1 });

function formatRateNumber(v: number): string {
 return v.toLocaleString('zh-CN', { maximumFractionDigits: 4 });
}

function summarizePrice(price: Price): string {
 const sym = price.currency === 'CNY' ? '¥' : '$';
 if (price.input === 0 && price.output === 0 && (price.cacheRead ?? 0) === 0 && (price.cacheWrite ?? 0) === 0) {
  return '免费 / 0';
 }
 return `${sym}${formatRateNumber(price.input)} / ${sym}${formatRateNumber(price.output)}`;
}

type CostEntry = {
 currency: Currency;
 amount: number;
 source: string;
 kind: 'reported' | 'custom' | 'catalog' | 'reference' | 'free';
 count: number;
};

function rowCostEntries(row: UsageRow): CostEntry[] {
 const entries: CostEntry[] = [];
 if (row.reportedCount > 0) {
  entries.push({
   currency: 'USD',
   amount: row.reportedUsd,
   source: '供应商上报',
   kind: 'reported',
   count: row.reportedCount,
  });
 }
 if (row.estimatedCount > 0) {
  const isZeroCustom = row.price && row.price.input === 0 && row.price.output === 0;
  entries.push({
   currency: row.price?.currency ?? 'USD',
   amount: row.estimated,
   source: row.price ? (isZeroCustom ? '自定义免费' : '自定义单价') : '网关目录价',
   kind: row.price ? (isZeroCustom ? 'free' : 'custom') : 'catalog',
   count: row.estimatedCount,
  });
 }
 if (row.reference) {
  const isFree = row.reference.source === '本地免费' || row.reference.source === '免费模型';
  entries.push({
   currency: row.reference.currency,
   amount: row.reference.amount,
   source: row.reference.source,
   kind: isFree ? 'free' : 'reference',
   count: row.reference.count,
  });
 }
 return entries;
}

function rowUnifiedUSD(row: UsageRow, usdToCny: number): number {
 const entries = rowCostEntries(row);
 if (!entries.length) return -1;
 return entries.reduce((sum, item) => sum + (item.currency === 'CNY' ? item.amount / usdToCny : item.amount), 0);
}

function rankValue(row: UsageRow, sort: Ranking, usdToCny: number): number {
 if (sort === 'tokens') return row.totalCount ? row.total : -1;
 if (sort === 'requests') return row.requests;
 return rowUnifiedUSD(row, usdToCny);
}

function PriceEditor({
 row,
 api,
 onClose,
 onSaved,
}: {
 row: UsageRow;
 api: Api;
 onClose: () => void;
 onSaved: () => void;
}) {
 const initial = row.price ?? row.referencePrice;
 const [currency, setCurrency] = useState<Currency>(initial?.currency ?? 'CNY');
 const [inputVal, setInputVal] = useState(initial ? String(initial.input) : '');
 const [outputVal, setOutputVal] = useState(initial ? String(initial.output) : '');
 const [cacheReadVal, setCacheReadVal] = useState(initial?.cacheRead != null ? String(initial.cacheRead) : '');
 const [cacheWriteVal, setCacheWriteVal] = useState(initial?.cacheWrite != null ? String(initial.cacheWrite) : '');
 const [error, setError] = useState('');
 const [saving, setSaving] = useState(false);
 const currencyField = useRef<HTMLSelectElement>(null);

 useEffect(() => {
  currencyField.current?.focus();
 }, []);

 async function update(price: Price | null) {
  setSaving(true);
  setError('');
  try {
   await api('usage/price', { connectionId: row.connectionId, model: row.model, price });
   onSaved();
  } catch (err) {
   setError(err instanceof Error ? err.message : '无法保存模型单价');
   setSaving(false);
  }
 }

 function applyPreset(preset: Price) {
  setCurrency(preset.currency);
  setInputVal(String(preset.input));
  setOutputVal(String(preset.output));
  setCacheReadVal(preset.cacheRead != null ? String(preset.cacheRead) : '');
  setCacheWriteVal(preset.cacheWrite != null ? String(preset.cacheWrite) : '');
  setError('');
 }

 function submit(event: FormEvent<HTMLFormElement>) {
  event.preventDefault();
  const optional = (raw: string) => (raw.trim() === '' ? null : Number(raw));
  void update({
   currency,
   input: Number(inputVal),
   output: Number(outputVal),
   cacheRead: optional(cacheReadVal),
   cacheWrite: optional(cacheWriteVal),
  });
 }

 return (
  <form
   className="usage-editor"
   aria-label={`${row.model} 估算单价`}
   onSubmit={submit}
   onKeyDown={event => {
    if (event.key === 'Escape' && !saving) {
     event.preventDefault();
     onClose();
    }
   }}
  >
   <fieldset disabled={saving}>
    <div className="usage-editor-head">
     <legend>{row.model} · 每百万 Token 单价</legend>
     <div className="usage-editor-presets">
      <button
       type="button"
       className="usage-chip"
       onClick={() => applyPreset({ currency, input: 0, output: 0, cacheRead: 0, cacheWrite: 0 })}
      >
       设为免费 / 包月 (0)
      </button>
      {row.referencePrice && (
       <button
        type="button"
        className="usage-chip"
        onClick={() => applyPreset(row.referencePrice!)}
       >
        填入内置参考价 ({summarizePrice(row.referencePrice)})
       </button>
      )}
     </div>
    </div>
    <div className="usage-fields">
     <label>
      币种
      <select
       name="currency"
       value={currency}
       onChange={e => setCurrency(e.target.value === 'CNY' ? 'CNY' : 'USD')}
       ref={currencyField}
      >
       <option value="CNY">CNY (¥)</option>
       <option value="USD">USD ($)</option>
      </select>
     </label>
     <label>
      普通输入
      <input
       type="number"
       name="input"
       min="0"
       max="1000000"
       step="0.00000001"
       required
       placeholder="必填"
       value={inputVal}
       onChange={e => setInputVal(e.target.value)}
      />
     </label>
     <label>
      输出
      <input
       type="number"
       name="output"
       min="0"
       max="1000000"
       step="0.00000001"
       required
       placeholder="必填"
       value={outputVal}
       onChange={e => setOutputVal(e.target.value)}
      />
     </label>
     <label>
      缓存读取
      <input
       type="number"
       name="cacheRead"
       min="0"
       max="1000000"
       step="0.00000001"
       placeholder="可留空"
       value={cacheReadVal}
       onChange={e => setCacheReadVal(e.target.value)}
      />
     </label>
     <label>
      缓存写入
      <input
       type="number"
       name="cacheWrite"
       min="0"
       max="1000000"
       step="0.00000001"
       placeholder="可留空"
       value={cacheWriteVal}
       onChange={e => setCacheWriteVal(e.target.value)}
      />
     </label>
    </div>
    <p>保存后按当前单价重算该连接与模型的历史估算；缓存单价留空时，含该类缓存的请求仍计为未计价。恢复自动估算将回退至网关目录价或内置参考价。</p>
    {error && <div role="alert" className="feedback error">{error}</div>}
    <div className="usage-editor-actions">
     <button className="button primary" type="submit">{saving ? '正在保存…' : '保存单价'}</button>
     <button className="button secondary" type="button" onClick={onClose}>取消</button>
     {row.price && (
      <button className="text-button" type="button" onClick={() => void update(null)}>
       恢复自动估算
      </button>
     )}
    </div>
   </fieldset>
  </form>
 );
}

type LimitDraft = { amount:string; currency:Currency; period:BudgetPeriod };

function initialLimit(amount = 0, currency: Currency = 'CNY', period: BudgetPeriod = 'monthly'): LimitDraft {
 return { amount: amount > 0 ? String(amount) : '', currency, period };
}

function FxPanel({
 settings,
 pending,
 api,
 onSaved,
 onClose,
}: {
 settings: UsageSettings;
 pending:boolean;
 api: Api;
 onSaved: (next: UsageSettings) => void;
 onClose: () => void;
}) {
 const [displayCurrency, setDisplayCurrency] = useState<DisplayCurrency>(settings.displayCurrency);
 const [rateText, setRateText] = useState(String(settings.usdToCny));
 const [initial] = useState(() => ({
  review: initialLimit(settings.budgetAmount, settings.budgetCurrency, settings.budgetPeriod),
  observer: initialLimit(settings.observerBudgetAmount, settings.observerBudgetCurrency, settings.observerBudgetPeriod),
 }));
 const [limits, setLimits] = useState(initial);
 function updateLimit(task:keyof UsageBudgets, patch:Partial<LimitDraft>) {
  setLimits(previous => ({...previous, [task]:{...previous[task], ...patch}}));
 }
 const [saving, setSaving] = useState(false);
 const [error, setError] = useState('');

 async function submit(event: FormEvent) {
  event.preventDefault();
  const rate = Number(rateText);
  if (!Number.isFinite(rate) || rate < 0.01 || rate > 1000) {
   setError('请填写 0.01 至 1000 之间的汇率数值。');
   return;
  }
  const patch:Partial<UsageSettings> = {};
  if (displayCurrency !== settings.displayCurrency) patch.displayCurrency = displayCurrency;
  if (rate !== settings.usdToCny) patch.usdToCny = rate;
  for (const {key, label} of budgetTasks) {
   const {amount, currency, period} = limits[key];
   const old = initial[key];
   if (old.amount === amount && old.currency === currency && old.period === period) continue;
   if (key === 'observer' && pending && !amount.trim()) {
    setError('请为 AI 记忆填写额度，输入 0 表示不设上限。');
    return;
   }
   const value = Number(amount);
   if (!Number.isFinite(value) || value < 0 || value > 1000000) {
    setError(label + '额度应在 0 到 1,000,000 之间。');
    return;
   }
   if (key === 'review') {
    patch.budgetAmount = value;
    patch.budgetCurrency = currency;
    patch.budgetPeriod = period;
   } else {
    patch.observerBudgetAmount = value;
    patch.observerBudgetCurrency = currency;
    patch.observerBudgetPeriod = period;
   }
  }
  if (!Object.keys(patch).length) {
   onClose();
   return;
  }
  setSaving(true);
  setError('');
  try {
   const saved = await api<UsageSettings>('usage/settings', patch);
   onSaved(saved);
   onClose();
  } catch (err) {
   setError(err instanceof Error ? err.message : '无法保存币种与额度设置');
   setSaving(false);
  }
 }

 return (
  <form className="usage-fx-panel" onSubmit={submit} aria-label="币种、汇率与费用额度设置">
   <div className="usage-fx-row">
    <label>
     汇总展示方式
     <select value={displayCurrency} onChange={e => { const value = e.target.value; setDisplayCurrency(value === 'CNY' || value === 'USD' ? value : 'auto'); }}>
      <option value="auto">按原币种展示（混币种时自动折算）</option>
      <option value="CNY">统一折合人民币 (CNY)</option>
      <option value="USD">统一折合美元 (USD)</option>
     </select>
    </label>
    <label>
     参考汇率（1 USD = CNY）
     <input
      type="number"
      min="0.01"
      max="1000"
      step="0.01"
      value={rateText}
      onChange={e => setRateText(e.target.value)}
     />
    </label>
   </div>
   <div className="usage-limit-editors">
    {budgetTasks.map(({key,label}) => {
     const limit = limits[key];
     const needsConfirmation = pending && key === 'observer';
     return <fieldset className="usage-fx-row" key={key} disabled={saving}>
      <legend>{label}</legend>
      <label>
       额度周期
       <select aria-label={label+'额度周期'} value={limit.period}
        onChange={e => updateLimit(key,{period:e.target.value==='daily'?'daily':'monthly'})}>
        <option value="monthly">每月</option>
        <option value="daily">每日</option>
       </select>
      </label>
      <label>
       币种
       <select aria-label={label+'额度币种'} value={limit.currency}
        onChange={e => updateLimit(key,{currency:e.target.value==='USD'?'USD':'CNY'})}>
        <option value="CNY">CNY ¥</option>
        <option value="USD">USD $</option>
       </select>
      </label>
      <label>
       额度上限
       <input type="number" aria-label={label+'额度上限'} min="0" max="1000000" step="any"
        placeholder={needsConfirmation?'待设置':'不限'} value={limit.amount}
        onChange={e => updateLimit(key,{amount:e.target.value})}/>
      </label>
      {needsConfirmation && <button type="button" className="text-button" onClick={()=>updateLimit(key,{amount:'0'})}>设为不限</button>}
     </fieldset>;
    })}
   </div>
   <div className="usage-fx-row">
    <p className="usage-footnote">两项独立计费，达到上限仅暂停该项付费调用。{pending?'请单独设置 AI 记忆额度，输入 0 表示不限。':'留空或填 0 表示不限。'}</p>
    <div className="usage-fx-actions">
     <button className="button primary" type="submit" disabled={saving}>{saving ? '保存中…' : '应用'}</button>
     <button className="button secondary" type="button" onClick={onClose}>关闭</button>
    </div>
   </div>
   {error && <div role="alert" className="feedback error">{error}</div>}
  </form>
 );
}

function UsageContent({
 rows,
 trend,
 settings,
 days,
 api,
 refresh,
}: {
 rows: UsageRow[];
 trend: UsagePoint[];
 settings: UsageSettings;
 days: number;
 api: Api;
 refresh: () => void;
}) {
 const [sort, setSort] = useState<Ranking>('cost');
 const [rowFilter, setRowFilter] = useState<RowFilter>('all');
 const [modelFilter, setModelFilter] = useState<string>('');
 const [edit, setEdit] = useState<UsageRow>();
 const activeButton = useRef<HTMLButtonElement>(null);

 const requests = rows.reduce((sum, row) => sum + row.requests, 0);
 const unknown = rows.reduce((sum, row) => sum + row.unknown, 0);
 const pricedRequests = requests - unknown;
 const coveragePct = requests > 0 ? Math.round((pricedRequests / requests) * 100) : 0;

 const totalCount = rows.reduce((sum, row) => sum + row.totalCount, 0);
 const totalTokens = rows.reduce((sum, row) => sum + row.total, 0);
 const totalInput = rows.reduce((sum, row) => sum + row.input, 0);
 const totalCacheRead = rows.reduce((sum, row) => sum + row.cacheRead, 0);
 const totalCacheWrite = rows.reduce((sum, row) => sum + row.cacheWrite, 0);
 const promptTotal = totalInput + totalCacheRead + totalCacheWrite;
 const cacheHitPct = promptTotal > 0 && totalCacheRead > 0 ? Math.round((totalCacheRead / promptTotal) * 100) : 0;

 // Aggregate total USD & CNY across reported + estimated + reference
 let sumUSD = 0;
 let sumCNY = 0;
 let hasUSD = false;
 let hasCNY = false;
 let reportedTotalUSD = 0;
 let reportedCount = 0;

 for (const row of rows) {
  if (row.reportedCount > 0) {
   reportedTotalUSD += row.reportedUsd;
   reportedCount += row.reportedCount;
  }
  for (const entry of rowCostEntries(row)) {
   if (entry.currency === 'CNY') {
    sumCNY += entry.amount;
    hasCNY = true;
   } else {
    sumUSD += entry.amount;
    hasUSD = true;
   }
  }
 }

 const hasCost = hasUSD || hasCNY;
 const mixedCurrencies = hasUSD && hasCNY;
 const primaryCurrency: Currency = settings.displayCurrency === 'auto'
  ? (hasCNY && !hasUSD ? 'CNY' : hasUSD && !hasCNY ? 'USD' : 'CNY')
  : settings.displayCurrency;
 const shouldConvert = hasCost && (settings.displayCurrency !== 'auto' || mixedCurrencies);
 const unifiedAmount = convertCost(sumUSD, sumCNY, primaryCurrency, settings.usdToCny);

 const rawBreakdownParts: string[] = [];
 if (hasUSD) rawBreakdownParts.push(formatMoney(sumUSD, 'USD'));
 if (hasCNY) rawBreakdownParts.push(formatMoney(sumCNY, 'CNY'));

 const parts: { key: string; label: string; value: number }[] = tokenKinds.map(({ key, label }) => ({
  key,
  label,
  value: rows.reduce((sum, row) => sum + row[key], 0),
 }));
 const unsplit = totalTokens - parts.reduce((sum, part) => sum + part.value, 0);
 if (unsplit > 0) parts.push({ key: 'unsplit', label: '未细分', value: unsplit });

 const visibleRows = rows.filter(r => {
  if (rowFilter === 'unknown' && r.unknown <= 0) return false;
  if (modelFilter && `${r.connectionId}::${r.model}` !== modelFilter) return false;
  return true;
 });
 const ordered = [...visibleRows].sort(
  (a, b) => rankValue(b, sort, settings.usdToCny) - rankValue(a, sort, settings.usdToCny) ||
   a.model.localeCompare(b.model) ||
   a.connectionId.localeCompare(b.connectionId),
 );

 const activeDays = Math.max(1, days > 0 ? days : Math.max(1, trend.length));
 const dailyBurn = hasCost ? unifiedAmount / activeDays : 0;
 // Estimate Prompt Cache savings from input vs cacheRead price differential
 let savedCacheAmount = 0;
 for (const row of rows) {
  if (row.cacheRead <= 0) continue;
  const price = row.price ?? row.referencePrice;
  if (!price || price.input <= 0) continue;
  const cacheRate = price.cacheRead ?? price.input * 0.1;
  if (price.input > cacheRate) {
   const diff = ((row.cacheRead * (price.input - cacheRate)) / 1_000_000);
   savedCacheAmount += price.currency === primaryCurrency
    ? diff
    : (price.currency === 'USD' ? diff * settings.usdToCny : diff / settings.usdToCny);
  }
 }

 // Build Donut breakdown items (by cost if available, else by tokens)
 const donutItems: DonutItem[] = (() => {
  const scored = rows.map(row => {
   const usd = rowUnifiedUSD(row, settings.usdToCny);
   const costInPrimary = usd >= 0 ? convertCost(usd, 0, primaryCurrency, settings.usdToCny) : 0;
   const val = hasCost ? costInPrimary : row.total;
   return {
    key: `${row.connectionId}::${row.model}`,
    label: row.model,
    sublabel: row.connectionName,
    value: val,
    displayValue: hasCost ? formatMoney(val, primaryCurrency) : compactNumbers.format(val),
   };
  }).filter(item => item.value > 0).sort((a, b) => b.value - a.value);
  if (scored.length <= 5) return scored;
  const top = scored.slice(0, 5);
  const restVal = scored.slice(5).reduce((s, x) => s + x.value, 0);
  top.push({
   key: '__others__',
   label: `其他 ${scored.length - 5} 项`,
   sublabel: '合并展示',
   value: restVal,
   displayValue: hasCost ? formatMoney(restVal, primaryCurrency) : compactNumbers.format(restVal),
  });
  return top;
 })();
 const totalUnifiedForShare = hasCost
  ? rows.reduce((s, r) => { const u = rowUnifiedUSD(r, settings.usdToCny); return s + (u > 0 ? u : 0); }, 0)
  : totalTokens;
 const colorByKey = new Map<string, string>();
 donutItems.forEach((item, idx) => {
  if (item.key !== '__others__') colorByKey.set(item.key, donutPalette[idx % donutPalette.length]);
 });

 function closeEditor() {
  setEdit(undefined);
  activeButton.current?.focus();
 }

 return (
  <>
   <div className="usage-summary" aria-label="用量概览">
    <section className="usage-kpi primary">
     <h2>费用估算</h2>
     <strong title={hasCost ? `${hasUSD ? formatExactMoney(sumUSD, 'USD') : ''}${mixedCurrencies ? ' + ' : ''}${hasCNY ? formatExactMoney(sumCNY, 'CNY') : ''}` : undefined}>
      {hasCost ? (shouldConvert ? `≈ ${formatMoney(unifiedAmount, primaryCurrency)}` : formatMoney(primaryCurrency === 'CNY' ? sumCNY : sumUSD, primaryCurrency)) : '—'}
     </strong>
     <small>
      {hasCost
       ? `${days > 1 ? `日均 ${formatMoney(dailyBurn, primaryCurrency)}` : `${integers.format(pricedRequests)} 次计价`}${shouldConvert ? ` · ${rawBreakdownParts.join(' + ')}` : ''}`
       : '暂无已计价记录'}
     </small>
    </section>

    <section className="usage-kpi">
     <h2>Token</h2>
     <strong title={totalCount ? `${integers.format(totalTokens)} Token` : undefined}>
      {totalCount ? compactNumbers.format(totalTokens) : '—'}
     </strong>
     <small>
      {integers.format(requests)} 次请求 · 覆盖 {coveragePct}%
      {unknown > 0 && rowFilter !== 'unknown' && (
       <>
        {' · '}
        <button type="button" className="text-button usage-inline-link" onClick={() => setRowFilter('unknown')}>
         {unknown} 待定价
        </button>
       </>
      )}
     </small>
    </section>

    <section className="usage-kpi">
     <div className="usage-kpi-head">
      <h2>缓存节省</h2>
      {cacheHitPct > 0 && <span className="usage-kpi-pill tone-green">{cacheHitPct}%</span>}
     </div>
     <strong>{savedCacheAmount > 0.0001 ? formatMoney(savedCacheAmount, primaryCurrency) : totalCacheRead > 0 ? compactNumbers.format(totalCacheRead) : '—'}</strong>
     <small>
      {totalCacheRead > 0
       ? `缓存读取 ${compactNumbers.format(totalCacheRead)} Token`
       : '暂无缓存命中'}
     </small>
    </section>
   </div>

   <div className="usage-charts-grid">
    <UsageTrend
     points={trend}
     displayCurrency={settings.displayCurrency}
     usdToCny={settings.usdToCny}
    />
    <UsageDonut
     title={hasCost ? '费用占比' : 'Token 占比'}
     items={donutItems}
     centerTotal={hasCost ? formatMoney(unifiedAmount, primaryCurrency) : compactNumbers.format(totalTokens)}
     centerCaption={hasCost ? '合计' : '总计'}
     selectedKey={modelFilter}
     onSelect={key => setModelFilter(key === '__others__' ? '' : key)}
    />
   </div>

   <section className="usage-tokens" aria-label="Token 构成">
    <header>
     <h2>
      Token 构成
      {cacheHitPct > 0 && <span className="usage-cache-pill">缓存命中 {cacheHitPct}%</span>}
     </h2>
     <span>{integers.format(totalCount)} / {integers.format(requests)} 次请求返回明细</span>
    </header>
    <div className="usage-stack" aria-hidden="true">
     {totalTokens > 0 && parts.filter(part => part.value > 0).map(part => (
      <span data-kind={part.key} key={part.key} style={{ width: `${(part.value / totalTokens) * 100}%` }} />
     ))}
    </div>
    <ul>
     {parts.map(part => {
      const pct = totalTokens > 0 && part.value > 0 ? `${Math.round((part.value / totalTokens) * 100)}%` : '';
      return (
       <li key={part.key}>
        <i data-kind={part.key} aria-hidden="true" />
        <span>{part.label}</span>
        <b>{part.key === 'unsplit' || rows.some(row => row.metered > 0) ? integers.format(part.value) : '—'}</b>
        {pct && <em>{pct}</em>}
       </li>
      );
     })}
    </ul>
   </section>

   <section className="usage-ranking">
    <header>
     <div className="usage-ranking-title">
      <h2>模型与连接明细</h2>
      {unknown > 0 && (
       <div className="segments" role="group" aria-label="明细筛选">
        <button type="button" aria-pressed={rowFilter === 'all'} onClick={() => setRowFilter('all')}>
         全部 ({rows.length})
        </button>
        <button type="button" aria-pressed={rowFilter === 'unknown'} onClick={() => setRowFilter('unknown')}>
         待定价 ({rows.filter(r => r.unknown > 0).length})
        </button>
       </div>
      )}
     </div>
     <label>
      排序
      <select value={sort} onChange={event => setSort(event.target.value as Ranking)}>
       <option value="cost">按费用</option>
       <option value="tokens">按 Token 用量</option>
       <option value="requests">按请求次数</option>
      </select>
     </label>
    </header>

    <div className="usage-table-scroll">
     <table aria-label="按连接和模型汇总的用量与费用">
      <thead>
       <tr>
        <th scope="col">模型 / 连接</th>
        <th scope="col">Token 明细</th>
        <th scope="col">费用与来源</th>
        <th scope="col">单价 (/M)</th>
       </tr>
      </thead>
      <tbody>
       {ordered.map(row => {
        const entries = rowCostEntries(row);
        const open = edit?.connectionId === row.connectionId && edit.model === row.model;
        const activePrice = row.price ?? row.referencePrice;
        return (
         <Fragment key={JSON.stringify([row.connectionId, row.model])}>
          <tr className={open ? 'usage-row-editing' : undefined}>
           <th scope="row">
            <span className="usage-model-title">
             <i className="usage-model-dot" style={{ background: colorByKey.get(`${row.connectionId}::${row.model}`) ?? '#cbd5e1' }} aria-hidden="true" />
             <strong>{row.model}</strong>
            </span>
            <small>{row.connectionName} · {integers.format(row.requests)} 次</small>
            {totalUnifiedForShare > 0 && (() => {
             const u = hasCost ? Math.max(0, rowUnifiedUSD(row, settings.usdToCny)) : row.total;
             const share = Math.round((u / totalUnifiedForShare) * 100);
             const swatch = colorByKey.get(`${row.connectionId}::${row.model}`) ?? '#3b82f6';
             return share > 0 ? (
              <div className="usage-row-share" aria-label={`占比 ${share}%`}>
               <span className="usage-row-share-track"><i style={{ width: `${share}%`, background: swatch }} /></span>
               <em>{share}%</em>
              </div>
             ) : null;
            })()}
           </th>
           <td data-label="Token 明细">
            <span className="usage-cell-main">{row.totalCount ? integers.format(row.total) : '—'}</span>
            {row.metered > 0 && (
             <small>
              入 {compactNumbers.format(row.input)} · 出 {compactNumbers.format(row.output)}
              {row.cacheRead > 0 ? ` · 缓 ${compactNumbers.format(row.cacheRead)}` : ''}
             </small>
            )}
           </td>
           <td data-label="费用与来源">
            {entries.length > 0 ? (
             <div className="usage-cost-list">
              {entries.map(item => (
               <div className="usage-cost-item" key={`${item.kind}-${item.source}-${item.currency}`}>
                <span className="usage-cell-main" title={formatExactMoney(item.amount, item.currency)}>
                 {formatMoney(item.amount, item.currency)}
                </span>
                <span className={`usage-badge ${item.kind}`}>{item.source}</span>
               </div>
              ))}
              {row.unknown > 0 && (
               <small className="usage-unknown-note">另有 {integers.format(row.unknown)} 次未计价</small>
              )}
             </div>
            ) : (
             <div className="usage-cost-list">
              <span className="usage-badge unknown">未计价</span>
              <small>{integers.format(row.unknown)} 次请求缺少价格或明细</small>
             </div>
            )}
           </td>
           <td data-label="单价 (/M)">
            <div className="usage-price-cell">
             <span className="usage-rate-text">
              {activePrice ? summarizePrice(activePrice) : '未配置'}
             </span>
             <button
              type="button"
              className="text-button usage-edit-toggle"
              aria-expanded={open}
              aria-label={`${row.connectionName} ${row.model} 的估算单价`}
              onClick={event => {
               activeButton.current = event.currentTarget;
               setEdit(open ? undefined : row);
              }}
             >
              {row.price ? '修改' : '定价'}
              <ChevronDown size={13} aria-hidden="true" />
             </button>
            </div>
           </td>
          </tr>
          {open && (
           <tr>
            <td colSpan={4} className="usage-editor-cell">
             <PriceEditor
              row={row}
              api={api}
              onClose={closeEditor}
              onSaved={() => {
               closeEditor();
               refresh();
              }}
             />
            </td>
           </tr>
          )}
         </Fragment>
        );
       })}
      </tbody>
     </table>
    </div>
    <p className="usage-footnote">
     按实报金额、自定义单价或公开参考价估算，可随时调整单价。
    </p>
   </section>
  </>
 );
}

export function UsageDashboard({ api, budgets, onSettings, onBudgetChange }: { api: Api; budgets?:UsageBudgets; onSettings: () => void; onBudgetChange?: () => void }) {
 const [days, setDays] = useState<number>(7);
 const [connectionId, setConnectionId] = useState<string>('');
 const [purpose, setPurpose] = useState('');
 const [refresh, setRefresh] = useState(0);
 const [data, setData] = useState<UsageData>();
 const [error, setError] = useState('');
 const [loading, setLoading] = useState(true);
 const [showFx, setShowFx] = useState(false);

 useEffect(() => {
  const controller = new AbortController();
  setLoading(true);
  setError('');
  const params = new URLSearchParams({ days: String(days) });
  if (connectionId) params.set('connectionId', connectionId);
  if (purpose) params.set('purpose', purpose);
  api<UsageData>(`usage?${params.toString()}`, undefined, controller.signal)
   .then(result => {
    if (!controller.signal.aborted) {
     setData(result);
     if (connectionId && !result.connections.some(c => c.id === connectionId)) {
      setConnectionId('');
     }
    }
   })
   .catch(err => {
    if (!controller.signal.aborted) {
     setData(undefined);
     setError(err instanceof Error ? err.message : '无法读取用量');
    }
   })
   .finally(() => {
    if (!controller.signal.aborted) setLoading(false);
   });
  return () => controller.abort();
 }, [api, days, connectionId, purpose, refresh]);

 const connections = data?.connections ?? [];
 function reload(){
  setRefresh(value => value + 1);
  onBudgetChange?.();
 }

 return (
  <div className="usage-page">
   {budgets && <BudgetSummary budgets={budgets}/>}
   <div className="usage-toolbar">
    <div className="usage-toolbar-left">
     <div className="segments" role="group" aria-label="用量时间范围">
      {periods.map(period => (
       <button
        key={period.days}
        type="button"
        aria-pressed={days === period.days}
        onClick={() => setDays(period.days)}
       >
        {period.label}
       </button>
      ))}
     </div>
     <label className="select usage-conn-select">
      <Filter size={13} aria-hidden="true"/>
      <select aria-label="按用途筛选" value={purpose}
       onChange={e=>{setPurpose(e.target.value); setConnectionId('');}}>
       <option value="">全部用途</option>
       {budgetTasks.map(({key,label})=><option value={key} key={key}>{label}</option>)}
       <option value="other">其他调用</option>
       <option value="legacy">旧版未分类</option>
      </select>
      <ChevronDown size={13} aria-hidden="true"/>
     </label>
     {connections.length > 1 && (
      <label className="select usage-conn-select">
       <Filter size={13} aria-hidden="true" />
       <select
        aria-label="按模型连接筛选"
        value={connectionId}
        onChange={e => setConnectionId(e.target.value)}
       >
        <option value="">全部连接 ({connections.length})</option>
        {connections.map(conn => (
         <option key={conn.id} value={conn.id}>{conn.name}</option>
        ))}
       </select>
       <ChevronDown size={13} aria-hidden="true" />
      </label>
     )}
    </div>

    <div className="usage-toolbar-right">
     <button
      type="button"
      className="button secondary usage-fx-toggle"
      aria-expanded={showFx}
      disabled={!data || loading}
      onClick={() => setShowFx(open => !open)}
     >
      <SlidersHorizontal size={13} aria-hidden="true" />
      <span>额度与汇率</span>
     </button>
     <button
      className="button secondary"
      type="button"
      disabled={loading}
      onClick={reload}
     >
      <RefreshCw size={14} aria-hidden="true" />
      刷新
     </button>
    </div>
   </div>

   {showFx && data && (
    <FxPanel
     settings={data.settings}
     pending={!!budgets?.observer.pending}
     api={api}
     onSaved={next => {
      setData(prev => (prev ? { ...prev, settings: next } : prev));
      onBudgetChange?.();
     }}
     onClose={() => setShowFx(false)}
    />
   )}

   {error && (
    <div className="feedback error" role="alert">
     {error}
     <button type="button" className="button secondary" onClick={reload}>
      重试
     </button>
    </div>
   )}

   {purpose==='legacy' && <p className="usage-footnote">旧版用量没有标记用途，保留在总用量中。</p>}
   {purpose==='other' && <p className="usage-footnote">其他调用包括单次会话提炼、报告生成和连接测试。</p>}
   {loading && <EagleLoading label="正在读取用量" />}

   {data && !loading && (data.rows.length ? (
    <UsageContent
     rows={data.rows}
     trend={data.trend}
     settings={data.settings}
     days={days}
     api={api}
     refresh={reload}
    />
   ) : (
    <div className="empty">
     <span className="empty-icon"><ChartNoAxesColumnIncreasing size={24} /></span>
     <h3>这段时间没有模型请求</h3>
     <p>可切换时间、用途或模型连接查看其他请求记录。</p>
     <div className="usage-empty-actions">
      {purpose && <button className="button secondary" type="button" onClick={()=>{ setPurpose(''); setConnectionId(''); }}>查看全部用途</button>}
      {connectionId && (
       <button className="button secondary" type="button" onClick={() => setConnectionId('')}>
        查看全部连接
       </button>
      )}
      {days !== 0 && (
       <button className="button secondary" type="button" onClick={() => setDays(0)}>
        查看全部时间
       </button>
      )}
      <button className="button secondary" type="button" onClick={onSettings}>
       查看模型连接
      </button>
     </div>
    </div>
   ))}
  </div>
 );
}
