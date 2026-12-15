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
 UsageTrend,
 convertCost,
 formatExactMoney,
 formatMoney,
 type DisplayCurrency,
 type UsagePoint,
} from './usage-trend';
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

function FxPanel({
 settings,
 api,
 onSaved,
 onClose,
}: {
 settings: UsageSettings;
 api: Api;
 onSaved: (next: UsageSettings) => void;
 onClose: () => void;
}) {
 const [displayCurrency, setDisplayCurrency] = useState<DisplayCurrency>(settings.displayCurrency);
 const [rateText, setRateText] = useState(String(settings.usdToCny));
 const [budgetPeriod, setBudgetPeriod] = useState<BudgetPeriod>(settings.budgetPeriod ?? 'monthly');
 const [budgetCurrency, setBudgetCurrency] = useState<Currency>(settings.budgetCurrency ?? 'CNY');
 const [budgetText, setBudgetText] = useState(settings.budgetAmount && settings.budgetAmount > 0 ? String(settings.budgetAmount) : '');
 const [saving, setSaving] = useState(false);
 const [error, setError] = useState('');

 async function submit(event: FormEvent) {
  event.preventDefault();
  const rate = Number(rateText);
  if (!Number.isFinite(rate) || rate < 0.01 || rate > 1000) {
   setError('请填写 0.01 至 1000 之间的汇率数值。');
   return;
  }
  const trimmedBudget = budgetText.trim();
  const budgetAmount = trimmedBudget === '' ? 0 : Number(trimmedBudget);
  if (!Number.isFinite(budgetAmount) || budgetAmount < 0 || budgetAmount > 1000000) {
   setError('请填写 0 至 1000000 之间的费用额度，留空表示不设上限。');
   return;
  }
  setSaving(true);
  setError('');
  try {
   const saved = await api<UsageSettings>('usage/settings', {
    displayCurrency,
    usdToCny: rate,
    budgetAmount,
    budgetCurrency,
    budgetPeriod,
   });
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
     <select value={displayCurrency} onChange={e => setDisplayCurrency(e.target.value as DisplayCurrency)}>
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
    <label>
     额度周期
     <select value={budgetPeriod} onChange={e => setBudgetPeriod(e.target.value as BudgetPeriod)}>
      <option value="monthly">每月额度</option>
      <option value="daily">每日额度</option>
     </select>
    </label>
    <label>
     额度上限（{budgetCurrency === 'CNY' ? '¥' : '$'}）
     <div style={{ display: 'flex', gap: 6 }}>
      <select aria-label="额度币种" value={budgetCurrency} onChange={e => setBudgetCurrency(e.target.value as Currency)} style={{ width: 78 }}>
       <option value="CNY">CNY ¥</option>
       <option value="USD">USD $</option>
      </select>
      <input
       type="number"
       min="0"
       max="1000000"
       step="0.5"
       placeholder="不限"
       value={budgetText}
       onChange={e => setBudgetText(e.target.value)}
      />
     </div>
    </label>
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
 api,
 refresh,
}: {
 rows: UsageRow[];
 trend: UsagePoint[];
 settings: UsageSettings;
 api: Api;
 refresh: () => void;
}) {
 const [sort, setSort] = useState<Ranking>('cost');
 const [rowFilter, setRowFilter] = useState<RowFilter>('all');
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

 const visibleRows = (rowFilter === 'unknown' ? rows.filter(r => r.unknown > 0) : rows);
 const ordered = [...visibleRows].sort(
  (a, b) => rankValue(b, sort, settings.usdToCny) - rankValue(a, sort, settings.usdToCny) ||
   a.model.localeCompare(b.model) ||
   a.connectionId.localeCompare(b.connectionId),
 );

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
       ? (shouldConvert
        ? `原币种 ${rawBreakdownParts.join(' + ')}`
        : reportedCount > 0
         ? `含 ${integers.format(reportedCount)} 次供应商实报（${formatMoney(reportedTotalUSD, 'USD')}）`
         : `${integers.format(pricedRequests)} 次请求已计价`)
       : '尚无已计价请求，可在下方为模型设置单价'}
     </small>
    </section>

    <section className="usage-kpi">
     <h2>Token 消耗</h2>
     <strong title={totalCount ? `${integers.format(totalTokens)} Token` : undefined}>
      {totalCount ? compactNumbers.format(totalTokens) : '—'}
     </strong>
     <small>
      {totalCount
       ? `${integers.format(totalTokens)} Token${cacheHitPct > 0 ? ` · 缓存命中 ${cacheHitPct}%` : ''}`
       : `${integers.format(requests)} 次请求未返回 Token`}
     </small>
    </section>

    <section className="usage-kpi">
     <h2>计费覆盖</h2>
     <strong>
      {requests > 0 ? `${coveragePct}%` : '—'}
      {unknown > 0 && <em>（{integers.format(unknown)} 次未计价）</em>}
     </strong>
     <small>
      共 {integers.format(requests)} 次请求，{integers.format(pricedRequests)} 次已计费
      {unknown > 0 && rowFilter !== 'unknown' && (
       <>
        {' · '}
        <button type="button" className="text-button usage-inline-link" onClick={() => setRowFilter('unknown')}>
         仅看未计价
        </button>
       </>
      )}
     </small>
    </section>
   </div>

   <UsageTrend
    points={trend}
    displayCurrency={settings.displayCurrency}
    usdToCny={settings.usdToCny}
   />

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
            <strong>{row.model}</strong>
            <small>{row.connectionName} · {integers.format(row.requests)} 次请求</small>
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
     计费优先级：供应商上报金额 &gt; 自定义单价 &gt; 网关目录价 &gt; 内置多厂商公开参考价（支持国内 CNY 与海外 USD 市场自动识别及本地免费模型）。自定义单价随时可修改或一键恢复自动估算。
    </p>
   </section>
  </>
 );
}

export function UsageDashboard({ api, onSettings, onBudgetChange }: { api: Api; onSettings: () => void; onBudgetChange?: () => void }) {
 const [days, setDays] = useState<number>(7);
 const [connectionId, setConnectionId] = useState<string>('');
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
 }, [api, days, connectionId, refresh]);

 const settings = data?.settings ?? { displayCurrency: 'auto' as DisplayCurrency, usdToCny: 7.2, budgetAmount: 0, budgetCurrency: 'CNY' as Currency, budgetPeriod: 'monthly' as BudgetPeriod };
 const connections = data?.connections ?? [];
 const budgetTag = settings.budgetAmount && settings.budgetAmount > 0
  ? ` · ${settings.budgetPeriod === 'daily' ? '日' : '月'}限 ${formatMoney(settings.budgetAmount, settings.budgetCurrency ?? 'CNY')}`
  : '';
 const fxLabel = (settings.displayCurrency === 'auto'
  ? `原币种 · 1:${settings.usdToCny}`
  : `折合 ${settings.displayCurrency} · 1:${settings.usdToCny}`) + budgetTag;

 return (
  <div className="usage-page">
   <div className="usage-toolbar">
    <div className="usage-toolbar-left">
     <div className="segments" role="group" aria-label="用量时间范围">
      {periods.map(period => (
       <button
        key={period.days}
        type="button"
        aria-pressed={days === period.days}
        onClick={() => {
         if (days !== period.days) {
          setData(undefined);
          setDays(period.days);
         }
        }}
       >
        {period.label}
       </button>
      ))}
     </div>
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
      onClick={() => setShowFx(open => !open)}
     >
      <SlidersHorizontal size={13} aria-hidden="true" />
      <span>{fxLabel}</span>
     </button>
     <button
      className="button secondary"
      type="button"
      disabled={loading}
      onClick={() => setRefresh(value => value + 1)}
     >
      <RefreshCw size={14} aria-hidden="true" />
      刷新
     </button>
    </div>
   </div>

   {showFx && (
    <FxPanel
     settings={settings}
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
     <button type="button" className="button secondary" onClick={() => setRefresh(value => value + 1)}>
      重试
     </button>
    </div>
   )}

   {!data && loading && <EagleLoading label="正在读取用量" />}

   {data && (data.rows.length ? (
    <UsageContent
     rows={data.rows}
     trend={data.trend}
     settings={settings}
     api={api}
     refresh={() => setRefresh(value => value + 1)}
    />
   ) : (
    <div className="empty">
     <span className="empty-icon"><ChartNoAxesColumnIncreasing size={24} /></span>
     <h3>这段时间没有模型请求</h3>
     <p>首次运行回顾、会话提炼、模型报告或测试连接后，Token 消耗与多厂商费用统计会出现在这里。</p>
     <div className="usage-empty-actions">
      {connectionId && (
       <button className="button secondary" type="button" onClick={() => setConnectionId('')}>
        查看全部连接
       </button>
      )}
      {days !== 0 && (
       <button className="button secondary" type="button" onClick={() => { setData(undefined); setDays(0); }}>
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
