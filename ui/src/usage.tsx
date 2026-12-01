import { Fragment, useEffect, useRef, useState, type FormEvent } from 'react';
import { ChartNoAxesColumnIncreasing, ChevronDown, RefreshCw } from 'lucide-react';
import { EagleLoading } from './eagle';
import { UsageTrend, type UsagePoint } from './usage-trend';
import './usage.css';

type Currency = 'USD' | 'CNY';
type Price = { currency: Currency; input: number; output: number; cacheRead: number | null; cacheWrite: number | null };
type Estimate = { currency: Currency; source: string; count: number; amount: number };
type UsageRow = {
 connectionId: string; connectionName: string; model: string;
 requests: number; metered: number; total: number; totalCount: number;
 input: number; output: number; cacheRead: number; cacheWrite: number;
 reportedCount: number; reportedUsd: number; estimatedCount: number; estimated: number; unknown: number;
 price: Price | null; reference?: Estimate;
};
type Api = <T>(path: string, data?: unknown, signal?: AbortSignal) => Promise<T>;
type Ranking = 'reported' | Currency | 'tokens';
type UsageData = { rows: UsageRow[]; trend: UsagePoint[] };

const periods = [{ days: 1, label: '今天' }, { days: 7, label: '近 7 天' }, { days: 30, label: '近 30 天' }, { days: 0, label: '全部' }] as const;
const tokenKinds = [
 { key: 'input', label: '普通输入' }, { key: 'output', label: '输出' },
 { key: 'cacheRead', label: '缓存读取' }, { key: 'cacheWrite', label: '缓存写入' },
] as const;
const currencies: readonly Currency[] = ['USD', 'CNY'];
const integers = new Intl.NumberFormat('zh-CN');
const amounts = new Intl.NumberFormat('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 8 });

function money(value: number, currency: Currency) {
 const amount = value > 0 && value < 0.00000001 ? '<0.00000001' : amounts.format(value);
 return `${currency} ${amount}`;
}

function rowEstimates(row: UsageRow): Estimate[] {
 const estimates: Estimate[] = [];
 if (row.estimatedCount) estimates.push({ currency: row.price?.currency ?? 'USD', amount: row.estimated,
  count: row.estimatedCount, source: row.price ? '自定义单价' : '网关目录价' });
 if (row.reference) estimates.push(row.reference);
 return estimates;
}

function rankValue(row: UsageRow, sort: Ranking) {
 if (sort === 'tokens') return row.totalCount ? row.total : -1;
 if (sort === 'reported') return row.reportedCount ? row.reportedUsd : -1;
 const matching = rowEstimates(row).filter(estimate => estimate.currency === sort);
 return matching.length ? matching.reduce((sum, item) => sum + item.amount, 0) : -1;
}

function PriceEditor({ row, api, onClose, onSaved }: {
 row: UsageRow; api: Api; onClose: () => void; onSaved: () => void;
}) {
 const [error, setError] = useState('');
 const [saving, setSaving] = useState(false);
 const currencyField = useRef<HTMLSelectElement>(null);
 useEffect(() => { currencyField.current?.focus(); }, []);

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

 function submit(event: FormEvent<HTMLFormElement>) {
  event.preventDefault();
  const form = new FormData(event.currentTarget);
  const optional = (key: string) => form.get(key) === '' ? null : Number(form.get(key));
  void update({
   currency: form.get('currency') === 'CNY' ? 'CNY' : 'USD',
   input: Number(form.get('input')), output: Number(form.get('output')),
   cacheRead: optional('cacheRead'), cacheWrite: optional('cacheWrite'),
  });
 }

 return <form className="usage-editor" aria-label={`${row.model} 估算单价`} onSubmit={submit}
  onKeyDown={event => { if (event.key === 'Escape' && !saving) { event.preventDefault(); onClose(); } }}>
  <fieldset disabled={saving}>
   <legend>{row.model} · 每百万 Token 单价</legend>
   <div className="usage-fields">
    <label>币种<select name="currency" defaultValue={row.price?.currency ?? 'USD'} ref={currencyField}><option>USD</option><option>CNY</option></select></label>
    {tokenKinds.map(({ key, label }) => <label key={key}>{label}<input type="number" name={key} min="0" max="1000000" step="0.00000001"
     required={key === 'input' || key === 'output'} placeholder={key === 'cacheRead' || key === 'cacheWrite' ? '可留空' : undefined}
     defaultValue={row.price?.[key] ?? ''}/></label>)}
   </div>
   <p>保存后按当前单价重算此连接和模型的历史估算。缓存单价留空时，含该类缓存的请求无法按此价估算。移除单价后恢复自动估算。</p>
   {error && <div role="alert" className="feedback error">{error}</div>}
   <div className="usage-editor-actions">
    <button className="button primary" type="submit">{saving ? '正在保存…' : '保存单价'}</button>
    <button className="button secondary" type="button" onClick={onClose}>取消</button>
    {row.price && <button className="text-button" type="button" onClick={() => void update(null)}>恢复自动估算</button>}
   </div>
  </fieldset>
 </form>;
}

function UsageRank({ rows, trend, api, refresh }: UsageData & { api: Api; refresh: () => void }) {
 const [choice, setChoice] = useState<Ranking>();
 const [edit, setEdit] = useState<UsageRow>();
 const [showPricing, setShowPricing] = useState(false);
 const activeButton = useRef<HTMLButtonElement>(null);
 const paid = rows.filter(row => row.reportedCount > 0);
 const allEstimates = rows.flatMap(rowEstimates);
 const estimates = currencies.map(currency => {
  const matching = allEstimates.filter(item => item.currency === currency);
  return { currency, count: matching.reduce((sum, item) => sum + item.count, 0), amount: matching.reduce((sum, item) => sum + item.amount, 0) };
 }).filter(item => item.count > 0);
 const sort = choice ?? (paid.length ? 'reported' : estimates[0]?.currency ?? 'tokens');
 const ordered = [...rows].sort((a, b) => rankValue(b, sort) - rankValue(a, sort) || a.model.localeCompare(b.model) || a.connectionId.localeCompare(b.connectionId));
 const requests = rows.reduce((sum, row) => sum + row.requests, 0);
 const unknown = rows.reduce((sum, row) => sum + row.unknown, 0);
 const totalCount = rows.reduce((sum, row) => sum + row.totalCount, 0);
 const total = rows.reduce((sum, row) => sum + row.total, 0);
 const parts: { key: string; label: string; value: number }[] = tokenKinds.map(({ key, label }) => ({ key, label, value: rows.reduce((sum, row) => sum + row[key], 0) }));
 const unsplit = total - parts.reduce((sum, part) => sum + part.value, 0);
 if (unsplit > 0) parts.push({ key: 'unsplit', label: '未细分', value: unsplit });

 function closeEditor() {
  setEdit(undefined);
  activeButton.current?.focus();
 }

 return <>
  <div className="usage-costs">
   <section><h2>供应商上报费用</h2><strong>{paid.length ? money(paid.reduce((sum, row) => sum + row.reportedUsd, 0), 'USD') : '—'}</strong>
    <small>{integers.format(paid.reduce((sum, row) => sum + row.reportedCount, 0))} 次请求返回金额</small></section>
   <section><h2>按单价估算</h2>{estimates.length ? estimates.map(item => <strong key={item.currency}>{money(item.amount, item.currency)}</strong>) : <strong>—</strong>}
    <small>{integers.format(estimates.reduce((sum, item) => sum + item.count, 0))} 次请求按 Token 计价</small></section>
   <section><h2>费用未知</h2><strong>{integers.format(unknown)} <em>次</em></strong><small>共 {integers.format(requests)} 次模型请求</small></section>
  </div>
  <UsageTrend points={trend}/>
  <section className="usage-tokens" aria-label="Token 构成">
   <header><h2>Token 用量 <strong>{totalCount ? integers.format(total) : '—'}</strong></h2>
    <span>{integers.format(totalCount)} / {integers.format(requests)} 次请求返回用量</span></header>
   <div className="usage-stack" aria-hidden="true">{total > 0 && parts.filter(part => part.value > 0).map(part =>
    <span data-kind={part.key} key={part.key} style={{ width: `${part.value / total * 100}%` }}/>)}</div>
   <ul>{parts.map(part => <li key={part.key}><i data-kind={part.key} aria-hidden="true"/>{part.label}
    <b>{part.key === 'unsplit' || rows.some(row => row.metered > 0) ? integers.format(part.value) : '—'}</b></li>)}</ul>
  </section>
  <section className="usage-ranking">
   <header><h2>模型消耗榜</h2><label>排序<select value={sort} onChange={event => {
    const next = event.target.value;
    if (next === 'reported' || next === 'tokens' || next === 'USD' || next === 'CNY') setChoice(next);
   }}>
    <option value="reported">上报费用 · USD</option>{currencies.map(currency => <option key={currency} value={currency}>估算费用 · {currency}</option>)}
    <option value="tokens">Token 用量</option>
   </select></label></header>
   <div className="usage-table-scroll"><table aria-label="按连接和模型汇总的用量与费用">
    <thead><tr><th scope="col">模型 / 连接</th><th scope="col">Token</th><th scope="col">供应商上报</th><th scope="col">按价估算</th><th scope="col">费用未知</th>{showPricing && <th scope="col">自定义单价</th>}</tr></thead>
    <tbody>{ordered.map(row => {
     const prices = rowEstimates(row);
     const open = showPricing && edit?.connectionId === row.connectionId && edit.model === row.model;
     return <Fragment key={JSON.stringify([row.connectionId, row.model])}><tr>
      <th scope="row"><strong>{row.model}</strong><small>{row.connectionName} · {integers.format(row.requests)} 次请求</small></th>
      <td data-label="Token">{row.totalCount ? integers.format(row.total) : '—'}</td>
      <td data-label="供应商上报">{row.reportedCount ? money(row.reportedUsd, 'USD') : '—'}</td>
      <td data-label="按价估算">{prices.length ? prices.map(item => <div key={item.source}>{money(item.amount, item.currency)}<small>{item.source}</small></div>) : '—'}</td>
      <td data-label="费用未知">{integers.format(row.unknown)} 次</td>
      {showPricing && <td data-label="自定义单价"><button type="button" className="text-button usage-edit-toggle" aria-expanded={open}
       aria-label={`${row.connectionName} ${row.model} 的估算单价`} onClick={event => {
        activeButton.current = event.currentTarget;
        setEdit(open ? undefined : row);
       }}>{row.price ? '编辑' : '自定义'}<ChevronDown size={13} aria-hidden="true"/></button></td>}
     </tr>{open && <tr><td colSpan={6} className="usage-editor-cell"><PriceEditor row={row} api={api} onClose={closeEditor} onSaved={() => { closeEditor(); refresh(); }}/></td></tr>}</Fragment>;
    })}</tbody>
   </table></div>
   <p className="usage-footnote">供应商返回金额时优先显示。网关目录价来自调用时的连接，模型参考价按本版价目估算，中转加价、套餐和折扣以供应商账单为准。缺少可用价格或 Token 明细的请求计入费用未知。</p>
   <button type="button" className="text-button" aria-expanded={showPricing} onClick={() => {
    setShowPricing(!showPricing); setEdit(undefined);
   }}>{showPricing ? '收起自定义单价' : '自定义单价（可选）'}</button>
  </section>
 </>;
}

export function UsageDashboard({ api, onSettings }: { api: Api; onSettings: () => void }) {
 const [days, setDays] = useState<number>(7);
 const [refresh, setRefresh] = useState(0);
 const [data, setData] = useState<UsageData>();
 const [error, setError] = useState('');
 const [loading, setLoading] = useState(true);
 useEffect(() => {
  const controller = new AbortController();
  setLoading(true);
  setError('');
  api<UsageData>(`usage?days=${days}`, undefined, controller.signal)
   .then(result => { if (!controller.signal.aborted) setData(result); })
   .catch(err => { if (!controller.signal.aborted) { setData(undefined); setError(err instanceof Error ? err.message : '无法读取用量'); } })
   .finally(() => { if (!controller.signal.aborted) setLoading(false); });
  return () => controller.abort();
 }, [api, days, refresh]);

 return <div className="usage-page">
  <div className="review-controls">
   <div className="segments" role="group" aria-label="用量时间范围">{periods.map(period => <button key={period.days} type="button" aria-pressed={days === period.days} onClick={() => {
    if (days !== period.days) { setData(undefined); setDays(period.days); }
   }}>{period.label}</button>)}</div>
   <button className="button secondary" type="button" disabled={loading} onClick={() => setRefresh(value => value + 1)}><RefreshCw size={14} aria-hidden="true"/>刷新</button>
  </div>
  {error && <div className="feedback error" role="alert">{error}<button type="button" className="button secondary" onClick={() => setRefresh(value => value + 1)}>重试</button></div>}
  {!data && loading && <EagleLoading label="正在读取用量"/>}
  {data && (data.rows.length ? <UsageRank rows={data.rows} trend={data.trend} api={api} refresh={() => setRefresh(value => value + 1)}/> :
   <div className="empty"><span className="empty-icon"><ChartNoAxesColumnIncreasing size={24}/></span><h3>这段时间没有模型请求</h3>
    <p>首次运行回顾、会话提炼、模型报告或测试连接后，用量会出现在这里。</p>
    <div className="usage-empty-actions">{days !== 0 && <button className="button secondary" type="button" onClick={() => { setData(undefined); setDays(0); }}>查看全部时间</button>}
     <button className="button secondary" type="button" onClick={onSettings}>查看模型连接</button></div>
   </div>)}
 </div>;
}
