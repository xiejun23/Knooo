import { useMemo, useState, type ReactNode } from 'react';
import { Check, RefreshCw, Search, Star, X } from 'lucide-react';
import type { Model, Profile } from './providers';

const makers: [RegExp, string][] = [
 [/^deepseek/i, 'DeepSeek'], [/^mini[-_ ]?max/i, 'MiniMax'],
 [/^(gpt|chatgpt|o[134](?:$|[-.])|codex|openai)/i, 'OpenAI'],
 [/^(claude|anthropic)/i, 'Anthropic'], [/^(gemini|gemma|google)/i, 'Google'],
 [/^(qwen|qwq|qvq|通义)/i, 'Qwen'], [/^(kimi|moonshot)/i, 'Kimi'],
 [/^(glm|chatglm|zhipu)/i, '智谱 GLM'], [/^(grok|xai)/i, 'xAI'],
 [/^(doubao|豆包)/i, '豆包'], [/^(hy\d|hunyuan|混元)/i, '腾讯混元'],
 [/^(step[-\d]|stepfun)/i, '阶跃星辰'], [/^(llama|meta-llama)/i, 'Meta'],
 [/^(mistral|mixtral|codestral)/i, 'Mistral'], [/^(mimo|xiaomi)/i, '小米 MiMo'],
];
const byVersion = new Intl.Collator('en', { numeric: true, sensitivity: 'base' });

function maker(model: Model) {
 const parts = model.id.split('/');
 const name = parts[parts.length - 1];
 // Aggregators often return the same owned_by for every model.
 return makers.find(([pattern]) => pattern.test(name) || pattern.test(model.display_name ?? ''))?.[1]
  ?? (parts.length > 1 ? parts[0] : model.owned_by || '其他');
}

function contextLabel(size: number) {
 if (size >= 1_000_000) return `${+(size / 1_000_000).toFixed(1)}M`;
 if (size >= 1000) return `${Math.round(size / (size % 1024 === 0 ? 1024 : 1000))}K`;
 return String(size);
}

export function selectedModels(profile: Profile): Model[] {
 if (profile.selectedModels?.length) return profile.selectedModels;
 return profile.model ? [{ id: profile.model }] : [];
}

export function mergeCatalog(catalog: Model[], selected: Model[]) {
 const byId = new Map(selected.map(model => [model.id, model]));
 for (const model of catalog) byId.set(model.id, model);
 return [...byId.values()];
}

function grouped(models: Model[], filter: string, latest: boolean) {
 const groups = new Map<string, Model[]>();
 const query = filter.trim().toLowerCase();
 for (const model of models) {
  const group = maker(model);
  if (query && ![group, model.id, model.display_name, model.owned_by].some(text => text?.toLowerCase().includes(query))) continue;
  const items = groups.get(group) ?? [];
  items.push(model);
  groups.set(group, items);
 }
 return [...groups].sort(([a], [b]) => a.localeCompare(b, 'zh-CN')).map(([name, items]) => {
  items.sort((a, b) => byVersion.compare(b.id, a.id));
  if (!latest) return { name, items };
  const series = new Set<string>();
  const newest = items.filter(model => {
   const family = model.id.toLowerCase().replace(/[-_.]?v?\d+(?:\.\d+)*/g, '').replace(/[-_](latest|preview)$/, '');
   if (series.has(family)) return false;
   series.add(family);
   return true;
  });
  return { name, items: newest };
 });
}

type PickerProps = {
 catalog: Model[];
 selected: Model[];
 value: string;
 disabled: boolean;
 onChange: (models: Model[], defaultId: string) => void;
 editor?: {
  loading: boolean;
  canRead: boolean;
  onRead: () => void;
  budget: ReactNode;
 };
};

export function ModelCatalog({ catalog, selected, value, disabled, onChange, editor }: PickerProps) {
 const [view, setView] = useState('供应商列表');
 const [query, setQuery] = useState('');
 const [manual, setManual] = useState('');
 const selectedIds = new Set(selected.map(item => item.id));
 const available = useMemo(() => mergeCatalog(catalog, selected), [catalog, selected]);
 const groups = useMemo(() => grouped(view === '仅所选' ? selected : available, query, view === '每系最新'),
  [view, selected, available, query]);
 const visible = groups.flatMap(group => group.items);

 function toggle(items: Model[], include: boolean) {
  const ids = new Set(items.map(item => item.id));
  const next = include ? [...selected, ...items.filter(item => !selectedIds.has(item.id))]
   : selected.filter(item => !ids.has(item.id));
  onChange(next, next.some(item => item.id === value) ? value : next[0]?.id ?? '');
 }

 function addManual() {
  const id = manual.trim();
  if (!id) return;
  const item = available.find(model => model.id === id) ?? { id };
  onChange(selectedIds.has(id) ? selected : [...selected, item], id);
  setManual('');
  setQuery('');
  setView('仅所选');
 }

 return <section className={editor ? 'model-library' : 'model-library compact'} aria-label="模型目录">
  <div className="model-library-head">
   {editor && <div className="segments" role="group" aria-label="模型视图">
    {['供应商列表', '仅所选', '每系最新', '整体费用'].map(tab => <button type="button" key={tab}
     aria-pressed={view === tab} onClick={() => setView(tab)}>{tab}</button>)}
   </div>}
   {view !== '整体费用' && (available.length > 6 || query) && <div className="provider-inline-search">
    <Search size={14} aria-hidden="true"/>
    <input value={query} placeholder="搜索厂商或模型" aria-label="搜索厂商或模型" onChange={e => setQuery(e.target.value)}
     onKeyDown={e => { if (e.key === 'Enter') e.preventDefault(); }}/>
    {query && <button type="button" className="provider-clear-btn" aria-label="清空模型搜索" onClick={() => setQuery('')}><X size={13}/></button>}
   </div>}
  </div>
  {view === '整体费用' ? editor?.budget : <>
   {editor && available.length > 0 && <div className="model-library-actions">
    <button type="button" className="button secondary" disabled={!visible.length} onClick={() => toggle(visible, true)}>全选</button>
    <button type="button" className="button secondary" disabled={!visible.some(item => selectedIds.has(item.id))} onClick={() => toggle(visible, false)}>全不选</button>
    <span>已选 {selected.length} 个{value && ` · 默认 ${value}`}</span>
   </div>}
   <div className="model-groups">
    {groups.map(({ name, items }) => {
     const all = items.every(item => selectedIds.has(item.id));
     const some = items.some(item => selectedIds.has(item.id));
     return <div className="model-group" key={name}>
      {editor ? <button className="model-maker" type="button" aria-pressed={all || (some ? 'mixed' : false)}
       title={all ? '取消选择这组模型' : '选择这组模型'} onClick={() => toggle(items, !all)}>
       <span aria-hidden="true">{all ? '✓' : some ? '−' : ''}</span>{name}
      </button> : <strong className="model-maker">{name}</strong>}
      <div className="model-chips">
       {items.map(item => {
        const active = editor ? selectedIds.has(item.id) : item.id === value;
        const label = item.display_name || item.id;
        const limits = [item.id, item.context_window && `上下文 ${item.context_window.toLocaleString()}`,
         item.max_output_tokens && `最大输出 ${item.max_output_tokens.toLocaleString()}`].filter(Boolean);
        return <span key={item.id} className="model-chip" data-selected={active}>
         <button type="button" aria-pressed={active} disabled={disabled} title={limits.join(' · ')}
          aria-label={item.id} onClick={() => editor ? toggle([item], !active) : onChange([item], item.id)}>
          {active && <Check size={12} aria-hidden="true"/>}
          <span>{label}</span>
          {label.toLowerCase() !== item.id.toLowerCase() && <small>{item.id}</small>}
          {!!item.context_window && <small className="model-context">{contextLabel(item.context_window)}</small>}
         </button>
         {editor && active && <button type="button" className="model-favorite" aria-label={`设为默认模型 ${item.id}`}
          aria-pressed={item.id === value} title={item.id === value ? '默认模型' : '设为默认模型'} onClick={() => onChange(selected, item.id)}>
          <Star size={12} fill={item.id === value ? 'currentColor' : 'none'}/>
         </button>}
        </span>;
       })}
      </div>
     </div>;
    })}
    {!groups.length && (available.length > 0 || query) && <p className="provider-hint">{query ? '没有匹配的模型' : '还没有选择模型'}</p>}
   </div>
   {editor && <div className="model-library-add">
    <input value={manual} placeholder="添加模型 ID…" maxLength={240} aria-label="添加模型 ID" onChange={event => setManual(event.target.value)}
     onKeyDown={event => { if (event.key === 'Enter' && !event.nativeEvent.isComposing) { event.preventDefault(); addManual(); } }}/>
    <button type="button" className="button secondary" disabled={!manual.trim()} onClick={addManual}>添加模型</button>
    <button type="button" className="button secondary" disabled={!editor.canRead || disabled} onClick={editor.onRead}>
     <RefreshCw size={13}/>{editor.loading ? '读取中…' : catalog.length ? '重新获取模型' : '读取模型'}
    </button>
   </div>}
  </>}
 </section>;
}
