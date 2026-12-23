import { useRef, useState } from 'react';
import { ChevronDown, Link2, Search, X } from 'lucide-react';
import { presetIcons, resolveIcon, type Connections, type Profile } from './providers';

const files = import.meta.glob<string>([
 './assets/models/*.{svg,png}',
 './assets/agents/{cline,codebuddy-color,roocode}.svg',
], { eager: true, import: 'default', query: '?no-inline' });

const icons = new Map(Object.entries(files).map(([path, src]) => {
 const id = path.slice(path.lastIndexOf('/') + 1).replace(/(-color)?\.(svg|png)$/, '');
 return [id, src];
}));
const iconIds = ['generic', ...icons.keys()].sort();
const aliases: Record<string, string> = {
 generic: '通用',
 claude: 'Anthropic', openai: 'ChatGPT', githubcopilot: 'GitHub Copilot', geminicli: 'Gemini CLI',
 ccswitch: 'CC Switch', lmstudio: 'LM Studio', google: '谷歌', qwen: '千问 通义',
 bailian: '阿里云百炼', doubao: '豆包', hunyuan: '腾讯混元', baidu: '百度', huawei: '华为',
 alibaba: '阿里巴巴', tencent: '腾讯', chatglm: '智谱', moonshot: '月之暗面',
 siliconflow: 'SiliconCloud 硅基流动', newapi: 'OneAPI', volcengine: '火山引擎',
};

export function ConnectionIcon({ id, size = 18 }: { id: string; size?: number }) {
 const src = icons.get(id);
 return <span className="section-icon connection-icon" aria-hidden="true">
  {src ? <img src={src} alt="" width={size} height={size}/> : <Link2 size={Math.max(15, size - 2)}/>}
 </span>;
}

export function ProviderIconPicker({ profile, connections, onChange }: {
 profile: Profile;
 connections: Connections;
 onChange: (id?: string) => void;
}) {
 const [open, setOpen] = useState(false);
 const [query, setQuery] = useState('');
 const trigger = useRef<HTMLButtonElement>(null);
 const selected = resolveIcon(profile);
 const search = query.trim().toLowerCase().replace(/\s/g, '');
 const matching = new Set(connections.presets
  .filter(preset => preset.id !== 'compatible' && preset.id !== 'gateway')
  .filter(preset => preset.name.toLowerCase().replace(/\s/g, '').includes(search))
  .map(preset => presetIcons[preset.id] ?? preset.id));
 const results = iconIds.filter(id => !search || matching.has(id) ||
  `${id} ${aliases[id] ?? ''}`.toLowerCase().replace(/\s/g, '').includes(search));

 function close() {
  setOpen(false);
  setQuery('');
  trigger.current?.focus({ preventScroll: true });
 }

 return <div className="connection-icon-picker" onKeyDown={event => {
  if (open && event.key === 'Escape') {
   event.preventDefault();
   close();
  }
 }}>
  <span className="provider-field-label">图标</span>
  <div className="provider-icon-controls">
   <ConnectionIcon id={selected} size={24}/>
   <button ref={trigger} type="button" className="button text-button" aria-expanded={open}
    onClick={() => open ? close() : setOpen(true)}>
    内置图标 <ChevronDown size={13}/>
   </button>
   {profile.iconOverride && <button type="button" className="button text-button"
    onClick={() => { onChange(); close(); }}>恢复默认</button>}
  </div>
  {open && <div className="provider-icon-browser">
   <div className="provider-quick-input">
    <Search size={14} aria-hidden="true"/>
    <input autoFocus value={query} placeholder="查找图标…" aria-label="查找图标" autoComplete="off"
     onChange={event => setQuery(event.target.value)}
     onKeyDown={event => {
      if (event.key !== 'Enter' || event.nativeEvent.isComposing) return;
      event.preventDefault();
      if (results.length === 1) { onChange(results[0]); close(); }
     }}/>
    {query && <button type="button" className="provider-clear-btn" aria-label="清空图标搜索" onClick={() => setQuery('')}><X size={14}/></button>}
   </div>
   <div className="provider-icon-grid" role="group" aria-label="内置图标">
    {results.map(id => <button type="button" key={id} title={id === 'generic' ? '通用' : id} aria-pressed={id === selected}
     onClick={() => { onChange(id); close(); }}>
     <ConnectionIcon id={id} size={19}/>
     <span className="visually-hidden">{id === 'generic' ? '通用' : id}</span>
    </button>)}
    {results.length === 0 && <p role="status">没有匹配的图标</p>}
   </div>
  </div>}
 </div>;
}
