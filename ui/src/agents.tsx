/// <reference types="vite/client" />
import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Check, LockKeyhole, Terminal, TriangleAlert } from 'lucide-react';
import { displayPath, locationKey, locationLabel, type Location } from './paths';
import codexIcon from './assets/agents/codex.png';
import claudeIcon from './assets/agents/claude.svg?no-inline';
import geminiIcon from './assets/agents/gemini.png';
import copilotIcon from './assets/agents/copilot.svg?no-inline';
import qwenIcon from './assets/agents/qwen.svg?no-inline';
import piIcon from './assets/agents/pi.svg?no-inline';
import workbuddyIcon from './assets/agents/workbuddy.svg?no-inline';
import deepseekIcon from './assets/agents/deepseek.svg?no-inline';
import antigravityIcon from './assets/agents/antigravity.svg?no-inline';
import cursorIcon from './assets/agents/cursor.svg?no-inline';
import windsurfIcon from './assets/agents/windsurf.svg?no-inline';
import opencodeIcon from './assets/agents/opencode.svg?no-inline';
import hermesIcon from './assets/agents/hermes.png?no-inline';
import kimiIcon from './assets/models/kimi.svg?no-inline';
import codebuddyIcon from './assets/agents/codebuddy-color.svg?no-inline';
import openclawIcon from './assets/agents/openclaw.svg?no-inline';
import ompIcon from './assets/agents/omp.svg?no-inline';
import droidIcon from './assets/agents/factory.svg?no-inline';
import qoderIcon from './assets/agents/qoder.svg?no-inline';
import clineIcon from './assets/agents/cline.svg?no-inline';
import kiroIcon from './assets/agents/kiro-color.svg?no-inline';
import traeIcon from './assets/agents/trae.svg?no-inline';
import rooIcon from './assets/agents/roocode.svg?no-inline';
import vscodeIcon from './assets/agents/vscode.svg?no-inline';
import zedIcon from './assets/agents/zed.svg?no-inline';

const agents = {
 codex: { name: 'Codex', icon: codexIcon },
 claude: { name: 'Claude Code', icon: claudeIcon },
 pi: { name: 'Pi', icon: piIcon },
 workbuddy: { name: 'WorkBuddy', icon: workbuddyIcon },
 dsh: { name: 'DeepSeek Harness', icon: deepseekIcon },
 antigravity: { name: 'Antigravity', icon: antigravityIcon },
 gemini: { name: 'Gemini CLI', icon: geminiIcon },
 copilot: { name: 'GitHub Copilot CLI', icon: copilotIcon },
 qwen: { name: 'Qwen Code', icon: qwenIcon },
 cursor: { name: 'Cursor', icon: cursorIcon },
 opencode: { name: 'OpenCode', icon: opencodeIcon },
 hermes: { name: 'Hermes Agent', icon: hermesIcon },
 kimi: { name: 'Kimi Code', icon: kimiIcon },
 codebuddy: { name: 'CodeBuddy', icon: codebuddyIcon },
 openclaw: { name: 'OpenClaw', icon: openclawIcon },
 omp: { name: 'oh-my-pi', icon: ompIcon },
 droid: { name: 'Factory Droid', icon: droidIcon },
 qoder: { name: 'Qoder', icon: qoderIcon },
 'qoder-cn': { name: 'Qoder CN', icon: qoderIcon },
 cline: { name: 'Cline CLI', icon: clineIcon },
 'cline-vscode': { name: 'Cline', icon: clineIcon },
 roo: { name: 'Roo Code', icon: rooIcon },
} as const;

export type Agent = keyof typeof agents;
export type AgentSource = {agent: Agent; agentVariant?: 'cli' | 'app'};
type AgentKey = Agent | 'antigravity:cli' | 'antigravity:app';
const variants = {
 'antigravity:cli': { name: 'Antigravity CLI', icon: antigravityIcon },
 'antigravity:app': { name: 'Antigravity App', icon: antigravityIcon },
} as const;
const badges = {...agents,...variants};
export const agentKey = ({agent,agentVariant}:AgentSource):AgentKey =>
 agent==='antigravity' && agentVariant ? `antigravity:${agentVariant}` : agent;
export const agentName = (source:AgentSource) => badges[agentKey(source)]?.name ?? source.agent;

export function AgentBadge({source}: {source:AgentSource}) {
 const icon = badges[agentKey(source)]?.icon;
 return <span className="agent">{icon && <img src={icon} width="16" height="16" alt=""/>}{agentName(source)}</span>;
}

const icons: Record<string, string | undefined> = {
 ...Object.fromEntries(Object.entries(badges).map(([id,entry])=>[id,entry.icon])),
 windsurf: windsurfIcon, 'claude-desktop': claudeIcon, kiro: kiroIcon, trae: traeIcon,
 vscode: vscodeIcon, zed: zedIcon,
};

type SessionSource = AgentSource & Location & {project:string; title:string; sourceRoot:string; updated:string};
type AgentGroup = {count:number; latest:SessionSource};
export type AgentGroups = ReadonlyMap<string, AgentGroup>;

export const sourceKey = (session: AgentSource & Location) => `${agentKey(session)}@${locationKey(session)}`;

export function groupAgents(sessions: readonly SessionSource[]): AgentGroups {
 const groups = new Map<string, AgentGroup>();
 for (const session of sessions) {
  const key = sourceKey(session);
  const group = groups.get(key);
  if (!group) groups.set(key, {count:1, latest:session});
  else {
   group.count++;
   if (Date.parse(session.updated) > Date.parse(group.latest.updated)) group.latest = session;
  }
 }
 return groups;
}

export function agentQuery(params: Record<string, string>, selected: readonly string[]) {
 const query = new URLSearchParams(params);
 for (const agent of selected) query.append('agent', agent);
 return query.toString();
}

// Measure the stationary buttons so magnification never feeds back into pointer tracking.
function updateDock(row: HTMLDivElement, pointer?: {clientX:number; clientY:number}) {
 const buttons = Array.from(row.querySelectorAll<HTMLButtonElement>('.agent-toggle'));
 const rects = pointer ? buttons.map(button=>button.getBoundingClientRect()) : [];
 const active = pointer && rects.some(rect=>pointer.clientY >= rect.top && pointer.clientY <= rect.bottom &&
  pointer.clientX >= rect.left-2 && pointer.clientX <= rect.right+2);
 buttons.forEach((button,i)=>{
  const rect = rects[i];
  if (!active || pointer.clientY < rect.top || pointer.clientY > rect.bottom) {
   button.style.removeProperty('--dock-transform');
   return;
  }
  const dx = rect.left + rect.width/2 - pointer.clientX;
  const strength = (1 + Math.cos(Math.min(1,Math.abs(dx)/76)*Math.PI))/2;
  const shift = Math.abs(dx) < 150 ? 8*Math.sin(dx*Math.PI/150) : 0;
  button.style.setProperty('--dock-transform', `translate(${shift}px,${-7*strength}px) scale(${1+0.34*strength})`);
 });
}

export function AgentDock({mcp,children}:{mcp?:boolean; children:ReactNode}) {
 return <div className={mcp ? 'agent-picker mcp-picker' : 'agent-picker'} role="group"
  aria-label={mcp ? '接入 Agent' : '筛选 Agent'}
  onPointerMove={event=>{if(event.pointerType==='mouse') updateDock(event.currentTarget,event);}}
  onPointerLeave={event=>updateDock(event.currentTarget)}
  onPointerCancel={event=>updateDock(event.currentTarget)}>
  {children}
 </div>;
}

type ToggleProps = {
 name:string; icon:string; environment:string; group?:AgentGroup;
 pressed:boolean; disabled?:boolean; onClick:()=>void;
 mcp?:{path:string; outdated:boolean; demo:boolean; continuity?:string};
};

export function AgentToggle({name,icon,environment,group,pressed,disabled,onClick,mcp}:ToggleProps) {
 const id = useId();
 const button = useRef<HTMLButtonElement>(null);
 const tip = useRef<HTMLDivElement>(null);
 const [open,setOpen] = useState(false);
 const src = icons[icon];
 const latest = group?.latest;
 const status = mcp ? (mcp.outdated ? '路径待更新' : pressed ? '已接入' : '未接入') : '';
 const count = group ? `${group.count} 条会话` : '';
 useLayoutEffect(()=>{
  if (!open || !button.current || !tip.current) return;
  const rect = button.current.getBoundingClientRect();
  const box = tip.current;
  box.style.left = Math.max(8,Math.min(rect.left+(rect.width-box.offsetWidth)/2,innerWidth-box.offsetWidth-8))+'px';
  box.style.top = (rect.bottom+box.offsetHeight+12<innerHeight ? rect.bottom+7 : Math.max(8,rect.top-box.offsetHeight-20))+'px';
  const close = ()=>setOpen(false);
  const escape = (event:KeyboardEvent)=>{if (event.key==='Escape') close();};
  window.addEventListener('keydown',escape);
  window.addEventListener('scroll',close,true);
  window.addEventListener('resize',close);
  return ()=>{
   window.removeEventListener('keydown',escape);
   window.removeEventListener('scroll',close,true);
   window.removeEventListener('resize',close);
  };
 },[open,status,count]);
 return <button type="button" className="agent-toggle" ref={button} aria-pressed={pressed}
  aria-disabled={disabled} aria-label={[name,environment,status,mcp?.continuity,count].filter(Boolean).join('，')}
  aria-describedby={open ? id : undefined}
  onMouseEnter={()=>setOpen(true)} onMouseLeave={()=>setOpen(false)}
  onFocus={()=>setOpen(true)} onBlur={()=>setOpen(false)}
  onClick={()=>{if (!disabled) onClick();}}>
  <span className="agent-face" aria-hidden="true">
   {src ? <img width="17" height="17" src={src} alt=""/> : <Terminal size={16}/>}
   {mcp?.demo ? <LockKeyhole className="agent-mark"/> :
    mcp?.outdated ? <TriangleAlert className="agent-mark warning"/> :
    pressed && <Check className="agent-mark checked"/>}
  </span>
  {open && createPortal(<div className="agent-tooltip" id={id} ref={tip} role="tooltip">
   <div><strong>{name}</strong><span>{environment}</span></div>
   {mcp && <p>{status} · {mcp.demo ? '演示模式只读' : pressed ? '点击移除' : '点击接入'}</p>}
   {mcp?.continuity && !mcp.demo && <p>{mcp.continuity}</p>}
   {latest && <>
    <p>已索引 {count}{latest.project && ` · 最近项目 ${latest.project}`}</p>
    {latest.title && <p className="agent-latest">{latest.title}</p>}
    {latest.sourceRoot && <small>会话目录　{displayPath(latest.sourceRoot)}</small>}
   </>}
   {mcp && <small>配置文件　{displayPath(mcp.path)}</small>}
  </div>,document.body)}
 </button>;
}

export function AgentPicker({groups, selected, onChange, disabled}: {
 groups:AgentGroups; selected:readonly string[]; onChange:(agents:string[])=>void; disabled?:boolean;
}) {
 if (!groups.size) return null;
 const ordered = [...groups].sort(([a],[b])=>a.localeCompare(b));
 return <AgentDock>
  <button type="button" className="agent-all" aria-label="全部 Agent" aria-pressed={!selected.length} disabled={disabled} onClick={()=>onChange([])}>全部</button>
  {ordered.map(([key,group])=>{
   const pressed = selected.includes(key);
   return <AgentToggle key={key} name={agentName(group.latest)} icon={agentKey(group.latest)}
    environment={locationLabel(group.latest)} group={group} pressed={pressed} disabled={disabled}
    onClick={()=>onChange(pressed ? selected.filter(agent=>agent!==key) : [...selected,key].sort())}/>;
  })}
 </AgentDock>;
}
