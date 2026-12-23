import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import {
 ArrowUpRight, BrainCircuit, ChevronDown, CircleAlert, Clock3, Cpu, Eye, EyeOff,
 FileSearch, Filter, FolderGit2, ListFilter, Play, RefreshCw,
 Search, Settings2, ShieldCheck, X,
} from 'lucide-react';
import { AgentBadge, AgentPicker, sourceKey, type AgentGroups, type AgentSource } from './agents';
import { EagleLoading } from './eagle';
import { selectedModels } from './model-catalog';
import type { UsageBudget } from './budget-ring';
import { budgetSummary, TaskBudgetFields, useTaskBudget } from './models';
import { Pagination } from './pagination';
import { locationKey } from './paths';
import { ReviewDates, ReviewProjectPicker, ReviewTitle, projectKey, reviewWindow, type ProjectSource, type ReviewRange } from './review-controls';
import { ConnectionIcon } from './provider-icons';
import { billingBadgeInfo, resolveIcon, type Profile } from './providers';
import { RecallPreview } from './observer-recall';
import { QualityPanel } from './observer-quality';
import './observer.css';

export type API = <T>(path: string, data?: unknown, signal?: AbortSignal) => Promise<T>;
type Settings = { connectionId:string; model:string; enabled:boolean; windowDays:number };
export type Source = AgentSource & ProjectSource & {id:string; title:string; count:number; updated:string};
export type Open = (id:string,anchor?:string,tab?:'raw',version?:string)=>void;
type Memory = {
 title:string; kind:string; problem:string; approach?:string; outcome?:string; lesson?:string; files?:string[];
 status:string; evidence:string[]; evidenceVersions?:Record<string,string>;
};
export type Entry = {id:number; sessionId:string; agent:string; project:string; model:string; updated:string; hidden:boolean; indexed:boolean; topic:Memory};
type Progress = {current:boolean; stale:boolean; sessionId:string; consumed:number; kept:number; saved:number; model:string; updated:string; issue?:string; retryAt?:number};
type Board = {
 settings:Settings; running:string; pending:string[]|null; issue?:string; progress:Progress[];
 items:Entry[]; consumed:number;kept:number;indexed:number; hidden:number; total:number; page:number;
};
type ConfigProps = {api:API; profiles:Profile[]; demo:boolean; budget?:UsageBudget; budgetChanged?:()=>void};
const kinds:Record<string,string> = {decision:'决策',pitfall:'踩坑',bugfix:'修复',discovery:'发现',feature:'功能',refactor:'重构'};
const statuses:Record<string,string> = {observed:'待核对',resolved:'已解决',verified:'有复测反馈',open:'待跟进'};
const tabs = {items:'记忆库', progress:'观察进度', quality:'质量检查', preview:'召回预览'} as const;
type Tab = keyof typeof tabs;
const clock = new Intl.DateTimeFormat('zh-CN',{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hour12:false});
const at = (value:string) => Number.isFinite(Date.parse(value)) ? clock.format(new Date(value)) : '';
const message = (error:unknown)=>error instanceof Error?error.message:String(error);
const usable = (p:Profile) => p.ready && !p.disabled && !!p.model;
const configuredModel=(profile:Profile|undefined,model:string)=>profile && usable(profile) && selectedModels(profile).some(m=>m.id===model);

function ObserverSettings({api,profiles,demo,initial,close,saved,manage,budget,budgetChanged}:ConfigProps & {
 initial:Settings; close:()=>void; saved:(s:Settings)=>void; manage?:()=>void;
}) {
 const dialog=useRef<HTMLDialogElement>(null);
 const [draft,setDraft]=useState(initial);
 const [busy,setBusy]=useState(false);
 const [error,setError]=useState('');
 const selected=profiles.find(p=>p.id===draft.connectionId);
 const choices=selected?selectedModels(selected):[];
 const valid=configuredModel(selected,draft.model);
 const edit=useTaskBudget(api,'observer',budget);
 const modelChanged=draft.connectionId!==initial.connectionId || draft.model!==initial.model ||
  draft.enabled!==initial.enabled || draft.windowDays!==initial.windowDays;
 const canSave=!busy && !demo && (modelChanged||edit.dirty) && (!modelChanged||!draft.connectionId||valid);
 useEffect(()=>{
  const node=dialog.current!;
  node.showModal();
  return ()=>node.close();
 },[]);
 async function submit(e:FormEvent) {
  e.preventDefault();
  if(!canSave)return;
  setError('');setBusy(true);
  let applied=false;
  try {
   if(edit.dirty){await edit.save();applied=true;}
   saved(modelChanged?await api<Settings>('observer/settings',draft):initial);
   budgetChanged?.();close();
  } catch(e){
   if(applied)budgetChanged?.();
   setError((applied?'AI 记忆额度已保存，观察设置未保存。':'')+message(e));
   setBusy(false);
  }
 }
 return <dialog className="obs-dialog obs-config" ref={dialog} aria-labelledby="obs-title" onCancel={e=>{e.preventDefault();if(!busy)close();}}>
  <form onSubmit={submit}>
   <div className="obs-row"><h2 id="obs-title">AI 记忆设置</h2><button type="button" className="icon-button" disabled={busy} aria-label="关闭观察设置" onClick={close}><X size={18}/></button></div>
   <p>选择观察模型，工作回顾和供应商默认模型保持不变。</p>
   <label>供应商
    <select aria-label="观察供应商" value={draft.connectionId} disabled={busy || demo} onChange={e=>{
     const p=profiles.find(item=>item.id===e.target.value);
     setDraft({...draft,connectionId:p?.id??'',model:p?.id===initial.connectionId?initial.model:p?.model??'',enabled:!!p && draft.enabled});
    }}>
     <option value="">不使用观察模型</option>
     {draft.connectionId && !selected && <option value={draft.connectionId}>原供应商已删除</option>}
     {profiles.map(p=><option value={p.id} key={p.id} disabled={!usable(p)}>{p.name}（{p.disabled?'已停用':!p.ready?'待填密钥':!p.model?'未选模型':billingBadgeInfo(p).label}）</option>)}
    </select>
   </label>
   {selected && <label>观察模型
    <select aria-label="观察模型" disabled={busy || demo || !usable(selected)} value={draft.model} onChange={e=>setDraft({...draft,model:e.target.value})}>
     {!valid && <option value={draft.model}>请重新选择模型</option>}
     {choices.map(m=><option key={m.id} value={m.id}>{m.id}</option>)}
    </select>
   </label>}
   {!profiles.some(usable) && <p>先在供应商页面保存一个可用模型，再回来选择。</p>}
   <label className="obs-switch"><input type="checkbox" disabled={busy || demo || (!valid&&!draft.enabled)} checked={draft.enabled} onChange={e=>setDraft({...draft,enabled:e.target.checked})}/>自动观察会话</label>
   {draft.enabled && <label>会话范围
    <select aria-label="自动观察范围" disabled={busy || demo} value={draft.windowDays} onChange={e=>setDraft({...draft,windowDays:Number(e.target.value)})}>
     {[1,3,7,30].map(d=><option key={d} value={d}>{d===1?'今天':'近 '+d+' 天'}</option>)}
    </select></label>}
   <p>{draft.enabled?'按最后活跃时间筛选所有项目，静默 2 小时后自动处理。首次可能读取整条会话的历史，之后只提炼新增内容。':'关闭自动观察后，仍可选一条会话手动提炼。'}</p>
   <TaskBudgetFields edit={edit} busy={busy||demo}/>
   <div className="obs-explain"><ShieldCheck size={17}/><span>过滤后的对话会发送给所选供应商。手动和自动观察计入 AI 记忆额度，请先归档不希望处理的会话。</span></div>
   {error && <p className="inline-error" role="alert">{error}</p>}
   <div className="obs-row">
    {manage && <button type="button" className="button text-button" disabled={busy} onClick={manage}>管理供应商<ArrowUpRight size={14}/></button>}
    {demo?<span>演示数据，不调用模型</span>:<button type="submit" className="button primary" disabled={!canSave}>{busy?'保存中…':'保存设置'}</button>}
   </div>
  </form>
 </dialog>;
}

export function ObserverProviderSettings(props:ConfigProps) {
 const [value,setValue]=useState<Settings>();
 const [error,setError]=useState('');
 const [show,setShow]=useState(false);
 const {api,profiles}=props;
 useEffect(()=>{
  const controller=new AbortController();
  api<Settings>('observer/settings',undefined,controller.signal).then(setValue).catch(e=>{if(!controller.signal.aborted)setError(message(e));});
  return ()=>controller.abort();
 },[api]);
 const profile=profiles.find(p=>p.id===value?.connectionId);
 return <section className="settings-box obs-row obs-provider">
  <div><h2>AI 记忆</h2><p>{error||(value?.model?(profile && configuredModel(profile,value.model)?profile.name+' / '+value.model+(value.enabled?'，自动观察已开启':'，仅手动观察'):'观察模型不可用，请重新选择'):'从已选模型中指定一个观察模型，用于提炼项目决策、经验和排错记录。')}</p></div>
  {props.budget && <span className="obs-provider-spend">{budgetSummary(props.budget)}</span>}
  <button className="button secondary" disabled={!value} onClick={()=>setShow(true)}><Settings2 size={15}/>观察设置</button>
  {show && value && <ObserverSettings {...props} initial={value} close={()=>setShow(false)} saved={setValue}/>}
 </section>;
}

export type EntryProps = {
 item:Entry;source?:Source;open:Open;onHide:()=>void;busy:boolean;expanded:boolean;toggle:()=>void;compare?:boolean;
};
function MemoryEntry({item,source,open,onHide,busy,expanded,toggle,compare}:EntryProps) {
 const t=item.topic;
 const text=compare?t.approach:t.lesson || t.outcome || t.approach;
 return <article className="obs-entry" data-expanded={expanded}>
  <button className="obs-summary" aria-expanded={expanded} onClick={toggle}>
   <span className="obs-kind" data-kind={t.kind}>{kinds[t.kind]??'观察'}</span>
   <span className="obs-body">
    <strong>{t.title}</strong>
    <span className="obs-lesson">{text}</span>
    <span className="obs-meta">
     <span><FolderGit2 size={13}/>{item.project||'未识别项目'}</span>
     {source?<AgentBadge source={source}/>:item.agent}
     <time dateTime={item.updated}>{at(item.updated)}</time>
     {compare&&<span>{item.model}</span>}
     <span>{t.evidence.length} 条依据</span>
     {!item.indexed && <span className="obs-warning">{item.hidden?'已隐藏':'未索引'}</span>}
    </span>
   </span>
   <ChevronDown size={16} aria-hidden="true"/>
  </button>
  {expanded && <div className="obs-more">
   <dl>
    {[['原始问题',t.problem],['做法与理由',t.approach],['结果',t.outcome],['经验',t.lesson]].map(([label,value])=>
     value && value!==text && <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
    {!!t.files?.length && <div><dt>相关文件</dt><dd>{t.files.map(f=><code key={f}>{f}</code>)}</dd></div>}
    <div><dt>观察模型</dt><dd>{item.model}　{statuses[t.status]??t.status}</dd></div>
    <div><dt>原文依据</dt><dd className="obs-cites">
     {t.evidence.map((id,i)=><button key={id} type="button" className="button text-button" title={id} onClick={()=>open(item.sessionId,id,'raw',t.evidenceVersions?.[id])}>消息 {i+1}<ArrowUpRight size={12}/></button>)}
    </dd></div>
   </dl>
   <div className="obs-row obs-controls">
    <span>{item.indexed?'已进入 MCP 索引':'未进入 MCP 索引'}，隐藏仅影响这条 AI 记忆。</span>
    <button className="button secondary" disabled={busy} onClick={onHide}>{item.hidden?<><Eye size={14}/>恢复召回</>:<><EyeOff size={14}/>隐藏记忆</>}</button>
   </div>
  </div>}
 </article>;
}

function FilterPreview({api,id,close}:{api:API;id:string;close:()=>void}) {
 const dialog=useRef<HTMLDialogElement>(null);
 const [data,setData]=useState<{total:number;kept:number;sample:{id:string;role:string;text:string}[]}>();
 const [error,setError]=useState('');
 useEffect(()=>{
  const d=dialog.current!, controller=new AbortController();
  d.showModal();
  api<typeof data>('observer/preview?'+new URLSearchParams({sessionId:id}),undefined,controller.signal)
   .then(setData).catch(e=>{if(!controller.signal.aborted)setError(message(e));});
  return ()=>{controller.abort();d.close();};
 },[api,id]);
 return <dialog className="obs-dialog obs-sample" ref={dialog} onCancel={close} aria-labelledby="obs-filter-title">
  <div className="obs-row"><h2 id="obs-filter-title">输入预览</h2><button className="icon-button" aria-label="关闭输入预览" onClick={close}><X size={17}/></button></div>
  <p>在本机对整条会话重新应用规则，最多显示前 8 条有效输入。此预览不调用模型，不改变进度。实际请求还会按增量和模型预算分批。</p>
  {error?<p className="inline-error" role="alert">{error}</p>:!data?<EagleLoading label="应用本地过滤规则"/>:<>
   <div className="obs-explain">原始 {data.total} 条　过滤或跳过 {data.total-data.kept} 条　有效 {data.kept} 条</div>
   {!data.kept && <p>没有可提炼的问答，观察模型将跳过这条会话。</p>}
   {data.sample.map(m=><div className="obs-fragment" key={m.id}><strong>{m.role==='user'?'用户':'助手'}</strong><p>{m.text}</p></div>)}
  </>}
 </dialog>;
}

export function ObserverDashboard({api,profiles,demo,sessions,open,manage,system,refresh,refreshing,budget,budgetChanged,agentGroups,selectedAgents,onAgentsChange}: ConfigProps & {
 agentGroups:AgentGroups;selectedAgents:readonly string[];onAgentsChange:(agents:string[])=>void;
 sessions:Source[];open:Open; manage:()=>void;system:()=>void;refresh:()=>void;refreshing:boolean;
}) {
 const [board,setBoard]=useState<Board>();
 const currentJob=board?.running;
 const prior=useRef('');
 useEffect(()=>{
  if(prior.current && currentJob!==prior.current)budgetChanged?.();
  prior.current=currentJob??'';
 },[currentJob,budgetChanged]);
 const [tab,setTab]=useState<Tab>('items');
 const [dialog,setDialog]=useState(false);
 const [sample,setSample]=useState('');
 const [query,setQuery]=useState('');
 const [selected,setSelected]=useState<Map<string,Source>>(()=>new Map());
 const [range,setRange]=useState<ReviewRange|null>(null);
 const [metric,setMetric]=useState<'all'|'skipped'|'kept'>('all');
 const [kind,setKind]=useState('');
 const [hidden,setHidden]=useState(false);
 const [expanded,setExpanded]=useState<number>();
 const [page,setPage]=useState(1);
 const [tick,setTick]=useState(0);
 const [pending,setPending]=useState('');
 const [error,setError]=useState('');
 const [notice,setNotice]=useState('');
 const [loadedTab,setLoadedTab]=useState<Tab>('items');
 const [fetchError,setFetchError]=useState('');
 const byID=useMemo(()=>new Map(sessions.map(s=>[s.id,s])),[sessions]);
 const dates=range?reviewWindow(range):undefined;
 const from=dates&&Date.parse(dates.from);
 const to=dates&&Date.parse(dates.to);
 const scoped=useMemo(()=>sessions.filter(s=>{
  if(selectedAgents.length && !selectedAgents.includes(sourceKey(s)))return false;
  if(from===undefined || to===undefined)return true;
  const time=Date.parse(s.updated);
  return time>=from && time<to;
 }),[sessions,selectedAgents,from,to]);
 const projects=useMemo(()=>{
  const result=new Map(selected);
  for(const s of scoped) if(s.projectPath)result.set(projectKey(s),s);
  return result;
 },[scoped,selected]);
 const previewProjects=useMemo(()=>new Map(sessions.filter(s=>s.projectPath).map(s=>[projectKey(s),s])),[sessions]);
 const params=new URLSearchParams(tab==='items'?{kind,hidden:String(hidden),q:query.trim(),page:String(page)}:
  {statsOnly:'true',progress:String(tab==='progress')});
 if(tab!=='preview'){
  for(const s of selected.values()){
   params.append('project',s.projectPath);
   params.append('location',locationKey(s));
  }
  if(dates){params.set('from',dates.from);params.set('to',dates.to);}
  for(const agent of selectedAgents)params.append('agent',agent);
 }
 const filter=params.toString();
 useEffect(()=>{
  const controller=new AbortController();
  let timer:ReturnType<typeof setTimeout>;
  async function load(){
   let delay=30000;
   try{
    const next=await api<Board>('observer?'+filter,undefined,controller.signal);
    if(controller.signal.aborted)return;
    setBoard(next);setLoadedTab(tab);setFetchError('');
    if(next.running || next.pending?.length)delay=1800;
    else if(!next.settings.enabled)return;
   }catch(err){if(!controller.signal.aborted)setFetchError(message(err));}
   if(!controller.signal.aborted)timer=setTimeout(load,delay);
  }
  timer=setTimeout(load,tab==='items'&&query?220:0);
  return ()=>{clearTimeout(timer);controller.abort();};
 },[api,filter,sessions,tick,tab]);
 function reset(){setPage(1);setExpanded(undefined);}
 function switchTab(next:Tab,progressFilter:typeof metric='all'){setTab(next);setMetric(progressFilter);setQuery('');setNotice('');setError('');reset();}
 function changeRange(value:ReviewRange|null){setRange(value);reset();}
 function changeAgents(agents:string[]){onAgentsChange(agents);reset();}
 function resetFilters(){setQuery('');setKind('');setRange(null);setMetric('all');onAgentsChange([]);setSelected(new Map());setHidden(false);reset();}
 async function change(path:string,body:unknown,success:string){
  setPending(path);setError('');setNotice('');
  try{
   const res=await api<{queued?:boolean}>('observer/'+path,body);
   setNotice(res.queued===false?'这条会话没有新增内容。':success);
   setTick(v=>v+1);
  }catch(e){setError(message(e));}
  finally{setPending('');}
 }
 if(!board)return fetchError?<div className="feedback error" role="alert">{fetchError}<button className="button secondary" onClick={()=>setTick(v=>v+1)}>重试</button></div>:<EagleLoading label="读取 AI 记忆"/>;
 const {settings,progress}=board;
 const profile=profiles.find(p=>p.id===settings.connectionId);
 const configured=configuredModel(profile,settings.model);
 const paused=!!budget && !budget.free && (budget.pending || budget.exceeded);
 const status=demo?'演示数据':board.running?'正在观察':!configured?settings.model?'模型不可用':'尚未配置':
  paused?(budget?.pending?'额度待设':'已达上限'):settings.enabled?'自动观察':'仅手动';
 const modelAction=<button className="button secondary obs-model" type="button" aria-label="AI 记忆设置" title="观察设置" onClick={()=>setDialog(true)}>
  {profile?<ConnectionIcon id={resolveIcon(profile)} size={16}/>:<Cpu size={16}/>}
  <span>{settings.model||'选择观察模型'}</span><Settings2 size={14}/>
 </button>;
 const {consumed:processed,kept}=board;
 const state=new Map(progress.map(p=>[p.sessionId,p]));
 const queued=new Set(board.pending);
 const filterText=query.trim().toLowerCase();
 const weight=(s:Source)=>s.id===board.running?4:queued.has(s.id)?3:state.get(s.id)?.issue?2:0;
 const visibleSessions=tab==='progress'?scoped.filter(s=>{
  if(selected.size && !selected.has(projectKey(s)))return false;
  const r=state.get(s.id);
  if(metric==='skipped' && (!r || r.consumed===r.kept))return false;
  if(metric==='kept' && !r?.kept)return false;
  return !filterText||(s.title+' '+s.project).toLowerCase().includes(filterText);
 }).sort((a,b)=>weight(b)-weight(a)||Date.parse(b.updated)-Date.parse(a.updated)):[];
 const progressPage=Math.min(page,Math.max(1,Math.ceil(visibleSessions.length/20)));
 const partial=!!(selectedAgents.length||selected.size||range||query||(tab==='items'?(kind||hidden):metric!=='all'));
 return <div className="obs">
  <div className="intro">
   <ReviewTitle title="AI 记忆" description="从会话中提炼项目决策、排错经验和可复用的做法。"/>
   <div className="intro-actions">
    {!demo && <button className="button secondary" disabled={refreshing} onClick={refresh}><RefreshCw size={16}/>刷新会话</button>}
    <span className="obs-mode" data-on={!!configured && settings.enabled && !paused}>{status}</span>
    {modelAction}
   </div>
  </div>
  {tab!=='preview' && <div className="review-controls">
   <ReviewDates range={range} onChange={changeRange} onAll={()=>changeRange(null)}/>
   <AgentPicker groups={agentGroups} selected={selectedAgents} onChange={changeAgents}/>
  </div>}
  {board.issue && <div role="alert" className="feedback error"><CircleAlert size={16}/>{board.issue}</div>}
  {(error||fetchError||notice) && <div role={error||fetchError?'alert':'status'} className={'feedback '+(error||fetchError?'error':'')}>
   {error||fetchError||notice}<button className="icon-button" aria-label="收起提示" onClick={()=>{setError('');setNotice('');setFetchError('');}}><X size={15}/></button>
  </div>}
  {(tab==='items'||tab==='progress') && <div className="review-summary-strip" role="group" aria-label="当前范围的记忆统计与快速筛选" title="日期按会话最后活跃时间筛选">
   <button className="review-metric" aria-pressed={tab==='progress' && metric==='all'} onClick={()=>switchTab('progress')}>
    <span>处理消息</span><strong>{processed.toLocaleString()}</strong>
   </button>
   <button className="review-metric is-open" aria-pressed={tab==='progress' && metric==='skipped'} onClick={()=>switchTab('progress',metric==='skipped'?'all':'skipped')}>
    <span>过滤或跳过</span><strong>{(processed-kept).toLocaleString()}</strong>
   </button>
   <button className="review-metric" aria-pressed={tab==='progress' && metric==='kept'} onClick={()=>switchTab('progress',metric==='kept'?'all':'kept')}>
    <span>有效输入</span><strong>{kept.toLocaleString()}</strong>
   </button>
   <button className="review-metric" aria-pressed={tab==='items'&&!hidden} onClick={()=>{switchTab('items');setHidden(false);setKind('');}}>
    <span>可召回记忆</span><strong>{board.indexed.toLocaleString()}</strong>
   </button>
  </div>}
  <div className="section-line review-section">
   <div className="review-heading">
    <h2>项目记忆</h2>
    {tab!=='preview' && <ReviewProjectPicker options={projects} selected={selected} onSelect={next=>{setSelected(next);reset();}}/>}
    <div className="segments" role="group" aria-label="AI 记忆视图">
     {(Object.keys(tabs) as Tab[]).map(id=><button key={id} aria-pressed={tab===id} onClick={()=>switchTab(id)}>{tabs[id]}</button>)}
    </div>
    {(tab==='items'||tab==='progress') && <div className="review-inline-search">
     <Search size={14}/><input value={query} maxLength={120} aria-label={tab==='items'?'筛选记忆':'筛选会话'} placeholder={tab==='items'?'筛选记忆内容或文件…':'筛选会话或项目…'} onChange={e=>{setQuery(e.target.value);reset();}}/>
     {query && <button type="button" className="provider-clear-btn" aria-label="清空筛选内容" onClick={()=>{setQuery('');reset();}}><X size={12}/></button>}
    </div>}
    {tab==='items' && <>
     <label className="select"><Filter size={14}/><select aria-label="记忆类型" value={kind} onChange={e=>{setKind(e.target.value);reset();}}>
      <option value="">全部类型</option>
      {Object.entries(kinds).map(([id,name])=><option key={id} value={id}>{name}</option>)}
     </select><ChevronDown size={13}/></label>
     <button type="button" className="button text-button obs-hidden" aria-pressed={hidden} onClick={()=>{setHidden(!hidden);reset();}}><EyeOff size={14}/>已隐藏 {board.hidden}</button>
    </>}
    {tab!=='preview' && partial && <button className="button text-button" onClick={resetFilters}>重置筛选</button>}
    {tab==='items' && <button className="button text-button obs-run" onClick={()=>switchTab('progress')}><Play size={13}/>选择会话提炼</button>}
   </div>
  </div>
  {!fetchError && tab!==loadedTab?<EagleLoading label="正在切换视图"/>:tab==='preview'? <RecallPreview api={api} sources={previewProjects} open={open} system={system} initial={selected.keys().next().value??''} indexed={board.indexed}/>:<>
   {tab==='quality'?<QualityPanel key={filter} api={api} filter={filter} revision={tick} indexed={board.indexed} open={open} byID={byID} busy={!!pending}
    onHide={id=>void change('visibility',{id,hidden:true},'已隐藏，可在记忆库中恢复。')} EntryView={MemoryEntry} preview={()=>switchTab('preview')}/>:tab==='items'?<>
    {board.items.length>0?<div className="obs-list">
     {board.items.map((item,i)=><MemoryEntry key={item.id} item={item} source={byID.get(item.sessionId)} open={open} busy={!!pending}
      expanded={expanded===undefined?i===0:expanded===item.id}
      toggle={()=>setExpanded((expanded??board.items[0]?.id)===item.id?0:item.id)}
      onHide={()=>void change('visibility',{id:item.id,hidden:!item.hidden},item.hidden?'已恢复记忆。':'已从 AI 记忆索引移除，可在「已隐藏」中恢复。')}/>)}
    </div>:<div className="obs-empty">
     {partial?<><ListFilter size={26}/><h2>没有匹配的记忆</h2><button className="button secondary" onClick={resetFilters}>清除筛选</button></>:<>
      <BrainCircuit size={30}/><h2>{configured?'从一条会话开始':'先为 AI 记忆选择一个模型'}</h2>
      <p>{configured?'选择一次有结论的讨论，看看 AI 能留下哪些经验。':'可以选择已有供应商中的低成本模型。保存后先手动试一条，再决定是否开启自动观察。'}</p>
      <button className="button primary" onClick={()=>configured?switchTab('progress'):setDialog(true)}>{configured?'选择会话':'设置观察模型'}</button>
     </>}
    </div>}
    <Pagination label="记忆分页" page={board.page} pageSize={20} total={board.total} onPageChange={n=>{setPage(n);setExpanded(undefined);}}/>
   </>:<>
    <p className="obs-tip"><Clock3 size={15}/>{demo?'演示工作区不会发送会话。':!configured?'请先选择观察模型。':settings.enabled?'静默 2 小时后自动观察。手动提炼可处理范围外的会话。':'手动提炼会将过滤后的对话发送给观察模型。首次可能处理整条会话，以后按增量提炼。'}</p>
    <p className="obs-caption">消息按首次处理时的结果统计，重复引用的上下文不另计。归档会话不参与观察或召回。</p>
    <div className="obs-list">
     {visibleSessions.slice((progressPage-1)*20,progressPage*20).map(s=>{
      const r=state.get(s.id),running=s.id===board.running,waiting=queued.has(s.id);
      const done=r&&!r.issue&&r.current&&r.consumed===s.count;
      const label=running?'观察中':waiting?'已排队':r?.issue?'重试':r?.stale?'重新提炼':done?'已完成':r?'继续提炼':'立即提炼';
      return <div className="obs-row obs-job" key={s.id}>
       <div className="obs-body">
        <button className="obs-open" title="查看会话" onClick={()=>open(s.id,undefined,'raw')}>{/<private|(?:token|api[_-]?key|password)\s*[:=]|sk-[a-z0-9_-]{16}/i.test(s.title)?'标题含敏感信息，点击查看原文':s.title||s.project||'无标题会话'}</button>
        <span className="obs-meta"><AgentBadge source={s}/><span>{s.project}</span><time>{at(s.updated)}</time>{r && <span>{r.model}</span>}</span>
        {r?.stale && <p className="obs-warning">历史消息已修改，原记忆已暂停召回。</p>}
        {r?.issue && <p className="inline-error">{r.issue}{r.retryAt?'，下次重试 '+at(new Date(r.retryAt*1000).toISOString()):''}</p>}
       </div>
       <div className="obs-numbers">{r?<><span>{r.consumed} / {s.count} 条消息</span><span>跳过 {r.consumed-r.kept}　输入 {r.kept}　记忆 {r.saved}</span></>:<span>{s.count} 条消息</span>}</div>
       <div className="obs-actions">
       <button className="button text-button" disabled={!s.count} onClick={()=>setSample(s.id)}>输入预览</button>
       <button className="button secondary" disabled={demo||!configured||!!pending||running||waiting||done||!s.count}
        onClick={()=>void change('run',{sessionId:s.id},'已加入观察队列，提炼完成后可在记忆库查看。')}>{label}</button>
       </div>
      </div>;
     })}
     {!visibleSessions.length && <div className="obs-empty"><FileSearch size={25}/><h2>没有可观察的会话</h2>{partial&&<button className="button secondary" onClick={resetFilters}>清除筛选</button>}</div>}
    </div>
    <Pagination label="观察进度分页" page={progressPage} pageSize={20} total={visibleSessions.length} onPageChange={setPage}/>
   </>}
  </>}
  {sample && <FilterPreview api={api} id={sample} close={()=>setSample('')}/>}
  {dialog && <ObserverSettings api={api} profiles={profiles} demo={demo} budget={budget} budgetChanged={budgetChanged} initial={settings} close={()=>setDialog(false)} manage={manage}
   saved={settings=>{setBoard({...board,settings});setTick(v=>v+1);setNotice('观察设置已保存。');}}/>}
 </div>;
}
