import { useEffect, useId, useRef, useState } from 'react';
import { ArrowRight, Settings, ShieldAlert, ShieldCheck, Sparkles } from 'lucide-react';
import { formatMoney } from './usage-trend';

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
 usdToCny: number;
};

function periodLabel(period: 'daily' | 'monthly'): string {
 return period === 'daily' ? '每日' : '每月';
}

function spentPeriodLabel(period: 'daily' | 'monthly'): string {
 return period === 'daily' ? '今日已用' : '本月已用';
}

function healthMeta(budget: UsageBudget): { label: string; tone: 'green' | 'yellow' | 'red' | 'neutral' } {
 switch (budget.health) {
  case 'green':
   return { label: '额度健康', tone: 'green' };
  case 'yellow':
   return { label: '接近限额', tone: 'yellow' };
  case 'red':
   return { label: budget.exceeded ? '已达上限' : '额度紧张', tone: 'red' };
  case 'free':
   return { label: '本地免费', tone: 'green' };
  case 'unbounded':
   return { label: '未设上限', tone: 'yellow' };
  default:
   return { label: '本地模式', tone: 'neutral' };
 }
}

function centerLabel(budget: UsageBudget): string {
 if (budget.budgetAmount > 0 && budget.configured) {
  const rounded = Math.round(budget.percent);
  if (rounded > 99) return '99+';
  return `${rounded}%`;
 }
 if (budget.health === 'free') return '免';
 if (budget.health === 'unbounded') return '∞';
 return '0%';
}

export function BudgetHealthRing({
 budget,
 onOpenUsage,
 onOpenSettings,
}: {
 budget?: UsageBudget;
 onOpenUsage: () => void;
 onOpenSettings: () => void;
}) {
 const [hovered, setHovered] = useState(false);
 const [pinned, setPinned] = useState(false);
 const wrapRef = useRef<HTMLDivElement>(null);
 const hideTimer = useRef<number | null>(null);
 const popoverId = useId();
 const gradId = useId();
 const tailGradId = useId();
 const open = hovered || pinned;

 useEffect(() => {
  if (!pinned) return;
  function onPointerDown(event: MouseEvent) {
   if (wrapRef.current && !wrapRef.current.contains(event.target as Node)) {
    setPinned(false);
   }
  }
  function onKeyDown(event: KeyboardEvent) {
   if (event.key === 'Escape') {
    setPinned(false);
    setHovered(false);
   }
  }
  document.addEventListener('mousedown', onPointerDown);
  document.addEventListener('keydown', onKeyDown);
  return () => {
   document.removeEventListener('mousedown', onPointerDown);
   document.removeEventListener('keydown', onKeyDown);
  };
 }, [pinned]);

 useEffect(() => () => {
  if (hideTimer.current !== null) window.clearTimeout(hideTimer.current);
 }, []);

 if (!budget) return null;

 const meta = healthMeta(budget);
 const size = 28;
 const stroke = 2.2;
 const radius = (size - stroke) / 2 - 1;
 const circumference = 2 * Math.PI * radius;
 const hasQuota = budget.configured && budget.budgetAmount > 0;
 const visualPercent = hasQuota
  ? Math.min(100, Math.max(budget.spentAmount > 0 ? 5 : 0, budget.percent))
  : budget.health === 'free'
   ? 100
   : budget.health === 'unbounded'
    ? 28
    : 0;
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
 const fullModel = budget.configured
  ? [budget.connectionName, budget.model].filter(Boolean).join(' · ')
  : '未配置模型（零费用本地模式）';
 const quotaText = budget.budgetAmount > 0
  ? `${periodLabel(budget.budgetPeriod)} ${formatMoney(budget.budgetAmount, budget.budgetCurrency)}`
  : budget.free
   ? '本地免费，无需额度'
   : '未设置费用上限';
 const spentText = budget.spentAmount > 0
  ? `约 ${formatMoney(budget.spentAmount, budget.spentCurrency)}`
  : formatMoney(0, budget.spentCurrency);

 function handleEnter() {
  if (hideTimer.current !== null) {
   window.clearTimeout(hideTimer.current);
   hideTimer.current = null;
  }
  setHovered(true);
 }

 function handleLeave() {
  if (hideTimer.current !== null) window.clearTimeout(hideTimer.current);
  hideTimer.current = window.setTimeout(() => {
   setHovered(false);
  }, 140);
 }

 const ariaSummary = hasQuota
  ? `模型额度健康度：${meta.label}，已使用 ${Math.round(budget.percent)}%`
  : `模型状态：${meta.label}`;

 return (
  <div
   ref={wrapRef}
   className="budget-ring-wrap"
   onMouseEnter={handleEnter}
   onMouseLeave={handleLeave}
  >
   <button
    type="button"
    className={`budget-ring-trigger tone-${meta.tone}${open ? ' is-open' : ''}${budget.exceeded ? ' is-exceeded' : ''}`}
    aria-label={ariaSummary}
    aria-expanded={open}
    aria-controls={popoverId}
    aria-haspopup="dialog"
    onClick={() => setPinned(v => !v)}
   >
    <span className="budget-ring-badge">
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
        strokeLinecap="round"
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
   </button>

   {open && (
    <div id={popoverId} className="budget-popover" role="dialog" aria-label="模型与费用额度详情">
     <div className="budget-popover-head">
      <span className={`budget-status-pill tone-${meta.tone}`}>
       {meta.tone === 'red' ? <ShieldAlert size={13} aria-hidden="true" /> : meta.tone === 'green' ? <ShieldCheck size={13} aria-hidden="true" /> : <Sparkles size={13} aria-hidden="true" />}
       <span>{meta.label}</span>
      </span>
      {hasQuota && (
       <span className={`budget-popover-pct tone-${meta.tone}`}>
        {budget.percent >= 100 ? `${Math.round(budget.percent)}%` : `${budget.percent.toFixed(budget.percent < 10 && budget.percent > 0 ? 1 : 0)}%`}
       </span>
      )}
     </div>

     <dl className="budget-popover-grid">
      <div>
       <dt>当前模型</dt>
       <dd className="budget-model-name" title={fullModel}>{fullModel}</dd>
      </div>
      <div className="budget-popover-pair">
       <div>
        <dt>额度配置</dt>
        <dd>{quotaText}</dd>
       </div>
       <div>
        <dt>{spentPeriodLabel(budget.budgetPeriod)}</dt>
        <dd>{spentText}</dd>
       </div>
      </div>
     </dl>

     {hasQuota && (
      <div className="budget-meter" aria-hidden="true">
       <span className={`budget-meter-bar tone-${meta.tone}`} style={{ width: `${Math.min(100, budget.percent)}%` }} />
      </div>
     )}

     {budget.exceeded && (
      <p className="budget-popover-warn">已达到费用上限，后台自动回顾已暂停。调高额度后将自动恢复。</p>
     )}
     {!budget.configured && (
      <p className="budget-popover-note">当前无需 API Key 即可按项目浏览与全文搜索；配置模型并设好额度后可开启 AI 自动回顾。</p>
     )}
     {budget.configured && !budget.free && budget.budgetAmount <= 0 && (
      <p className="budget-popover-note">建议设置每日或每月费用额度，超出上限时会自动暂停后台回顾。</p>
     )}

     <div className="budget-popover-actions">
      <button
       type="button"
       className="button primary budget-popover-primary"
       onClick={() => { setPinned(false); setHovered(false); onOpenUsage(); }}
      >
       查看用量详情 <ArrowRight size={14} />
      </button>
      <button
       type="button"
       className="button secondary"
       onClick={() => { setPinned(false); setHovered(false); onOpenSettings(); }}
      >
       <Settings size={14} /> {budget.configured ? '模型与额度' : '去配置'}
      </button>
     </div>
    </div>
   )}
  </div>
 );
}
