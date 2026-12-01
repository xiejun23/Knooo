import { useRef, useState } from 'react';

export type UsagePoint = { label: string; period: string; total: number; totalCount: number; requests: number };

const numbers = new Intl.NumberFormat('zh-CN');
const ticks = new Intl.NumberFormat('zh-CN', { notation: 'compact', maximumFractionDigits: 1 });

function describe(point: UsagePoint) {
 const requests = `${numbers.format(point.requests)} 次请求`;
 if (!point.requests) return '0 次请求';
 if (!point.totalCount) return `${requests} · 未返回 Token`;
 const missing = point.requests - point.totalCount;
 return `${numbers.format(point.total)} Token · ${requests}${missing ? `（${missing} 次未返回 Token）` : ''}`;
}

export function UsageTrend({ points }: { points: UsagePoint[] }) {
 const [choice, setChoice] = useState<'total' | 'requests'>();
 const [selected, setSelected] = useState<number>();
 const bars = useRef<HTMLDivElement>(null);
 if (!points.length) return null;
 const metric = choice ?? (points.some(point => point.totalCount > 0) ? 'total' : 'requests');
 const latest = points.reduce((last, point, index) => point.requests ? index : last, 0);
 const active = selected !== undefined && selected < points.length ? selected : latest;
 const maximum = Math.max(2, ...points.map(point => point[metric]));
 const unit = 10 ** Math.floor(Math.log10(maximum));
 const ceiling = ([1, 2, 4, 6, 8, 10].find(step => step * unit >= maximum) ?? 10) * unit;
 const middle = Math.floor((points.length - 1) / 2);
 return <section className="usage-trend" aria-labelledby="usage-trend-heading">
  <header><h2 id="usage-trend-heading">用量趋势</h2>
   <div className="segments" role="group" aria-label="趋势指标">
    <button type="button" aria-pressed={metric === 'total'} onClick={() => setChoice('total')}>Token</button>
    <button type="button" aria-pressed={metric === 'requests'} onClick={() => setChoice('requests')}>请求次数</button>
   </div>
  </header>
  <div className="usage-trend-chart">
   <div className="usage-trend-scale" aria-hidden="true"><span>{ticks.format(ceiling)}</span><span>{ticks.format(ceiling / 2)}</span><span>0</span></div>
   <div className="usage-trend-bars" role="group" aria-label="各时段用量" data-dense={points.length > 7} ref={bars}>
    {points.map((point, i) => {
     const missing = metric === 'total' && point.requests > 0 && !point.totalCount;
     const tick = points.length <= 7 || i === 0 || i === middle || i === points.length - 1;
     return <button type="button" key={point.period} tabIndex={i === active ? 0 : -1} aria-pressed={i === active}
      aria-label={`${point.period}，${describe(point)}`} onFocus={() => setSelected(i)} onClick={() => setSelected(i)}
      onPointerEnter={event => { if (event.pointerType === 'mouse') setSelected(i); }}
      onKeyDown={event => {
       const positions: Record<string, number> = { ArrowLeft: i - 1, ArrowRight: i + 1, Home: 0, End: points.length - 1 };
       const position = positions[event.key];
       if (typeof position !== 'number') return;
       event.preventDefault();
       const target = bars.current?.children.item(Math.max(0, Math.min(points.length - 1, position)));
       if (target instanceof HTMLButtonElement) target.focus();
      }}>
      <span aria-hidden="true" className={missing ? 'usage-trend-missing' : 'usage-trend-bar'}
       style={{height: `${point[metric] / ceiling * 100}%`, minHeight: point[metric] > 0 ? 1 : undefined}}/>
      {tick && <small aria-hidden="true" className={i === middle || i === 0 || i === points.length - 1 ? '' : 'wide-tick'}>{point.label}</small>}
     </button>;
    })}
   </div>
  </div>
  <p className="usage-trend-detail"><strong>{points[active].period}</strong>{describe(points[active])}</p>
 </section>;
}
