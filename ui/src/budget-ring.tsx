import { useEffect, useId, useRef, useState } from 'react';
import { ArrowRight, Settings } from 'lucide-react';
import { formatExactMoney, formatMoney } from './usage-trend';
import './budget-ring.css';

export type BudgetHealth = 'green' | 'yellow' | 'red' | 'idle' | 'free' | 'unbounded';

export type UsageBudget = {
 configured: boolean;
 connectionId?: string;
 connectionName?: string;
 model?: string;
 free: boolean;
 budgetAmount: number;
 budgetCurrency: 'CNY' | 'USD';
 budgetPeriod: 'daily' | 'monthly';
 spentAmount: number;
 spentCurrency: 'CNY' | 'USD';
 percent: number;
 health: BudgetHealth;
 exceeded: boolean;
 requests: number;
 unknown: number;
 pending?: boolean;
 usdToCny: number;
};

export type UsageBudgets = { review: UsageBudget; observer: UsageBudget };
export const budgetTasks = [
 { key:'review', label:'工作回顾' },
 { key:'observer', label:'AI 记忆' },
] as const;

function healthMeta(budget: UsageBudget): { label: string; tone: 'green' | 'yellow' | 'red' | 'neutral' } {
 if (budget.pending && !budget.free) return { label: '待设额度', tone: 'yellow' };
 if (budget.free) return { label: '免费模型', tone: 'green' };
 switch (budget.health) {
  case 'green':
   return { label: '额度健康', tone: 'green' };
  case 'yellow':
   return { label: '接近限额', tone: 'yellow' };
  case 'red':
   return { label: budget.exceeded ? '已达上限' : '额度紧张', tone: 'red' };
  case 'unbounded':
   return { label: '未设上限', tone: 'yellow' };
  default:
   return { label: '未配置模型', tone: 'neutral' };
 }
}

function percentText(percent:number) {
 if (percent>0 && percent<1) return '<1%';
 if (percent>100 && percent<101) return '>100%';
 return Math.floor(percent)+'%';
}

function centerLabel(budget:UsageBudget) {
 if (budget.free) return '免';
 if (budget.pending) return '待设';
 if (!budget.configured) return '—';
 if (budget.budgetAmount<=0) return '∞';
 return budget.percent>100?'100+':percentText(budget.percent);
}

function BudgetBadge({budget}:{budget:UsageBudget}) {
 const gradId = useId();
 const tailGradId = useId();
 const meta = healthMeta(budget);
 const size = 28;
 const stroke = 2.2;
 const radius = (size - stroke) / 2 - 1;
 const circumference = 2 * Math.PI * radius;
 const hasQuota = budget.configured && !budget.free && !budget.pending && budget.budgetAmount > 0;
 const visualPercent = hasQuota ? Math.min(100,budget.percent) : 0;
 const dashOffset = circumference * (1 - visualPercent / 100);
 const pctText = centerLabel(budget);
 const gradientStops: Record<'green' | 'yellow' | 'red' | 'neutral', [string, string]> = {
  green: ['#34d399', '#15803d'],
  yellow: ['#fbbf24', '#d97706'],
  red: ['#f87171', '#dc2626'],
  neutral: ['#60a5fa', '#215c9e'],
 };
 const rocketColors: Record<'green' | 'yellow' | 'red' | 'neutral', { body: string; fin: string; tail: string }> = {
  green: { body: '#10b981', fin: '#047857', tail: '#34d399' },
  yellow: { body: '#f59e0b', fin: '#b45309', tail: '#fbbf24' },
  red: { body: '#ef4444', fin: '#b91c1c', tail: '#f87171' },
  neutral: { body: '#2563eb', fin: '#1d4ed8', tail: '#60a5fa' },
 };
 const [gradStart, gradEnd] = gradientStops[meta.tone];
 const rocketPalette = rocketColors[meta.tone];
 const tailArcLen = circumference * 0.24;

 return (
  <span className="budget-ring-badge" aria-hidden="true">
     <svg className="budget-ring-svg" width={size} height={size} viewBox={`0 0 ${size} ${size}`} aria-hidden="true">
      <defs>
       <linearGradient id={gradId} x1="0%" y1="0%" x2="100%" y2="100%">
        <stop offset="0%" stopColor={gradStart} />
        <stop offset="100%" stopColor={gradEnd} />
       </linearGradient>
       <linearGradient id={tailGradId} x1="100%" y1="0%" x2="0%" y2="100%">
        <stop offset="0%" stopColor="#fb923c" stopOpacity="0.92" />
        <stop offset="38%" stopColor={rocketPalette.tail} stopOpacity="0.58" />
        <stop offset="100%" stopColor={rocketPalette.tail} stopOpacity="0" />
       </linearGradient>
      </defs>
      <circle className="budget-ring-face" cx={size / 2} cy={size / 2} r={radius - stroke / 2} />
      <circle className="budget-ring-track" cx={size / 2} cy={size / 2} r={radius} strokeWidth={stroke} />
      {visualPercent > 0 && (
       <circle
        className="budget-ring-fill"
        cx={size / 2}
        cy={size / 2}
        r={radius}
        stroke={`url(#${gradId})`}
        strokeWidth={stroke}
        strokeDasharray={circumference}
        strokeDashoffset={dashOffset}
        strokeLinecap="butt"
        transform={`rotate(-90 ${size / 2} ${size / 2})`}
       />
      )}
      <g className="budget-rocket-orbit" style={{ transformOrigin: `${size / 2}px ${size / 2}px` }}>
       <circle
        className="budget-rocket-tail-arc"
        cx={size / 2}
        cy={size / 2}
        r={radius}
        stroke={`url(#${tailGradId})`}
        strokeWidth={2.2}
        strokeDasharray={`${tailArcLen} ${circumference}`}
        strokeLinecap="round"
        transform={`rotate(-182 ${size / 2} ${size / 2})`}
       />
       <g transform={`translate(${size / 2}, ${size / 2 - radius})`}>
        <path className="budget-rocket-flame-outer" d="M -3.1 0 L -6.0 -1.35 L -4.8 0 L -6.0 1.35 Z" />
        <path className="budget-rocket-flame-inner" d="M -2.9 0 L -4.7 -0.65 L -4.0 0 L -4.7 0.65 Z" />
        <path fill={rocketPalette.fin} d="M -1.8 -1.0 L -3.3 -2.3 L -2.6 -0.6 Z M -1.8 1.0 L -3.3 2.3 L -2.6 0.6 Z" />
        <path fill={rocketPalette.body} d="M 3.4 0 C 2.1 -1.45 0.2 -1.6 -2.3 -1.15 L -2.9 0 L -2.3 1.15 C 0.2 1.6 2.1 1.45 3.4 0 Z" />
        <circle className="budget-rocket-window" cx="0.35" cy="0" r="0.72" />
       </g>
      </g>
     </svg>
     <span className={`budget-ring-text ${pctText.length >= 3 ? 'is-compact' : ''}`}>{pctText}</span>
  </span>
 );
}

export function BudgetSummary({budgets,only}:{budgets:UsageBudgets;only?:keyof UsageBudgets}) {
 return <div className="budget-summary">
  {budgetTasks.map(({key,label})=>{
   if(only && key!==only) return null;
   const b=budgets[key];
   const meta=healthMeta(b);
   const pending=b.pending&&!b.free;
   const limited=b.budgetAmount>0&&!pending;
   const model=[b.connectionName,b.model].filter(Boolean).join(' / ');
   const showMeter=limited&&b.configured&&!b.free;
   const balance=b.percent===100?0:b.budgetAmount-b.spentAmount;
   return <section key={key} aria-label={label+'费用额度'}>
    <div className="budget-popover-head">
     <strong>{label}</strong>
     <span className={`budget-status-pill tone-${meta.tone}`}>
      {meta.label}{showMeter && ' '+percentText(b.percent)}
     </span>
    </div>
    {model && <div className="budget-summary-model" title={model}>{model}</div>}
    <div className="budget-summary-amounts">
     <span>{b.budgetPeriod==='daily'?'今日':'本月'}已用 <b title={formatExactMoney(b.spentAmount,b.spentCurrency)}>{formatMoney(b.spentAmount,b.spentCurrency)}</b></span>
     {limited && <span>上限 <b>{formatMoney(b.budgetAmount,b.budgetCurrency)}</b></span>}
    </div>
    {showMeter && <div className="budget-meter" aria-hidden="true">
     <span className={`budget-meter-bar tone-${meta.tone}`} style={{width:Math.min(100,b.percent)+'%'}}/>
    </div>}
    {only && <p className="budget-popover-note">{b.requests} 次请求{showMeter && (balance<0?'，超出 ':'，剩余 ')+formatMoney(Math.abs(balance),b.budgetCurrency)}</p>}
    {pending && <p className="budget-popover-warn">请先设置{label}额度，再使用付费模型。</p>}
    {!pending && b.exceeded && !b.free && <p className="budget-popover-warn">{label}的付费调用已暂停。</p>}
    {b.unknown>0 && <p className="budget-popover-note">另有 {b.unknown} 次费用未知，未计入已用金额。</p>}
   </section>;
  })}
 </div>;
}

export function BudgetHealthRing({
 budget,
 onInspect,
 onOpenUsage,
 onOpenSettings,
}: {
 budget?: UsageBudgets;
 onInspect: () => void;
 onOpenUsage: () => void;
 onOpenSettings: () => void;
}) {
 const [active,setActive]=useState<keyof UsageBudgets>();
 const [pinned,setPinned]=useState(false);
 const wrapRef=useRef<HTMLDivElement>(null);
 const hideTimer=useRef<number|undefined>(undefined);
 const popoverId=useId();

 function cancelHide() {
  window.clearTimeout(hideTimer.current);
 }
 function close() {
  cancelHide();
  setActive(undefined);
  setPinned(false);
 }
 function show(key:keyof UsageBudgets) {
  cancelHide();
  if (active!==key) {
   setActive(key);
   setPinned(false);
   onInspect();
  }
 }
 useEffect(()=>{
  if (!active) return;
  function outside(event:PointerEvent) {
   if (event.target instanceof Node && !wrapRef.current?.contains(event.target)) close();
  }
  function escape(event:KeyboardEvent) {
   if(event.key!=='Escape')return;
   if(wrapRef.current?.contains(document.activeElement)) {
    wrapRef.current.querySelector<HTMLButtonElement>('button[aria-expanded=true]')?.focus();
   }
   close();
  }
  document.addEventListener('pointerdown',outside);
  document.addEventListener('keydown',escape);
  return ()=>{
   cancelHide();
   document.removeEventListener('pointerdown',outside);
   document.removeEventListener('keydown',escape);
  };
 },[active]);

 if(!budget)return null;
 return (
  <div className="budget-ring-wrap" ref={wrapRef} onMouseEnter={cancelHide}
   onMouseLeave={()=>{
    if(!pinned && !wrapRef.current?.querySelector(':focus-visible')) {
     hideTimer.current=window.setTimeout(close,140);
    }
   }}
   onBlur={e=>{if(!e.currentTarget.contains(e.relatedTarget))close();}}>
   <div className="budget-ring-pair">
    {budgetTasks.map(({key,label})=>{
     const b=budget[key],meta=healthMeta(b);
     const selected=key===active;
     const percent=b.budgetAmount>0 && b.configured && !b.free && !b.pending?' '+percentText(b.percent):'';
     return <button key={key} type="button"
      className={`budget-ring-trigger tone-${meta.tone}${selected?' is-open':''}${b.exceeded&&!b.free?' is-exceeded':''}`}
      aria-label={label+'额度，'+meta.label+percent} aria-expanded={selected}
      aria-controls={selected?popoverId:undefined} aria-haspopup="dialog"
      onMouseEnter={()=>show(key)}
      onFocus={e=>{if(e.currentTarget.matches(':focus-visible'))show(key);}}
      onClick={()=>{if(selected&&pinned)close();else{show(key);setPinned(true);}}}>
      <BudgetBadge budget={b}/>
     </button>;
    })}
   </div>
   {active && (
    <div id={popoverId} className="budget-popover" role="dialog" aria-label="模型与费用额度详情">
     <BudgetSummary budgets={budget} only={active}/>
     <div className="budget-popover-actions">
      <button
       type="button"
       className="button primary budget-popover-primary"
       onClick={() => { close(); onOpenUsage(); }}
      >
       查看用量详情 <ArrowRight size={14} />
      </button>
      <button
       type="button"
       className="button secondary"
       onClick={() => { close(); onOpenSettings(); }}
      >
       <Settings size={14} /> 模型与额度
      </button>
     </div>
    </div>
   )}
  </div>
 );
}
