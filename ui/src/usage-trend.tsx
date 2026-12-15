import { useId, useRef, useState } from 'react';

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
 const [chartKind, setChartKind] = useState<'area' | 'bar'>('area');
 const [selected, setSelected] = useState<number>();
 const bars = useRef<HTMLDivElement>(null);
 const areaGradId = useId();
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
 const avgVal = values.length > 0 ? values.reduce((a, b) => a + b, 0) / values.length : 0;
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

 // Build smooth SVG area/line coordinates
 const svgW = 580;
 const svgH = 164;
 const padL = 14;
 const padR = 14;
 const padT = 14;
 const padB = 14;
 const plotW = svgW - padL - padR;
 const plotH = svgH - padT - padB;
 const coords = values.map((v, i) => {
  const x = points.length === 1 ? padL + plotW / 2 : padL + (i / (points.length - 1)) * plotW;
  const y = padT + plotH - (ceiling > 0 ? Math.min(1, v / ceiling) * plotH : 0);
  return { x, y, v };
 });
 const avgY = padT + plotH - (ceiling > 0 ? Math.min(1, avgVal / ceiling) * plotH : 0);
 let linePath = '';
 if (coords.length === 1) {
  linePath = `M ${coords[0].x} ${coords[0].y}`;
 } else if (coords.length > 1) {
  linePath = `M ${coords[0].x.toFixed(1)} ${coords[0].y.toFixed(1)}`;
  for (let i = 0; i < coords.length - 1; i++) {
   const p0 = coords[i];
   const p1 = coords[i + 1];
   const midX = ((p0.x + p1.x) / 2).toFixed(1);
   linePath += ` C ${midX} ${p0.y.toFixed(1)}, ${midX} ${p1.y.toFixed(1)}, ${p1.x.toFixed(1)} ${p1.y.toFixed(1)}`;
  }
 }
 const baselineY = (padT + plotH).toFixed(1);
 const areaPath = coords.length > 1
  ? `${linePath} L ${coords[coords.length - 1].x.toFixed(1)} ${baselineY} L ${coords[0].x.toFixed(1)} ${baselineY} Z`
  : '';

 return (
  <section className="usage-trend" aria-labelledby="usage-trend-heading">
   <header>
    <div className="usage-trend-title">
     <h2 id="usage-trend-heading">消耗趋势</h2>
     {metric === 'cost' && isConverted && (
      <span className="usage-trend-note">折合 {chartCurrency}</span>
     )}
    </div>
    <div className="usage-trend-controls">
     <div className="segments" role="group" aria-label="图表形态">
      <button type="button" aria-pressed={chartKind === 'area'} onClick={() => setChartKind('area')}>曲线</button>
      <button type="button" aria-pressed={chartKind === 'bar'} onClick={() => setChartKind('bar')}>柱状</button>
     </div>
     <div className="segments" role="group" aria-label="趋势指标">
      <button type="button" aria-pressed={metric === 'cost'} onClick={() => setChoice('cost')}>费用</button>
      <button type="button" aria-pressed={metric === 'total'} onClick={() => setChoice('total')}>Token</button>
      <button type="button" aria-pressed={metric === 'requests'} onClick={() => setChoice('requests')}>请求</button>
     </div>
    </div>
   </header>

   {chartKind === 'area' ? (
    <div className="usage-trend-chart usage-trend-area-wrap">
     <div className="usage-trend-scale" aria-hidden="true">
      <span>{formatTick(ceiling)}</span>
      <span>{formatTick(ceiling / 2)}</span>
      <span>{metric === 'cost' ? formatCostTick(0, chartCurrency) : '0'}</span>
     </div>
     <div className="usage-area-stage">
      <svg className="usage-area-svg" viewBox={`0 0 ${svgW} ${svgH}`} preserveAspectRatio="none" role="img" aria-label="用量趋势曲线图">
       <defs>
        <linearGradient id={areaGradId} x1="0" y1="0" x2="0" y2="1">
         <stop offset="0%" stopColor="#215c9e" stopOpacity="0.18" />
         <stop offset="100%" stopColor="#215c9e" stopOpacity="0.01" />
        </linearGradient>
       </defs>
       <line className="usage-grid-line" x1={padL} y1={padT} x2={svgW - padR} y2={padT} />
       <line className="usage-grid-line" x1={padL} y1={padT + plotH / 2} x2={svgW - padR} y2={padT + plotH / 2} />
       <line className="usage-grid-line is-base" x1={padL} y1={padT + plotH} x2={svgW - padR} y2={padT + plotH} />
       {avgVal > 0 && (
        <g className="usage-avg-group" aria-hidden="true">
         <line className="usage-avg-line" x1={padL} y1={avgY} x2={svgW - padR} y2={avgY} />
         <text className="usage-avg-label" x={svgW - padR - 2} y={Math.max(padT + 9, avgY - 4)} textAnchor="end">
          均 {formatTick(avgVal)}
         </text>
        </g>
       )}
       {areaPath && <path className="usage-area-fill" d={areaPath} fill={`url(#${areaGradId})`} />}
       {linePath && <path className="usage-area-line" d={linePath} />}
       {coords[active] && (
        <line className="usage-cursor-line" x1={coords[active].x} y1={padT} x2={coords[active].x} y2={padT + plotH} />
       )}
       {coords.map((pt, i) => (
        <g key={points[i].period}>
         {i === active && <circle className="usage-point-halo" cx={pt.x} cy={pt.y} r="7.5" />}
         <circle
          className={`usage-point-dot${i === active ? ' is-active' : ''}${pt.v === 0 ? ' is-zero' : ''}`}
          cx={pt.x}
          cy={pt.y}
          r={i === active ? 4 : 2.5}
         />
         <rect
          className="usage-point-hit"
          x={points.length === 1 ? padL : pt.x - plotW / Math.max(2, (points.length - 1) * 2)}
          y={0}
          width={points.length === 1 ? plotW : plotW / Math.max(1, points.length - 1)}
          height={svgH}
          onMouseEnter={() => setSelected(i)}
          onClick={() => setSelected(i)}
         />
        </g>
       ))}
       {coords[active] && (() => {
        const pt = coords[active];
        const tipText = metric === 'cost'
         ? formatMoney(pt.v, chartCurrency)
         : metric === 'total'
          ? compactTicks.format(pt.v)
          : `${pt.v} 次`;
        const boxW = Math.max(46, tipText.length * 7.2 + 14);
        const clampedX = Math.min(svgW - padR - boxW / 2, Math.max(padL + boxW / 2, pt.x));
        const above = pt.y > padT + 26;
        const boxY = above ? pt.y - 28 : pt.y + 11;
        return (
         <g className="usage-svg-tooltip" pointerEvents="none">
          <rect x={clampedX - boxW / 2} y={boxY} width={boxW} height="20" rx="5" />
          <text x={clampedX} y={boxY + 13.5} textAnchor="middle">{tipText}</text>
         </g>
        );
       })()}
      </svg>
      <div className="usage-area-ticks" aria-hidden="true">
       {points.map((point, i) => {
        const show = points.length <= 7 || i === 0 || i === middle || i === points.length - 1;
        return <span key={point.period} className={i === active ? 'is-active' : undefined}>{show ? point.label : ''}</span>;
       })}
      </div>
     </div>
    </div>
   ) : (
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
   )}
   <p className="usage-trend-detail">
    <strong>{points[active].period}</strong>
    <span>{describePoint(points[active], chartCurrency, usdToCny, isConverted)}</span>
    {avgVal > 0 && <em className="usage-trend-avg">均值 {formatTick(avgVal)}</em>}
   </p>
  </section>
 );
}

export const donutPalette = ['#2563eb', '#10b981', '#f59e0b', '#8b5cf6', '#ec4899', '#64748b'];

export type DonutItem = {
 key: string;
 label: string;
 sublabel: string;
 value: number;
 displayValue: string;
};

export function UsageDonut({
 title,
 items,
 centerTotal,
 centerCaption,
 selectedKey,
 onSelect,
}: {
 title: string;
 items: DonutItem[];
 centerTotal: string;
 centerCaption: string;
 selectedKey: string;
 onSelect: (key: string) => void;
}) {
 const [hoveredKey, setHoveredKey] = useState('');
 const total = items.reduce((sum, item) => sum + item.value, 0);
 if (!items.length || total <= 0) return null;

 const size = 152;
 const stroke = 15;
 const radius = (size - stroke) / 2 - 4;
 const circumference = 2 * Math.PI * radius;

 let acc = 0;
 const slices = items.map((item, idx) => {
  const frac = item.value / total;
  const len = frac * circumference;
  const offset = acc;
  acc += len;
  const gap = items.length > 1 ? 3 : 0;
  return {
   ...item,
   pct: Math.round(frac * 100),
   color: donutPalette[idx % donutPalette.length],
   dashArray: `${Math.max(2, len - gap)} ${circumference}`,
   dashOffset: -offset,
  };
 });

 const focused = slices.find(s => s.key === (hoveredKey || selectedKey));

 return (
  <section className="usage-donut-card" aria-labelledby="usage-donut-heading">
   <header className="usage-donut-head">
    <h2 id="usage-donut-heading">{title}</h2>
    {selectedKey && (
     <button type="button" className="text-button usage-inline-link" onClick={() => onSelect('')}>
      全部
     </button>
    )}
   </header>
   <div className="usage-donut-body">
    <div className="usage-donut-visual">
     <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} role="img" aria-label={title}>
      <circle className="usage-donut-inner-ring" cx={size / 2} cy={size / 2} r={radius - stroke / 2 - 5} />
      <circle className="usage-donut-track" cx={size / 2} cy={size / 2} r={radius} strokeWidth={stroke} />
      {slices.map(slice => {
       const isFocused = slice.key === hoveredKey || slice.key === selectedKey;
       const isDim = (hoveredKey || selectedKey) && !isFocused;
       return (
        <circle
         key={slice.key}
         className={`usage-donut-slice${isDim ? ' is-dim' : ''}${isFocused ? ' is-focus' : ''}`}
         cx={size / 2}
         cy={size / 2}
         r={radius}
         stroke={slice.color}
         strokeWidth={isFocused ? stroke + 3 : stroke}
         strokeDasharray={slice.dashArray}
         strokeDashoffset={slice.dashOffset}
         transform={`rotate(-90 ${size / 2} ${size / 2})`}
         onMouseEnter={() => setHoveredKey(slice.key)}
         onMouseLeave={() => setHoveredKey('')}
         onClick={() => onSelect(selectedKey === slice.key ? '' : slice.key)}
        />
       );
      })}
     </svg>
     <div className="usage-donut-center">
      <strong>{focused ? `${focused.pct}%` : centerTotal}</strong>
      <span title={focused?.label}>{focused ? focused.label : centerCaption}</span>
     </div>
    </div>
    <ul className="usage-donut-legend">
     {slices.map(slice => {
      const active = selectedKey === slice.key;
      return (
       <li key={slice.key}>
        <button
         type="button"
         className={`usage-donut-row${active ? ' is-active' : ''}`}
         onMouseEnter={() => setHoveredKey(slice.key)}
         onMouseLeave={() => setHoveredKey('')}
         onClick={() => onSelect(active ? '' : slice.key)}
        >
         <i style={{ background: slice.color }} aria-hidden="true" />
         <span className="usage-donut-name">
          <strong title={slice.label}>{slice.label}</strong>
          <small>{slice.sublabel}</small>
         </span>
         <span className="usage-donut-stat">
          <b>{slice.displayValue}</b>
          <em>{slice.pct}%</em>
         </span>
        </button>
       </li>
      );
     })}
    </ul>
   </div>
  </section>
 );
}
