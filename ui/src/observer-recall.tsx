import { useEffect, useRef, useState } from 'react';
import { ArrowUpRight, BookmarkPlus, ChevronDown, RefreshCw, Search, Trash2, X } from 'lucide-react';
import { EagleLoading } from './eagle';
import { ReviewProjectPicker } from './review-controls';
import type { API, Open, Source } from './observer';

type Score = {match:number;source:number;project:number;status:number;recency:number;fts:boolean;literal:boolean;partial:boolean};
type Match = {
 id:string;layer:string;title:string;sessionId?:string;agent?:string;date?:string;status:string;
 lesson?:string;outcome?:string;approach?:string;evidence?:string[];score?:number;explain?:Score;
};
type Recall = {items?:Match[];observations?:Match[];recentIndex?:Match[];curatedNotes?:Match[];openItems?:Match[]};
type Check = {id:number;question:string;title:string;rank:number;baseline:number};
type Handoff = {text:string;handoff:boolean};
type View = 'summary'|'handoff'|'checks';
type Result = {view:'summary';data:Recall}|{view:'handoff';data:Handoff}|{view:'checks';data:Check[]};
const layers:Record<string,string>={observer:'AI 记忆',note:'知识库',review:'工作回顾',topic:'会话主题',agent_note:'候选知识'};
const statuses:Record<string,string>={observed:'待核对',resolved:'已解决',verified:'已验证',open:'待跟进'};
const message=(e:unknown)=>e instanceof Error?e.message:String(e);
const rank=(n:number)=>n?'第 '+n+' 名':'未进前五';

function SaveCheck({api,cwd,item,question,close,saved}:{
 api:API;cwd:string;item:Match;question:string;close:()=>void;saved:()=>void;
}) {
 const dialog=useRef<HTMLDialogElement>(null);
 const [text,setText]=useState(question);
 const [error,setError]=useState('');
 const [busy,setBusy]=useState(false);
 useEffect(()=>{
  const d=dialog.current!;
  d.showModal();
  return ()=>d.close();
 },[]);
 async function save(){
  setBusy(true);setError('');
  try{
   await api('observer/checks',{cwd,target:item.id,question:text.trim()});
   saved();
  }catch(e){setError(message(e));setBusy(false);}
 }
 return <dialog className="obs-dialog" ref={dialog} aria-labelledby="obs-case-title" onCancel={e=>{e.preventDefault();if(!busy)close();}}>
  <form onSubmit={e=>{e.preventDefault();void save();}}>
   <div className="obs-row"><h2 id="obs-case-title">添加召回测试</h2><button type="button" className="icon-button" disabled={busy} aria-label="关闭" onClick={close}><X size={16}/></button></div>
   <label>测试问题<input type="text" autoFocus required maxLength={160} placeholder="用你平时问 AI 的方式提问" value={text} onChange={e=>setText(e.target.value)}/></label>
   <div><p>期望找到</p><strong>{item.title}</strong></div>
   <p>保存问题和本次排名，方便以后复测。每个项目最多 30 条，仅保存在本机。请勿填写敏感内容。</p>
   {error&&<div className="inline-error" role="alert">{error}</div>}
   <button className="button primary" disabled={busy||!text.trim()}>保存并测试</button>
  </form>
 </dialog>;
}

function Explanation({score,detail}:{score:number;detail:Score}) {
 const signals=[detail.literal&&'原词命中',detail.fts&&'全文检索',detail.partial&&'部分字词匹配'].filter(Boolean);
 return <details className="obs-explanation">
  <summary>{signals.join(' / ')}　排序分 {score}<ChevronDown size={14}/></summary>
  <div className="obs-score-values">
   <span>文本匹配 <b>{detail.match}</b></span><span>来源 <b>{detail.source}</b></span>
   <span>项目 <b>{detail.project}</b></span><span>状态 <b>{detail.status}</b></span><span>时间 <b>{detail.recency}</b></span>
  </div>
  <small>分数用于比较本次结果的先后顺序，不能表示结论的准确率。</small>
 </details>;
}

function Matches({data,open,add}:{data:Recall;open:Open;add:(item:Match)=>void}) {
 const groups:[string,Match[]|undefined][]=data.items?[['检索结果',data.items]]:[
  ['知识库',data.curatedNotes],['观察要点',data.observations],['待跟进',data.openItems],['近期记录',data.recentIndex]
 ];
 if(!groups.some(([,rows])=>rows?.length))return <p>当前项目没有匹配的记忆。{data.items&&'可用文件名、错误码或更短的关键词再试。'}</p>;
 return <>{groups.map(([label,rows])=>rows?.length?<section key={label}>
  <h3>{label}（{rows.length}）</h3>
  {rows.map(row=><div key={row.id} className="obs-hit">
   <span className="obs-kind">{layers[row.layer]??row.layer}</span>
   <div><strong>{row.title}</strong>{(row.lesson||row.outcome||row.approach)&&<p>{row.lesson||row.outcome||row.approach}</p>}
    <small>{[row.agent,row.date,row.layer==='agent_note'?'未经核验':statuses[row.status],row.id].filter(Boolean).join(' / ')}</small>
    {row.explain && row.score!==undefined && <Explanation score={row.score} detail={row.explain}/>}
   </div>
   <div className="obs-actions">
    {row.sessionId && <button type="button" className="button text-button" onClick={()=>open(row.sessionId!,row.evidence?.[0],'raw')}>原文<ArrowUpRight size={13}/></button>}
    <button type="button" className="button text-button" onClick={()=>add(row)} title="将这条记忆设为测试问题的期望结果"><BookmarkPlus size={14}/>加入测试</button>
   </div>
  </div>)}
 </section>:null)}</>;
}

function CheckResults({checks,search,remove,busy}:{checks:Check[];search:(q:string)=>void;remove:(id:number)=>void;busy:boolean}) {
 const [confirm,setConfirm]=useState<number>();
 const active=checks.filter(c=>c.title);
 const hits=active.filter(c=>c.rank>0).length;
 const original=active.filter(c=>c.baseline>0).length;
 if(!checks.length)return <div className="obs-empty"><BookmarkPlus size={24}/><h3>还没有测试问题</h3>
  <p>在项目摘要或检索结果中选择「加入测试」，写下你希望找到这条记忆的问题。</p>
  <button className="button secondary" onClick={()=>search('')}>选择项目记忆</button>
 </div>;
 return <>
  {active.length>0?<div className="obs-check-stats">
   <span>首位命中 <b>{active.filter(c=>c.rank===1).length} / {active.length}</b></span>
   <span>前五命中 <b>{hits} / {active.length}</b></span>
   <span>首次测试进前五 <b>{original} / {active.length}</b></span>
   {!!(checks.length-active.length)&&<span>已排除 {checks.length-active.length} 条</span>}
  </div>:<p>当前没有可计分的测试问题。</p>}
  <p>按每个问题保存时选定的记忆核对排名。样本来自你的选择，仅代表这组测试。</p>
  {checks.map(c=><div key={c.id} className="obs-row obs-check">
   <div className="obs-body">{c.title?<><button className="obs-open" title={c.question} onClick={()=>search(c.question)}>{c.question}</button>
    <small>期望找到　{c.title}</small></>:<span>目标已变更或不可用，不计入统计</span>}
   </div>
   {c.title&&<div className="obs-numbers"><strong className={c.rank?'':'obs-warning'}>本次 {rank(c.rank)}</strong><span>首次 {rank(c.baseline)}</span></div>}
   {confirm===c.id?<div className="obs-actions">
    <button className="button secondary" disabled={busy} onClick={()=>setConfirm(undefined)}>取消</button>
    <button className="button text-button" disabled={busy} onClick={()=>remove(c.id)}>确认移除</button>
   </div>:<button className="icon-button" disabled={busy} onClick={()=>setConfirm(c.id)} aria-label={'移除测试 '+(c.question||c.id)} title="移除测试"><Trash2 size={15}/></button>}
  </div>)}
 </>;
}

export function RecallPreview({api,sources,open,system,initial,indexed}:{
 api:API;sources:Map<string,Source>;open:Open;system:()=>void;initial:string;indexed:number;
}) {
 const [project,setProject]=useState(initial);
 const [serial,repeat]=useState(0);
 const [view,setView]=useState<View>('summary');
 const [query,setQuery]=useState('');
 const [request,setRequest]=useState('');
 const [result,setResult]=useState<Result>();
 const [error,setError]=useState('');
 const [removing,setRemoving]=useState(false);
 const [target,setTarget]=useState<Match>();
 const selected=sources.has(project)?project:sources.keys().next().value??'';
 const cwd=sources.get(selected)?.projectPath??'';
 function search(q:string){setView('summary');setQuery(q);setRequest(q);repeat(n=>n+1);}
 const indexRevision=view==='checks'?0:indexed;
 useEffect(()=>setTarget(undefined),[cwd]);
 useEffect(()=>{
  setResult(undefined);setError('');
  if(!cwd)return;
  const controller=new AbortController();
  const {signal}=controller;
  async function load():Promise<Result>{
   const params=new URLSearchParams({cwd});
   if(view==='handoff')return {view,data:await api<Handoff>('observer/handoff?'+params,undefined,signal)};
   if(view==='checks')return {view,data:await api<Check[]>('observer/checks?'+params,undefined,signal)};
   params.set('q',request);params.set('explain','true');
   return {view,data:await api<Recall>('mcp/preview?'+params,undefined,signal)};
  }
  load().then(next=>{if(!signal.aborted)setResult(next);}).catch(e=>{if(!signal.aborted)setError(message(e));});
  return ()=>controller.abort();
 },[api,cwd,request,serial,view,indexRevision]);
 async function remove(id:number){
  setRemoving(true);
  try{await api('observer/checks',{cwd,remove:id});repeat(n=>n+1);}
  catch(e){setError(message(e));}
  finally{setRemoving(false);}
 }
 return <div className="obs-preview">
  <form className="obs-tools" onSubmit={e=>{e.preventDefault();search(query.trim());}}>
   <ReviewProjectPicker single options={sources} selected={selected} onSelect={key=>{setProject(key);setQuery('');setRequest('');}}/>
   <label><Search size={15}/><input aria-label="MCP 记忆查询" type="search" maxLength={160} placeholder="输入问题、文件名或错误码" value={query} onChange={e=>setQuery(e.target.value)}/></label>
   <button className="button primary" disabled={!cwd}>查询</button>
   <button className="button text-button" type="button" onClick={system}>接入 Agent<ArrowUpRight size={14}/></button>
  </form>
  <div className="obs-row obs-views">
   <div className="segments" role="group" aria-label="预览内容">
    <button aria-pressed={view==='summary'&&!request} onClick={()=>search('')}>项目摘要</button>
    {request&&<button aria-pressed={view==='summary'} onClick={()=>setView('summary')}>检索结果</button>}
    <button aria-pressed={view==='handoff'} onClick={()=>setView('handoff')}>自动接续</button>
    <button aria-pressed={view==='checks'} onClick={()=>setView('checks')}>召回测试</button>
   </div>
   <button className="button text-button" disabled={!cwd||(!result&&!error)} onClick={()=>repeat(n=>n+1)}><RefreshCw size={14}/>{view==='checks'?'重新测试':'刷新'}</button>
  </div>
  {error?<p className="inline-error" role="alert">{error}</p>:!cwd?<p>还没有可预览的项目。</p>:!result?<EagleLoading label="读取项目记忆"/>:
   result.view==='checks'?<CheckResults checks={result.data} remove={id=>void remove(id)} busy={removing} search={search}/>:
   result.view==='handoff'?<>
    <p>按当前索引模拟 Codex / Claude Code 新会话启动时的上下文。{result.data.handoff?'包含 24 小时内的临时交接。':''}实际接收还取决于客户端是否启用了钩子。</p>
    {result.data.text?<pre className="obs-context" tabIndex={0}>{result.data.text}</pre>:<div className="obs-empty">当前目录没有可自动接续的内容。请检查项目路径和记忆索引。</div>}
   </>:<>
    <p>{request?'查询「'+request+'」，展开排序分可查看命中依据。':'这是 MCP 可查询的项目摘要。选择「自动接续」查看启动时的精简内容。'}</p>
    <Matches data={result.data} open={open} add={setTarget}/>
   </>}
  {target&&<SaveCheck api={api} cwd={cwd} item={target} question={request} close={()=>setTarget(undefined)} saved={()=>{setTarget(undefined);setView('checks');}}/>}
 </div>;
}
