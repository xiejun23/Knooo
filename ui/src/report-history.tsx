import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { CalendarDays, ChevronRight, ChevronUp, RefreshCw, Search } from 'lucide-react';
import { Pagination } from './pagination';
import { CalendarMonth, dateRangeBetween, dateValue, dayStart, rangeLabel, ReviewDropdown, type DateInterval } from './date-range';

export type HistoryReport = {scope:string;title:string;kind:string;from:string;to:string;project:string;resume:boolean};
const kinds:Record<string,string> = {daily:'日报',weekly:'周报',monthly:'月报',custom:'自定义报告'};
function reportFilters(item:HistoryReport) {
 const params = new URLSearchParams(item.scope);
 return [item.project || '全部项目',params.get('location'),...params.getAll('agent')].filter(Boolean).join(' · ');
}

export function ReportEntry({kind,title,subtitle,resume,expanded,onToggle,children}:{
 kind:string;title:string;subtitle:string;resume?:boolean;expanded:boolean;onToggle:()=>void;children?:ReactNode;
}) {
 const detailId = useId();
 const trigger = useRef<HTMLButtonElement>(null);
 return <article className="history-report-row">
  <h2><button ref={trigger} className="history-report" type="button" aria-expanded={expanded} aria-controls={detailId} onClick={onToggle}>
   <ChevronRight size={16} aria-hidden="true"/>
   <span className="report-row-title"><strong>{title || kinds[kind] || '工作报告'}</strong><small>{subtitle}</small></span>
   {resume && <em>可继续生成</em>}<span className="history-report-kind" data-report-kind={kind}>{kinds[kind] || '报告'}</span>
  </button></h2>
  <div className="history-detail" id={detailId} hidden={!expanded}>{children}
   {expanded && <button className="button text-button" type="button" onClick={()=>{
    onToggle();trigger.current?.focus();
   }}><ChevronUp size={15}/>收起报告</button>}
  </div>
 </article>;
}

export function ReportHistory({api,revision,opened,openedTitle,onOpen,children}:{
 api:<T>(path:string,data?:unknown,signal?:AbortSignal)=>Promise<T>;revision:number;
 opened?:HistoryReport;openedTitle?:string;onOpen:(item?:HistoryReport)=>void;children:ReactNode;
}) {
 const [rows,setRows] = useState<HistoryReport[]>();
 const [error,setError] = useState('');
 const [query,setQuery] = useState('');
 const [kind,setKind] = useState('');
 const [range,setRange] = useState<DateInterval>();
 const [anchor,setAnchor] = useState<string>();
 const [page,setPage] = useState(1);
 const [retry,setRetry] = useState(0);
 useEffect(()=>{
  const controller = new AbortController();
  api<HistoryReport[]>('report/history',undefined,controller.signal).then(items=>{
   if (!controller.signal.aborted) {setRows(items);setError('');}
  }).catch(err=>{if (!controller.signal.aborted) setError(err instanceof Error ? err.message : String(err));});
  return ()=>controller.abort();
 },[api,revision,retry]);
 function resetList() {setPage(1);onOpen(undefined);}
 const term = query.trim().toLowerCase();
 const candidates = (rows ?? []).filter(item=>(!range || (item.from<=range.to && range.from<=item.to)) &&
  [item.title,kinds[item.kind],rangeLabel(item),reportFilters(item)].join(' ').toLowerCase().includes(term));
 const matches = kind ? candidates.filter(item=>item.kind===kind) : candidates;
 const counts = new Map<string,number>();
 for (const item of candidates) counts.set(item.kind,(counts.get(item.kind) ?? 0)+1);
 function calendar(close?:()=>void) {
  return <>
   <CalendarMonth initialDay={range?.to ?? dateValue(dayStart())} range={range} selectingFrom={anchor} onChoose={day=>{
    setRange(dateRangeBetween(anchor ?? day,day));
    setAnchor(anchor ? undefined : day);
    resetList();
    if (anchor) close?.();
   }}/>
   <small className="muted history-date-caption" role="status">{anchor ? `${anchor} · 选择结束日期` : range ? rangeLabel(range) : '选择开始和结束日期'}</small>
  </>;
 }
 return <div className="report-history">
  <aside className="history-filters" aria-label="历史报告筛选">
   <section className="changelog-side-card"><h3>报告类型</h3>
   <div className="history-kind-list changelog-side-list" role="group" aria-label="筛选报告类型">
    {Object.entries({'':'全部类型',...kinds}).map(([key,label])=><button key={key} className="changelog-filter-row" type="button"
     aria-pressed={kind===key} onClick={()=>{setKind(kind===key ? '' : key);resetList();}}>
     <span className="report-kind-dot" data-report-kind={key} aria-hidden="true"/><span className="changelog-filter-label">{label}</span>
     {rows && <span className="changelog-filter-count">{key ? counts.get(key) ?? 0 : candidates.length}</span>}</button>)}
   </div>
   </section>
   <section className="changelog-side-card history-date">
    <div className="changelog-side-head"><h3>报告日期</h3><button className="icon-button" type="button" aria-label="清除日期范围" title="清除日期范围" disabled={!range} onClick={()=>{
     setRange(undefined);setAnchor(undefined);resetList();
    }}><RefreshCw size={15} aria-hidden="true"/></button></div>
    <div className="history-full-calendar">{calendar()}</div>
    <div className="history-compact-calendar"><ReviewDropdown label={range ? `筛选报告日期，${rangeLabel(range)}` : '筛选报告日期'} onDismiss={()=>setAnchor(undefined)}
     trigger={<><CalendarDays size={15}/>{range ? rangeLabel(range) : '选择日期范围'}</>}>{calendar}</ReviewDropdown></div>
   </section>
  </aside>
  <section className="history-results" aria-label="历史报告列表">
   <div className="history-results-head"><label className="provider-search"><Search size={16}/><input type="search" aria-label="查询报告历史" placeholder="搜索报告标题、日期或项目" value={query} onChange={e=>{setQuery(e.target.value);resetList();}}/></label>
    {rows && <span className="muted" role="status">{matches.length} 份报告</span>}</div>
   {error ? <p role="alert">{error} <button type="button" className="button secondary" onClick={()=>setRetry(n=>n+1)}>重试</button></p> : !rows ? <p role="status">正在读取历史报告…</p> :
    !matches.length ? <p className="history-empty muted">{rows.length ? '没有符合条件的报告。' : '还没有历史报告。生成第一份报告后，可在这里查看。'}</p> :
    <>{matches.slice((page-1)*20,page*20).map(item=>{
     const expanded = item.scope===opened?.scope;
     return <ReportEntry key={item.scope} kind={item.kind} title={(expanded && openedTitle) || item.title} subtitle={`${rangeLabel(item)} · ${reportFilters(item)}`}
      expanded={expanded} resume={item.resume} onToggle={()=>onOpen(expanded ? undefined : item)}>{expanded && children}</ReportEntry>;
    })}
    {matches.length>20 && <Pagination label="报告历史分页" page={page} pageSize={20} total={matches.length} onPageChange={value=>{onOpen(undefined);setPage(value);}}/>}</>}
  </section>
 </div>;
}
