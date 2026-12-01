import { useEffect, useRef, useState } from 'react';
import { FolderOpen } from 'lucide-react';

type API = <T>(path:string, data?:unknown, signal?:AbortSignal)=>Promise<T>;
type Directory = {path:string;displayPath?:string};

export function ReportFolder({api}:{api:API}) {
 const [saved,setSaved] = useState('');
 const [path,setPath] = useState('');
 const [pending,setPending] = useState<'load'|'open'|'browse'|'save'|undefined>('load');
 const [error,setError] = useState('');
 const [notice,setNotice] = useState('');
 const picker = useRef<AbortController | undefined>(undefined);
 useEffect(()=>{
  const controller = new AbortController();
  setPending('load');
  api<Directory>('report/directory',undefined,controller.signal).then(result=>{
   if (!controller.signal.aborted) {const value=result.displayPath || result.path;setSaved(value);setPath(value);}
  }).catch(err=>{if (!controller.signal.aborted) setError(String(err.message ?? err));})
   .finally(()=>{if (!controller.signal.aborted) setPending(undefined);});
  return ()=>{controller.abort();picker.current?.abort();};
 },[api]);
 async function openFolder() {
  setPending('open');setError('');setNotice('');
  try {
   await api('report/directory/open',{});
  } catch(err) {setError(err instanceof Error ? err.message : String(err));}
  finally {setPending(undefined);}
 }
 async function browse() {
  const controller = new AbortController();
  picker.current = controller;
  setPending('browse');setError('');setNotice('');
  try {
   const result = await api<Directory>('report/directory/pick',{path},controller.signal);
   if (!controller.signal.aborted && result.path) setPath(result.displayPath || result.path);
  } catch(err) {
   if (!controller.signal.aborted) setError(err instanceof Error ? err.message : String(err));
  } finally {
   if (!controller.signal.aborted) setPending(undefined);
  }
 }
 async function save() {
  setPending('save');setError('');setNotice('');
  try {
   const result = await api<Directory>('report/directory',{path});
   const value=result.displayPath || result.path;
   setSaved(value);setPath(value);setNotice('已保存报告目录。');
  } catch(err) {setError(err instanceof Error ? err.message : String(err));}
  finally {setPending(undefined);}
 }
 return <section className="settings-box workspace-backup report-folder">
  <h2><label htmlFor="report-folder-path">工作报告保存位置</label></h2><p>新报告和编辑稿保存到这里。之前的报告仍可从历史中打开。</p>
  <div className="settings-actions"><input id="report-folder-path" value={path} disabled={!!pending} onChange={e=>{setPath(e.target.value);setNotice('');setError('');}} placeholder="输入文件夹的完整路径"/>
   {path===saved && saved && <button type="button" className="button secondary" disabled={!!pending} onClick={()=>void openFolder()}><FolderOpen size={16}/>{pending==='open' ? '打开中…' : '打开文件夹'}</button>}
   <button type="button" className="button secondary" disabled={!!pending} onClick={()=>void browse()}>{pending==='browse' ? '选择中…' : '更改位置…'}</button>
   {path!==saved && <button type="button" className="button primary" disabled={!!pending || !path} onClick={()=>void save()}>保存位置</button>}
  </div>
  {error && <p className="inline-error" role="alert">{error}</p>}
  {notice && <p className="inline-note" role="status">{notice}</p>}
 </section>;
}
