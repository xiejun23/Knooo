import { CalendarDays, ChevronDown, Folder } from 'lucide-react';
import { DateRangePicker, ReviewDropdown, dateValue, dayStart, type DateInterval } from './date-range';
import { displayPath, locationKey, locationLabel, type Location } from './paths';

export type ProjectSource = Location & {project:string;projectPath:string};
export const projectKey = (source:ProjectSource) => JSON.stringify([locationKey(source),displayPath(source.projectPath)]);
export const projectOrigin = (session:ProjectSource) => `${locationLabel(session)}${session.projectPath ? ` · ${displayPath(session.projectPath)}` : ''}`;

const ranges = [{value:1,label:'今天'},{value:3,label:'近 3 天'},{value:7,label:'近 7 天'},{value:30,label:'近 30 天'}] as const;
export type ReviewRange = typeof ranges[number]['value'] | DateInterval;

export function ReviewTitle({title,description}:{title:string;description:string}) {
 const today = new Intl.DateTimeFormat('zh-CN',{year:'numeric',month:'long',day:'numeric',weekday:'long'}).format(new Date());
 return <div><div className="date-line"><CalendarDays size={15}/>{today}</div><h1>{title}</h1><p>{description}</p></div>;
}

export function reviewWindow(range:ReviewRange) {
 const from = typeof range==='number' ? dayStart(1-range) : new Date(`${range.from}T00:00:00`);
 const to = typeof range==='number' ? dayStart() : new Date(`${range.to}T00:00:00`);
 to.setDate(to.getDate()+1);
 return {from:from.toISOString(),to:to.toISOString()};
}

export function ReviewDates({range,onChange,onAll}:{
 range:ReviewRange|null;onChange:(range:ReviewRange)=>void;onAll?:()=>void;
}) {
 const custom = range!==null && typeof range!=='number';
 const from = custom ? range.from : dateValue(dayStart(1-(range??1)));
 const to = custom ? range.to : dateValue(dayStart());
 return <div className="review-time">
  <div className="segments" role="group" aria-label="时间范围">
   {onAll && <button type="button" aria-pressed={range===null} onClick={onAll}>全部时间</button>}
   {ranges.map(({value,label})=><button key={value} type="button" aria-pressed={range===value} onClick={()=>onChange(value)}>{label}</button>)}
  </div>
  <DateRangePicker range={{from,to}} active={custom} showRange onChange={onChange}/>
 </div>;
}

type ProjectSelection<T> =
 | {single:true; selected:string; onSelect:(key:string)=>void}
 | {single?:false; selected:Map<string,T>; onSelect:(next:Map<string,T>)=>void};

export function ReviewProjectPicker<T extends ProjectSource>(props:{options:Map<string,T>} & ProjectSelection<T>) {
 const {options}=props;
 const count=props.single?0:props.selected.size;
 const active=props.single?options.get(props.selected):undefined;
 const title=props.single?active?.project || '选择项目':count?`已选 ${count} 个项目`:'全部项目';
 const label=props.single?'预览项目':count?`筛选项目，已选 ${count} 个`:'筛选项目';
 const ordered=[...options].sort(([,a],[,b])=>a.project.localeCompare(b.project,'zh-CN') || projectOrigin(a).localeCompare(projectOrigin(b)));
 return <ReviewDropdown label={label} className="review-project-picker"
  trigger={<><Folder size={15}/><span>{title}</span><ChevronDown size={14}/></>}>
  {close=><div className="review-project-options" role="group" aria-label="项目筛选">
   {!props.single && count>0 && <button type="button" className="button text-button" onClick={()=>{close();props.onSelect(new Map());}}>清除项目筛选</button>}
   {options.size===0 && <p>当前范围没有项目</p>}
   {ordered.map(([key,session])=>
    <label key={key} className="review-project-option">
     <input type={props.single?'radio':'checkbox'} name={props.single?'preview-project':undefined} checked={props.single?props.selected===key:props.selected.has(key)} onChange={event=>{
      if(props.single){close();props.onSelect(key);return;}
      const next=new Map(props.selected);
      if(event.target.checked) next.set(key,session);
      else next.delete(key);
      props.onSelect(next);
     }}/><span><strong>{session.project || '未关联项目'}</strong><small>{projectOrigin(session)}</small></span>
    </label>)}
  </div>}
 </ReviewDropdown>;
}
