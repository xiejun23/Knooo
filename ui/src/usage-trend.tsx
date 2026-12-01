import { useRef, useState } from 'react';

export type UsagePoint = {
 label: string;
 period: string;
 total: number;
 totalCount: number;
 requests: number;
 costUsd: number;
 costCny: number;
 costCount: number;
};

export type DisplayCurrency = 'auto' | 'CNY' | 'USD';

const integers = new Intl.NumberFormat('zh-CN');
const compactTicks = new Intl.NumberFormat('zh-CN', { notation: 'compact', maximumFractionDigits: 1 });

export function formatMoney(value: number, currency: 'USD' | 'CNY'): string {
 const symbol = currency === 'CNY' ? '¥' : '$';
 if (value === 0) return `${symbol}0.00`;
 const abs = Math.abs(value);
 if (abs < 0.0001) return `${symbol}<0.0001`;
 const digits = abs < 0.01 ? 4 : abs < 1 ? 3 : 2;
 return `${symbol}${value.toLocaleString('zh-CN', { minimumFractionDigits: digits, maximumFractionDigits: digits })}`;
}

export function formatExactMoney(value: number, currency: 'USD' | 'CNY'): string {
 if (value > 0 && value < 0.00000001) return `${currency} <0.00000001`;
 return `${currency} ${value.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 8 })}`;
}

export function convertCost(usd: number, cny: number, target: 'USD' | 'CNY', usdToCny: number): number {
 return target === 'CNY' ? cny + usd * usdToCny : usd + cny / usdToCny;
}

function pointCostValue(point: UsagePoint, targetCurrency: 'USD' | 'CNY', usdToCny: number): number {
 return convertCost(point.costUsd, point.costCny, targetCurrency, usdToCny);
}

function formatCostTick(value: number, currency: 'USD' | 'CNY'): string {
 const symbol = currency === 'CNY' ? '¥' : '$';
 if (value === 0) return `${symbol}0`;
 if (value < 0.01) return `${symbol}${value.toFixed(4)}`;
 if (value < 1) return `${symbol}${value.toFixed(2)}`;
 return `${symbol}${compactTicks.format(value)}`;
}

function describePoint(point: UsagePoint, targetCurrency: 'USD' | 'CNY', usdToCny: number, isConverted: boolean): string {
 const requests = `${integers.format(point.requests)} 次请求`;
 if (!point.requests) return '0 次请求';
 const parts: string[] = [];
 if (point.costCount > 0) {
  if (isConverted) {
   const val = pointCostValue(point, targetCurrency, usdToCny);
   parts.push(`约 ${formatMoney(val, targetCurrency)}`);
  } else {
   const raw: string[] = [];
   if (point.costUsd > 0 || (point.costCny === 0 && point.costCount > 0)) raw.push(formatMoney(point.costUsd, 'USD'));
   if (point.costCny > 0) raw.push(formatMoney(point.costCny, 'CNY'));
   parts.push(raw.join(' + '));
  }
 }
 if (point.totalCount > 0) {
  parts.push(`${integers.format(point.total)} Token`);
 } else {
  parts.push('未返回 Token');
 }
 const missing = point.requests - point.totalCount;
 parts.push(missing > 0 && point.totalCount > 0 ? `${requests}（${missing} 次无 Token）` : requests);
 return parts.join(' · ');
}

export function UsageTrend({
 points,
 displayCurrency,
 usdToCny,
}: {
 points: UsagePoint[];
 displayCurrency: DisplayCurrency;
 usdToCny: number;
}) {
 const [choice, setChoice] = useState<'cost' | 'total' | 'requests'>();
 const [selected, setSelected] = useState<number>();
 const bars = useRef<HTMLDivElement>(null);
 if (!points.length) return null;

 const hasCost = points.some(point => point.costCount > 0);
 const hasTokens = points.some(point => point.totalCount > 0);
 const hasUSD = points.some(point => point.costUsd > 0);
 const hasCNY = points.some(point => point.costCny > 0);
 const chartCurrency: 'USD' | 'CNY' = displayCurrency === 'auto'
  ? (hasCNY && !hasUSD ? 'CNY' : hasUSD && !hasCNY ? 'USD' : 'CNY')
  : displayCurrency;
 const isConverted = displayCurrency !== 'auto' || (hasUSD && hasCNY);

 const metric = choice ?? (hasCost ? 'cost' : hasTokens ? 'total' : 'requests');
 const latest = points.reduce((last, point, index) => (point.requests ? index : last), 0);
 const active = selected !== undefined && selected < points.length ? selected : latest;

 const values = points.map(point => {
  if (metric === 'cost') return pointCostValue(point, chartCurrency, usdToCny);
  return point[metric];
 });
 const rawMax = Math.max(...values, 0);
 let ceiling: number;
 if (metric === 'cost') {
  const safeMax = Math.max(0.0004, rawMax);
  const unit = 10 ** Math.floor(Math.log10(safeMax));
  ceiling = ([1, 2, 4, 6, 8, 10].find(step => step * unit >= safeMax) ?? 10) * unit;
 } else {
  const safeMax = Math.max(2, rawMax);
  const unit = 10 ** Math.floor(Math.log10(safeMax));
  ceiling = ([1, 2, 4, 6, 8, 10].find(step => step * unit >= safeMax) ?? 10) * unit;
 }

 const middle = Math.floor((points.length - 1) / 2);
 const formatTick = (v: number) => (metric === 'cost' ? formatCostTick(v, chartCurrency) : compactTicks.format(v));

 return (
  <section className="usage-trend" aria-labelledby="usage-trend-heading">
   <header>
    <div className="usage-trend-title">
     <h2 id="usage-trend-heading">消耗趋势</h2>
     {metric === 'cost' && isConverted && (
      <span className="usage-trend-note">折合 {chartCurrency}</span>
     )}
    </div>
    <div className="segments" role="group" aria-label="趋势指标">
     <button type="button" aria-pressed={metric === 'cost'} onClick={() => setChoice('cost')}>费用</button>
     <button type="button" aria-pressed={metric === 'total'} onClick={() => setChoice('total')}>Token</button>
     <button type="button" aria-pressed={metric === 'requests'} onClick={() => setChoice('requests')}>请求次数</button>
    </div>
   </header>
   <div className="usage-trend-chart">
    <div className="usage-trend-scale" aria-hidden="true">
     <span>{formatTick(ceiling)}</span>
     <span>{formatTick(ceiling / 2)}</span>
     <span>{metric === 'cost' ? formatCostTick(0, chartCurrency) : '0'}</span>
    </div>
    <div className="usage-trend-bars" role="group" aria-label="各时段用量" data-dense={points.length > 7} ref={bars}>
     {points.map((point, i) => {
      const value = values[i];
      const missing = (metric === 'total' && point.requests > 0 && !point.totalCount) ||
       (metric === 'cost' && point.requests > 0 && !point.costCount);
      const tick = points.length <= 7 || i === 0 || i === middle || i === points.length - 1;
      const heightPct = ceiling > 0 ? Math.min(100, (value / ceiling) * 100) : 0;
      return (
       <button
        type="button"
        key={point.period}
        tabIndex={i === active ? 0 : -1}
        aria-pressed={i === active}
        aria-label={`${point.period}，${describePoint(point, chartCurrency, usdToCny, isConverted)}`}
        onFocus={() => setSelected(i)}
        onClick={() => setSelected(i)}
        onPointerEnter={event => { if (event.pointerType === 'mouse') setSelected(i); }}
        onKeyDown={event => {
         const positions: Record<string, number> = { ArrowLeft: i - 1, ArrowRight: i + 1, Home: 0, End: points.length - 1 };
         const position = positions[event.key];
         if (typeof position !== 'number') return;
         event.preventDefault();
         const target = bars.current?.children.item(Math.max(0, Math.min(points.length - 1, position)));
         if (target instanceof HTMLButtonElement) target.focus();
        }}
       >
        <span
         aria-hidden="true"
         className={missing ? 'usage-trend-missing' : 'usage-trend-bar'}
         style={{ height: `${heightPct}%`, minHeight: value > 0 ? 2 : undefined }}
        />
        {tick && (
         <small aria-hidden="true" className={i === middle || i === 0 || i === points.length - 1 ? '' : 'wide-tick'}>
          {point.label}
         </small>
        )}
       </button>
      );
     })}
    </div>
   </div>
   <p className="usage-trend-detail">
    <strong>{points[active].period}</strong>
    <span>{describePoint(points[active], chartCurrency, usdToCny, isConverted)}</span>
   </p>
  </section>
 );
}
