import { useEffect, useState, type ComponentType } from 'react';
import { ChevronDown, RefreshCw, ShieldCheck } from 'lucide-react';
import { EagleLoading } from './eagle';
import { Pagination } from './pagination';
import type { API, Entry, EntryProps, Open, Source } from './observer';

const reasons = [
 {id:'stale',label:'依据失效',hint:'会话已改写或缺少可核对的引用。请在观察进度中核对原文和提炼状态。'},
 {id:'conflict',label:'做法不一致',hint:'同一项目的相同问题出现了不同做法。请结合原文判断是否有一条已被替代。'},
 {id:'noise',label:'信息不足',hint:'内容可能只包含操作过程或简短回复，缺少可复用的结论。'},
 {id:'aged',label:'长期待跟进',hint:'会话超过 14 天未更新。这类待跟进记忆可主动检索，项目摘要会跳过。'},
] as const;
type Reason = typeof reasons[number]['id'];
type QualityReport = Record<Reason,number> & {
 total:number; indexed:number; hidden:number; flagged:number; matches:number; page:number;
 models:{model:string;total:number;indexed:number;hidden:number;flagged:number;verified:number}[];
 items:(Entry & {reason:Reason;peer?:Entry})[];
};
type Props = {
 api:API; filter:string; revision:number; indexed:number; open:Open; byID:Map<string,Source>;
 busy:boolean; onHide:(id:number)=>void; EntryView:ComponentType<EntryProps>; preview:()=>void;
};

export function QualityPanel({api,filter,revision,indexed,open,byID,busy,onHide,EntryView,preview}:Props) {
 const [report,setReport]=useState<QualityReport>();
 const [model,setModel]=useState('');
 const [reason,setReason]=useState<Reason|''>('');
 const [page,setPage]=useState(1);
 const [expanded,setExpanded]=useState<number>();
 const [error,setError]=useState('');
 const [serial,setSerial]=useState(0);
 useEffect(()=>{
  const controller=new AbortController();
  const params=new URLSearchParams(filter);
  params.set('reason',reason);
  params.set('model',model);
  params.set('page',String(page));
  setError('');
  api<QualityReport>('observer/quality?'+params,undefined,controller.signal)
   .then(result=>{if(!controller.signal.aborted)setReport(result);})
   .catch(e=>{if(!controller.signal.aborted)setError(String(e.message||e));});
  return ()=>controller.abort();
 },[api,filter,model,page,reason,revision,indexed,serial,byID]);
 function reset(){setPage(1);setExpanded(undefined);}
 function entry(item:Entry,compare:boolean){
  return <EntryView item={item} compare={compare} source={byID.get(item.sessionId)} open={open} busy={busy} onHide={()=>onHide(item.id)}
   expanded={expanded===item.id} toggle={()=>setExpanded(expanded===item.id?undefined:item.id)}/>;
 }
 const refresh=<button className="button text-button" onClick={()=>setSerial(n=>n+1)}><RefreshCw size={14}/>重新检查</button>;
 if(error)return <div className="feedback error" role="alert">{error}{refresh}</div>;
 if(!report)return <EagleLoading label="检查记忆依据和结论"/>;
 const shown=new Set<number>();
 return <div className="obs-quality">
  <div className="obs-row">
   <h3>待复核 <strong>{report.flagged}</strong></h3>
   <span className="obs-caption">共 {report.total} 条记忆，已索引 {report.indexed} 条，已隐藏 {report.hidden} 条</span>
   {refresh}
  </div>
  <div className="review-summary-strip" role="group" aria-label="按复核原因筛选">
   {reasons.map(r=><button key={r.id} type="button" className="review-metric" title={r.hint} aria-pressed={reason===r.id}
    onClick={()=>{reset();setReason(reason===r.id?'':r.id);}}>
    <span>{r.label}</span><strong>{report[r.id]}</strong>
   </button>)}
  </div>
  <div className="obs-row">
   <p className="obs-caption">{reasons.find(r=>r.id===reason)?.hint??'依据失效或信息不足的记忆不进入索引。每条记忆按主要原因计一次。'}</p>
   {(model||report.models.length>1) && <label className="select">
    <select aria-label="按观察模型筛选待复核记录" value={model} onChange={e=>{reset();setModel(e.target.value);}}>
     <option value="">全部观察模型</option>
     {report.models.map(m=><option key={m.model} value={m.model}>{m.model}</option>)}
    </select><ChevronDown size={14}/>
   </label>}
   {(reason||model)&&<button className="button text-button" onClick={()=>{reset();setModel('');setReason('');}}>清除条件</button>}
  </div>
  {report.items.length?<div className="obs-list">
   {report.items.map(item=>{
    if(shown.has(item.id))return null;
    shown.add(item.id);
    const peer=item.peer&&!shown.has(item.peer.id)?item.peer:undefined;
    if(peer)shown.add(peer.id);
    return <div key={item.id} className="obs-audit-row">
    <div className="obs-row"><strong>{reasons.find(r=>r.id===item.reason)?.label}</strong>
     <span>{item.peer?'展开记忆可核对做法和原文':item.model}</span>
    </div>
    {item.peer && <p>{item.topic.problem}</p>}
    {entry(item,!!item.peer)}
    {peer && entry(peer,true)}
   </div>;})}
  </div>:<div className="obs-checked">
   <ShieldCheck size={21}/>
   <span>{!report.total?'当前范围还没有记忆。':reason||model?'没有符合筛选条件的记录。':report.hidden===report.total?'当前范围内的记忆均已隐藏。':'当前范围未发现上述问题。可用真实问题检查召回结果。'}</span>
   {report.indexed>0 && <button className="button text-button" onClick={preview}>试试召回</button>}
  </div>}
  <Pagination label="复核记录分页" page={report.page} pageSize={20} total={report.matches} onPageChange={setPage}/>
  {!!report.models.length && <section>
   <h3>观察模型对比</h3>
   <div className="obs-table"><table>
    <thead><tr><th>观察模型</th><th>记忆数</th><th>已索引</th><th>有复测反馈</th><th>待复核</th><th>已隐藏</th></tr></thead>
    <tbody>{report.models.map(m=><tr key={m.model}>
     <td>{m.model||'未记录模型'}</td><td>{m.total}</td><td>{m.indexed}</td><td>{m.verified}</td><td>{m.flagged}</td><td>{m.hidden}</td>
    </tr>)}</tbody>
   </table></div>
   <p className="obs-caption">按生成记忆时的模型名统计。有复测反馈的记录须已索引。各模型处理的会话可能不同，数据仅供排查。</p>
  </section>}
 </div>;
}
