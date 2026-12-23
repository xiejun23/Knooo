import { useEffect, useState } from 'react';
import {
 BookMarked, Check, Clock, Compass, Copy, FileSearch,
 FolderGit2, History, RefreshCw, Search, Sparkles, Terminal, X,
} from 'lucide-react';
import { AgentDock, AgentToggle, type AgentGroups } from './agents';
import { locationLabel, locationKey } from './paths';

type API = <T>(path: string, data?: unknown, signal?: AbortSignal) => Promise<T>;

type MCPStats = {
 projects: number;
 sessions: number;
 memoryItems: number;
 notes: number;
 reviews: number;
 observations: number;
 agentMemories: number;
 openItems: number;
};

type MCPClientSnippet = {
 id: string;
 name: string;
 format: string;
 path: string;
 config: string;
};

type MCPTarget = {
 id: string;
 name: string;
 icon?: string;
 environment?: string;
 wsl?: string;
 format: string;
 configPath: string;
 detected: boolean;
 installed: boolean;
 upToDate: boolean;
 hookStatus?: 'configured' | 'missing' | 'outdated' | 'unavailable';
};

type MCPInfoPayload = {
 executablePath: string;
 dataDir?: string;
 platform?: string;
 demo: boolean;
 stats: MCPStats;
 environments?: { platform: string; state: string }[];
 clients: MCPClientSnippet[];
 targets: MCPTarget[];
};

const mcpCapabilities = [
 {
  name: '项目上下文',
  tool: 'get_project_context',
  desc: 'Codex 和 Claude Code 可在新会话开始时自动获取项目摘要。其他客户端可按需查询近期进展、决策和待办。',
  tone: 'blue',
  icon: Compass,
 },
 {
  name: '跨 Agent 记忆检索',
  tool: 'search_memory',
  desc: '按关键词、文件路径、Agent 或条目类型精准检索沉淀过的经验与排错记录。',
  tone: 'green',
  icon: Search,
 },
 {
  name: '时间线回溯',
  tool: 'get_timeline',
  desc: '按时间顺序串起不同 Agent 在同一项目上的演进脉络，快速找回上下文。',
  tone: 'indigo',
  icon: History,
 },
 {
  name: '详情与原始证据',
  tool: 'get_memory_details / get_evidence',
  desc: '按需展开单条记忆的完整做法与结果，并下钻查看对应的原始对话片段。',
  tone: 'amber',
  icon: FileSearch,
 },
 {
  name: '写回候选知识',
  tool: 'save_knowledge',
  desc: 'Agent 在解决问题后可直接将可复用的结论与踩坑记录写入 Knooo 知识库。',
  tone: 'coral',
  icon: BookMarked,
 },
] as const;

function baseTargetId(target: MCPTarget): string {
 if (target.environment === 'wsl' && target.wsl) {
  const prefix = `wsl:${target.wsl}:`;
  if (target.id.startsWith(prefix)) return target.id.slice(prefix.length);
 }
 return target.id;
}

function isPrimaryHarnessTarget(target: MCPTarget): boolean {
 const base = baseTargetId(target);
 if (base === 'mcp-shared') return target.installed;
 if (base.includes(':')) return target.installed;
 return true;
}

function McpCapabilitiesModal({ open, onClose }: { open: boolean; onClose: () => void }) {
 useEffect(() => {
  if (!open) return;
  const onKey = (e: KeyboardEvent) => {
   if (e.key === 'Escape') onClose();
  };
  window.addEventListener('keydown', onKey);
  return () => window.removeEventListener('keydown', onKey);
 }, [open, onClose]);

 if (!open) return null;
 return <div className="mcp-modal-backdrop" onClick={e => { if (e.target === e.currentTarget) onClose(); }}>
  <div className="mcp-modal" role="dialog" aria-modal="true" aria-labelledby="mcp-cap-modal-title">
   <div className="mcp-modal-head">
    <div className="mcp-modal-head-copy">
     <span className="mcp-modal-eyebrow"><Sparkles size={13} aria-hidden="true"/> 本地跨 Agent 记忆协议</span>
     <h3 id="mcp-cap-modal-title">Knooo MCP 能为你的 Agent 做什么</h3>
     <p>接入后，任意支持 MCP 的本地 Agent 都能直接读取你的 Knooo 历史项目记忆，并把新总结写回知识库。</p>
    </div>
    <button type="button" className="icon-button" aria-label="关闭弹窗" onClick={onClose}>
     <X size={16}/>
    </button>
   </div>
   <div className="mcp-modal-body">
    <div className="mcp-cap-grid">
     {mcpCapabilities.map(cap => {
      const Icon = cap.icon;
      return <div key={cap.name} className={`mcp-cap-card is-${cap.tone}`}>
       <span className="mcp-cap-icon" aria-hidden="true"><Icon size={16}/></span>
       <div className="mcp-cap-copy">
        <div className="mcp-cap-title-row">
         <strong>{cap.name}</strong>
         <code>{cap.tool}</code>
        </div>
        <p>{cap.desc}</p>
       </div>
      </div>;
     })}
    </div>
    <div className="mcp-modal-tips">
     <strong>使用小贴士</strong>
     <ul>
      <li>勾选 Codex 或 Claude Code 时，同时配置会话开始与回复结束钩子。请在客户端允许钩子运行，Codex 可用 <code>/hooks</code> 查看。</li>
      <li>每个项目只保留一条临时交接，摘自最近一轮回复，最多 480 字，24 小时后不再召回。取消勾选会移除 Knooo 的接入配置。</li>
      <li>Knooo 在本机处理记忆。接入后，客户端可能把召回的内容发送给它使用的模型。</li>
     </ul>
    </div>
   </div>
   <div className="mcp-modal-foot">
    <button type="button" className="button primary" onClick={onClose}>知道了</button>
   </div>
  </div>
 </div>;
}

export function McpMemoryPanel({ api, agentGroups }: { api: API; agentGroups: AgentGroups }) {
 const [info, setInfo] = useState<MCPInfoPayload>();
 const [showWSL, setShowWSL] = useState(false);
 const [selectedClient, setSelectedClient] = useState('claude-cli');
 const [syncing, setSyncing] = useState(false);
 const [togglingId, setTogglingId] = useState('');
 const [copied, setCopied] = useState(false);
 const [capabilitiesOpen, setCapabilitiesOpen] = useState(false);
 const [error, setError] = useState('');
 const [notice, setNotice] = useState('');

 useEffect(() => {
  const controller = new AbortController();
  api<MCPInfoPayload>('mcp', undefined, controller.signal)
   .then(next => {
    if (controller.signal.aborted) return;
    setInfo(next);
    if (next.clients.length > 0 && !next.clients.some(c => c.id === selectedClient)) {
     setSelectedClient(next.clients[0].id);
    }
   })
   .catch(err => {
    if (!controller.signal.aborted) {
     setError(err instanceof Error ? err.message : String(err));
    }
   });
  return () => controller.abort();
 }, [api]);

 async function rebuildIndex() {
  setSyncing(true);
  setError('');
  setNotice('');
  try {
   const next = await api<MCPInfoPayload>('mcp/sync', {});
   setInfo(next);
   setNotice(`记忆索引已同步，当前共 ${next.stats.memoryItems} 条可检索记忆。`);
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  } finally {
   setSyncing(false);
  }
 }

 async function toggleTarget(target: MCPTarget, enabled: boolean) {
  setTogglingId(target.id);
  setError('');
  setNotice('');
  try {
   const next = await api<MCPInfoPayload>('mcp/install', { target: target.id, enabled });
   setInfo(next);
   const name = targetLabel(target);
   if (!enabled) {
    setNotice(`已从 ${name} 移除 Knooo 接入配置。`);
   } else if (target.hookStatus) {
    const action = baseTargetId(target) === 'codex' ? '请在 Codex 中用 /hooks 核对并信任 Knooo 钩子。' : '请允许 Claude Code 运行钩子后新开会话。';
    setNotice(`${name} 已配置自动接续。${action}`);
   } else {
    setNotice(`${name} 已接入 MCP，请重启客户端或新开会话。`);
   }
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  } finally {
   setTogglingId('');
  }
 }

 async function updateAllOutdated(targets: MCPTarget[]) {
  if (targets.length === 0) return;
  setTogglingId('__all__');
  setError('');
  setNotice('');
  try {
   for (const target of targets) {
    setInfo(await api<MCPInfoPayload>('mcp/install', { target: target.id, enabled: true }));
   }
   setNotice(`已更新全部 ${targets.length} 个客户端的 Knooo MCP 路径。`);
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  } finally {
   setTogglingId('');
  }
 }

 async function copyConfig(text: string) {
  try {
   await navigator.clipboard.writeText(text);
   setCopied(true);
   window.setTimeout(() => setCopied(false), 1600);
  } catch (err) {
   setError(err instanceof Error ? err.message : String(err));
  }
 }

 const orderedTargets = info?.targets.filter(t => (t.detected || t.installed) && isPrimaryHarnessTarget(t)) ?? [];
 const isWindows = info?.platform === 'windows';
 const wslEnvs = info?.environments?.filter(env => env.platform === 'wsl') ?? [];
 const showEnvTabs = isWindows && wslEnvs.length > 0;
 const wslActive = showEnvTabs && showWSL;
 const wslScanned = wslEnvs.some(env => env.state === 'scanned');
 const wslTargets = orderedTargets.filter(t => t.environment === 'wsl');
 const localTargets = orderedTargets.filter(t => t.environment !== 'wsl');
 const envTargets = wslActive ? wslTargets : localTargets;

 function targetLabel(target: MCPTarget) {
  const duplicate = target.wsl && wslTargets.some(t => t.name === target.name && t.id !== target.id);
  return duplicate ? `${target.name}（${target.wsl}）` : target.name;
 }

 const activeClient = info?.clients.find(c => c.id === selectedClient) ?? info?.clients[0];
 const residual = envTargets.filter(t => !t.installed && (t.hookStatus === 'configured' || t.hookStatus === 'outdated'));
 const upgradeTargets = envTargets.filter(t => t.installed && (t.hookStatus === 'missing' || t.hookStatus === 'outdated'));
 const outdatedTargets = envTargets.filter(t => t.installed && !t.upToDate && !upgradeTargets.includes(t));
 const automatic = envTargets.filter(t => t.hookStatus);
 const configured = automatic.filter(t => t.installed && t.hookStatus === 'configured');
 const totalInstalled = orderedTargets.filter(t => t.installed).length;
 const detectedCount = orderedTargets.length;

 return <section className="settings-box mcp-memory-box" aria-labelledby="mcp-memory-heading">
  <div className="mcp-memory-head">
   <div className="mcp-memory-title-wrap">
    <span className="mcp-head-badge" aria-hidden="true"><Terminal size={18}/></span>
    <div>
     <div className="mcp-heading-row">
      <h2 id="mcp-memory-heading">Agent 记忆服务（MCP）</h2>
      {info && (
       <span className={`mcp-status-pill${totalInstalled > 0 ? ' is-connected' : ''}`}>
        {totalInstalled > 0 ? `已接入 ${totalInstalled} 个` : '待接入'}
       </span>
      )}
     </div>
     <p>勾选 Agent 即可共享 Knooo 项目记忆和知识库，再次点击可移除接入。</p>
    </div>
   </div>
   <div className="mcp-head-actions">
    <button type="button" className="button mcp-guide-trigger" onClick={() => setCapabilitiesOpen(true)}>
     <Sparkles size={14}/> 了解 MCP 能力
    </button>
    <button type="button" className="button secondary" disabled={syncing || !!togglingId || !info} onClick={() => void rebuildIndex()}>
     <RefreshCw size={14} className={syncing ? 'is-spinning' : undefined}/>
     {syncing ? '正在同步…' : '同步索引'}
    </button>
   </div>
  </div>

  {info && <>
   <div className="mcp-memory-stats" aria-label="MCP 记忆索引统计">
    <div className="mcp-stat-card is-blue">
     <span className="mcp-stat-icon" aria-hidden="true"><FolderGit2 size={15}/></span>
     <div><span>已索引项目</span><strong>{info.stats.projects}</strong></div>
    </div>
    <div className="mcp-stat-card is-green">
     <span className="mcp-stat-icon" aria-hidden="true"><BookMarked size={15}/></span>
     <div><span>知识条目（含候选）</span><strong>{info.stats.notes + info.stats.agentMemories}</strong></div>
    </div>
    <div className="mcp-stat-card is-indigo">
     <span className="mcp-stat-icon" aria-hidden="true"><Sparkles size={15}/></span>
     <div><span>已提炼工作回顾</span><strong>{info.stats.reviews}</strong></div>
    </div>
    <div className="mcp-stat-card is-green">
     <span className="mcp-stat-icon" aria-hidden="true"><FileSearch size={15}/></span>
     <div><span>AI 观察记忆</span><strong>{info.stats.observations}</strong></div>
    </div>
    <div className="mcp-stat-card is-amber">
     <span className="mcp-stat-icon" aria-hidden="true"><Clock size={15}/></span>
     <div><span>待跟进事项</span><strong>{info.stats.openItems}</strong></div>
    </div>
   </div>

   <div className="mcp-targets-block">
    <div className="mcp-targets-head">
     <h3>本机 Agent 接入（{detectedCount}）</h3>
     <span>{totalInstalled} / {detectedCount} 已接入</span>
    </div>
    {info.demo && <p className="mcp-demo-banner">演示模式只读，不会修改 Agent 配置。</p>}

    {showEnvTabs && (
     <div className="mcp-env-tabs" role="tablist" aria-label="自动识别的运行环境">
      <button type="button" role="tab" aria-selected={!wslActive}
       className={`mcp-env-tab${!wslActive ? ' is-active' : ''}`}
       onClick={() => setShowWSL(false)}>
       <span>Windows 本机</span><em>{localTargets.length}</em>
      </button>
      <button type="button" role="tab" aria-selected={wslActive}
       className={`mcp-env-tab is-wsl${wslActive ? ' is-active' : ''}`}
       onClick={() => setShowWSL(true)}>
       <span>WSL</span><em>{wslScanned ? wslTargets.length : '未运行'}</em>
      </button>
     </div>
    )}

    {wslActive && !wslScanned ? (
     <p className="provider-hint">WSL 未运行或暂时无法访问。启动 WSL 后，请点击「同步索引」重新检测。</p>
    ) : envTargets.length === 0 ? (
     <p className="provider-hint">未检测到已安装的 Agent，可使用下方「手动复制配置」接入。</p>
    ) : (
     <AgentDock mcp>
      {envTargets.map(target => {
       const base = baseTargetId(target);
       const env = {platform:target.environment || info.platform || '', wsl:target.wsl};
       const location = locationKey(env);
       const group = base === 'antigravity'
        ? agentGroups.get(`antigravity:app@${location}`) ?? agentGroups.get(`antigravity:cli@${location}`)
        : agentGroups.get(`${base}@${location}`);
       return <AgentToggle key={target.id} icon={target.icon || base} name={target.name}
        environment={locationLabel(env)} group={group} pressed={target.installed}
        disabled={info.demo || !!togglingId || syncing}
        mcp={{path:target.configPath, outdated:target.installed && !target.upToDate, demo:info.demo,
         continuity:target.hookStatus === 'unavailable' ? '无法读取自动接续配置' : target.hookStatus === 'configured' ? '已配置自动接续' : target.hookStatus ? (target.installed ? '可升级自动接续' : '接入时配置自动接续') : undefined}}
        onClick={()=>void toggleTarget(target, !target.installed)}/>;
      })}
     </AgentDock>
    )}

    {!info.demo && automatic.length > 0 && <div className="mcp-continuity">
     <p>{configured.length ? `${configured.map(targetLabel).join('、')} 已配置自动接续。` : `勾选 ${automatic.map(targetLabel).join('、')} 时会同时配置自动接续。`}
      客户端允许后，新会话可读取同一项目的摘要和 24 小时内的回复摘录。
      {configured.some(t=>baseTargetId(t)==='codex') && <>请在 Codex 用 <code>/hooks</code> 核对并信任 Knooo 钩子。</>}
     </p>
     {residual.map(t=><button key={t.id} type="button" className="button secondary" disabled={!!togglingId || syncing}
      onClick={()=>void toggleTarget(t,false)}>移除 {targetLabel(t)} 残留的自动接续钩子</button>)}
     {upgradeTargets.map(t=><button key={t.id} type="button" className="button secondary" disabled={!!togglingId || syncing}
      onClick={()=>void toggleTarget(t,true)}>{t.hookStatus==='missing' ? '启用' : '修复'} {targetLabel(t)} 自动接续</button>)}
    </div>}

    {outdatedTargets.length > 0 && !info.demo && (
     <div className="mcp-outdated-bar">
      <span>检测到 {outdatedTargets.map(targetLabel).join('、')} 的 Knooo 路径与当前版本不一致：</span>
      {outdatedTargets.length > 1 && (
       <button type="button" className="button primary" disabled={!!togglingId || syncing} onClick={() => void updateAllOutdated(outdatedTargets)}>
        一键更新全部
       </button>
      )}
      {outdatedTargets.map(t => (
       <button key={t.id} type="button" className="button secondary" disabled={!!togglingId || syncing} onClick={() => void toggleTarget(t, true)}>
        更新 {targetLabel(t)} 路径
       </button>
      ))}
     </div>
    )}
   </div>

   <details className="connection-advanced mcp-manual-details" open={orderedTargets.length === 0}>
    <summary>{isWindows ? '手动复制配置（自定义客户端 / WSL）' : '手动复制配置（自定义客户端）'}</summary>
    <div className="mcp-manual-body">
     <div className="mcp-client-tabs" role="tablist" aria-label="选择客户端接入方式">
      {info.clients.map(client => (
       <button
        key={client.id}
        type="button"
        role="tab"
        aria-selected={activeClient?.id === client.id}
        className={`mcp-client-tab${activeClient?.id === client.id ? ' is-active' : ''}`}
        onClick={() => { setSelectedClient(client.id); setCopied(false); }}
       >
        {client.name}
       </button>
      ))}
     </div>

     {activeClient && <div className="mcp-snippet-card" role="tabpanel">
      <div className="mcp-snippet-bar">
       <span>{activeClient.path}</span>
       <button type="button" className="button secondary" onClick={() => void copyConfig(activeClient.config)}>
        {copied ? <Check size={14}/> : <Copy size={14}/>}
        {copied ? '已复制' : '复制配置'}
       </button>
      </div>
      <pre className="mcp-snippet-code"><code>{activeClient.config}</code></pre>
     </div>}
    </div>
   </details>
  </>}

  {error && <p className="inline-error" role="alert">{error}</p>}
  {notice && <p className="inline-note" role="status">{notice}</p>}
  <McpCapabilitiesModal open={capabilitiesOpen} onClose={() => setCapabilitiesOpen(false)}/>
 </section>;
}
