import { lazy, Suspense, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react';
import { BrainCircuit, Archive, ArchiveRestore, ArrowLeft, ArrowRight, ArrowUpRight, BookOpen, ChartNoAxesColumnIncreasing, Check, Cpu, History, Settings2, Settings, ChevronDown, ChevronRight, CircleHelp, Copy, FileStack, FileText, Folder, FolderGit2, LayoutList, ListChecks, ListTree, MessagesSquare, PanelLeftClose, PanelLeftOpen, PanelRightClose, PanelRightOpen, Pin, Plus, RefreshCw, ScanText, Search, SlidersHorizontal, SquareTerminal, Trash2, X } from 'lucide-react';
import { ModelPicker, ReviewSettingsDialog, SettingsWorkspace, type Connections, type Profile } from './models';
import { PanelGrip } from './panels';
import { Pagination } from './pagination';
import { AgentBadge, AgentPicker, sourceKey, agentKey, agentName, agentQuery, groupAgents, type AgentGroups, type AgentSource } from './agents';
import { displayPath, displayScanWarning, homeRelativePath, locationKey, locationLabel, type Location } from './paths';
import { EagleLoading, EagleMark } from './eagle';
import { AboutContent, UpdateButton, type About, type Update, type UpdateActivity } from './about';
import { DateRangePicker, ReviewDropdown, dateValue, dayStart, rangeLabel, type DateInterval } from './date-range';
import { ReviewDates, ReviewProjectPicker, ReviewTitle, projectKey, projectOrigin, reviewWindow, type ProjectSource, type ReviewRange } from './review-controls';
import { PlatformLogs } from './logs';
import { BudgetHealthRing, type UsageBudgets } from './budget-ring';
import { ReportEntry, ReportHistory, type HistoryReport } from './report-history';
import { ReportDocument, type WorkReport } from './report-document';

const ObserverDashboard = lazy(() => import('./observer').then(m => ({default: m.ObserverDashboard})));
const UsageDashboard = lazy(() => import('./usage').then(m => ({default: m.UsageDashboard})));

type Page = 'review' | 'observer' | 'search' | 'sessions' | 'notes' | 'reports' | 'logs' | 'usage' | 'settings' | 'about';
type Session = AgentSource & { id: string; project: string; projectPath: string; platform:string; wsl?:string; sourceRoot:string; title: string; cwd: string; path: string; start: string; updated: string; parentId?: string; archived?:boolean; count: number; messages?: Message[] };
type Message = { id: string; role: string; text: string; timestamp: string; line: number };
type Topic = { title: string; problem: string; approach?:string; outcome: string; status: string; lesson: string; exercise: string; evidence: string[]; evidenceVersions?:Record<string,string>; evidenceStale?:boolean };
type ReviewEntry = { session:Session; state:'ready'|'queued'|'running'|'cooldown'|'skipped'|'error'|'disabled'; topics?:Topic[]; autoReviewAt?:string };
type RetryReview = (id:string, incremental:boolean)=>Promise<void>;
type Review = { connectionId:string; error?:string; settingsError?:boolean; entries:ReviewEntry[] };
type Detail = { session: Session; topics: Topic[] | null; generated: boolean; messageCount:number };
type TranscriptWindow = { session:Session; start:number; total:number; revision:string; staleAnchor:boolean };
type DistillPlan = { inputBudget:number; outputBudget:number; totalOutputBudget?:number; thinkingBudget?:number; estimatedInput:number; included:number; total:number; shortened:boolean; confirmation:string };
type Match = { sessionId: string; messageId: string; snippet: string; evidenceVersion?:string };
type Hit = AgentSource & { sessionId: string; project: string; topic: Topic; matches: Match[]; moreMatches?:string[] };
type SearchPage = { hits:Hit[]; page:number; pageSize:number; total:number };
type SearchMatchPage = { matches:Match[]; hasMore:boolean };
type Note = { id: number; sessionId: string; topic: Topic; source?: 'agent'; agent?: string; project?: string; updated?: string };
type ReaderFocus = {id:string;anchor?:string;tab:'topic'|'raw';evidenceVersion?:string};
type OpenSession = (id:string,anchor?:string,tab?:ReaderFocus['tab'],evidenceVersion?:string)=>void;
type ScanEnvironment = Location & { home?:string; state:string; lastSuccessfulScan?:string };
type ScanRoot = Location & AgentSource & { directory:string; state:string; sessions:number; configured?:boolean };
type Coverage = { environments:ScanEnvironment[]; roots:ScanRoot[]; archiveIncomplete?:boolean; lastSuccessfulScan?:string };
type Listing = { sessions: Session[]; warnings: string[] | null; coverage?:Coverage };
type ScanPhase = 'idle' | 'discovering' | 'reading' | 'indexing' | 'saving';
type ScanProgress = { phase:ScanPhase; completed:number; total:number };

const launchToken = new URLSearchParams(location.hash.slice(1)).get('open');
if (launchToken) {
 sessionStorage.setItem('knooo-launch', launchToken);
 history.replaceState(null, '', location.pathname + location.search);
}
const token = sessionStorage.getItem('knooo-launch') ?? '';
const nativeTitleBar = new URLSearchParams(location.search).get('desktop') === '1';

const nav = [
 { id: 'review', label: '工作回顾', icon: LayoutList }, { id:'observer', label:'AI 记忆', icon:BrainCircuit }, { id: 'search', label: '搜索', icon: Search },
 { id: 'sessions', label: '会话', icon: MessagesSquare }, { id: 'notes', label: '知识库', icon: BookOpen },
 { id: 'reports', label: '工作报告', icon: FileStack }, { id: 'logs', label: '平台日志', icon: ListTree },
 { id: 'usage', label: '用量', icon: ChartNoAxesColumnIncreasing }, { id: 'settings', label: '本机设置', icon: SlidersHorizontal },
 { id: 'about', label: '关于', icon: CircleHelp },
] as const;
const narrowLayout = 920;
const leftBounds = {min:164,max:304};
const rightBounds = {min:328,max:684};
function savedWidth(key:string, fallback:number, bounds:{min:number;max:number}) {
 const saved = Number(localStorage.getItem(key));
 return saved ? Math.max(bounds.min,Math.min(bounds.max,saved)) : fallback;
}
const formatTime = (time: string) => time && new Date(time).toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false });
const historyDate = new Intl.DateTimeFormat('zh-CN', { year:'numeric', month:'2-digit', day:'2-digit' });
const historyTime = (value:string) => value ? `${historyDate.format(new Date(value))} ${formatTime(value)}` : '';
const topicStatus: Record<string,string> = {verified:'已验证',resolved:'已解决',open:'待处理',observed:'已观察'};

async function request(path: string, data?: unknown, signal?: AbortSignal): Promise<Response> {
 const headers = { Authorization: `Bearer ${token}` };
 const response = await fetch(`/api/${path}`, data === undefined ? {signal,headers} : {method:'POST',headers:{...headers,'Content-Type':'application/json'},body:data instanceof File ? data : JSON.stringify(data),signal});
 if (!response.ok) throw new Error((await response.text()).trim() || '操作失败');
 return response;
}

async function api<T>(path: string, data?: unknown, signal?: AbortSignal): Promise<T> {
 return (await request(path, data, signal)).json();
}

const scanPhaseLabels: Record<ScanPhase, string> = {
 idle:'正在准备会话',
 discovering:'正在查找会话来源',
 reading:'正在扫描会话文件',
 indexing:'正在建立历史索引',
 saving:'正在保存会话索引',
};

function ScanActivity() {
 const [progress, setProgress] = useState<ScanProgress>();
 useEffect(() => {
  const controller = new AbortController();
  let timer: ReturnType<typeof setTimeout>;
  async function poll() {
   try {
    const next = await api<ScanProgress>('scan-progress', undefined, controller.signal);
    if (!controller.signal.aborted) setProgress(next);
   } catch {
    // The session request still reports errors if the progress request fails.
   } finally {
    if (!controller.signal.aborted) timer = setTimeout(poll, 500);
   }
  }
  void poll();
  return () => { controller.abort(); clearTimeout(timer); };
 }, []);
 const label = scanPhaseLabels[progress?.phase ?? 'idle'] ?? scanPhaseLabels.idle;
 const measured = progress && progress.total > 0 && (progress.phase === 'reading' || progress.phase === 'indexing');
 return <div className="scan-activity">
  <div className="scan-activity-line">
   <strong role="status">{label}</strong>
   {measured && <span aria-hidden="true">{progress.completed.toLocaleString('zh-CN')} / {progress.total.toLocaleString('zh-CN')}</span>}
  </div>
  {measured && <progress aria-label={label} max={progress.total} value={progress.completed}/>}
 </div>;
}

function readWindowPin(response: unknown) {
 if (!response || typeof response !== 'object' || !('available' in response) ||
     typeof response.available !== 'boolean' || !('pinned' in response) || typeof response.pinned !== 'boolean') {
  throw new Error('无法读取窗口置顶状态。');
 }
 return response.available ? response.pinned : undefined;
}

function Empty({ icon, title, children }: {icon: ReactNode; title: string; children: ReactNode}) { return <div className="empty"><span className="empty-icon">{icon}</span><h3>{title}</h3>{children}</div>; }
function ProjectIcon() { return <span className="project-icon"><FolderGit2 size={18}/></span>; }

function App() {
 const [page, setPage] = useState<Page>(() => {
  const view = new URLSearchParams(location.search).get('view');
  return view === 'observer' || view === 'sessions' || view === 'usage' ? view : 'review';
 });
 const [settingsOpen,setSettingsOpen] = useState(false);
 const [settingsSection,setSettingsSection] = useState<'providers'|'system'>('providers');
 function openSettings(section:'providers'|'system') {
  setSettingsOpen(true);setSettingsSection(section);navigate('settings');
 }
 const [reviewLogs,setReviewLogs] = useState(false);
 const [about, setAbout] = useState<About|null>();
 const [update, setUpdate] = useState<Update>();
 const [updateActivity, setUpdateActivity] = useState<UpdateActivity>('idle');
 const [updateError, setUpdateError] = useState('');
 const updateBusy = useRef(false);
 const [listing, setListing] = useState<Listing>({sessions:[],warnings:null});
 const [reviewRange,setReviewRange] = useState<ReviewRange>(1);
 const [autoRangeNotice,setAutoRangeNotice] = useState<number|null>(null);
 const autoAdjustedRange = useRef(false);
 const [reviewProjects,setReviewProjects] = useState<Map<string,Session>>(()=>new Map());
 const [collapsedReviewProjects,setCollapsedReviewProjects] = useState<Set<string>>(()=>new Set());
 const [review, setReview] = useState<Review>();
 const [reviewTick, setReviewTick] = useState(0);
 const [guideDrawerOpen, setGuideDrawerOpen] = useState(false);
 const [reviewConfigOpen,setReviewConfigOpen]=useState(false);
 const [budget, setBudget] = useState<UsageBudgets>();
 const [budgetTick, setBudgetTick] = useState(0);
 const budgetReadAt=useRef(0);
 const [project, setProject] = useState('');
 const [storedAgents, setAgents] = useState<string[]>([]);
 const [query, setQuery] = useState('');
 const [searched, setSearched] = useState('');
 const [searchResult, setSearchResult] = useState<SearchPage>();
 const [searchPosition, setSearchPosition] = useState({scope:'',page:1});
 const [searching, setSearching] = useState(false);
 const [notes, setNotes] = useState<Note[]>();
 const [focus, setFocus] = useState<ReaderFocus>();
 const [viewport,setViewport] = useState(window.innerWidth);
 const [navCollapsed,setNavCollapsed] = useState(localStorage.getItem('knooo-nav-collapsed') === 'true');
 const [windowPinned, setWindowPinned] = useState<boolean>();
 const [pinPending, setPinPending] = useState(false);
 const [readerCollapsed,setReaderCollapsed] = useState(false);
 const [leftWidth,setLeftWidth] = useState(()=>savedWidth('knooo-left-width',204,leftBounds));
 const [rightWidth,setRightWidth] = useState(()=>savedWidth('knooo-right-width',432,rightBounds));
 const [connections,setConnections] = useState<Connections>({profiles:[],presets:[],gatewayExamples:[]});
 const [loadingConnections,setLoadingConnections] = useState(true);
 const [profileId,setProfileId] = useState('');
 const [model,setModel] = useState('');
 const [refreshing, setRefreshing] = useState(false);
 const [loadingListing, setLoadingListing] = useState(true);
 const [automaticRefreshFailed, setAutomaticRefreshFailed] = useState(false);
 const [ready, setReady] = useState(false);
 const [error, setError] = useState('');
 const [notice, setNotice] = useState('');
 const searchBox = useRef<HTMLInputElement>(null);
 const navToggle = useRef<HTMLButtonElement>(null);
 const readerToggle = useRef<HTMLButtonElement>(null);
 const listingRequest = useRef(0);
 const listingApplied = useRef(0);
 const current = nav.find(item => item.id === page)!;
 const narrow = viewport < narrowLayout;
 const readerAvailable = !!focus && page !== 'settings' && page !== 'usage';
 const showReader = readerAvailable && !readerCollapsed;
 const left = navCollapsed ? 54 : leftWidth;
 const maxRight = Math.min(rightBounds.max,Math.max(rightBounds.min,viewport-left-358));
 const maxLeft = Math.min(leftBounds.max,Math.max(leftBounds.min,viewport-(showReader ? rightBounds.min : 0)-358));
 const displayLeft = Math.min(left,maxLeft);
 const navToggleLabel = navCollapsed ? '展开导航栏' : '收起导航栏';
 const NavToggleIcon = navCollapsed ? PanelLeftOpen : PanelLeftClose;
 const appVersion = about ? `v${about.version}` : '';

 async function checkUpdate() {
  if (updateBusy.current) return;
  updateBusy.current = true;
  setUpdateActivity('checking');
  setUpdateError('');
  try {
   setUpdate(await api<Update>('update'));
  } catch (err) {
   setUpdateError(err instanceof Error ? err.message : '无法检查更新，请稍后重试。');
  } finally {
   updateBusy.current = false;
   setUpdateActivity('idle');
  }
 }

 async function installUpdate() {
  if (updateBusy.current || !update?.available || !update.canInstall) return;
  updateBusy.current = true;
  setUpdateActivity('installing');
  setUpdateError('');
  try {
   await api('update', { version: update.available.version });
   setUpdateActivity('started');
  } catch (err) {
   updateBusy.current = false;
   setUpdateActivity('idle');
   setUpdateError(err instanceof Error ? err.message : '无法安装更新，请稍后重试。');
   setPage('about');
  }
 }
 const displayRight = Math.min(rightWidth,maxRight);
 const profile = connections.profiles.find(item=>item.id===profileId);
 const activeSessions = useMemo(()=>listing.sessions.filter(s=>!s.archived),[listing.sessions]);
 const activeAgents = useMemo(()=>groupAgents(activeSessions),[activeSessions]);
 const selectedAgents = useMemo(()=>storedAgents.filter(agent=>activeAgents.has(agent)),[storedAgents,activeAgents]);
 const projects = useMemo(() => [...new Map(activeSessions.filter(s=>s.projectPath).map(s => [projectKey(s),s])).entries()].sort((a,b)=>a[1].project.localeCompare(b[1].project)), [activeSessions]);
 const selectedProject = projects.find(([key])=>key===project)?.[1];
 const projectPath = displayPath(selectedProject?.projectPath ?? '');
 const projectLocation = selectedProject ? locationKey(selectedProject) : '';
 const searchScope = agentQuery({q:searched,project:projectPath,location:projectLocation},selectedAgents).toString();
 const searchPage = searchPosition.scope===searchScope ? searchPosition.page : 1;
 const sessionMap = useMemo(() => new Map(listing.sessions.map(session => [session.id, session])), [listing]);
 const fail = (err:unknown) => setError(err instanceof Error ? err.message : String(err));
 async function toggleWindowPin() {
  if (windowPinned === undefined || pinPending) return;
  setPinPending(true);
  try {
   setWindowPinned(readWindowPin(await api<unknown>('desktop-topmost', { pinned: !windowPinned })));
  } catch (err) {
   fail(err);
  } finally {
   setPinPending(false);
  }
 }
 function collapseReader() { setReaderCollapsed(true);readerToggle.current?.focus(); }
 async function retryReviewSession(id: string, incremental: boolean) {
  setError('');
  setNotice('');
  try {
   const result = await api<{queued:boolean}>('reviews/retry', { id, incremental });
   setNotice(result.queued ? '已加入提炼队列，稍后自动更新。' : '这条会话已提炼，或已进入提炼队列。');
   setReviewTick(v => v + 1);
  } catch (err) {
   fail(err);
  }
 }
 async function saveReviewNote(sessionId: string, topic: Topic) {
  await api('notes', { sessionId, topic });
  setNotice('已存入知识库。');
 }
 function navigate(next:Page, fromReview=false) { setPage(next);setReviewLogs(fromReview);setError('');setNotice(''); }
 function open(id:string, anchor?:string, tab:ReaderFocus['tab']=anchor ? 'raw' : 'topic', evidenceVersion?:string) { setFocus({id,anchor,tab,evidenceVersion});setReaderCollapsed(false); }
 function selectProfile(id:string) { setProfileId(id);setModel(connections.profiles.find(p=>p.id===id)?.model ?? ''); }
 async function loadConnections() {
  const next = await api<Connections>('connections');
  setConnections(next);
  if (profileId) {
   const updated = next.profiles.find(item => item.id === profileId && !item.disabled);
   if (!updated) selectProfile('');
   else if (model === profile?.model || (profile?.selectedModels?.some(item => item.id === model) &&
    !updated.selectedModels?.some(item => item.id === model))) setModel(updated.model);
  }
 }
 useEffect(()=>{
  const resize = ()=>setViewport(window.innerWidth);
  window.addEventListener('resize',resize);
  return ()=>window.removeEventListener('resize',resize);
 },[]);
 useEffect(()=>localStorage.setItem('knooo-nav-collapsed',String(navCollapsed)),[navCollapsed]);
 useEffect(()=>localStorage.setItem('knooo-left-width',String(leftWidth)),[leftWidth]);
 useEffect(()=>localStorage.setItem('knooo-right-width',String(rightWidth)),[rightWidth]);
 async function loadListing() {
  const seq = ++listingRequest.current;
  const next = await api<Listing>('sessions');
  if (seq > listingApplied.current) {
   listingApplied.current = seq;
   setListing(next);
   setAutomaticRefreshFailed(false);
   setReady(true);
  }
  return next;
 }
 async function refresh() {
  setRefreshing(true);setError('');setNotice('');
  try { await api('refresh',{manual:true}); const next = await loadListing();setNotice(`已发现 ${next.sessions.length} 条会话。`); }
  catch (err) { fail(err); }
  finally { setRefreshing(false); }
 }
 useEffect(() => {
  if (page !== 'review') return;
  const controller = new AbortController();
  let timer: ReturnType<typeof setTimeout>;
  async function poll() {
   let delay = 60000;
   try {
    const args = agentQuery(reviewWindow(reviewRange),selectedAgents);
    const next = await api<Review>(`reviews?${args}`,undefined,controller.signal);
    if (!controller.signal.aborted) {
     setReview(next);
     const hasActive = next.entries.some(entry => entry.state === 'running' || entry.state === 'queued');
     const hasCooldown = next.entries.some(entry => entry.state === 'cooldown');
     delay = hasActive ? 4000 : hasCooldown ? 30000 : 60000;
    }
   } catch (err) {
    if (!controller.signal.aborted) { fail(err); delay = 15000; }
   } finally {
    if (!controller.signal.aborted) {
     timer = setTimeout(() => {
      if (document.hidden && delay >= 30000) timer = setTimeout(poll, delay);
      else void poll();
     }, delay);
    }
   }
  }
  void poll();
  return ()=>{controller.abort();clearTimeout(timer);};
 },[page,reviewRange,selectedAgents,listing,reviewTick]);
 useEffect(()=>{
  if (about?.demo !== false || loadingListing || autoAdjustedRange.current) return;
  if (listing.sessions.length === 0) return;
  autoAdjustedRange.current = true;
  if (reviewRange !== 1) return;
  const active = listing.sessions.filter(s => !s.archived);
  if (active.length === 0) return;
  const todayStart = dayStart(0).getTime();
  if (active.some(s => Date.parse(s.updated) >= todayStart)) return;
  const weekStart = dayStart(-6).getTime();
  if (active.some(s => Date.parse(s.updated) >= weekStart)) {
   setReviewRange(7);
   setAutoRangeNotice(7);
   return;
  }
  const monthStart = dayStart(-29).getTime();
  if (active.some(s => Date.parse(s.updated) >= monthStart)) {
   setReviewRange(30);
   setAutoRangeNotice(30);
  }
 },[about?.demo,loadingListing,listing.sessions,reviewRange]);

 const reviewActive=useMemo(()=>review?.entries.some(entry=>entry.state==='running'||entry.state==='queued'),[review]);
 useEffect(()=>{
  const controller = new AbortController();
  api<UsageBudgets>('usage/budget?purpose=both', undefined, controller.signal).then(value=>{
   if (!controller.signal.aborted) {budgetReadAt.current=Date.now();setBudget(value);}
  }).catch(()=>{if(!controller.signal.aborted)setBudget(undefined);});
  return ()=>controller.abort();
 },[page,reviewTick,budgetTick,connections,reviewActive,review?.error]);

 useEffect(() => {
  loadConnections().catch(fail).finally(()=>setLoadingConnections(false));
  api<About>('about').then(value=>{setAbout(value);if (!value.demo) void checkUpdate();}).catch(err=>{setAbout(null);fail(err);});
  if (!nativeTitleBar) api<unknown>('desktop-topmost').then(readWindowPin).then(setWindowPinned).catch(fail);
  loadListing().catch(fail).finally(()=>setLoadingListing(false));
 },[]);
 useEffect(() => {
  if (about?.demo !== false) return;
  const timer = setInterval(() => { if (!document.hidden) void checkUpdate(); }, 60 * 60 * 1000);
  return () => clearInterval(timer);
 },[about?.demo]);
 useEffect(() => {
  if (page!=='sessions' || !ready || about?.demo!==false || refreshing) return;
  let active = true;
  let timer: ReturnType<typeof setTimeout>;
  async function poll() {
   try {
    if (!document.hidden) {
     await api('refresh',{});
     if (!active) return;
     await loadListing();
    }
   } catch {
    if (active) setAutomaticRefreshFailed(true);
   } finally {
    if (active) timer=setTimeout(poll,15000);
   }
  }
  timer=setTimeout(poll,15000);
  return ()=>{active=false;clearTimeout(timer);};
 },[page,ready,about?.demo,refreshing]);
 useEffect(() => {
  if (page !== 'search' || !searched) return;
  const controller = new AbortController();
  setSearching(true);
  const params = new URLSearchParams(searchScope);
  params.set('page',String(searchPage));
  api<SearchPage>(`search?${params}`,undefined,controller.signal)
   .then(next=>{
    if (controller.signal.aborted) return;
    setSearchResult(next);
    if (next.hits.some(hit=>hit.matches.some(match=>!sessionMap.has(match.sessionId)))) {
     void loadListing().catch(fail);
    }
   })
   .catch(err=>{if (!controller.signal.aborted) {setSearchResult(undefined);fail(err);}})
   .finally(()=>{if (!controller.signal.aborted) setSearching(false);});
  return () => controller.abort();
 },[page,searched,searchScope,searchPage,searchPosition,listing]);
 useEffect(() => {
  if (page!=='notes') return;
  const controller = new AbortController();
  setNotes(undefined);
  api<Note[]>('notes',undefined,controller.signal)
   .then(next=>{if (!controller.signal.aborted) setNotes(next);})
   .catch(err=>{if (!controller.signal.aborted) {setNotes([]);fail(err);}});
  return () => controller.abort();
 },[page]);
 useEffect(() => {
  function shortcut(e: KeyboardEvent) {
   if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase()==='k') { e.preventDefault(); searchBox.current?.focus(); }
   if (e.key === 'Escape' && !e.defaultPrevented && readerToggle.current?.getAttribute('aria-expanded') === 'true') collapseReader();
  }
  document.addEventListener('keydown',shortcut);
  return () => document.removeEventListener('keydown',shortcut);
 },[]);
 function startSearch(value:string) {
  const term = value.trim();
  if (!term) return;
  setQuery(term);
  setSearched(term);
  setSearchPosition({scope:'',page:1});
  navigate('search');
 }
 function search(e:FormEvent) { e.preventDefault(); startSearch(query); }
 const filter = <div className="filters"><AgentPicker groups={activeAgents} selected={selectedAgents} onChange={setAgents}/><label className="select"><Folder size={16}/><select aria-label="项目" title={selectedProject ? projectOrigin(selectedProject) : '全部项目'} value={selectedProject ? project : ''} onChange={e=>setProject(e.target.value)}><option value="">全部项目</option>{projects.map(([key,session])=><option key={key} value={key}>{session.project} · {projectOrigin(session)}</option>)}</select><ChevronDown size={13}/></label></div>;
 const scanning = refreshing || loadingListing;
 const scanActive = scanning && about?.demo !== true;
 const refreshAction = about?.demo ? undefined : <button className="button secondary" disabled={scanning} onClick={()=>void refresh()}><RefreshCw size={16}/> 刷新会话</button>;
 const scanNotice = scanActive ? <ScanActivity/> : listing.coverage?.archiveIncomplete ? <div className="feedback scan-warning">
  <span role="status">历史索引未完成。会话可以正常浏览。</span>
  <button type="button" className="button secondary" onClick={()=>void refresh()}>重试索引</button>
 </div> : null;
 return <div className={`shell ${showReader ? 'with-reader' : ''} ${navCollapsed ? 'nav-compact' : ''}`} style={{gridTemplateColumns:narrow ? undefined : `${displayLeft}px minmax(0,1fr)${showReader ? ` ${displayRight}px` : ''}`}}>
  <aside className="rail" id="navigation" aria-label="主导航">
   {!nativeTitleBar && <button className="brand" aria-label="Knooo 首页" title="Knooo" onClick={()=>navigate('review')}>
    <EagleMark/>
    <span className="brand-wordmark" aria-hidden="true"><span>K</span><span>n</span><span>o</span><span>o</span><span>o</span></span>
   </button>}
   <div className="rail-navigation">
    <nav className="nav-group" aria-label="工作台">{nav.slice(0,6).map(({id,label,icon:Icon})=><button key={id} className={`nav-item ${page===id ? 'active' : ''}`} title={label} aria-label={label} aria-current={page===id ? 'page' : undefined} onClick={()=>navigate(id)}><Icon size={18} strokeWidth={1.75}/><span>{label}</span></button>)}</nav>
    <nav className="nav-group system" aria-label="应用">{nav.slice(6).map(({id,label,icon:Icon})=>id==='settings'
     ? <div key={id}><button className="nav-item" title={label} aria-label={label} aria-controls="settings-menu" aria-expanded={settingsOpen} onClick={()=>setSettingsOpen(!settingsOpen)}><Icon size={18}/><span>{label}</span><span className="nav-chevron">{settingsOpen ? <ChevronDown size={14}/> : <ChevronRight size={14}/>}</span></button>
      <div id="settings-menu" hidden={!settingsOpen}>{([{id:'providers',label:'供应商',icon:Cpu},{id:'system',label:'系统设置',icon:Settings}] as const).map(item=><button key={item.id} title={item.label} aria-label={item.label} aria-current={page==='settings' && settingsSection===item.id ? 'page' : undefined} className={`nav-item nav-child ${page==='settings' && settingsSection===item.id ? 'active' : ''}`} onClick={()=>openSettings(item.id)}><item.icon size={16}/><span>{item.label}</span></button>)}</div></div>
     : <button key={id} className={`nav-item ${page===id ? 'active' : ''}`} title={label} aria-label={label} aria-current={page===id ? 'page' : undefined} onClick={()=>navigate(id)}><Icon size={18} strokeWidth={1.75}/><span>{label}</span></button>)}</nav>
   </div>
   {!narrow && <div className="rail-footer">
    <div className="rail-bottom">{about?.demo && <div><span className="connection-dot"/><span>演示工作区</span></div>}<button type="button" aria-label={appVersion ? `关于 Knooo，${appVersion}` : '关于 Knooo'} onClick={()=>navigate('about')}>{appVersion || '关于'}</button></div>
    <div className="nav-group rail-controls">
     <button ref={navToggle} type="button" className="nav-item" aria-controls="navigation" aria-expanded={!navCollapsed}
      aria-label={navToggleLabel} onClick={()=>setNavCollapsed(value=>!value)}>
      <NavToggleIcon size={18} strokeWidth={1.75}/>
     </button>
    </div>
   </div>}
   {!narrow && !navCollapsed && <PanelGrip side="left" width={displayLeft} min={leftBounds.min} max={maxLeft} onResize={setLeftWidth}/>}
  </aside>
  <div className="workbench">
   <header className="topbar">
    <div className="crumb"><current.icon size={17} strokeWidth={1.75}/><span>{current.label}</span>{page==='settings' && <><span aria-hidden="true">/</span><strong aria-current="page">{settingsSection==='providers' ? '供应商' : '系统设置'}</strong></>}</div>
    <form className="global-search" onSubmit={search}><Search size={15}/><input ref={searchBox} value={query} onChange={e=>setQuery(e.target.value)} aria-label="搜索会话原文或路径" placeholder="搜索会话或路径"/><kbd>Ctrl K</kbd></form>
    <BudgetHealthRing budget={budget} onInspect={()=>{
     if(Date.now()-budgetReadAt.current>15000)setBudgetTick(v=>v+1);
    }} onOpenUsage={()=>navigate('usage')} onOpenSettings={()=>openSettings('providers')}/>
    {readerAvailable && <button ref={readerToggle} className="icon-button restore-reader" aria-controls="session-reader" aria-expanded={showReader} aria-label={showReader ? '收起阅读器' : '展开阅读器'} title={showReader ? '收起阅读器' : '展开阅读器'} onClick={()=>setReaderCollapsed(!readerCollapsed)}>{showReader ? <PanelRightClose size={18}/> : <PanelRightOpen size={18}/>}</button>}
    {about && update?.available && <UpdateButton update={update} activity={updateActivity} repository={about.repository} onInstall={()=>void installUpdate()}/>}
    {windowPinned !== undefined && <button type="button" className="icon-button window-pin" aria-label="窗口置顶" aria-pressed={windowPinned}
     aria-disabled={pinPending} title={windowPinned ? '取消窗口置顶' : '窗口置顶'} onClick={()=>void toggleWindowPin()}>
     <Pin aria-hidden="true" size={17} strokeWidth={1.75}/>
    </button>}
   </header>
   <main className="workspace" id="workspace" data-page={page}>
    {error && <div className="feedback error" role="alert">{error}<button className="icon-button" aria-label="收起提示" onClick={()=>setError('')}><X size={16}/></button></div>}
    {notice && <div className="feedback" role="status"><Check size={16}/>{notice}<button className="icon-button" aria-label="收起提示" onClick={()=>setNotice('')}><X size={16}/></button></div>}
    {scanActive && page !== 'review' && page !== 'sessions' && scanNotice}
    {page==='review' && <>
     <div className="intro review-intro">
      <ReviewTitle title="工作回顾" description="按项目查看各次会话处理了哪些问题、采取了什么做法，以及结果如何。"/>
      <div className="intro-actions">
       {refreshAction}
       <button className="button secondary review-model-button" aria-label="工作回顾设置" title="工作回顾设置" onClick={()=>setReviewConfigOpen(true)}>
        <Cpu size={15}/><span>{budget?.review.model || '选择回顾模型'}</span><Settings2 size={14}/>
       </button>
       <button type="button" className="button secondary ai-guide-cta" onClick={()=>setGuideDrawerOpen(true)}>
        <span className="ai-guide-dot" aria-hidden="true"/>
        <span>了解 AI 自动回顾</span>
        <ArrowUpRight size={14} className="ai-guide-arrow" aria-hidden="true"/>
       </button>
      </div>
     </div>
     {reviewConfigOpen && <ReviewSettingsDialog api={api} profiles={connections.profiles} budget={budget?.review} demo={about?.demo===true}
      close={()=>setReviewConfigOpen(false)} manage={()=>{setReviewConfigOpen(false);openSettings('providers');}}
      changed={()=>setReviewTick(value=>value+1)}/>}
     <div className="review-controls"><ReviewDates range={reviewRange} onChange={next=>{setAutoRangeNotice(null);setReviewRange(next);}}/><AgentPicker groups={activeAgents} selected={selectedAgents} onChange={setAgents}/></div>
     {scanNotice}
     {review ? <WorkReview review={review} selected={reviewProjects} onSelect={setReviewProjects}
      collapsed={collapsedReviewProjects} onCollapse={setCollapsedReviewProjects}
      totalLocalSessions={listing.sessions.length} coverage={listing.coverage}
      autoRangeNotice={autoRangeNotice} onDismissAutoRange={()=>setAutoRangeNotice(null)}
      onChangeRange={next=>{setAutoRangeNotice(null);setReviewRange(next);}}
      onRefresh={()=>void refresh()} scanning={scanning}
      guideOpen={guideDrawerOpen} onCloseGuide={()=>setGuideDrawerOpen(false)}
      demo={about?.demo===true} onSettings={()=>setReviewConfigOpen(true)} onLogs={()=>navigate('logs',true)}
      onBrowse={()=>navigate('sessions')} onSearch={startSearch}
      onRetry={retryReviewSession} onSaveNote={saveReviewNote} open={open}/> : !error && !scanActive && <EagleLoading label="正在读取工作回顾"/>}
    </>}
    {page==='observer' && <Suspense fallback={<EagleLoading label="读取 AI 记忆"/>}><ObserverDashboard api={api} budget={budget?.observer} profiles={connections.profiles} demo={about?.demo===true} sessions={activeSessions} open={open}
     agentGroups={activeAgents} selectedAgents={selectedAgents} onAgentsChange={setAgents}
     manage={()=>openSettings('providers')} system={()=>openSettings('system')} refresh={()=>void refresh()} refreshing={scanning} budgetChanged={()=>setBudgetTick(tick=>tick+1)}/></Suspense>}
    {page==='sessions' && <>
     <Heading title="会话" description={about?.demo ? '示例会话 · 按项目浏览 Agent 历史。' : '自动发现本机 Agent 的会话记录。'} action={refreshAction}/>
     <SessionLibrary listing={listing} scanning={scanning} scanNotice={scanNotice}
      freshness={about?.demo !== true && listing.coverage ? <ScanFreshness coverage={listing.coverage} refreshFailed={automaticRefreshFailed} scanning={scanning} onRefresh={()=>void refresh()}/> : null}
      selected={focus?.id} open={(id,anchor)=>open(id,anchor,'raw')} reload={loadListing} onError={fail} onNotice={setNotice}/>
    </>}
    {page==='search' && <>
     <Heading title="搜索" description="查找会话原文、标题或来源路径。" action={refreshAction}/>
     <form className="search-page-form" onSubmit={search}><Search size={21}/><input aria-label="搜索关键字" placeholder="输入关键字、错误码或文件路径" value={query} onChange={e=>setQuery(e.target.value)}/><button className="button primary" type="submit">搜索</button></form>
     <div className="review-controls">{filter}</div>
     {searching ? <EagleLoading label="正在搜索会话"/> : searchResult?.hits.map(h=><SearchResult key={h.sessionId} hit={h} sessions={sessionMap} open={open} searchScope={searchScope}/>)}
     {!searching && searchResult && <Pagination label="搜索结果分页" page={searchResult.page} pageSize={searchResult.pageSize} total={searchResult.total} onPageChange={next=>{setError('');setSearchPosition({scope:searchScope,page:next});}}/>}
     {!searching && !error && !searchResult?.hits.length && <Empty icon={<Search size={25}/>} title={searched ? '没有匹配的会话' : '搜索会话'}><p>{searched ? '试试缩短关键字，或调整筛选范围。' : '输入一个工作中记得的关键词。'}</p></Empty>}
    </>}
    {page==='notes' && <NotesWorkspace notes={notes} sessions={sessionMap} demo={about?.demo===true} onBrowse={()=>navigate('sessions')} open={open}
     onDelete={async (id, source)=>{
      await api('notes/delete',{id, source});
      setNotes(current=>current?.filter(item=>!(item.id===id && item.source===source)));
     }} fail={fail}/>}
    {page==='reports' && <Reports listing={listing} agentGroups={activeAgents} selectedAgents={selectedAgents} onAgentsChange={setAgents} profiles={connections.profiles} onOpen={open} fail={fail}/>}
    {page==='logs' && <><Heading title="平台日志" description="按级别、模块与时间范围排查会话扫描、自动回顾、AI 记忆和模型连接记录。"/><PlatformLogs key={String(reviewLogs)} api={api} sessions={sessionMap} reviewOnly={reviewLogs} open={id=>open(id,undefined,'raw')}/></>}
    {page==='usage' && <><Heading title="用量" description="统计此工作区中工作回顾、AI 记忆、会话提炼、报告生成和连接测试消耗的 Token 与费用。"/><Suspense fallback={<EagleLoading label="读取用量"/>}><UsageDashboard api={api} budgets={budget} onSettings={()=>openSettings('providers')} onBudgetChange={()=>setBudgetTick(tick=>tick+1)}/></Suspense></>}
    {page==='settings' && <>{settingsSection==='system' && <Heading title="系统设置"/>}{loadingConnections || about===undefined ? <EagleLoading label="正在读取本机设置"/> : <SettingsWorkspace agentGroups={activeAgents} section={settingsSection} connections={connections} budget={budget} api={api} onChange={async()=>{await loadConnections();setBudgetTick(tick=>tick+1);}} onBudgetChange={()=>setBudgetTick(tick=>tick+1)} demo={about?.demo===true}
     downloadBackup={async()=> (await request('backup')).blob()}
     onRestore={()=>{setReviewTick(tick=>tick+1);setBudgetTick(tick=>tick+1);void loadListing().catch(fail);}}/>}</>}
    {page==='about' && <>
     <Heading title="关于"/>
     {about === undefined && <EagleLoading label="正在读取版本信息"/>}
     {about && <AboutContent about={about} update={update} activity={updateActivity} updateError={updateError}
      onCheck={()=>void checkUpdate()} onInstall={()=>void installUpdate()}/>}
    </>}
   </main>
  </div>
  {showReader && narrow && <button className="reader-backdrop" aria-label="收起阅读器" onClick={collapseReader}/>}
  {focus && <Reader key={focus.id} focus={focus} setFocus={setFocus} collapsed={!showReader} close={collapseReader} profile={profile} model={model} demo={about?.demo===true} childrenSessions={listing.sessions.filter(s=>s.parentId===focus.id)} parent={sessionMap.get(sessionMap.get(focus.id)?.parentId ?? '')} open={(id,anchor)=>open(id,anchor,anchor ? 'raw' : focus.tab)}
   panelGrip={showReader && !narrow && <PanelGrip side="right" width={displayRight} min={rightBounds.min} max={maxRight} onResize={setRightWidth}/>}
   modelPicker={disabled=><ModelPicker key={profileId} profiles={connections.profiles} profileId={profileId} model={model} onSelect={selectProfile} onModel={setModel} api={api} onSettings={()=>openSettings('providers')} demo={about?.demo===true} disabled={disabled}/>}/> }
 </div>;
}

function Heading({ title, description, action }: {title:string;description?:string;action?:ReactNode}) { return <div className="intro standard"><div><h1>{title}</h1>{description && <p>{description}</p>}</div>{action}</div>; }

const gitMicroStepPattern = /^(?:暂存|提交|推送|拉取|切[换到]?分支|还原.*格式|生成\s*commit|提供\s*commit)/i;
const gitMicroStepDetailPattern = /(?:放入\s*Git?\s*暂存区|commit\s*message|commit\s*信息|推送到远端|提交到\s*Git)/i;

function isSecondaryTopic(topic:Topic) {
 if (topic.status === 'observed') return true;
 const title = topic.title.trim();
 return gitMicroStepPattern.test(title) || gitMicroStepDetailPattern.test(title);
}

type ReviewStatusFilter = 'all' | 'done' | 'open' | 'observed';

function matchesStatusFilter(topic:Topic, filter:ReviewStatusFilter) {
 if (filter === 'all') return true;
 if (filter === 'done') return topic.status === 'verified' || topic.status === 'resolved';
 if (filter === 'open') return topic.status === 'open';
 return topic.status === 'observed';
}

function matchesReviewQuery(topic:Topic, session:Session, query:string) {
 if (!query) return true;
 const q = query.toLowerCase();
 return topic.title.toLowerCase().includes(q) ||
  topic.problem.toLowerCase().includes(q) ||
  (topic.approach?.toLowerCase().includes(q) ?? false) ||
  topic.outcome.toLowerCase().includes(q) ||
  session.title.toLowerCase().includes(q) ||
  session.project.toLowerCase().includes(q);
}

function ReviewTopicCard({topic,sessionTitle,sessionId,demo,onSaveNote,open}:{
 topic:Topic; sessionTitle:string; sessionId:string; demo:boolean;
 onSaveNote:(sessionId:string,topic:Topic)=>Promise<void>;
 open:OpenSession;
}) {
 const [allEvidence,setAllEvidence] = useState(false);
 const [savingNote,setSavingNote] = useState(false);
 const [savedNote,setSavedNote] = useState(false);
 const [saveError,setSaveError] = useState('');
 const heading = topic.title && topic.title!==sessionTitle ? topic.title : topic.problem;
 const visibleEvidence = allEvidence ? topic.evidence : topic.evidence.slice(0,4);
 const hiddenEvidence = topic.evidence.length - visibleEvidence.length;
 async function handleSave() {
  if (savingNote || savedNote) return;
  setSavingNote(true);
  setSaveError('');
  try {
   await onSaveNote(sessionId, topic);
   setSavedNote(true);
  } catch (err) {
   setSaveError(err instanceof Error ? err.message : String(err));
  } finally {
   setSavingNote(false);
  }
 }
 return <li>
  <div className="review-question-title"><h5>{heading}</h5>{topicStatus[topic.status] && <span className="status-label" data-status={topic.status}>{topicStatus[topic.status]}</span>}</div>
  {topic.problem!==heading && <p>{topic.problem}</p>}
  <dl>{topic.approach && <div><dt>做法</dt><dd>{topic.approach}</dd></div>}
   <div><dt>结果</dt><dd>{topic.outcome || '会话中没有确认结果'}</dd></div>
  </dl>
  <div className="review-topic-foot">
   <div className="topic-evidence">
    {visibleEvidence.map((id,index)=><button key={id} className="button text-button" onClick={()=>open(sessionId,id,'raw',topic.evidenceVersions?.[id])}>依据 {index+1} <ArrowUpRight size={13}/></button>)}
    {hiddenEvidence>0 && <button type="button" className="button text-button review-more-evidence" onClick={()=>setAllEvidence(true)}>+{hiddenEvidence} 条依据</button>}
    {allEvidence && topic.evidence.length>4 && <button type="button" className="button text-button review-more-evidence" onClick={()=>setAllEvidence(false)}>收起依据</button>}
   </div>
   {!demo && <button type="button" className={`button text-button review-save-note ${savedNote ? 'is-saved' : ''}`} disabled={savingNote || savedNote} onClick={()=>void handleSave()}>
    {savedNote ? <><Check size={13}/>已存知识库</> : <><BookOpen size={13}/>{savingNote ? '保存中…' : '存入知识库'}</>}
   </button>}
  </div>
  {saveError && <p className="feedback error" role="alert">{saveError}</p>}
 </li>;
}

function reviewCountdown(deadline:number, now:number) {
 const minutes = Math.ceil((deadline-now)/60000);
 if (minutes<=0) return '等待后台调度';
 if (minutes===1) return '不到 1 分钟后自动提炼';
 const hours = Math.floor(minutes/60);
 return `${hours ? `${hours} 小时 ` : ''}${minutes%60 ? `${minutes%60} 分钟` : ''}`.trim() + '后自动提炼';
}

function ReviewRunButton({entry,onRetry}: {entry:ReviewEntry; onRetry:RetryReview}) {
 const [submitting,setSubmitting] = useState(false);
 const rebuild = entry.state==='ready';
 if (entry.state==='running' || entry.state==='queued') return <span className="review-session-count">{entry.state==='running' ? '提炼中…' : '已排队'}</span>;
 async function run() {
  setSubmitting(true);
  try { await onRetry(entry.session.id,!rebuild); }
  finally { setSubmitting(false); }
 }
 return <button type="button" className={`button ${rebuild ? 'text-button review-retry-btn' : 'secondary'}`} disabled={submitting}
  title={rebuild ? '从头重新提炼这条会话' : undefined} onClick={()=>void run()}>
  <RefreshCw size={13}/>{submitting ? '正在提交…' : rebuild ? '重新提炼' : '立即提炼'}
 </button>;
}

function ReviewSessionBlock({entry,collapsed,onToggle,focusedMode,statusFilter,searchTerm,demo,canRetry,now,onRetry,onSaveNote,open}:{
 entry:ReviewEntry; collapsed:boolean; onToggle:()=>void; focusedMode:boolean; statusFilter:ReviewStatusFilter; searchTerm:string;
 demo:boolean; canRetry:boolean; now:number;
 onRetry:RetryReview;
 onSaveNote:(sessionId:string,topic:Topic)=>Promise<void>;
 open:OpenSession;
}) {
 const [showAllPrimary,setShowAllPrimary] = useState(false);
 const [showSecondary,setShowSecondary] = useState(false);
 const {session,topics=[]} = entry;
 const filtered = topics.filter(topic => matchesStatusFilter(topic, statusFilter) && matchesReviewQuery(topic, session, searchTerm));
 if (filtered.length === 0) return null;

 const effectiveFocused = focusedMode && statusFilter === 'all' && !searchTerm;
 const primary:Topic[] = [];
 const secondary:Topic[] = [];
 for (const topic of filtered) {
  if (isSecondaryTopic(topic)) secondary.push(topic);
  else primary.push(topic);
 }
 const primaryLimit = 5;
 const fallbackLimit = 2;
 let shown:Topic[];
 let hiddenPrimary = 0;
 let foldedSecondary:Topic[] = [];
 if (!effectiveFocused) {
  shown = filtered;
 } else if (primary.length > 0) {
  shown = showAllPrimary ? primary : primary.slice(0, primaryLimit);
  hiddenPrimary = primary.length - shown.length;
  foldedSecondary = secondary;
 } else {
  shown = showSecondary ? secondary : secondary.slice(0, fallbackLimit);
  foldedSecondary = showSecondary ? [] : secondary.slice(fallbackLimit);
 }
 const summaryParts = primary.length > 0
  ? [`${primary.length} 项重点`, secondary.length > 0 ? `${secondary.length} 条观察/微步骤` : ''].filter(Boolean)
  : [`${secondary.length} 条观察`];

 return <article className={`review-session ${collapsed ? 'is-collapsed' : ''}`}>
  <div className="review-session-heading">
   <button type="button" className="review-session-toggle" aria-expanded={!collapsed} title={collapsed ? '点击展开该会话条目' : '点击收起该会话条目'} onClick={onToggle}>
    <div className="review-session-badges">
     <AgentBadge source={session}/>
     <span className="review-session-count">{summaryParts.join(' · ')}</span>
     {session.updated && <span className="review-session-time">{historyTime(session.updated)}</span>}
     {entry.autoReviewAt && <span className="review-session-time">{reviewCountdown(Date.parse(entry.autoReviewAt),now)}</span>}
     {collapsed && <span className="review-session-folded-pill">已收起</span>}
    </div>
    <h4>{session.title}</h4>
   </button>
   <div className="review-session-actions">
    {canRetry && <ReviewRunButton entry={entry} onRetry={onRetry}/>}
    <button className="button secondary" onClick={()=>open(session.id,undefined,'raw')}>查看会话 <ArrowUpRight size={14}/></button>
   </div>
  </div>
  {!collapsed && <>
   <ul className="review-questions">{shown.map((topic,index)=><ReviewTopicCard key={`${topic.title}-${index}`} topic={topic} sessionTitle={session.title} sessionId={session.id} demo={demo} onSaveNote={onSaveNote} open={open}/>)}</ul>
   {effectiveFocused && hiddenPrimary > 0 && <button type="button" className="button text-button review-fold-toggle" onClick={()=>setShowAllPrimary(true)}>
    <ChevronDown size={14}/>展开其余 {hiddenPrimary} 项重点工作
   </button>}
   {effectiveFocused && primary.length > primaryLimit && showAllPrimary && <button type="button" className="button text-button review-fold-toggle" onClick={()=>setShowAllPrimary(false)}>
    <ChevronRight size={14}/>收起多余重点工作
   </button>}
   {effectiveFocused && primary.length > 0 && foldedSecondary.length > 0 && <div className="review-secondary-drawer">
    <button type="button" className="review-secondary-toggle" aria-expanded={showSecondary} onClick={()=>setShowSecondary(v=>!v)}>
     {showSecondary ? <ChevronDown size={14}/> : <ChevronRight size={14}/>}
     <span>{showSecondary ? '收起背景观察与微步骤' : `另有 ${foldedSecondary.length} 条背景观察与微步骤`}</span>
    </button>
    {showSecondary && <ul className="review-questions is-secondary">{foldedSecondary.map((topic,index)=><ReviewTopicCard key={`sec-${topic.title}-${index}`} topic={topic} sessionTitle={session.title} sessionId={session.id} demo={demo} onSaveNote={onSaveNote} open={open}/>)}</ul>}
   </div>}
   {effectiveFocused && primary.length === 0 && secondary.length > fallbackLimit && <button type="button" className="button text-button review-fold-toggle" onClick={()=>setShowSecondary(v=>!v)}>
    {showSecondary ? <><ChevronRight size={14}/>收起其余观察</> : <><ChevronDown size={14}/>展开其余 {secondary.length - fallbackLimit} 条观察</>}
   </button>}
  </>}
 </article>;
}

type DiscoveredHint = { id: string; source: string; profile: { name: string; model?: string; preset?: string } };

function LocalModeGuide({open,onClose,aiEnabled,totalLocalSessions,visibleCount,onBrowse,onSettings}:{
 open:boolean;onClose:()=>void;aiEnabled:boolean;
 totalLocalSessions:number;visibleCount:number;
 onBrowse:()=>void;onSettings:()=>void;
}) {
 const [discovered, setDiscovered] = useState<DiscoveredHint[]>([]);

 useEffect(() => {
  if (!open) return;
  const controller = new AbortController();
  api<DiscoveredHint[]>('connections/discovery', undefined, controller.signal)
   .then(items => { if (!controller.signal.aborted && Array.isArray(items)) setDiscovered(items); })
   .catch(() => {});
  return () => controller.abort();
 }, [open]);

 useEffect(() => {
  if (!open) return;
  function onKeyDown(event: KeyboardEvent) {
   if (event.key === 'Escape') onClose();
  }
  document.addEventListener('keydown', onKeyDown);
  return () => document.removeEventListener('keydown', onKeyDown);
 }, [open, onClose]);

 if (!open) return null;

 const discoveredNames = [...new Set(discovered.map(item => item.profile?.name || item.source).filter(Boolean))];

 return <div className="guide-drawer-backdrop" role="presentation" onClick={event => { if (event.target === event.currentTarget) onClose(); }}>
  <aside className="guide-drawer" role="dialog" aria-modal="true" aria-labelledby="guide-drawer-title">
   <header className="guide-drawer-head">
    <div>
     <span className="review-mode-pill">开箱即用 · 零费用起步</span>
     <h2 id="guide-drawer-title">认识 Knooo 工作回顾</h2>
     <p>不配置模型即可按项目回看所有 Agent 对话；按需开启 AI 提炼，费用可设上限。</p>
    </div>
    <button type="button" className="icon-button" aria-label="关闭引导抽屉" onClick={onClose}><X size={17}/></button>
   </header>

   <div className="guide-drawer-body">
    <div className="guide-dock-visual" aria-hidden="true">
     <svg viewBox="0 0 216 62" fill="none" className="guide-dock-svg">
      <defs>
       <linearGradient id="knooo-guide-flow" x1="0%" y1="0%" x2="100%" y2="0%">
        <stop offset="0%" stopColor="#93c5fd"/>
        <stop offset="100%" stopColor="#215c9e"/>
       </linearGradient>
      </defs>
      <rect x="4" y="8" width="76" height="46" rx="7" fill="#ffffff" stroke="#d5e2f0"/>
      <circle cx="15" cy="20" r="3" fill="#94a3b8"/>
      <rect x="22" y="18" width="44" height="4" rx="2" fill="#cbd5e1"/>
      <rect x="12" y="29" width="56" height="4" rx="2" fill="#e2e8f0"/>
      <rect x="12" y="39" width="38" height="4" rx="2" fill="#e2e8f0"/>
      <path className="guide-flow-line" d="M 85 31 L 112 31" stroke="url(#knooo-guide-flow)" strokeWidth="2" strokeLinecap="round" strokeDasharray="3 4"/>
      <path d="M 108 26.5 L 114 31 L 108 35.5" stroke="#215c9e" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round"/>
      <rect x="120" y="6" width="92" height="50" rx="8" fill="#ffffff" stroke="#bdd5f2"/>
      <rect x="128" y="13" width="32" height="10" rx="5" fill="#ecfdf3"/>
      <text x="144" y="20.5" textAnchor="middle" fill="#15803d" fontSize="6.5" fontWeight="700">已验证</text>
      <rect x="165" y="16" width="38" height="4" rx="2" fill="#334155"/>
      <rect x="128" y="30" width="16" height="4" rx="2" fill="#93c5fd"/>
      <rect x="148" y="30" width="54" height="4" rx="2" fill="#cbd5e1"/>
      <rect x="128" y="40" width="16" height="4" rx="2" fill="#86efac"/>
      <rect x="148" y="40" width="46" height="4" rx="2" fill="#cbd5e1"/>
     </svg>
    </div>

    <section className="guide-mode-compare" aria-label="模式说明">
     <div className={`guide-mode-card${aiEnabled ? '' : ' is-active'}`}>
      <div className="guide-mode-card-head">
       <strong>{aiEnabled ? '本地模式' : '本地模式（当前）'}</strong>
       <span>零费用</span>
      </div>
      <p>自动扫描并按项目聚合本机 Agent 会话{totalLocalSessions > 0 ? `（已发现 ${totalLocalSessions} 条${visibleCount > 0 ? `，当前范围 ${visibleCount} 条` : ''}）` : ''}，支持原文阅读与毫秒级全文搜索。</p>
     </div>
     <div className={`guide-mode-card${aiEnabled ? ' is-active' : ''}`}>
      <div className="guide-mode-card-head">
       <strong>{aiEnabled ? 'AI 自动回顾（当前）' : 'AI 自动回顾（可选）'}</strong>
       <span>可设额度上限</span>
      </div>
      <p>自动把零散对话沉淀为「问题 / 做法 / 结果」卡片，支持一键存知识库与生成日报、周报；触达每日或每月上限时自动暂停。</p>
     </div>
    </section>

    <section className="guide-preview-section" aria-label="AI 自动提炼效果示例">
     <div className="onboarding-preview-card">
      <div className="onboarding-preview-head">
       <span className="onboarding-preview-tag">示例效果 · 开启 AI 回顾后自动生成</span>
       <span className="topic-status" data-status="verified">已验证</span>
      </div>
      <strong className="onboarding-preview-title">并发回调按订单去重</strong>
      <dl className="onboarding-preview-facts">
       <div><dt>问题</dt><dd>支付回调重试时触发重复扣款，并发入口未共用幂等键</dd></div>
       <div><dt>做法</dt><dd>扣款与状态迁移改用订单幂等键并在同一事务内提交</dd></div>
       <div><dt>结果</dt><dd>并发回调回归测试通过，支持一键回跳原文依据或存入知识库</dd></div>
      </dl>
     </div>
    </section>

    {discoveredNames.length > 0 && <section className="onboarding-discovery-banner" role="status">
     <span>检测到本机已有可用连接：<strong>{discoveredNames.slice(0, 3).join('、')}{discoveredNames.length > 3 ? ` 等 ${discoveredNames.length} 项` : ''}</strong>，无需手动填 Key 即可直接导入。</span>
     <button type="button" className="button secondary" onClick={() => { onClose(); onSettings(); }}>前往导入 <ArrowRight size={14}/></button>
    </section>}
   </div>

   <footer className="guide-drawer-foot">
    <button type="button" className="button primary" onClick={() => { onClose(); onSettings(); }}>{aiEnabled ? '管理模型与费用额度' : '配置模型与费用额度'} <ArrowRight size={15}/></button>
    <button type="button" className="button secondary" onClick={() => { onClose(); onBrowse(); }}>浏览全部会话</button>
    <button type="button" className="button text-button" onClick={onClose}>{aiEnabled ? '知道了' : '继续使用本地模式'}</button>
   </footer>
  </aside>
 </div>;
}

function WorkReview({review,selected,onSelect,collapsed,onCollapse,totalLocalSessions,coverage,autoRangeNotice,onDismissAutoRange,onChangeRange,onRefresh,scanning,guideOpen,onCloseGuide,demo,onSettings,onLogs,onBrowse,onSearch,onRetry,onSaveNote,open}: {
 review:Review; selected:Map<string,Session>; onSelect:(next:Map<string,Session>)=>void;
 collapsed:Set<string>; onCollapse:(next:Set<string>)=>void;
 totalLocalSessions:number; coverage?:Coverage;
 autoRangeNotice:number|null; onDismissAutoRange:()=>void;
 onChangeRange:(next:ReviewRange)=>void;
 onRefresh:()=>void; scanning:boolean;
 guideOpen:boolean; onCloseGuide:()=>void;
 demo:boolean; onSettings:()=>void; onLogs:()=>void; onBrowse:()=>void; onSearch:(query:string)=>void;
 onRetry:RetryReview;
 onSaveNote:(sessionId:string,topic:Topic)=>Promise<void>;
 open:OpenSession;
}) {
 const [viewMode,setViewMode] = useState<'focused'|'all'>('focused');
 const [statusFilter,setStatusFilter] = useState<ReviewStatusFilter>('all');
 const [searchQuery,setSearchQuery] = useState('');
 const [showUnreviewed,setShowUnreviewed] = useState<boolean>();
 const [collapsedSessions,setCollapsedSessions] = useState<Set<string>>(()=>new Set());
 const [now,setNow] = useState(Date.now);

 const options = new Map(selected);
 for (const {session} of review.entries) options.set(projectKey(session),session);
 const visible = selected.size ? review.entries.filter(({session})=>selected.has(projectKey(session))) : review.entries;
 const ready = visible.filter(entry=>entry.state==='ready').length;
 const pending = visible.filter(entry=>entry.state==='queued'||entry.state==='running').length;
 const cooling = visible.filter(entry=>entry.state==='cooldown').length;
 const unreviewed = visible.filter(entry=> !entry.topics?.length && entry.state!=='ready' && entry.state!=='disabled');
 const nextReviewAt = visible.reduce((next,{autoReviewAt})=>autoReviewAt ? Math.min(next,Date.parse(autoReviewAt)) : next,Infinity);
 const running = visible.some(entry=>entry.state==='running');
 useEffect(()=>{
  if (!Number.isFinite(nextReviewAt)) return;
  setNow(Date.now());
  const timer = setInterval(()=>setNow(Date.now()),15000);
  return ()=>clearInterval(timer);
 },[nextReviewAt]);

 let doneCount = 0;
 let openCount = 0;
 let observedCount = 0;
 const projectKeysWithTopics = new Set<string>();
 const searchTerm = searchQuery.trim();
 const groups = new Map<string,ReviewEntry[]>();
 const visibleSessionIds:string[] = [];
 for (const entry of visible) {
  if (!entry.topics?.length) continue;
  const pKey = projectKey(entry.session);
  projectKeysWithTopics.add(pKey);
  for (const topic of entry.topics) {
   if (topic.status === 'verified' || topic.status === 'resolved') doneCount++;
   else if (topic.status === 'open') openCount++;
   else if (topic.status === 'observed') observedCount++;
  }
  const hasMatch = entry.topics.some(topic => matchesStatusFilter(topic, statusFilter) && matchesReviewQuery(topic, entry.session, searchTerm));
  if (!hasMatch) continue;
  visibleSessionIds.push(entry.session.id);
  const group = groups.get(pKey);
  if (group) group.push(entry);
  else groups.set(pKey,[entry]);
 }
 const totalTopics = doneCount + openCount + observedCount;
 const canRetry = !demo && !!review.connectionId;
 const unreviewedExpanded = showUnreviewed ?? totalTopics===0;
 const hasActiveFilter = statusFilter !== 'all' || !!searchTerm;
 const allSessionsCollapsed = visibleSessionIds.length > 0 && visibleSessionIds.every(id => collapsedSessions.has(id));
 function toggleSessionFold(id:string) {
  setCollapsedSessions(current => {
   const next = new Set(current);
   if (next.has(id)) next.delete(id);
   else next.add(id);
   return next;
  });
 }
 function toggleAllSessionsFold() {
  setCollapsedSessions(current => {
   const next = new Set(current);
   if (allSessionsCollapsed) {
    for (const id of visibleSessionIds) next.delete(id);
   } else {
    for (const id of visibleSessionIds) next.add(id);
   }
   return next;
  });
 }

 const localOnly = !demo && !review.connectionId;
 const localGroups = new Map<string,ReviewEntry[]>();
 if (localOnly) {
  for (const entry of visible) {
   const pKey = projectKey(entry.session);
   const list = localGroups.get(pKey);
   if (list) list.push(entry);
   else localGroups.set(pKey, [entry]);
  }
 }

 const unavailableEnvs = (coverage?.environments ?? []).filter(env => env.state === 'unavailable');

 return <>
  <LocalModeGuide open={guideOpen} onClose={onCloseGuide} aiEnabled={!localOnly} totalLocalSessions={totalLocalSessions} visibleCount={visible.length} onBrowse={onBrowse} onSettings={onSettings}/>
  {unavailableEnvs.length > 0 && <div className="auto-range-banner is-warning" role="status">
   <span>{unavailableEnvs.map(locationLabel).join('、')} 暂未响应，当前保留上次已扫描的会话。</span>
   <button type="button" className="button text-button" disabled={scanning} onClick={onRefresh}><RefreshCw size={13}/> 重试扫描</button>
  </div>}
  {autoRangeNotice && <div className="auto-range-banner" role="status">
   <span>今天暂无新会话，已自动为你展示近 {autoRangeNotice} 天的本机工作记录。</span>
   <div className="auto-range-actions">
    <button type="button" className="button text-button" onClick={()=>onChangeRange(1)}>切回今天</button>
    <button type="button" className="icon-button" aria-label="关闭提示" onClick={onDismissAutoRange}><X size={14}/></button>
   </div>
  </div>}
  {review.error && <div className="feedback error" role="alert"><span>{review.error}</span><div className="filters">
   <button className="button secondary" onClick={onLogs}>查看回顾日志</button>
   {review.settingsError && <button className="button secondary" onClick={onSettings}>检查模型设置</button>}
  </div></div>}

  {totalTopics > 0 && <div className="review-summary-strip" role="group" aria-label="回顾统计与快速状态筛选">
   <button type="button" className="review-metric" aria-pressed={statusFilter==='all'} onClick={()=>setStatusFilter('all')}>
    <span>活跃项目 / 总条目</span>
    <strong>{projectKeysWithTopics.size} <small>项目 · {totalTopics} 项</small></strong>
   </button>
   <button type="button" className="review-metric" aria-pressed={statusFilter==='done'} onClick={()=>setStatusFilter(current=>current==='done' ? 'all' : 'done')}>
    <span>已完成（验证 / 解决）</span>
    <strong>{doneCount}</strong>
   </button>
   <button type="button" className="review-metric is-open" aria-pressed={statusFilter==='open'} onClick={()=>setStatusFilter(current=>current==='open' ? 'all' : 'open')}>
    <span>待处理</span>
    <strong>{openCount}</strong>
   </button>
   <button type="button" className="review-metric" aria-pressed={statusFilter==='observed'} onClick={()=>setStatusFilter(current=>current==='observed' ? 'all' : 'observed')}>
    <span>已观察</span>
    <strong>{observedCount}</strong>
   </button>
  </div>}

  <div className="section-line review-section">
   <div className="review-heading"><h2>项目回顾</h2>
    <ReviewProjectPicker options={options} selected={selected} onSelect={onSelect}/>
    {!localOnly && <div className="segments" role="group" aria-label="回顾展示模式">
     <button type="button" aria-pressed={viewMode==='focused'} onClick={()=>setViewMode('focused')}>聚焦重点</button>
     <button type="button" aria-pressed={viewMode==='all'} onClick={()=>setViewMode('all')}>全部条目</button>
    </div>}
    {totalTopics > 0 && <div className="review-inline-search">
     <Search size={14} aria-hidden="true"/>
     <input value={searchQuery} onChange={e=>setSearchQuery(e.target.value)} placeholder="筛选当前回顾…" aria-label="筛选当前工作回顾"/>
     {searchQuery && <button type="button" className="provider-clear-btn" aria-label="清空回顾筛选" onClick={()=>setSearchQuery('')}><X size={12}/></button>}
    </div>}
    {visibleSessionIds.length > 0 && <button type="button" className="button text-button review-fold-all-btn" onClick={toggleAllSessionsFold}>
     {allSessionsCollapsed ? '展开各会话' : '收起各会话'}
    </button>}
    {hasActiveFilter && <button type="button" className="button text-button" onClick={()=>{setStatusFilter('all');setSearchQuery('');}}>重置筛选</button>}
   </div>
   {visible.length>0 && <div className="review-progress">
    <span role="status">{localOnly ? `本地模式 · 当前范围 ${visible.length} 条会话（点击可直接查看原文）` : <>已提炼 {ready} / {visible.length} 条会话{pending>0 ? ` · ${pending} 条处理中或排队` : ''}{cooling>0 ? ` · ${cooling} 条等待自动提炼` : ''}</>}</span>
    {!localOnly && Number.isFinite(nextReviewAt) && <span>下一条会话 · {reviewCountdown(nextReviewAt,now)}</span>}
   </div>}
  </div>

  {(running || pending>0 && !review.error) && <div className="review-flight"><EagleLoading label={running ? '正在提炼会话' : '等待提炼会话'}/></div>}
  {unreviewed.length > 0 && canRetry && <div className="review-unreviewed-box">
   <button type="button" className="review-secondary-toggle" aria-expanded={unreviewedExpanded} onClick={()=>setShowUnreviewed(!unreviewedExpanded)}>
    {unreviewedExpanded ? <ChevronDown size={14}/> : <ChevronRight size={14}/>}
    <span>待提炼会话（{unreviewed.length}）</span>
   </button>
   {unreviewedExpanded && <ul className="review-unreviewed-list">{unreviewed.map(entry=>{
    const {session,state,autoReviewAt} = entry;
    const detail = autoReviewAt ? reviewCountdown(Date.parse(autoReviewAt),now) : state==='skipped' ? '超出自动回顾范围' : state==='error' ? '上次提炼失败' : '';
    return <li key={session.id}>
     <AgentBadge source={session}/>
     <div className="review-unreviewed-copy">
      <strong>{session.title}</strong>
      <small>{[session.project,historyTime(session.updated),detail].filter(Boolean).join(' · ')}</small>
     </div>
     <ReviewRunButton entry={entry} onRetry={onRetry}/>
    </li>})}</ul>}
  </div>}
  {visible.length===0 && (totalLocalSessions > 0
   ? <Empty icon={<Folder size={25}/>} title="当前时间范围没有会话">
     <p>本机共发现 {totalLocalSessions} 条 Agent 会话，可切换更长时间范围查看近期工作记录。</p>
     <div className="empty-actions">
      <button type="button" className="button primary" onClick={()=>onChangeRange(7)}>查看近 7 天</button>
      <button type="button" className="button secondary" onClick={()=>onChangeRange(30)}>查看近 30 天</button>
      <button type="button" className="button text-button" onClick={onBrowse}>浏览全部会话 <ArrowRight size={14}/></button>
     </div>
    </Empty>
   : <Empty icon={<Folder size={25}/>} title="暂未发现本机 Agent 会话">
     <p>Knooo 已自动检查本机常见 Agent 会话目录，开始一次对话后点击「刷新会话」即可按项目汇总展示。</p>
     {coverage?.roots.some(root=>root.state!=='missing' || root.configured) && <ul className="cold-scan-grid" aria-label="已检测的本机会话来源">
      {[...new Map(coverage.roots.filter(root=>root.state!=='missing' || root.configured).map(root => [agentName(root), root])).entries()].map(([name, root]) => (
       <li key={name} className={`cold-scan-item is-${root.state}`}>
        <strong>{name}</strong>
        <span>{root.state === 'scanned' ? '已扫描 · 暂无会话' : (scanLabels[root.state] ?? root.state)}</span>
       </li>
      ))}
     </ul>}
     <div className="empty-actions">
      <button type="button" className="button primary" disabled={scanning} onClick={onRefresh}><RefreshCw size={14}/> 刷新会话</button>
      <button type="button" className="button secondary" onClick={onBrowse}>查看会话与扫描来源</button>
     </div>
    </Empty>)}
  {localOnly && localGroups.size > 0 && <div className="projects">{[...localGroups.entries()].map(([key,entries])=>{
   const project = entries[0].session;
   const expanded = !collapsed.has(key);
   return <section className="project-card" key={key}>
    <h3><button className="project-head review-project-toggle" aria-expanded={expanded} onClick={()=>{
     const next = new Set(collapsed);
     if (expanded) next.add(key);
     else next.delete(key);
     onCollapse(next);
    }}><ProjectIcon/><span className="review-project-name"><strong>{project.project}</strong><small title={project.projectPath}>{projectOrigin(project)}</small></span><span className="project-count-pill"><span>{entries.length} 条会话</span><ChevronDown size={12} strokeWidth={1.9} className="project-chevron" aria-hidden="true"/></span></button></h3>
    {expanded && <ul className="review-local-list">{entries.map(({session})=><li className="review-local-row" key={session.id}>
     <button type="button" className="review-local-link" onClick={()=>open(session.id,undefined,'raw')}>
      <AgentBadge source={session}/>
      <span className="review-local-copy">
       <strong title={session.title}>{session.title}</strong>
       <small>{historyTime(session.updated)} · {session.count} 条消息</small>
      </span>
      <span className="review-local-open">查看原文 <ArrowUpRight size={14}/></span>
     </button>
    </li>)}</ul>}
   </section>;
  })}</div>}
  {groups.size===0 && totalTopics>0 && hasActiveFilter && <Empty icon={<Search size={25}/>} title="当前筛选条件下没有匹配条目"><p>试试切换状态筛选或清空关键词。</p><button type="button" className="button secondary" onClick={()=>{setStatusFilter('all');setSearchQuery('');}}>查看全部条目</button></Empty>}
  {groups.size===0 && totalTopics===0 && ready>0 && unreviewed.length===0 && <Empty icon={<ListChecks size={25}/>} title="没有可回顾的工作问题"><p>这个范围内已处理的会话没有可单独回顾的工作问题。</p></Empty>}
  <div className="projects">{[...groups.entries()].map(([key,entries])=>{
   const project = entries[0].session;
   const expanded = !collapsed.has(key);
   return <section className="project-card" key={key}>
    <h3><button className="project-head review-project-toggle" aria-expanded={expanded} onClick={()=>{
     const next = new Set(collapsed);
     if (expanded) next.add(key);
     else next.delete(key);
     onCollapse(next);
    }}><ProjectIcon/><span className="review-project-name"><strong>{project.project}</strong><small title={project.projectPath}>{projectOrigin(project)}</small></span><span className="project-count-pill"><span>{entries.length} 条会话</span><ChevronDown size={12} strokeWidth={1.9} className="project-chevron" aria-hidden="true"/></span></button></h3>
    {expanded && entries.map(entry=><ReviewSessionBlock key={entry.session.id} entry={entry} collapsed={collapsedSessions.has(entry.session.id)} onToggle={()=>toggleSessionFold(entry.session.id)} focusedMode={viewMode==='focused'} statusFilter={statusFilter} searchTerm={searchTerm} demo={demo} canRetry={canRetry} now={now} onRetry={onRetry} onSaveNote={onSaveNote} open={open}/>)}
   </section>;
  })}</div>

 </>;
}

function noteToMarkdown(n: Note, session?: Session): string {
 const lines = [`## ${n.topic.title}`];
 if (n.source==='agent') lines.push('- Agent 写入的候选知识，待核验');
 const projectName = n.project || session?.project;
 if (projectName) lines.push(`- 项目：${projectName}`);
 if (n.topic.problem) lines.push(`- 问题：${n.topic.problem}`);
 if (n.topic.approach) lines.push(`- 做法：${n.topic.approach}`);
 if (n.topic.outcome) lines.push(`- 结果：${n.topic.outcome}`);
 if (n.topic.lesson) lines.push(`- 经验：${n.topic.lesson}`);
 if (n.topic.exercise) lines.push(`- 练习：${n.topic.exercise}`);
 return lines.join('\n');
}

function NotesWorkspace({notes,sessions,demo,onBrowse,open,onDelete,fail}:{
 notes?:Note[]; sessions:Map<string,Session>; demo:boolean;
 onBrowse:()=>void; open:OpenSession;
 onDelete:(id:number, source?:Note['source'])=>Promise<void>; fail:(err:unknown)=>void;
}) {
 const [term, setTerm] = useState('');
 const [projectFilter, setProjectFilter] = useState('');
 const [copiedKey, setCopiedKey] = useState('');
 const [confirmDeleteKey, setConfirmDeleteKey] = useState<string>();
 const [deletingKey, setDeletingKey] = useState<string>();

 const projects = useMemo(() => {
  const names = new Set<string>();
  for (const n of notes ?? []) {
   const name = n.project || sessions.get(n.sessionId)?.project;
   if (name) names.add(name);
  }
  return [...names].sort((a, b) => a.localeCompare(b, 'zh-CN'));
 }, [notes, sessions]);

 const filtered = useMemo(() => {
  const q = term.trim().toLowerCase();
  return (notes ?? []).filter(n => {
   const sess = sessions.get(n.sessionId);
   const projectName = n.project || sess?.project || '';
   if (projectFilter && projectName !== projectFilter) return false;
   if (!q) return true;
   return [n.topic.title, n.topic.problem, n.topic.approach, n.topic.outcome, n.topic.lesson, n.topic.exercise, projectName, n.agent]
    .filter(Boolean)
    .join(' ')
    .toLowerCase()
    .includes(q);
  });
 }, [notes, sessions, term, projectFilter]);

 async function copyText(key: string, text: string) {
  try {
   await navigator.clipboard.writeText(text);
   setCopiedKey(key);
   window.setTimeout(() => setCopiedKey(cur => cur === key ? '' : cur), 1600);
  } catch (err) {
   fail(err);
  }
 }

 async function removeNote(n: Note) {
  const key = `${n.source ?? 'user'}-${n.id}`;
  setDeletingKey(key);
  try {
   await onDelete(n.id, n.source);
   setConfirmDeleteKey(undefined);
  } catch (err) {
   fail(err);
  } finally {
   setDeletingKey(undefined);
  }
 }

 return <>
  <Heading
   title="知识库"
   description="沉淀会话中值得复用的经验与结论。"
   action={filtered.length > 0 ? (
    <button type="button" className="button secondary" onClick={() => void copyText('all', filtered.map(n => noteToMarkdown(n, sessions.get(n.sessionId))).join('\n\n'))}>
     {copiedKey === 'all' ? <Check size={14}/> : <Copy size={14}/>}
     {copiedKey === 'all' ? '已复制全部' : `复制 Markdown (${filtered.length})`}
    </button>
   ) : undefined}
  />
  {!notes ? <EagleLoading label="正在读取知识库"/> : notes.length === 0 ? (
   <Empty icon={<BookOpen size={25}/>} title="还没有知识条目">
    <p>打开一条会话，在主题里点击「存入知识库」。</p>
    <button className="button secondary" onClick={onBrowse}>查看会话 <ArrowRight size={15}/></button>
   </Empty>
  ) : <>
   <div className="notes-toolbar">
    <label className="provider-search notes-search">
     <Search size={15} aria-hidden="true"/>
     <input type="search" value={term} onChange={e => setTerm(e.target.value)} placeholder="筛选标题、经验或项目…" aria-label="筛选知识条目"/>
     {term && <button type="button" className="provider-clear-btn" aria-label="清空筛选" onClick={() => setTerm('')}><X size={13}/></button>}
    </label>
    {projects.length > 1 && (
     <label className="select">
      <Folder size={15} aria-hidden="true"/>
      <select aria-label="按项目筛选知识库" value={projectFilter} onChange={e => setProjectFilter(e.target.value)}>
       <option value="">全部项目</option>
       {projects.map(name => <option key={name} value={name}>{name}</option>)}
      </select>
      <ChevronDown size={13} aria-hidden="true"/>
     </label>
    )}
    <span className="muted notes-count">{filtered.length} 条</span>
   </div>
   {filtered.length === 0 ? (
    <Empty icon={<Search size={24}/>} title="没有匹配的知识条目">
     <p>试试更换关键词或清空项目筛选。</p>
     <button type="button" className="button secondary" onClick={() => { setTerm(''); setProjectFilter(''); }}>重置筛选</button>
    </Empty>
   ) : (
    <div className="notes-list">
     {filtered.map(n => {
      const sess = n.sessionId ? sessions.get(n.sessionId) : undefined;
      const projectName = n.project || sess?.project;
      const noteKey = `${n.source ?? 'user'}-${n.id}`;
      const copyId = `note-${noteKey}`;
      return <article className="note-card" key={noteKey}>
       <div className="note-card-head">
        <div>
         <div className="note-card-meta">
          {sess && <AgentBadge source={sess}/>}
          {n.source === 'agent' && <span className="provider-tag is-accent">候选知识 · Agent 写入{n.agent ? ` · ${n.agent}` : ''}</span>}
          {projectName && <span className="provider-tag">{projectName}</span>}
          {n.source !== 'agent' && n.topic.status && topicStatus[n.topic.status] && <span className="topic-status" data-status={n.topic.status}>{topicStatus[n.topic.status]}</span>}
         </div>
         <h3>{n.topic.title}</h3>
        </div>
        <div className="note-card-actions">
         <button type="button" className="button secondary" onClick={() => void copyText(copyId, noteToMarkdown(n, sess))}>
          {copiedKey === copyId ? <Check size={14}/> : <Copy size={14}/>}
          {copiedKey === copyId ? '已复制' : '复制'}
         </button>
         {n.sessionId && <button type="button" className="button secondary" onClick={() => {
          const id = n.topic.evidenceStale ? undefined : n.topic.evidence[0];
          open(n.sessionId, id, 'raw', id ? n.topic.evidenceVersions?.[id] : undefined);
         }}>原文 <ArrowUpRight size={14}/></button>}
         {!demo && (
          <button
           type="button"
           className={`button text-button note-delete-btn${confirmDeleteKey === noteKey ? ' is-confirm' : ''}`}
           disabled={deletingKey === noteKey}
           onClick={() => confirmDeleteKey === noteKey ? void removeNote(n) : setConfirmDeleteKey(noteKey)}
          >
           <Trash2 size={14}/>
           {deletingKey === noteKey ? '删除中…' : confirmDeleteKey === noteKey ? '确认删除' : '删除'}
          </button>
         )}
        </div>
       </div>
       <dl className="note-card-facts">
        {n.topic.lesson && <div><dt>经验</dt><dd>{n.topic.lesson}</dd></div>}
        {n.topic.problem && <div><dt>问题</dt><dd>{n.topic.problem}</dd></div>}
        {n.topic.approach && <div><dt>做法</dt><dd>{n.topic.approach}</dd></div>}
        {n.topic.outcome && <div><dt>结果</dt><dd>{n.topic.outcome}</dd></div>}
        {n.topic.exercise && <div><dt>练习</dt><dd>{n.topic.exercise}</dd></div>}
       </dl>
       {n.topic.evidenceStale && <p className="feedback error">原文依据已变更或需要核对。</p>}
      </article>;
     })}
    </div>
   )}
  </>}
 </>;
}

function SearchResult({hit,sessions,open,searchScope}: {hit:Hit;sessions:Map<string,Session>;open:OpenSession;searchScope:string}) {
 const project = sessions.get(hit.sessionId);
 const sources = new Map<string,Match[]>();
 for (const match of hit.matches) {
  const group=sources.get(match.sessionId) ?? [];
  group.push(match);
  sources.set(match.sessionId,group);
 }
 return <article className="search-hit">
  <div className="result-source"><AgentBadge source={hit}/><span>{hit.project || '未关联项目'}</span>{project && <span>{locationLabel(project)}</span>}</div>
  {project?.projectPath && <div className="result-project-path" title={project.projectPath}>{displayPath(project.projectPath)}</div>}
  <button className="text-button result-title" onClick={()=>open(hit.sessionId)}>{hit.topic.title}<ArrowUpRight size={16}/></button>
  {hit.topic.outcome && <p>{hit.topic.outcome}</p>}
  {[...sources].map(([id,matches])=><SearchTranscript key={id} id={id} session={sessions.get(id)} matches={matches}
   hasMore={hit.moreMatches?.includes(id) ?? false} open={open} searchScope={searchScope}/>)}
 </article>;
}

function SearchTranscript({id,session,matches,hasMore,open,searchScope}:{
 id:string;session?:Session;matches:Match[];hasMore:boolean;open:OpenSession;searchScope:string;
}) {
 const [extra,setExtra] = useState<SearchMatchPage>();
 const [busy,setBusy] = useState(false);
 const [error,setError] = useState('');
 const active = useRef<AbortController | null>(null);
 useEffect(()=>()=>active.current?.abort(),[]);
 async function loadMore() {
  const controller = new AbortController();
  active.current = controller;
  setBusy(true);
  setError('');
  const params = new URLSearchParams(searchScope);
  params.set('session',id);
  params.set('offset',String(matches.length + (extra?.matches.length ?? 0)));
  try {
   const next = await api<SearchMatchPage>(`search/matches?${params}`,undefined,controller.signal);
   if (!controller.signal.aborted) setExtra(previous=>({matches:[...(previous?.matches ?? []),...next.matches],hasMore:next.hasMore}));
  } catch (err) {
   if (!controller.signal.aborted) setError(err instanceof Error ? err.message : String(err));
  } finally {
   if (!controller.signal.aborted) setBusy(false);
  }
 }
 return <div className="result-transcript">
  {session && <button className="text-button transcript-link" onClick={()=>open(id,undefined,'raw')}>
   <FileText size={15}/><span><strong>{locationLabel(session)}</strong><code title={session.path}>{displayPath(session.path)}</code></span><ArrowUpRight size={14}/>
  </button>}
  {[...new Map([...matches,...(extra?.matches ?? [])].filter(m=>m.messageId).map(m=>[m.messageId,m])).values()].map(m=>
   <button className="evidence-link" key={m.messageId} onClick={()=>open(id,m.messageId,'raw',m.evidenceVersion)}><span>{m.snippet}</span><ArrowRight size={15}/></button>)}
  {(extra?.hasMore ?? hasMore) && <button className="button text-button" type="button" disabled={busy} onClick={()=>void loadMore()}>{busy ? '正在读取…' : '加载更多匹配消息'}</button>}
  {error && <p className="feedback error" role="alert">{error}</p>}
 </div>;
}

const scanLabels:Record<string,string> = {
 scanned:'已扫描', missing:'目录不存在', partial:'部分读取', unavailable:'无法读取', stopped:'未运行，未扫描', empty:'未发现发行版',
};

function sourceNeedsAttention(root:ScanRoot) {
 return root.state==='partial' || root.state==='unavailable' || root.state==='missing' && root.configured;
}

function ScanFreshness({coverage,refreshFailed,scanning,onRefresh}:{
 coverage:Coverage;refreshFailed:boolean;scanning:boolean;onRefresh:()=>void;
}) {
 const unavailable = coverage.environments.filter(env=>env.state==='stopped' || env.state==='unavailable');
 const unavailableKeys = new Set(unavailable.map(locationKey));
 const affected = [
  ...unavailable.map(env=>({key:locationKey(env), label:locationLabel(env), state:env.state, path:env.home})),
  ...coverage.roots.filter(root=>sourceNeedsAttention(root) && !unavailableKeys.has(locationKey(root)))
   .map(root=>({key:`${root.agent}:${root.directory}`, label:`${locationLabel(root)} · ${agentName(root)}`, state:root.state, path:root.directory})),
 ];
 const last = coverage.lastSuccessfulScan;
 return <section className="scan-freshness" aria-label="会话扫描状态">
  <div className="scan-freshness-line">
   <span>{last ? <>上次成功扫描 <time dateTime={last}>{historyTime(last)}</time></> : '本次启动暂无成功扫描'}</span>
   {(refreshFailed || affected.length>0) && <button type="button" className="button secondary" disabled={scanning} onClick={onRefresh}>重新扫描</button>}
  </div>
  {refreshFailed && <p role="status">自动刷新失败，当前显示上次读取的会话。</p>}
  {affected.length>0 && <div className="scan-freshness-issues">
   <strong>部分来源暂未更新</strong>
   <ul>{affected.slice(0,3).map(source=><li key={source.key} title={source.path && displayPath(source.path)}>{source.label} · {scanLabels[source.state]}</li>)}
    {affected.length>3 && <li>另有 {affected.length-3} 个来源，展开「扫描来源」查看。</li>}
   </ul>
  </div>}
 </section>;
}

function ScanCoverage({coverage,warnings}: {coverage:Coverage;warnings:string[]}) {
 const grouped = new Map(coverage.environments.map(env=>[locationKey(env),{env,roots:[] as ScanRoot[]}]));
 for (const root of coverage.roots) {
  const key=locationKey(root);
  const group=grouped.get(key);
  if (group) group.roots.push(root);
  else grouped.set(key,{env:{...root,state:'scanned'},roots:[root]});
 }
 return <details className="source-coverage">
  <summary><SquareTerminal size={17}/><strong>扫描来源</strong><span>{[...grouped.values()].map(({env,roots})=>{
   const count=roots.reduce((sum,root)=>sum+root.sessions,0);
   return `${locationLabel(env)} ${env.state==='scanned' ? `${count} 条` : scanLabels[env.state]}`;
  }).join(' / ')}</span></summary>
  <div className="coverage-list">{[...grouped].map(([key,{env,roots}])=><section className="coverage-environment" key={key}>
   <h3>{locationLabel(env)} <span>{env.state==='scanned' && roots.some(sourceNeedsAttention) ? '部分读取' : scanLabels[env.state]}</span></h3>
   {env.lastSuccessfulScan && <small className="muted">上次成功扫描 <time dateTime={env.lastSuccessfulScan}>{historyTime(env.lastSuccessfulScan)}</time></small>}
   {env.home && <code className="coverage-home" title={env.home}>{displayPath(env.home)}</code>}
   <ul>{roots.filter(root=>root.sessions>0 || sourceNeedsAttention(root)).map(root=><li key={`${root.agent}:${root.directory}`}>
    <div><AgentBadge source={root}/><span>{scanLabels[root.state]}{(root.state==='scanned' || root.state==='partial') && ` · ${root.sessions} 条会话`}</span></div>
    <code title={root.directory}>{displayPath(root.directory)}</code>
   </li>)}</ul>
  </section>)}
  {!!warnings.length && <details className="warnings"><summary>{warnings.length} 条扫描提示</summary><ul>{warnings.map((text,i)=><li key={i} title={text}>{displayScanWarning(text)}</li>)}</ul></details>}
  </div>
 </details>;
}

function SessionPaths({session}: {session:Session}) {
 const [feedback,setFeedback]=useState('');
 async function copy(label:string,value:string) {
  try {
   await navigator.clipboard.writeText(value);
   setFeedback(`已复制${label}`);
  } catch {
   setFeedback('无法写入剪贴板，可选中路径手动复制。');
  }
 }
 const paths = [
  ['项目目录',session.projectPath],
  ...(session.cwd && session.cwd!==session.projectPath ? [['工作目录',session.cwd]] : []),
  ['Agent 日志目录',session.sourceRoot],
  ['会话文件',session.path],
 ];
 return <>
  <dl>{paths.filter(([,path])=>path).map(([label,path])=><div key={label}>
   <dt>{label}</dt>
   <dd><code title={path}>{displayPath(path)}</code><button className="icon-button" aria-label={`复制${label}`} title={`复制${label}`} onClick={()=>void copy(label,path)}><Copy size={15}/></button></dd>
  </div>)}</dl>
  {feedback && <p role="status">{feedback}</p>}
 </>;
}

type HistoryMatches = Record<string,Match>;
type HistoryOpen = (id:string, anchor?:string)=>void;
type HistorySelection = {picked:Set<string>; toggle:(id:string)=>void; busy:boolean};

function SessionLibrary({listing,scanning,scanNotice,freshness,selected,open,reload,onError,onNotice}:{
 listing:Listing;scanning:boolean;scanNotice:ReactNode;freshness:ReactNode;selected?:string;open:HistoryOpen;reload:()=>Promise<Listing>;onError:(error:unknown)=>void;onNotice:(message:string)=>void;
}) {
 const [storedAgents,setAgents]=useState(()=>(localStorage.getItem('knooo-history-agent') ?? '').split(',').filter(Boolean));
 const [location,setLocation]=useState('');
 const [selectedProjects,setSelectedProjects]=useState<Set<string>>(()=>new Set());
 const [projectFilterQuery,setProjectFilterQuery]=useState('');
 const [query,setQuery]=useState('');
 const [search,setSearch]=useState<{key:string;matches:HistoryMatches;error?:string}>();
 const [archived,setArchived]=useState(false);
 const [picking,setPicking]=useState(false);
 const [picked,setPicked]=useState(new Set<string>());
 const [busy,setBusy]=useState(false);
 const scope=listing.sessions.filter(s=>!!s.archived===archived);
 const locations=[...new Map(scope.map(s=>[locationKey(s),locationLabel(s)]))];
 const activeLocation=locations.some(([id])=>id===location) ? location : '';
 const locationSessions=activeLocation ? scope.filter(s=>activeLocation===locationKey(s)) : scope;

 const {rootProjectKeys, projectOptions}=useMemo(()=>{
  const byId=new Map(locationSessions.map(s=>[s.id,s]));
  const rootKeys=new Map<string,string>();
  const options=new Map<string,{session:Session;count:number;latest:number}>();
  for (const session of locationSessions) {
   let root=session;
   let parent=byId.get(root.parentId ?? '');
   const seen=new Set([session.id]);
   while (parent && !seen.has(parent.id) && seen.size <= 8) {
    root=parent;seen.add(parent.id);parent=byId.get(parent.parentId ?? '');
   }
   if (parent) root=session;
   const pKey=projectKey(root);
   rootKeys.set(session.id,pKey);
   const updatedAt=Date.parse(session.updated || session.start) || 0;
   const existing=options.get(pKey);
   if (existing) {
    existing.count++;
    if (updatedAt > existing.latest) existing.latest=updatedAt;
   } else {
    options.set(pKey,{session:root,count:1,latest:updatedAt});
   }
  }
  return {rootProjectKeys:rootKeys,projectOptions:options};
 },[locationSessions]);

 const activeProjects=useMemo(()=>{
  const next=new Set<string>();
  for (const key of selectedProjects) {
   if (projectOptions.has(key)) next.add(key);
  }
  return next;
 },[selectedProjects,projectOptions]);

 const projectSessions=activeProjects.size
  ? locationSessions.filter(s=>activeProjects.has(rootProjectKeys.get(s.id) ?? projectKey(s)))
  : locationSessions;
 const availableAgents=groupAgents(projectSessions);
 const selectedAgents=[...availableAgents].filter(([key,group])=>storedAgents.includes(key) || storedAgents.includes(agentKey(group.latest))).map(([key])=>key);
 const term=query.trim();
 const key=agentQuery({q:term},selectedAgents);
 const matches=term && search?.key===key ? search.matches : undefined;
 const searching=!!term && search?.key!==key;
 const searchError=term && search?.key===key ? search.error : undefined;
 const sessions=selectedAgents.length ? projectSessions.filter(s=>selectedAgents.includes(sourceKey(s))) : projectSessions;
 const matchCount=matches ? sessions.filter(s=>Object.hasOwn(matches,s.id)).length : sessions.length;
 const loading=scanning && (!matchCount || searching);
 const selection=picking ? {picked,toggle(id:string){setPicked(current=>{
  const next=new Set(current);
  if (next.has(id)) next.delete(id); else next.add(id);
  return next;
 });},busy} : undefined;

 const sortedProjectOptions=useMemo(()=>{
  const q=projectFilterQuery.trim().toLowerCase();
  const list=[...projectOptions.entries()].sort(([,a],[,b])=>
   b.latest - a.latest || (a.session.project || '未关联项目').localeCompare(b.session.project || '未关联项目','zh-CN')
  );
  if (!q) return list;
  return list.filter(([,item])=>
   (item.session.project || '未关联项目').toLowerCase().includes(q) ||
   projectOrigin(item.session).toLowerCase().includes(q)
  );
 },[projectOptions,projectFilterQuery]);

 const activeProjectLabel=useMemo(()=>{
  if (activeProjects.size === 0) return '全部项目';
  if (activeProjects.size === 1) {
   const onlyKey=[...activeProjects][0];
   return projectOptions.get(onlyKey)?.session.project || '未关联项目';
  }
  return `已选 ${activeProjects.size} 个项目`;
 },[activeProjects,projectOptions]);

 useEffect(()=>{
  if (!term || scanning) return;
  const controller=new AbortController();
  const timer=setTimeout(async ()=>{
   try {
    const matches=await api<HistoryMatches>(`history/search?${key}`,undefined,controller.signal);
    if (!controller.signal.aborted) setSearch({key,matches});
   } catch (error) {
    if (!controller.signal.aborted) setSearch({key,matches:{},error:error instanceof Error ? error.message : '无法搜索会话'});
   }
  },220);
  return ()=>{clearTimeout(timer);controller.abort();};
 },[term,key,scanning,listing.sessions]);
 function resetSelection() { setPicked(new Set());setPicking(false); }
 function selectAgents(agents:string[]) {
  setAgents(agents);
  localStorage.setItem('knooo-history-agent',agents.join(','));
  resetSelection();
 }
 function toggleProject(pKey:string, checked:boolean) {
  setSelectedProjects(current=>{
   const next=new Set(current);
   if (checked) next.add(pKey);
   else next.delete(pKey);
   return next;
  });
  resetSelection();
 }
 function clearProjects() {
  setSelectedProjects(new Set());
  setProjectFilterQuery('');
  resetSelection();
 }
 async function archivePicked() {
  const ids=sessions.filter(s=>picked.has(s.id)).map(s=>s.id);
  if (!ids.length) return;
  setBusy(true);
  try {
   await api('history/archive',{ids,archived:!archived});
   await reload();
   resetSelection();
   onNotice(`已${archived ? '恢复' : '归档'} ${ids.length} 条会话。`);
  } catch (error) { onError(error); }
  finally { setBusy(false); }
 }
 const projectKeyToken=[...activeProjects].sort().join(',');
 return <>
  <div className="history-toolbar">
   <AgentPicker groups={availableAgents} selected={selectedAgents} onChange={selectAgents} disabled={busy}/>
   <div className="history-actions">
    <label className="select"><SquareTerminal size={16}/><select aria-label="运行环境" value={activeLocation} disabled={busy} onChange={e=>{setLocation(e.target.value);resetSelection();}}><option value="">全部环境</option>{locations.map(([id,label])=><option key={id} value={id}>{label}</option>)}</select><ChevronDown size={13}/></label>
    <ReviewDropdown label={activeProjects.size ? `筛选项目，已选 ${activeProjects.size} 个` : '筛选项目'}
     className={`review-project-picker history-project-picker ${activeProjects.size ? 'has-selection' : ''}`}
     trigger={<><Folder size={15}/><span className="history-project-trigger-label">{activeProjectLabel}</span><ChevronDown size={13}/></>}>
     {close=><div className="review-project-options" role="group" aria-label="项目筛选">
      {projectOptions.size > 5 && <div className="history-project-filter-search">
       <Search size={13} aria-hidden="true"/>
       <input value={projectFilterQuery} onChange={e=>setProjectFilterQuery(e.target.value)} placeholder="筛选项目名称或路径…" aria-label="筛选项目列表"/>
       {projectFilterQuery && <button type="button" className="provider-clear-btn" aria-label="清空项目搜索" onClick={()=>setProjectFilterQuery('')}><X size={12}/></button>}
      </div>}
      {activeProjects.size>0 && <button type="button" className="button text-button" onClick={()=>{close();clearProjects();}}>清除项目筛选</button>}
      {sortedProjectOptions.length===0 && <p>{projectFilterQuery.trim() ? '没有匹配的项目' : '当前范围没有项目'}</p>}
      {sortedProjectOptions.map(([pKey,{session,count}])=>
       <label key={pKey} className="review-project-option">
        <input type="checkbox" checked={activeProjects.has(pKey)} onChange={event=>toggleProject(pKey,event.target.checked)}/>
        <span><strong>{session.project || '未关联项目'}</strong><small>{projectOrigin(session)}</small></span>
        <em className="history-project-option-count">{count}</em>
       </label>)}
     </div>}
    </ReviewDropdown>
    <label className="history-search"><Search size={16}/><input type="search" value={query} disabled={busy} aria-label="搜索会话" placeholder="搜索标题、路径或原文" onChange={e=>{setQuery(e.target.value);setPicked(new Set());}}/></label>
    <button className="button secondary" aria-pressed={picking} disabled={busy || (!picking && !matchCount)} onClick={()=>{setPicking(!picking);setPicked(new Set());}}><ListChecks size={16}/>{picking ? '取消选择' : '选择'}</button>
    <button className="button secondary" aria-pressed={archived} disabled={busy} onClick={()=>{setArchived(!archived);setLocation('');clearProjects();}}><Archive size={16}/>{archived ? '返回会话' : '已归档'}</button>
   </div>
  </div>
  <div className="history-status">
   <div className="history-status-summary">
    <span className="muted" role="status">{loading || searching ? '' : searchError ? '搜索失败' : `${matchCount} 条${archived ? '已归档' : ''}会话`}</span>
    {activeProjects.size > 0 && <button type="button" className="button text-button history-clear-projects" onClick={clearProjects}>清除项目筛选</button>}
   </div>
   {picking && <button className="button primary" disabled={busy || !picked.size} onClick={()=>void archivePicked()}>{busy ? <EagleMark flying/> : archived ? <ArchiveRestore size={16}/> : <Archive size={16}/>} {busy ? archived ? '正在恢复…' : '正在归档…' : `${archived ? '恢复' : '归档'}所选（${picked.size}）`}</button>}
  </div>
  {freshness}
  {listing.coverage && <ScanCoverage coverage={listing.coverage} warnings={listing.warnings ?? []}/>}
  {scanNotice}
  {loading ? !scanNotice && <EagleLoading label="正在发现本机会话"/> :
   searching ? <EagleLoading label="正在搜索会话"/> :
   searchError ? <p className="feedback error" role="alert">{searchError}</p> :
   matchCount>0 ? <SessionHistory key={`${archived}:${activeLocation}:${projectKeyToken}:${key}`} sessions={sessions} environments={listing.coverage?.environments} selected={selected} open={open} matches={matches} selection={selection} expandAll={activeProjects.size > 0}/> :
   <Empty icon={<MessagesSquare size={25}/>} title={term ? '没有匹配的会话' : archived ? '没有已归档的会话' : '当前视图没有会话'}>
    <p>{term ? '试试缩短关键字。' : selectedAgents.length || activeLocation || activeProjects.size ? '切换 Agent、项目或运行环境查看其他来源。' : archived ? '归档的会话可以在这里恢复。' : 'Agent 历史会自动出现在这里。'}</p>
   </Empty>}
 </>;
}

function SessionHistory({sessions, environments, selected, open, matches, selection, expandAll=false}: {sessions:Session[]; environments?:ScanEnvironment[]; selected?:string; open:HistoryOpen;matches?:HistoryMatches;selection?:HistorySelection;expandAll?:boolean}) {
 const {groups, children} = useMemo(()=>{
  const byId = new Map(sessions.map(s=>[s.id,s]));
  const visible=new Set<string>();
  if (matches) {
   for (const session of sessions) {
    if (!Object.hasOwn(matches,session.id)) continue;
    let item:Session|undefined=session;
    while (item && !visible.has(item.id)) {
     visible.add(item.id);
     item=byId.get(item.parentId ?? '');
    }
   }
  }
  const children = new Map<string,Session[]>();
  const groups = new Map<string,{origin:Session; latest:Session; roots:Session[]; count:number}>();
  for (const session of sessions) {
   if (matches && !visible.has(session.id)) continue;
   let root = session;
   let parent = byId.get(root.parentId ?? '');
   const seen = new Set([session.id]);
   while (parent && !seen.has(parent.id) && seen.size <= 8) {
    root=parent;seen.add(parent.id);parent=byId.get(parent.parentId ?? '');
   }
   if (parent) root=session; // Keep cycles and excessively deep chains visible at the top.
   if (root!==session) {
    const siblings = children.get(session.parentId!) ?? [];
    siblings.push(session);
    children.set(session.parentId!,siblings);
   }
   const key = projectKey(root);
   const group = groups.get(key) ?? {origin:root,latest:session,roots:[],count:0};
   group.count++;
   if (root===session) group.roots.push(session);
   groups.set(key,group);
  }
  for (const siblings of children.values()) {
   siblings.sort((a,b)=>Date.parse(a.start || a.updated)-Date.parse(b.start || b.updated));
  }
  return {groups,children};
 },[sessions,matches]);
 return <div className="projects">{[...groups].map(([path,group],index)=>
  <HistoryProject key={path} group={group} home={environments?.find(env=>locationKey(env)===locationKey(group.origin))?.home} defaultOpen={!!matches || expandAll || index===0}>
   {group.roots.map(session=><HistoryBranch key={session.id} session={session} childrenById={children} selected={selected} open={open} matches={matches} selection={selection}/>)}
  </HistoryProject>)}</div>;
}

function HistoryProject({group, home, defaultOpen, children}:{
 group:{origin:Session;latest:Session;count:number}; home?:string; defaultOpen:boolean; children:ReactNode;
}) {
 const [expanded,setExpanded] = useState(defaultOpen);
 const {project,projectPath,wsl}=group.origin;
 const title=project || '未关联项目';
 const path=wsl ? homeRelativePath(projectPath,home ?? '') : displayPath(projectPath);
 const location=wsl || locationLabel(group.origin);
 return <section className="project-card history-project">
  <button className="project-head" aria-expanded={expanded} onClick={()=>setExpanded(!expanded)}>
   <span className="tree-chevron" aria-hidden="true"><ChevronRight size={12} strokeWidth={2.2}/></span>
   <ProjectIcon/>
   <span className="history-project-copy"><strong title={title}>{title}</strong><small title={projectOrigin(group.origin)}>{location}{path && ` · ${path}`}</small></span>
   <time className="history-project-time" dateTime={group.latest.updated}>{historyTime(group.latest.updated)}</time>
   <span className="project-count-tag">{group.count} 条会话</span>
  </button>
  {expanded && <div className="history-project-body">{children}</div>}
 </section>;
}

function HistoryBranch({session, childrenById, selected, open, matches, selection, depth=0}:{
 session:Session; childrenById:Map<string,Session[]>; selected?:string; open:HistoryOpen;matches?:HistoryMatches;selection?:HistorySelection;depth?:number;
}) {
 const [expanded,setExpanded] = useState(!!matches);
 const [showSource,setShowSource] = useState(false);
 const sourceId=useId();
 const children = childrenById.get(session.id);
 const match=matches && Object.hasOwn(matches,session.id) ? matches[session.id] : undefined;
 const isChild = depth > 0;
 return <div className={`history-branch ${isChild ? 'is-child' : ''}`}>
  <div className={`history-entry ${selection ? 'picking' : ''} ${children ? 'has-children' : ''}`}>
   {!isChild && <div className="history-tree-gutter">
    {children ? <button type="button" className="history-fold" aria-expanded={expanded} aria-label={`${expanded ? '收起' : '展开'} ${session.title} 的 ${children.length} 条子会话`} onClick={()=>setExpanded(!expanded)}>
     <ChevronRight size={11} strokeWidth={2.3}/>
    </button> : <span className="history-leaf-dot" aria-hidden="true"/>}
   </div>}
   {isChild && children && <div className="history-tree-gutter is-inline">
    <button type="button" className="history-fold" aria-expanded={expanded} aria-label={`${expanded ? '收起' : '展开'} ${session.title} 的 ${children.length} 条子会话`} onClick={()=>setExpanded(!expanded)}>
     <ChevronRight size={11} strokeWidth={2.3}/>
    </button>
   </div>}
   {selection && <input type="checkbox" className="history-check" aria-label={`选择 ${session.title}`} checked={selection.picked.has(session.id)} disabled={selection.busy} onChange={()=>selection.toggle(session.id)}/>}
   <div className={`session-row ${selected===session.id ? 'selected' : ''}`}>
    <span className={`session-icon ${isChild ? 'is-child' : ''}`} aria-hidden="true">{isChild ? <ListTree size={13} strokeWidth={2.1}/> : <MessagesSquare size={14} strokeWidth={2}/>}</span>
    <div className="session-copy">
     <button className="session-open" aria-current={selected===session.id || undefined} title={session.title} onClick={()=>open(session.id,match?.messageId)}>{session.title}</button>
     <div className="session-labels">
      <button className="history-source-toggle" aria-label={`会话来源 ${locationLabel(session)} · ${session.title}`} aria-expanded={showSource} aria-controls={showSource ? sourceId : undefined} onClick={()=>setShowSource(!showSource)}>
       <SquareTerminal size={11.5}/><span>{locationLabel(session)}</span><ChevronDown size={10.5} strokeWidth={1.9}/>
      </button>
      <AgentBadge source={session}/>
      {children && <button type="button" className="history-children-badge" aria-expanded={expanded} onClick={()=>setExpanded(!expanded)}>
       {children.length} 条子会话
      </button>}
     </div>
     {match?.snippet && <small>{match.snippet}</small>}
    </div>
    <div className="session-stats">
     <time dateTime={session.updated}>{historyTime(session.updated)}</time>
     <span>{session.count} 条消息</span>
    </div>
   </div>
  </div>
  {showSource && <div className="history-source-panel session-source" id={sourceId}><SessionPaths session={session}/></div>}
  {expanded && children && <div className="child-session">{children.map(child=><HistoryBranch key={child.id} session={child} childrenById={childrenById} selected={selected} open={open} matches={matches} selection={selection} depth={depth+1}/>)}</div>}
 </div>;
}

function useTranscriptWindow(focus:ReaderFocus, scroller:RefObject<HTMLDivElement | null>) {
 const [snapshot, setSnapshot] = useState<{key:string;page:TranscriptWindow}>();
 const [error, setError] = useState('');
 const [moving, setMoving] = useState(false);
 const [attempt, setAttempt] = useState(0);
 const request = useRef<AbortController | null>(null);
 const moveInProgress = useRef(false);
 const previousScroll = useRef(0);
 const restore = useRef<{id:string;top:number;direction:number} | null>(null);
 const { id, tab, anchor, evidenceVersion } = focus;
 const key = JSON.stringify([id, anchor, evidenceVersion, attempt]);
 const page = snapshot?.key === key ? snapshot.page : undefined;
 useEffect(() => {
  if (tab !== 'raw') return;
  const controller = new AbortController();
  request.current = controller;
  restore.current = null;
  moveInProgress.current = false;
  setMoving(false);
  setError('');
  const params = new URLSearchParams({id});
  if (anchor) params.set('anchor', anchor);
  if (evidenceVersion) params.set('evidenceVersion', evidenceVersion);
  api<TranscriptWindow>(`session/messages?${params}`, undefined, controller.signal)
   .then(next => { if (!controller.signal.aborted) setSnapshot({key,page:next}); })
   .catch(err => { if (!controller.signal.aborted) setError(err.message); });
  return () => { controller.abort(); request.current = null; };
 }, [id, tab, anchor, evidenceVersion, key]);
 useLayoutEffect(() => {
  const element = scroller.current;
  if (tab !== 'raw' || !page || !element) return;
  const location = restore.current;
  restore.current = null;
  if (location) {
   const message = document.getElementById(location.id);
   if (message) {
    element.scrollTop += message.getBoundingClientRect().top - element.getBoundingClientRect().top - location.top;
   } else {
    element.scrollTop = location.direction > 0 ? 0 : element.scrollHeight;
   }
  } else {
   element.scrollTop = 0;
   if (anchor && !page.staleAnchor) document.getElementById(`message-${anchor}`)?.scrollIntoView({block:'nearest'});
  }
  previousScroll.current = element.scrollTop;
 }, [anchor, page, scroller, tab]);
 const count = page?.session.messages?.length ?? 0;
 const hasEarlier = !!page && page.start > 0;
 const hasLater = !!page && page.start + count < page.total;
 async function move(direction:number) {
  const controller = request.current;
  if (!page || !controller || moveInProgress.current || error || (direction < 0 ? !hasEarlier : !hasLater)) return;
  const offset = Math.max(0, page.start + direction * Math.max(1, Math.floor(count / 2)));
  const params = new URLSearchParams({id, offset:String(offset), revision:page.revision});
  moveInProgress.current = true;
  setMoving(true);
  try {
   const next = await api<TranscriptWindow>(`session/messages?${params}`, undefined, controller.signal);
   if (controller.signal.aborted) return;
   const element = scroller.current;
   if (element) {
    const top = element.getBoundingClientRect().top;
    const visible = Array.from(element.querySelectorAll('article.message')).find(message => message.getBoundingClientRect().bottom > top);
    restore.current = {id:visible?.id ?? '', top:visible ? visible.getBoundingClientRect().top - top : 0, direction};
   }
   setSnapshot({key,page:{...next,staleAnchor:page.staleAnchor}});
  } catch (err) {
   if (!controller.signal.aborted) setError(err instanceof Error ? err.message : '无法读取会话原文');
  } finally {
   if (!controller.signal.aborted) {
    moveInProgress.current = false;
    setMoving(false);
   }
  }
 }
 function onScroll() {
  const element = scroller.current;
  if (!element) return;
  const delta = element.scrollTop - previousScroll.current;
  previousScroll.current = element.scrollTop;
  if (delta < 0 && element.scrollTop < 60) void move(-1);
  if (delta > 0 && element.scrollHeight - element.clientHeight - element.scrollTop < 100) void move(1);
 }
 return {page, error, count, hasEarlier, hasLater, moving, move, onScroll, retry:()=>setAttempt(n=>n+1)};
}

function Reader({focus,setFocus,collapsed,close,profile,model,modelPicker,panelGrip,demo,childrenSessions,parent,open}: {
 focus:ReaderFocus;setFocus:(f:ReaderFocus)=>void;collapsed:boolean;close:()=>void;profile?:Profile;model:string;
 modelPicker:(disabled:boolean)=>ReactNode;panelGrip:ReactNode;demo:boolean;childrenSessions:Session[];parent?:Session;
 open:(id:string,anchor?:string)=>void;
}) {
 const [detail,setDetail]=useState<Detail>();
 const [error,setError]=useState('');
 const [busy,setBusy]=useState(false);
 const [saved,setSaved]=useState<string[]>([]);
 const [saving,setSaving]=useState<string>();
 const [confirm,setConfirm]=useState<DistillPlan>();
 const scroller=useRef<HTMLDivElement>(null);
 const transcript = useTranscriptWindow(focus, scroller);
 useEffect(()=>{
  if (focus.tab !== 'topic') return;
  const controller = new AbortController();
  setError('');
  const params = new URLSearchParams({id:focus.id,view:'topics'});
  api<Detail>(`session?${params}`,undefined,controller.signal)
   .then(next=>{if(!controller.signal.aborted) setDetail(next);})
   .catch(err=>{if(!controller.signal.aborted) setError(err.message);});
  return ()=>controller.abort();
 },[focus.id,focus.tab]);
 useEffect(()=>{
  if (focus.tab==='topic' && scroller.current) scroller.current.scrollTop=0;
 },[focus.tab,detail]);
 useEffect(()=>{setConfirm(undefined);},[profile?.id,model]);
 function distillRequest() {
  return {id:focus.id,connectionId:demo ? '' : profile?.id,model:demo ? '' : model.trim()};
 }
 async function preview() {
  setError('');setBusy(true);
  try {setConfirm(await api<DistillPlan>('distill',{...distillRequest(),preview:true}));}
  catch(e){setError((e as Error).message);} finally {setBusy(false);}
 }
 async function generate() {
  setConfirm(undefined);setError('');setBusy(true);
  try { const topics=await api<Topic[]>('distill',{...distillRequest(),confirmation:confirm?.confirmation});setDetail(d=>d ? {...d,topics,generated:true} : d); }
  catch(e){setError((e as Error).message);} finally {setBusy(false);}
 }
 async function save(topic:Topic) {
  setError('');setSaving(topic.title);
  try{await api('notes',{sessionId:focus.id,topic});setSaved(previous=>[...previous,topic.title]);}
  catch(e){setError((e as Error).message);} finally {setSaving(undefined);}
 }
 const raw = transcript.page;
 const isRaw = focus.tab==='raw';
 const session = isRaw ? raw?.session : detail?.session;
 const size = isRaw ? raw?.total ?? 0 : detail?.messageCount ?? 0;
 const issue = isRaw ? transcript.error : error;
 const activeAnchor = raw && !raw.staleAnchor ? focus.anchor : undefined;
 return <aside data-collapsed={collapsed} className="reader" id="session-reader" aria-label="会话阅读器">
 {panelGrip}<div className="reader-top"><span><MessagesSquare size={17}/> 会话阅读器</span><button className="icon-button" onClick={close} aria-label="收起会话阅读器" title="收起会话阅读器"><PanelRightClose size={18}/></button></div>
 {session && <><div className="reader-intro"><div className="result-source"><AgentBadge source={session}/><span>{session.project}</span><span>{locationLabel(session)}</span></div><h2>{session.title}</h2><div className="reader-meta">{size} 条消息 · {formatTime(session.updated)}</div></div><div className="reader-tabs"><button aria-pressed={!isRaw} onClick={()=>setFocus({id:focus.id,tab:'topic'})}><ScanText size={15}/> 主题</button><button aria-pressed={isRaw} onClick={()=>setFocus({id:focus.id,tab:'raw'})}><FileText size={15}/> 原文</button></div></>}
 <div className="reader-body" ref={scroller} data-transcript={isRaw || undefined} onScroll={isRaw ? transcript.onScroll : undefined}>
 {issue && <div className="feedback error"><span role="alert">{issue}</span>{isRaw && <button type="button" className="button secondary" onClick={transcript.retry}>重新加载原文</button>}</div>}
 {!session && !issue && <EagleLoading label={isRaw ? "正在读取原文" : "正在读取会话"}/>}
 {session && <details className="source-coverage session-source" open={isRaw}><summary><Folder size={16}/><strong>会话来源</strong><span>{locationLabel(session)}</span></summary><SessionPaths session={session}/></details>}
 {isRaw ? raw && <>
  {raw.staleAnchor && <p className="feedback error" role="status">引用的消息已变更，可浏览当前原文。</p>}
  {(transcript.hasEarlier || transcript.hasLater) && <div className="reader-window">
   <span className="muted">第 {raw.start+1}–{raw.start+transcript.count} 条</span>
   {transcript.hasEarlier && <button className="button secondary" disabled={transcript.moving || !!issue} onClick={()=>void transcript.move(-1)}>加载上一段</button>}
  </div>}
  {raw.session.messages?.map(m=><article id={`message-${m.id}`} key={m.id} className={`message ${activeAnchor===m.id ? 'highlighted' : ''}`}><div><strong>{m.role==='user' ? '用户' : m.role==='assistant' ? agentName(raw.session) : m.role}</strong><span>{raw.session.agent==='antigravity' ? `步骤 ${m.line}` : `第 ${m.line} 行`} · {formatTime(m.timestamp)}</span></div><p>{m.text}</p></article>)}
  {transcript.hasLater && <div className="reader-window"><button className="button secondary" disabled={transcript.moving || !!issue} onClick={()=>void transcript.move(1)}>{transcript.moving ? '正在读取原文…' : '加载下一段'}</button></div>}
 </> : detail && <>{modelPicker(busy || !!confirm)}<div className="extract-bar"><span className="muted">{detail.generated ? '已保存的主题' : '本地摘录'}</span><button className="button primary" disabled={busy || !!confirm || size===0 || !!profile && (!profile.ready || !model.trim())} onClick={()=>{if(!profile || demo) void generate();else void preview();}}>{busy ? <EagleMark flying/> : <ScanText size={15}/>} {busy ? '正在处理会话…' : detail.generated ? '重新提炼' : '提炼会话'}</button></div>{confirm && <div className="confirm"><p>通过「{profile?.name}」向 <strong>{model}</strong> 发送 {confirm.included} / {confirm.total} 条消息。</p>
 <p>预计输入 {confirm.estimatedInput.toLocaleString()} / {confirm.inputBudget.toLocaleString()} token，输出最多 {(confirm.totalOutputBudget ?? confirm.outputBudget).toLocaleString()} token{confirm.thinkingBudget ? `（正文 ${confirm.outputBudget.toLocaleString()}，思考 ${confirm.thinkingBudget.toLocaleString()}）` : ''}。</p>
 {(confirm.included<confirm.total || confirm.shortened) && <p>超出预算时优先保留近期消息。{confirm.shortened && '最新长消息只发送开头和结尾。'}</p>}
 {profile?.preset==='gateway' && <p>本地网关会按其配置处理请求，可能转发给云模型供应商。</p>}
 <button className="button secondary" onClick={()=>setConfirm(undefined)}>取消</button> <button className="button primary" onClick={()=>void generate()}>发送并提炼</button></div>}{(detail.topics ?? []).map((t,i)=><section className="topic" key={`${t.title}-${i}`}><div className="status-label">{({verified:'已验证',resolved:'已解决',open:'待处理',observed:'原文摘录'} as Record<string,string>)[t.status] ?? t.status}</div><h3>{t.title}</h3>{t.problem && <p>{t.problem}</p>}{t.outcome && <p>{t.outcome}</p>}{t.lesson && <p><strong>可复用经验</strong><br/>{t.lesson}</p>}{t.exercise && <p><strong>学习练习</strong><br/>{t.exercise}</p>}{t.evidenceStale ? <p className="feedback error">原文依据已变更或需要核对，可重新提炼。</p> : <div className="topic-evidence">{(t.evidence ?? []).map((id,j)=><button key={id} className="button secondary" onClick={()=>setFocus({id:focus.id,anchor:id,tab:'raw',evidenceVersion:t.evidenceVersions?.[id]})}>查看依据 {j+1}<ArrowUpRight size={14}/></button>)}</div>}{!t.evidenceStale && t.evidence?.length>0 && <button className="button text-button" disabled={saving!==undefined || saved.includes(t.title)} onClick={()=>void save(t)}>{saving===t.title ? <EagleMark flying/> : saved.includes(t.title) ? <Check size={15}/> : <Plus size={15}/>} {saving===t.title ? '正在保存…' : saved.includes(t.title) ? '已存入知识库' : '存入知识库'}</button>}</section>)}</>}
 {parent && <button className="button secondary" onClick={()=>open(parent.id)}><ArrowLeft size={15}/> 父会话</button>}{childrenSessions.length>0 && <section className="children"><h3>子会话</h3>{childrenSessions.map(s=><button key={s.id} className="evidence-link" onClick={()=>open(s.id)}><span>{s.title}</span><ChevronRight size={15}/></button>)}</section>}</div></aside>;
}

const reportPresets = [{id:'daily',label:'日报'},{id:'weekly',label:'周报'},{id:'monthly',label:'月报'}] as const;
type ReportKind = typeof reportPresets[number]['id'] | 'custom';
type SavedReport = {
 markdownPath?:string;
 resume?:boolean;
 report:WorkReport|null;
 reportRevision:number;
 draft:WorkReport|null;
 draftRevision:number;
};
type ReportView = {kind:ReportKind;range:DateInterval;projectKeyValue:string};
type PendingReportDraft = {draft:WorkReport;revision:number;savedRevision?:number};
const reportInFlight = new Set<string>();
const savingReportDrafts = new Set<string>();
const pendingReportDrafts = new Map<string,PendingReportDraft>();
const reportDraftErrors = new Map<string,string>();
const reportListeners = new Set<(scope:string)=>void>();
let reportView:ReportView | undefined;

function hasLegacyReportCache() {
 try {
  for (let index=0;index<localStorage.length;index++) {
   const key = localStorage.key(index);
   if (key==='knooo-reports-v1:local' || key==='knooo-reports-v1:demo') return true;
  }
 } catch { /* Storage can be blocked by browser settings. */ }
 return false;
}

function warnUnsavedReport(event:BeforeUnloadEvent) {
 event.preventDefault();
 event.returnValue = true;
}
function updatePendingReport(scope:string, pending?:PendingReportDraft) {
 if (pending) pendingReportDrafts.set(scope,pending);
 else pendingReportDrafts.delete(scope);
 if ([...pendingReportDrafts.values()].some(entry=>entry.savedRevision===undefined)) {
  window.addEventListener('beforeunload',warnUnsavedReport);
 } else {
  window.removeEventListener('beforeunload',warnUnsavedReport);
 }
}
function notifyReportListeners(scope:string) {
 for (const listener of reportListeners) listener(scope);
}

const twoDigits = (value:number)=>String(value).padStart(2,'0');
function localTimestamp(date:Date) {
 const offset = -date.getTimezoneOffset();
 return `${dateValue(date)}T${twoDigits(date.getHours())}:${twoDigits(date.getMinutes())}:00${offset<0 ? '-' : '+'}${twoDigits(Math.floor(Math.abs(offset)/60))}:${twoDigits(Math.abs(offset)%60)}`;
}
function Reports({listing,agentGroups,selectedAgents,onAgentsChange,profiles,onOpen,fail}:{
 listing:Listing;agentGroups:AgentGroups;selectedAgents:readonly string[];onAgentsChange:(agents:string[])=>void;profiles:Profile[];
 onOpen:OpenSession;fail:(e:unknown)=>void;
}) {
 const [view,setView] = useState<ReportView>(()=>{
  const today = dateValue(dayStart());
  return reportView ?? {kind:'daily',range:{from:today,to:today},projectKeyValue:''};
 });
 const [showHistory,setShowHistory] = useState(false);
 const [opened,setOpened] = useState<HistoryReport>();
 const [collapsedScope,setCollapsedScope] = useState('');
 const [historyRevision,refreshHistory] = useState(0);
 const {kind,range,projectKeyValue} = view;
 const [projectResult,setProjectResult] = useState<{query:string;projects:ProjectSource[];error?:string}>();
 const [reportResult,setReportResult] = useState<{scope:string;document?:SavedReport;error?:string}>();
 const [legacyCache] = useState(hasLegacyReportCache);
 const [,rerender] = useState(0);
 const [connectionId,setConnectionId] = useState('');
 const connection = profiles.find(profile=>profile.id===connectionId && profile.ready && profile.model);
 const {from,to}=range;
 const end = new Date(`${to}T00:00:00`);
 end.setDate(end.getDate()+1);
 end.setHours(0,0,0,0);
 const projectQuery = agentQuery({from:localTimestamp(new Date(`${from}T00:00:00`)),to:localTimestamp(end)},selectedAgents);
 const currentProjects = projectResult?.query===projectQuery ? projectResult : undefined;
 const selected = currentProjects?.projects.find(item=>projectKey(item)===projectKeyValue);
 const groups = new Map<string,{label:string;projects:ProjectSource[]}>();
 for (const item of currentProjects?.projects ?? []) {
  const key=locationKey(item);
  if (!groups.has(key)) groups.set(key,{label:locationLabel(item),projects:[]});
  groups.get(key)?.projects.push(item);
 }
 const args = new URLSearchParams(projectQuery);
 args.set('kind',kind);
 if (selected) {
  args.set('project',selected.projectPath);
  args.set('location',locationKey(selected));
 }
 // Match the server's saved scope so pending edits follow the report into history.
 args.set('project',args.get('project') ?? '');
 args.set('location',args.get('location') ?? '');
 const agents = args.getAll('agent').sort();
 args.delete('agent');
 agents.forEach(agent=>args.append('agent',agent));
 for (const key of ['from','to']) args.set(key,args.get(key)!.replace(/\+00:00$/,'Z'));
 args.sort();
 const scope = opened ? new URLSearchParams(opened.scope).toString() : (!showHistory && (!projectKeyValue || selected) ? args.toString() : '');
 const busy = reportInFlight.has(scope);
 const saving = savingReportDrafts.has(scope);
 const currentResult = reportResult?.scope===scope ? reportResult : undefined;
 const saved = currentResult?.document;
 const pending = pendingReportDrafts.get(scope);
 const dirty = !!pending && pending.savedRevision===undefined;
 function updateReportView(patch:Partial<ReportView>) {
  reportView = {...view,...patch};
  setView(reportView);
 }
 useEffect(()=>{
  const controller = new AbortController();
  api<{connectionId:string}>('review-settings',undefined,controller.signal).then(({connectionId})=>{
   if (!controller.signal.aborted) setConnectionId(connectionId);
  }).catch(()=>{});
  return ()=>controller.abort();
 },[]);
 useEffect(()=>{
  const controller = new AbortController();
  api<ProjectSource[]>(`report/projects?${projectQuery}`,undefined,controller.signal).then(projects=>{
   if (controller.signal.aborted) return;
   projects.sort((a,b)=>a.project.localeCompare(b.project,'zh-CN') || a.projectPath.localeCompare(b.projectPath));
   setProjectResult({query:projectQuery,projects});
   const currentProject = reportView?.projectKeyValue;
   if (reportView && currentProject && !projects.some(item=>projectKey(item)===currentProject)) {
    reportView = {...reportView,projectKeyValue:''};
    setView(reportView);
   }
  }).catch(err=>{
   if (!controller.signal.aborted) setProjectResult({query:projectQuery,projects:[],error:err instanceof Error ? err.message : String(err)});
  });
  return ()=>controller.abort();
 },[projectQuery,listing]);
 useEffect(()=>{
  if (!scope) return;
  let controller:AbortController | undefined;
  function load(target:string) {
   if (target!==scope) return;
   controller?.abort();
   const request = new AbortController();
   controller = request;
   api<SavedReport>(`report/document?${scope}`,undefined,request.signal).then(document=>{
    if (request.signal.aborted) return;
    const entry = pendingReportDrafts.get(scope);
    if (entry?.savedRevision!==undefined && entry.savedRevision<=document.draftRevision) updatePendingReport(scope);
    setReportResult({scope,document});
   }).catch(err=>{
    if (!request.signal.aborted) setReportResult(current=>({
     scope,document:current?.scope===scope ? current.document : undefined,
     error:err instanceof Error ? err.message : String(err),
    }));
   });
  }
  reportListeners.add(load);
  load(scope);
  return ()=>{
   controller?.abort();
   reportListeners.delete(load);
  };
 },[scope]);
 function selectPreset(next:typeof reportPresets[number]['id']) {
  const today = dayStart();
  const start = next==='weekly' ? dayStart(-((today.getDay()+6)%7)) : next==='monthly' ? new Date(today.getFullYear(),today.getMonth(),1) : today;
  const last = new Date(start);
  if (next==='weekly') last.setDate(start.getDate()+6);
  if (next==='monthly') last.setMonth(start.getMonth()+1,0);
  updateReportView({kind:next,range:{from:dateValue(start),to:dateValue(last)}});
 }
 async function generate(resume=false) {
  if (!scope || reportInFlight.has(scope) || (!opened && !resume && (!currentProjects || currentProjects.error))) return;
  setCollapsedScope('');
  reportInFlight.add(scope);
  rerender(count=>count+1);
  try {
   await api<WorkReport>(`report?${scope}`,{connectionId:connection?.id ?? '',resume});
  } catch(err) {
   fail(err);
  } finally {
   reportInFlight.delete(scope);
   refreshHistory(n=>n+1);
   notifyReportListeners(scope);
  }
 }
 function editDraft(draft:WorkReport) {
  if (!saved || savingReportDrafts.has(scope)) return;
  updatePendingReport(scope,{draft,revision:pending?.savedRevision ?? pending?.revision ?? saved.draftRevision});
  reportDraftErrors.delete(scope);
  rerender(count=>count+1);
 }
 function discardPendingDraft() {
  updatePendingReport(scope);
  reportDraftErrors.delete(scope);
  rerender(count=>count+1);
 }
 async function saveDraft(useGenerated:boolean) {
  if (!saved || savingReportDrafts.has(scope) || (!useGenerated && !pending)) return;
  reportDraftErrors.delete(scope);
  savingReportDrafts.add(scope);
  rerender(count=>count+1);
  try {
   const result = await api<{draftRevision:number}>(`report/document?${scope}`,{
    draft:useGenerated ? null : pending?.draft,
    draftRevision:useGenerated ? saved.draftRevision : pending?.revision,
    reportRevision:saved.reportRevision,
   });
   refreshHistory(n=>n+1);
   if (useGenerated) updatePendingReport(scope);
   else if (pending) updatePendingReport(scope,{...pending,savedRevision:result.draftRevision});
  } catch(err) {
   reportDraftErrors.set(scope,err instanceof Error ? err.message : String(err));
  } finally {
   savingReportDrafts.delete(scope);
   notifyReportListeners(scope);
   rerender(count=>count+1);
  }
 }
 const period = opened ?? range;
 const documentContent = <> {busy && <p role="status" className="visually-hidden">正在提炼报告</p>}
 {currentResult?.error && <p className="feedback error" role="alert">{currentResult.error}
  <button className="button text-button" type="button" onClick={()=>notifyReportListeners(scope)}>重试</button>
 </p>}
 {!busy && scope && !currentResult && <p className="muted" role="status">正在读取已保存的报告…</p>}
 {saved?.report && <ReportDocument key={scope} report={saved.report} draft={pending?.draft ?? saved.draft}
  dirty={dirty} saving={saving} canReplace={!busy && !!saved.draft}
  error={reportDraftErrors.get(scope)} onDraftChange={editDraft}
  onSave={()=>saveDraft(false)} onDiscard={discardPendingDraft} onReplace={()=>saveDraft(true)}
  period={rangeLabel(period)} project={opened?.project ?? selected?.project ?? ''} filename={`knooo-${period.from}-${period.to}.md`}
  onOpen={(id,message,version)=>onOpen(id,version ? message : undefined,'raw',version)}/>}
 {saved?.markdownPath && <p className="report-file-path muted">本机文件 · {saved.markdownPath}</p>}
 {!busy && saved && !saved.report && !saved.resume && <Empty icon={<FileText size={22}/>} title="选择期间后生成报告"><p>可在这里阅读、编辑和导出成稿。</p></Empty>}
 </>;
 const actions = <>  <div className="report-actions">
   <button className="button primary" type="button" onClick={()=>void generate()} disabled={busy || !scope || (!opened && (!currentProjects || !!currentProjects.error || (!!projectKeyValue && !selected)))}>{busy ? <EagleMark flying/> : <FileText size={16}/>} {busy ? '正在提炼报告…' : saved?.report ? '重新生成' : '生成报告'}</button>
   {saved?.resume && <button className="button secondary" type="button" disabled={busy} onClick={()=>void generate(true)}><RefreshCw size={15}/>从断点继续</button>}
   <span className="report-action-period muted">{rangeLabel(period)}</span>
  </div>
  {connection && <p className="report-model-note muted">生成时将期间的工作回顾摘要发送给 {connection.name}。</p>}
  {legacyCache && <p className="report-model-note muted">检测到旧版浏览器缓存，其所属工作区无法确认。请在当前工作区重新生成报告。</p>}
 </>;

 if (showHistory) return <><Heading title="报告历史" action={<button className="button secondary" onClick={()=>{setOpened(undefined);setShowHistory(false);}}><ArrowLeft size={16}/>返回工作报告</button>}/>
  <ReportHistory api={api} revision={historyRevision} opened={opened} openedTitle={pending?.draft.title ?? saved?.draft?.title} onOpen={setOpened}>
   {actions}{documentContent}
  </ReportHistory></>;
 return <><Heading title="工作报告" description="从工作回顾提炼所选期间的成果、发现和下一步。" action={<button className="button secondary" onClick={()=>setShowHistory(true)}><History size={16}/>报告历史</button>}/>
 <section className="settings-box report-box">
  <div className="report-toolbar">
   <div className="review-time">
    <div className="segments" role="group" aria-label="报告类型">{reportPresets.map(({id,label})=><button type="button" key={id} aria-pressed={kind===id} onClick={()=>selectPreset(id)}>{label}</button>)}</div>
    <DateRangePicker range={range} active={kind==='custom'} onChange={next=>updateReportView({kind:next.from===next.to ? 'daily' : 'custom',range:next})}/>
   </div>
   <label className="select report-project"><Folder size={16}/><select aria-label="报告项目" title={selected?.projectPath ?? '全部项目'} value={selected ? projectKeyValue : ''} disabled={!groups.size} onChange={event=>updateReportView({projectKeyValue:event.target.value})}>
    <option value="">{!currentProjects ? '正在读取项目…' : currentProjects.error ? '项目读取失败' : groups.size ? '全部项目' : '期间无项目'}</option>
    {[...groups].sort((a,b)=>a[1].label.localeCompare(b[1].label)).map(([key,group])=><optgroup key={key} label={group.label}>
     {group.projects.map(item=><option key={projectKey(item)} value={projectKey(item)}>{item.project} · {displayPath(item.projectPath)}</option>)}
    </optgroup>)}
   </select><ChevronDown size={13}/></label>
  </div>
  <AgentPicker groups={agentGroups} selected={selectedAgents} onChange={onAgentsChange}/>
  {currentProjects?.error && <p className="feedback error" role="alert">{currentProjects.error}</p>}
  {actions}
 </section>
 {saved?.report ? <ReportEntry key={scope} title={pending?.draft.title || saved.draft?.title || saved.report.title} kind={kind}
  subtitle={`${rangeLabel(range)} · ${selected?.project || '全部项目'}`} expanded={collapsedScope!==scope}
  onToggle={()=>setCollapsedScope(collapsedScope===scope ? '' : scope)}>{documentContent}</ReportEntry> : documentContent}
 </>;
}

import {createRoot} from 'react-dom/client';
createRoot(document.getElementById('root')!).render(<App/>);
