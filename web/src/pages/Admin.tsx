import { useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { fmtBytes } from '../format'
import { Modal } from '../Modal'
import { Link } from '@tanstack/react-router'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Activity, AlertTriangle, ArrowLeft, ArrowRightLeft, CheckCircle2, ChevronDown, ChevronRight, CircleAlert, Clock, Copy, Database, Download, ExternalLink, FileX2, Film, Folder, FolderOpen, FolderX, GitMerge, HardDrive, KeyRound, LayoutDashboard, Library as LibraryIcon, ListTodo, Loader2, Plus, QrCode, RefreshCw, Save, ScanLine, Search, Settings, ShieldCheck, Tag as TagIcon, Tags as TagsIcon, Trash2, UserCircle, Users, XCircle } from 'lucide-react'
import {
  api,
  type Job,
  type Library,
  type Person,
  type Routing,
  type ScrapeSource,
  type Tag,
  type WorkList,
} from '../api'

type Tab = 'overview' | 'libraries' | 'unmatched' | 'duplicates' | 'invalid' | 'organize' | 'people' | 'tags' | 'jobs' | 'scrape' | 'account' | 'settings' | 'logs'
type Icon = React.ComponentType<{ className?: string }>

const TABS: { key: Tab; label: string }[] = [
  { key: 'overview', label: '概览' },
  { key: 'libraries', label: '媒体库' },
  { key: 'unmatched', label: '未匹配' },
  { key: 'duplicates', label: '重复媒体' },
  { key: 'organize', label: '整理' },
  { key: 'people', label: '演员' },
  { key: 'tags', label: '标签' },
  { key: 'jobs', label: '任务中心' },
  { key: 'scrape', label: '刮削源' },
  { key: 'account', label: '115 账号' },
]

const NAV: { label: string; items: { key: Tab; label: string; icon: Icon }[] }[] = [
  { label: '总览', items: [{ key: 'overview', label: '仪表盘', icon: LayoutDashboard }] },
  {
    label: '内容',
    items: [
      { key: 'libraries', label: '媒体库', icon: LibraryIcon },
      { key: 'unmatched', label: '未匹配', icon: CircleAlert },
      { key: 'duplicates', label: '重复媒体', icon: Copy },
      { key: 'organize', label: '整理', icon: FolderOpen },
      { key: 'invalid', label: '无效媒体', icon: FileX2 },
      { key: 'people', label: '演员', icon: Users },
      { key: 'tags', label: '标签', icon: TagsIcon },
    ],
  },
  {
    label: '任务与刮削',
    items: [
      { key: 'jobs', label: '任务中心', icon: ListTodo },
      { key: 'scrape', label: '刮削源', icon: Database },
    ],
  },
  { label: '系统', items: [{ key: 'account', label: '115 账号', icon: UserCircle }, { key: 'settings', label: '系统设置', icon: Settings }, { key: 'logs', label: '日志', icon: FileX2 }] },
]

const panel = 'rounded-xl border border-white/[0.06] bg-surface'
const btn =
  'inline-flex h-9 items-center justify-center gap-1.5 rounded-full border border-white/10 px-3.5 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg disabled:opacity-40'
const btnPrimary =
  'inline-flex h-9 items-center justify-center gap-1.5 rounded-full bg-accent px-4 text-xs font-medium text-white transition-colors hover:bg-accent/85 disabled:opacity-40'
const input =
  'h-9 rounded-lg border border-white/10 bg-bg px-2.5 text-sm text-fg outline-none transition-colors placeholder:text-dim focus:border-white/30'

function isTab(v: string | null): v is Tab {
  return TABS.some((t) => t.key === v)
}

export default function AdminPage() {
  const [tab, setTabState] = useState<Tab>(() => {
    const raw = new URLSearchParams(window.location.search).get('tab')
    return isTab(raw) ? raw : 'overview'
  })
  const setTab = (key: Tab) => {
    setTabState(key)
    const url = new URL(window.location.href)
    url.searchParams.set('tab', key)
    window.history.replaceState(null, '', url)
  }
  return (
    <div className="flex flex-col gap-5 md:flex-row md:gap-7">
      <aside className="shrink-0 md:w-52">
        <div className="md:sticky md:top-24">
          <div className="mb-4 flex items-center justify-between gap-2">
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-[0.2em] text-dim">Vela Admin</div>
              <h1 className="mt-0.5 text-xl font-bold">管理控制台</h1>
            </div>
            <Link to="/" className="flex h-8 w-8 items-center justify-center rounded-full border border-white/10 text-muted hover:text-fg md:hidden" aria-label="返回首页">
              <ArrowLeft className="h-4 w-4" />
            </Link>
          </div>
          <nav className="hidden flex-col gap-5 md:flex">
            {NAV.map((group) => (
              <div key={group.label}>
                <div className="mb-1.5 px-3 text-[10px] font-semibold uppercase tracking-[0.16em] text-dim">{group.label}</div>
                <div className="space-y-0.5">
                  {group.items.map((it) => {
                    const Svg = it.icon
                    const active = tab === it.key
                    return (
                      <button
                        key={it.key}
                        type="button"
                        onClick={() => setTab(it.key)}
                        className={`flex h-9 w-full items-center gap-2.5 rounded-lg px-3 text-[13px] transition-colors ${
                          active ? 'bg-white/[0.08] font-medium text-fg' : 'text-muted hover:bg-white/[0.04] hover:text-fg'
                        }`}
                      >
                        <Svg className={`h-4 w-4 ${active ? 'text-accent' : ''}`} />
                        {it.label}
                      </button>
                    )
                  })}
                </div>
              </div>
            ))}
            <div className="border-t border-white/[0.06] pt-4">
              <a href="/settings/playback" className="flex h-9 items-center gap-2.5 rounded-lg px-3 text-[13px] text-muted hover:bg-white/[0.04] hover:text-fg">
                <Settings className="h-4 w-4" /> 播放设置 <ExternalLink className="ml-auto h-3 w-3 opacity-50" />
              </a>
              <Link to="/" className="flex h-9 items-center gap-2.5 rounded-lg px-3 text-[13px] text-muted hover:bg-white/[0.04] hover:text-fg">
                <ArrowLeft className="h-4 w-4" /> 返回浏览站
              </Link>
            </div>
          </nav>
          <div className="no-scrollbar flex gap-1.5 overflow-x-auto pb-1 md:hidden">
            {TABS.map((t) => (
              <button
                key={t.key}
                type="button"
                onClick={() => setTab(t.key)}
                className={`shrink-0 rounded-full px-3.5 py-1.5 text-xs transition-colors ${
                  tab === t.key ? 'bg-fg text-bg' : 'border border-white/10 text-muted'
                }`}
              >
                {t.label}
              </button>
            ))}
            <a href="/settings/playback" className="shrink-0 rounded-full border border-white/10 px-3.5 py-1.5 text-xs text-muted">
              播放设置
            </a>
          </div>
        </div>
      </aside>

      <section className="min-w-0 flex-1">
        {tab === 'overview' ? <OverviewTab onNavigate={setTab} /> : null}
        {tab === 'libraries' ? <LibrariesTab /> : null}
        {tab === 'unmatched' ? <UnmatchedTab /> : null}
        {tab === 'duplicates' ? <DuplicatesTab /> : null}
        {tab === 'organize' ? <OrganizeTab /> : null}
        {tab === 'settings' ? <SettingsTab /> : null}
        {tab === 'logs' ? <LogsTab /> : null}
        {tab === 'invalid' ? <InvalidMediaTab /> : null}
        {tab === 'people' ? <PeopleTab /> : null}
        {tab === 'tags' ? <TagsTab /> : null}
        {tab === 'jobs' ? <JobsTab /> : null}
        {tab === 'scrape' ? <ScrapeTab /> : null}
        {tab === 'account' ? <AccountTab /> : null}
      </section>
    </div>
  )
}

function PageHead({ title, desc, actions }: { title: string; desc?: string; actions?: ReactNode }) {
  return (
    <div className="mb-5 flex flex-wrap items-start gap-3">
      <div className="min-w-0 flex-1">
        <h2 className="text-2xl font-bold tracking-tight">{title}</h2>
        {desc ? <p className="mt-1 text-xs leading-relaxed text-muted">{desc}</p> : null}
      </div>
      {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
    </div>
  )
}

function Notice({ text }: { text: string }) {
  if (!text) return null
  return <div className="mb-4 rounded-lg border border-white/10 bg-surface px-3 py-2 text-xs text-muted">{text}</div>
}

function LoadingBox({ label = '加载中…' }: { label?: string }) {
  return (
    <div className={`${panel} flex items-center justify-center gap-2 px-4 py-10 text-sm text-muted`}>
      <Loader2 className="h-4 w-4 animate-spin" /> {label}
    </div>
  )
}

function ErrorBox({ error }: { error: unknown }) {
  return (
    <div className="rounded-xl border border-red-500/25 bg-red-500/[0.06] px-4 py-3 text-xs text-red-300">
      加载失败：{(error as Error)?.message ?? String(error)}
    </div>
  )
}

function EmptyHint({ children }: { children: ReactNode }) {
  return <div className={`${panel} px-4 py-10 text-center text-sm text-muted`}>{children}</div>
}

function progressPct(part: number, total: number): number {
  if (!total || total <= 0) return 0
  return Math.max(0, Math.min(100, Math.round((part / total) * 100)))
}

function fmtSec(sec?: number): string {
  if (!sec) return '0s'
  if (sec >= 3600) return `${+(sec / 3600).toFixed(1)}h`
  if (sec >= 60) return `${+(sec / 60).toFixed(1)}m`
  return `${sec}s`
}

// ─────────────────────────── 概览 ───────────────────────────

function OverviewTab({ onNavigate }: { onNavigate: (t: Tab) => void }) {
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const jobs = useQuery({
    queryKey: ['jobs'],
    queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'),
    refetchInterval: 5000,
  })
  const works = useQuery({ queryKey: ['works', 'overview-count'], queryFn: () => api<{ total: number }>('/api/works?limit=1') })
  const libraries = libs.data?.items ?? []
  const jobList = jobs.data?.items ?? []
  const totalVideos = libraries.reduce((n, l) => n + l.video_count, 0)
  const matched = libraries.reduce((n, l) => n + l.matched_count, 0)
  const unmatched = libraries.reduce((n, l) => n + l.unmatched_count, 0)
  const running = jobList.filter((j) => j.status === 'running')
  const failed = jobList.filter((j) => j.status === 'failed')

  return (
    <div>
      <PageHead title="仪表盘" desc="媒体库、任务与 115 账号的运行概况。所有写操作都在对应页面手动触发。" />
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard icon={Film} label="作品总数" value={works.data ? works.data.total.toLocaleString('zh-CN') : '—'} sub={`${totalVideos.toLocaleString('zh-CN')} 个视频文件`} />
        <StatCard icon={LibraryIcon} label="媒体库" value={String(libraries.length)} sub={`${libraries.filter((l) => l.source === '115').length} 个 115 · ${libraries.filter((l) => l.source === 'local').length} 个本地`} />
        <StatCard icon={ShieldCheck} label="匹配率" value={totalVideos > 0 ? `${progressPct(matched, totalVideos)}%` : '—'} sub={`${matched.toLocaleString('zh-CN')} 已匹配 · ${unmatched.toLocaleString('zh-CN')} 待处理`} bar={progressPct(matched, totalVideos)} />
        <StatCard icon={Activity} label="任务" value={`${running.length} 运行中`} sub={`最近 ${jobList.length} 条 · ${failed.length} 条失败`} tone={running.length > 0 ? 'accent' : 'normal'} />
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-[1.45fr_1fr]">
        <div className={`${panel} p-4`}>
          <div className="mb-3 flex items-center gap-2">
            <h3 className="text-sm font-semibold">媒体库</h3>
            <span className="text-xs text-dim">{libraries.length} 个</span>
            <button type="button" onClick={() => onNavigate('libraries')} className={`${btn} ml-auto h-8`}>
              管理媒体库 <ChevronRight className="h-3.5 w-3.5" />
            </button>
          </div>
          {libs.isLoading ? <LoadingBox /> : libs.error ? <ErrorBox error={libs.error} /> : (
            <div className="space-y-1">
              {libraries.map((l) => {
                const p = progressPct(l.matched_count, l.video_count)
                return (
                  <div key={l.id} className="flex items-center gap-3 rounded-lg px-2 py-2 hover:bg-white/[0.03]">
                    <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-white/[0.05] text-muted">
                      <LibraryIcon className="h-4 w-4" />
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <Link to="/library/$libraryId" params={{ libraryId: String(l.id) }} className="truncate text-sm font-medium hover:text-white">
                          {l.name}
                        </Link>
                        <span className="rounded bg-white/[0.06] px-1.5 text-[10px] uppercase text-muted">{l.source}</span>
                        <span className="text-[11px] text-dim">{l.kind}</span>
                      </div>
                      <div className="mt-1 flex items-center gap-2">
                        <div className="h-1 max-w-40 flex-1 overflow-hidden rounded-full bg-white/10">
                          <div className="h-full rounded-full bg-accent" style={{ width: `${p}%` }} />
                        </div>
                        <span className="text-[11px] text-dim">{p}%</span>
                      </div>
                    </div>
                    <div className="hidden shrink-0 text-right text-[11px] text-muted sm:block">
                      <div>{l.video_count.toLocaleString('zh-CN')} 视频</div>
                      <div className="text-dim">{l.unmatched_count} 未匹配</div>
                    </div>
                  </div>
                )
              })}
              {libraries.length === 0 ? <div className="py-6 text-center text-xs text-muted">还没有媒体库，去「媒体库」新增一个。</div> : null}
            </div>
          )}
        </div>

        <div className="space-y-4">
          <div className={`${panel} p-4`}>
            <div className="mb-2 flex items-center gap-2">
              <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-white/[0.05] text-muted"><UserCircle className="h-4 w-4" /></span>
              <div className="min-w-0">
                <div className="text-sm font-semibold">115 账号</div>
                <div className="mt-0.5 text-xs text-muted">连接状态、容量、扫码登录与系统工具</div>
              </div>
            </div>
            <div className="mt-3 flex flex-wrap items-center gap-2 text-[11px] text-dim">
              <span className="rounded-md bg-bg/60 px-2 py-1">查看连接状态</span>
              <span className="rounded-md bg-bg/60 px-2 py-1">扫码更新 Cookie</span>
              <span className="rounded-md bg-bg/60 px-2 py-1">备份 / 证书 / 清理</span>
            </div>
            <div className="mt-3 flex items-center gap-2">
              <button type="button" onClick={() => onNavigate('account')} className={`${btn} h-8`}>
                打开 115 账号 <ChevronRight className="h-3.5 w-3.5" />
              </button>
              <a href="/settings/playback" className={`${btn} h-8`}>
                <Settings className="h-3.5 w-3.5" /> 播放设置
              </a>
            </div>
          </div>

          <div className={`${panel} p-4`}>
            <div className="mb-3 flex items-center gap-2">
              <h3 className="text-sm font-semibold">最近任务</h3>
              <button type="button" onClick={() => onNavigate('jobs')} className={`${btn} ml-auto h-8`}>
                全部任务 <ChevronRight className="h-3.5 w-3.5" />
              </button>
            </div>
            {jobs.isLoading ? <div className="text-xs text-muted">加载中…</div> : jobList.length ? (
              <div className="space-y-1">
                {jobList.slice(0, 6).map((j) => (
                  <JobMini key={j.id} job={j} libraries={libraries} />
                ))}
              </div>
            ) : (
              <div className="text-xs text-muted">还没有任务。</div>
            )}
          </div>
        </div>
      </div>

      <div className="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <QuickTile icon={CircleAlert} label="未匹配文件" value={unmatched.toLocaleString('zh-CN')} onClick={() => onNavigate('unmatched')} />
        <QuickTile icon={Database} label="刮削源" value={`${libraries.length ? '路由/冷却' : '配置'}`} onClick={() => onNavigate('scrape')} />
        <QuickTile icon={Users} label="演员库" value="合并 / Gfriends" onClick={() => onNavigate('people')} />
        <QuickTile icon={TagIcon} label="标签" value="浏览 / 跳转" onClick={() => onNavigate('tags')} />
      </div>
    </div>
  )
}

function StatCard({ icon: Icon, label, value, sub, bar, tone }: { icon: Icon; label: string; value: string; sub?: string; bar?: number; tone?: 'accent' | 'normal' }) {
  return (
    <div className={`${panel} p-4`}>
      <div className="flex items-center gap-1.5 text-xs text-muted">
        <Icon className={`h-3.5 w-3.5 ${tone === 'accent' ? 'text-accent' : ''}`} />
        {label}
      </div>
      <div className="mt-1.5 truncate text-xl font-bold md:text-2xl">{value}</div>
      {typeof bar === 'number' ? (
        <div className="mt-2 h-1 overflow-hidden rounded-full bg-white/10">
          <div className="h-full rounded-full bg-accent" style={{ width: `${bar}%` }} />
        </div>
      ) : null}
      {sub ? <div className="mt-1 truncate text-[11px] text-dim">{sub}</div> : null}
    </div>
  )
}

function QuickTile({ icon: Icon, label, value, onClick }: { icon: Icon; label: string; value: string; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className={`${panel} flex items-center gap-3 p-3.5 text-left transition-colors hover:border-white/20`}>
      <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-white/[0.05] text-muted"><Icon className="h-4 w-4" /></span>
      <span className="min-w-0">
        <span className="block truncate text-[13px] font-medium">{label}</span>
        <span className="block truncate text-[11px] text-dim">{value}</span>
      </span>
    </button>
  )
}

function jobStatus(status: string): { label: string; cls: string; Icon: Icon; spin?: boolean } {
  switch (status) {
    case 'running':
      return { label: '进行中', cls: 'text-sky-300 bg-sky-500/10', Icon: Loader2, spin: true }
    case 'done':
      return { label: '完成', cls: 'text-emerald-300 bg-emerald-500/10', Icon: CheckCircle2 }
    case 'failed':
      return { label: '失败', cls: 'text-red-300 bg-red-500/10', Icon: XCircle }
    case 'interrupted':
      return { label: '已中断', cls: 'text-amber-300 bg-amber-500/10', Icon: AlertTriangle }
    case 'queued':
      return { label: '排队中', cls: 'text-muted bg-white/[0.06]', Icon: Clock }
    default:
      return { label: status, cls: 'text-muted bg-white/[0.06]', Icon: Clock }
  }
}

function jobTitle(j: Job, libraries: Library[]): string {
  const type = j.type === 'scan' ? '扫描' : j.type === 'scrape' ? '刮削' : j.type
  const lib = j.library_id ? libraries.find((l) => l.id === j.library_id) : undefined
  return `${type}${lib ? ` · ${lib.name}` : ''}`
}

function jobSummary(j: Job): string {
  if (j.error) return j.error
  const d = j.detail
  if (!d || typeof d !== 'object') return ''
  const o = d as Record<string, unknown>
  if (typeof o.phase === 'string') {
    if (typeof o.done === 'number' && typeof o.total === 'number') return `阶段 ${o.phase} · ${o.done}/${o.total}`
    return `阶段 ${o.phase}`
  }
  const pairs: [string, string][] = [
    ['new', '新增'], ['changed', '变更'], ['vanished', '移除'], ['matched', '匹配'], ['unmatched', '未匹配'],
    ['probe_failed', '探测失败'], ['probe_risk', '探测风控'], ['ok', '成功'], ['not_found', '未找到'],
    ['skipped', '跳过'], ['failed', '失败'],
  ]
  const parts: string[] = []
  for (const [k, label] of pairs) {
    if (typeof o[k] === 'number') parts.push(`${label} ${o[k]}`)
  }
  return parts.join(' · ') || JSON.stringify(o).slice(0, 140)
}

function JobMini({ job, libraries }: { job: Job; libraries: Library[] }) {
  const meta = jobStatus(job.status)
  const Svg = meta.Icon
  return (
    <div className="flex items-center gap-2.5 rounded-lg px-2 py-1.5 text-xs hover:bg-white/[0.03]">
      <Svg className={`h-3.5 w-3.5 shrink-0 ${meta.spin ? 'animate-spin' : ''} ${meta.cls.split(' ')[0]}`} />
      <span className="min-w-0 flex-1 truncate">
        <span className="text-dim">#{job.id}</span> {jobTitle(job, libraries)}
      </span>
      <span className="shrink-0 text-dim">{Math.round((job.progress || 0) * 100)}%</span>
    </div>
  )
}

// ─────────────────────────── 媒体库 ───────────────────────────

const KIND_LABELS: Record<string, string> = {
  jav: 'JAV 有码',
  jav_western: 'JAV 欧美',
  jav_fc2: 'FC2',
  mixed: '混合',
  movie: '电影',
  series: '剧集',
}

const libraryKinds = Object.keys(KIND_LABELS)
const REGION_OPTIONS: [string, string][] = [['', '未设置'], ['jp', '日本'], ['kr', '韩国'], ['cn', '国产'], ['west', '欧美'], ['other', '其他']]

function LibrariesTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const [showCreate, setShowCreate] = useState(false)
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const jobs = useQuery({ queryKey: ['jobs'], queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'), refetchInterval: 4000 })
  const libraries = libs.data?.items ?? []
  const runningScanLibs = useMemo(
    () => new Set((jobs.data?.items ?? []).filter((j) => j.type === 'scan' && j.status === 'running' && j.library_id).map((j) => j.library_id!)),
    [jobs.data],
  )
  const scan = async (l: Library) => {
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${l.id}/scan`, { method: 'POST' })
      setMsg(`已启动「${l.name}」扫描任务 #${res.job_id}（进度看任务中心）`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('扫描失败：' + (e as Error).message)
    }
  }
  return (
    <div>
      <PageHead
        title="媒体库"
        desc="管理 115 与本地媒体库。扫描只在你点「扫描」或设定的定时到点时执行，不自动监听本地目录。"
        actions={
          <button type="button" onClick={() => setShowCreate((v) => !v)} className={showCreate ? btn : btnPrimary}>
            {showCreate ? '取消新增' : <><Plus className="h-3.5 w-3.5" /> 新增媒体库</>}
          </button>
        }
      />
      <Notice text={msg} />
      {showCreate ? <CreateLibraryForm onCreated={(m) => { setMsg(m); setShowCreate(false); qc.invalidateQueries({ queryKey: ['libraries'] }) }} /> : null}
      {libs.isLoading ? <LoadingBox /> : libs.error ? <ErrorBox error={libs.error} /> : libraries.length === 0 ? (
        <EmptyHint>还没有媒体库，点右上角「新增媒体库」。</EmptyHint>
      ) : (
        <div className="grid gap-3 xl:grid-cols-2">
          {libraries.map((l) => (
            <LibraryCard key={l.id} l={l} scanning={runningScanLibs.has(l.id)} onScan={() => scan(l)} onMsg={setMsg} />
          ))}
        </div>
      )}
    </div>
  )
}

function CreateLibraryForm({ onCreated }: { onCreated: (msg: string) => void }) {
  const [name, setName] = useState('')
  const [kind, setKind] = useState('jav')
  const [source, setSource] = useState<'115' | 'local'>('115')
  const [rootCid, setRootCid] = useState('')
  const [rootPath, setRootPath] = useState('')
  const [interval, setInterval] = useState('0')
  const [region, setRegion] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const submit = async () => {
    setErr('')
    if (!name.trim()) return setErr('填库名称')
    if (source === '115' && !rootCid.trim()) return setErr('115 库需要 root_cid')
    if (source === 'local' && !rootPath.trim()) return setErr('本地库需要 root_path（服务器上的绝对路径）')
    const minutes = Number(interval)
    if (!Number.isFinite(minutes) || minutes < 0) return setErr('定时扫描间隔必须是非负数字（0 = 关闭）')
    const body: Record<string, unknown> = {
      name: name.trim(),
      kind,
      source,
      scan_settings: { scan_interval_minutes: Math.floor(minutes) },
      region,
    }
    if (source === '115') body.root_cid = rootCid.trim()
    else body.root_path = rootPath.trim()
    setBusy(true)
    try {
      const created = await api<Library>('/api/libraries', { method: 'POST', body: JSON.stringify(body) })
      onCreated(`已创建媒体库「${created.name}」#${created.id}；可点「扫描」开始入库`)
    } catch (e) {
      setErr('创建失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className={`${panel} mb-4 p-4`}>
      <div className="mb-3 text-sm font-semibold">新增媒体库</div>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <label className="block text-xs text-muted">名称
          <input value={name} onChange={(e) => setName(e.target.value)} className={`${input} mt-1 w-full`} placeholder="例如 J 或 P/new" />
        </label>
        <label className="block text-xs text-muted">类型
          <select value={kind} onChange={(e) => setKind(e.target.value)} className={`${input} mt-1 w-full`}>
            {libraryKinds.map((k) => <option key={k} value={k}>{KIND_LABELS[k]}（{k}）</option>)}
          </select>
        </label>
        <label className="block text-xs text-muted">来源
          <select value={source} onChange={(e) => setSource(e.target.value as '115' | 'local')} className={`${input} mt-1 w-full`}>
            <option value="115">115 网盘</option>
            <option value="local">本地目录（含 NAS/PVR 挂载）</option>
          </select>
        </label>
        <label className="block text-xs text-muted">定时扫描（分钟，0=关）
          <input value={interval} onChange={(e) => setInterval(e.target.value)} inputMode="numeric" className={`${input} mt-1 w-full`} />
        </label>
        <label className="block text-xs text-muted">内容产地（库内作品默认产地）
          <select value={region} onChange={(e) => setRegion(e.target.value)} className={`${input} mt-1 w-full`}>
            {REGION_OPTIONS.map(([v, label]) => <option key={v} value={v}>{label}</option>)}
          </select>
        </label>
        {source === '115' ? (
          <label className="block text-xs text-muted sm:col-span-2 lg:col-span-3">115 根目录 CID
            <input value={rootCid} onChange={(e) => setRootCid(e.target.value)} className={`${input} mt-1 w-full font-mono`} placeholder="例如 3368614887171294840" />
          </label>
        ) : (
          <label className="block text-xs text-muted sm:col-span-2 lg:col-span-3">本地根目录（服务器路径）
            <input value={rootPath} onChange={(e) => setRootPath(e.target.value)} className={`${input} mt-1 w-full font-mono`} placeholder="/Volumes/Media/PVR 或 D:\\Media\\Movies" />
          </label>
        )}
        <div className="flex items-end">
          <button type="button" onClick={submit} disabled={busy} className={`${btnPrimary} w-full`}>
            {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Plus className="h-3.5 w-3.5" />} 创建
          </button>
        </div>
      </div>
      {err ? <div className="mt-2 text-xs text-red-400">{err}</div> : null}
    </div>
  )
}

function LibraryCard({ l, scanning, onScan, onMsg }: { l: Library; scanning: boolean; onScan: () => void; onMsg: (m: string) => void }) {
  const qc = useQueryClient()
  const cfg = (l.scan_settings ?? {}) as { scan_interval_minutes?: number }
  const [intervalMin, setIntervalMin] = useState(String(cfg.scan_interval_minutes ?? 0))
  const [region, setRegion] = useState(l.region ?? '')
  const [saving, setSaving] = useState(false)
  const pct = progressPct(l.matched_count, l.video_count)
  const save = async () => {
    const n = Number(intervalMin)
    if (!Number.isFinite(n) || n < 0) {
      onMsg('定时扫描间隔必须是非负数字（分钟）')
      return
    }
    setSaving(true)
    try {
      await api(`/api/libraries/${l.id}`, {
        method: 'PATCH',
        body: JSON.stringify({ scan_settings: { scan_interval_minutes: Math.floor(n) }, region }),
      })
      await qc.invalidateQueries({ queryKey: ['libraries'] })
      onMsg(`已保存「${l.name}」的扫描设置`)
    } catch (e) {
      onMsg('保存失败：' + (e as Error).message)
    } finally {
      setSaving(false)
    }
  }
  return (
    <div className={`${panel} p-4`}>
      <div className="flex items-start gap-3">
        <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-white/[0.05] text-muted"><LibraryIcon className="h-4 w-4" /></span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="truncate text-sm font-semibold">{l.name}</span>
            <span className="text-[11px] text-dim">#{l.id}</span>
            <span className="rounded bg-white/[0.06] px-1.5 py-0.5 text-[10px] uppercase text-muted">{l.source}</span>
            <span className="rounded bg-white/[0.06] px-1.5 py-0.5 text-[10px] text-muted">{KIND_LABELS[l.kind] ?? l.kind}</span>
          </div>
          <div className="mt-1 truncate font-mono text-[11px] text-dim" title={l.root_path || l.root_cid}>
            {l.root_path || (l.root_cid ? `cid ${l.root_cid}` : '—')}
          </div>
        </div>
        <Link to="/library/$libraryId" params={{ libraryId: String(l.id) }} className={`${btn} h-8 shrink-0 px-3`}>
          打开 <ExternalLink className="h-3 w-3" />
        </Link>
      </div>

      <div className="mt-3 grid grid-cols-3 gap-2 rounded-lg bg-bg/60 p-2.5 text-center">
        <div><div className="text-base font-semibold">{l.video_count.toLocaleString('zh-CN')}</div><div className="text-[10px] text-dim">视频</div></div>
        <div><div className="text-base font-semibold">{l.matched_count.toLocaleString('zh-CN')}</div><div className="text-[10px] text-dim">已匹配</div></div>
        <div><div className={`text-base font-semibold ${l.unmatched_count > 0 ? 'text-amber-300' : ''}`}>{l.unmatched_count.toLocaleString('zh-CN')}</div><div className="text-[10px] text-dim">未匹配</div></div>
      </div>
      <div className="mt-2.5 flex items-center gap-2">
        <div className="h-1 flex-1 overflow-hidden rounded-full bg-white/10"><div className="h-full rounded-full bg-accent" style={{ width: `${pct}%` }} /></div>
        <span className="text-[11px] text-dim">{pct}%</span>
      </div>

      <div className="mt-3 flex flex-wrap items-center gap-2">
        <label className="flex items-center gap-1.5 text-xs text-muted" title="每隔多少分钟自动扫描一次（0 = 关闭）">
          定时
          <input value={intervalMin} onChange={(e) => setIntervalMin(e.target.value)} inputMode="numeric" className="h-8 w-14 rounded-lg border border-white/10 bg-bg px-2 text-right text-xs outline-none focus:border-white/30" />
          分钟
        </label>
        <label className="flex items-center gap-1.5 text-xs text-muted" title="库内新入库作品的默认内容产地（欧美/国产/日本…）">
          产地
          <select value={region} onChange={(e) => setRegion(e.target.value)} className="h-8 rounded-lg border border-white/10 bg-bg px-2 text-xs outline-none focus:border-white/30">
            {REGION_OPTIONS.map(([v, label]) => <option key={v} value={v}>{label}</option>)}
          </select>
        </label>
        <button type="button" onClick={save} disabled={saving} className={`${btn} h-8`}>
          {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Save className="h-3.5 w-3.5" />} 保存
        </button>
        <button type="button" onClick={onScan} disabled={scanning} className={`${btn} ml-auto h-8 border-white/20 text-fg`}>
          {scanning ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ScanLine className="h-3.5 w-3.5" />}
          {scanning ? '扫描中…' : '扫描'}
        </button>
      </div>
    </div>
  )
}

// ─────────────────────────── 任务中心 ───────────────────────────

function JobsTab() {
  const qc = useQueryClient()
  const [filter, setFilter] = useState<'all' | 'running' | 'failed' | 'done'>('all')
  const [expanded, setExpanded] = useState<number | null>(null)
  const [retrying, setRetrying] = useState<number | null>(null)
  const [canceling, setCanceling] = useState<number | null>(null)
  const [msg, setMsg] = useState('')
  const jobs = useQuery({ queryKey: ['jobs'], queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'), refetchInterval: 2500 })
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const all = jobs.data?.items ?? []
  const libraries = libs.data?.items ?? []
  const counts = {
    all: all.length,
    running: all.filter((j) => j.status === 'running').length,
    failed: all.filter((j) => j.status === 'failed' || j.status === 'interrupted').length,
    done: all.filter((j) => j.status === 'done').length,
  }
  const shown = all.filter((j) => {
    if (filter === 'all') return true
    if (filter === 'failed') return j.status === 'failed' || j.status === 'interrupted'
    return j.status === filter
  })
  const cancelJob = async (j: Job) => {
    if (!confirm(`取消任务 #${j.id}？运行中的扫描/刮削会立即停止。`)) return
    setCanceling(j.id)
    setMsg('')
    try {
      await api(`/api/jobs/${j.id}/cancel`, { method: 'POST' })
      setMsg(`已请求取消任务 #${j.id}`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('取消失败：' + (e as Error).message)
    } finally {
      setCanceling(null)
    }
  }
  const retry = async (j: Job) => {
    if (!j.library_id) return
    setRetrying(j.id)
    setMsg('')
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${j.library_id}/scan`, { method: 'POST' })
      setMsg(`已重新启动扫描任务 #${res.job_id}`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('重试失败：' + (e as Error).message)
    } finally {
      setRetrying(null)
    }
  }
  const filters: { key: typeof filter; label: string }[] = [
    { key: 'all', label: '全部' }, { key: 'running', label: '进行中' }, { key: 'failed', label: '失败/中断' }, { key: 'done', label: '已完成' },
  ]
  return (
    <div>
      <PageHead title="任务中心" desc="扫描与刮削后台任务（2.5 秒刷新一次）。扫描任务失败/中断且带媒体库的可直接重试；后台任务没有取消接口。" actions={<button type="button" onClick={() => qc.invalidateQueries({ queryKey: ['jobs'] })} className={btn}><RefreshCw className="h-3.5 w-3.5" /> 刷新</button>} />
      <Notice text={msg} />
      <div className="mb-4 flex flex-wrap gap-2">
        {filters.map((f) => (
          <button key={f.key} type="button" onClick={() => setFilter(f.key)} className={`h-8 rounded-full px-3.5 text-xs transition-colors ${filter === f.key ? 'bg-fg text-bg' : 'border border-white/10 text-muted hover:text-fg'}`}>
            {f.label} <span className="opacity-60">{counts[f.key]}</span>
          </button>
        ))}
      </div>
      {jobs.isLoading ? <LoadingBox /> : jobs.error ? <ErrorBox error={jobs.error} /> : shown.length === 0 ? <EmptyHint>没有符合条件的任务</EmptyHint> : (
        <div className="space-y-2">
          {shown.map((j) => {
            const meta = jobStatus(j.status)
            const Svg = meta.Icon
            const pct = Math.round((j.progress || 0) * 100)
            const open = expanded === j.id
            const summary = jobSummary(j)
            return (
              <div key={j.id} className={`${panel} px-4 py-3`}>
                <div className="flex items-start gap-3">
                  <Svg className={`mt-0.5 h-4 w-4 shrink-0 ${meta.spin ? 'animate-spin' : ''} ${meta.cls.split(' ')[0]}`} />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-medium">#{j.id} {jobTitle(j, libraries)}</span>
                      <span className={`rounded-full px-2 py-0.5 text-[10px] ${meta.cls}`}>{meta.label}</span>
                    </div>
                    <div className={`mt-1 truncate text-xs ${j.error ? 'text-red-300' : 'text-muted'}`}>{summary || '—'}</div>
                  </div>
                  <div className="shrink-0 text-right">
                    <div className="font-mono text-sm tabular-nums">{pct}%</div>
                    <div className="mt-0.5 text-[10px] text-dim">{j.created_at.replace('T', ' ').slice(5, 16)}</div>
                  </div>
                </div>
                <div className="mt-2.5 h-1.5 overflow-hidden rounded-full bg-white/10">
                  <div className={`h-full rounded-full ${j.status === 'failed' ? 'bg-red-400' : j.status === 'interrupted' ? 'bg-amber-400' : 'bg-accent'}`} style={{ width: `${pct}%` }} />
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
                  {j.library_id ? <span className="text-dim">库 #{j.library_id}</span> : null}
                  {j.finished_at ? <span className="text-dim">结束 {j.finished_at.replace('T', ' ').slice(5, 16)}</span> : null}
                  <button type="button" onClick={() => setExpanded(open ? null : j.id)} className="ml-auto flex items-center gap-1 text-muted hover:text-fg">
                    详情 <ChevronDown className={`h-3.5 w-3.5 transition-transform ${open ? 'rotate-180' : ''}`} />
                  </button>
                  {j.status === 'running' ? (
                    <button type="button" onClick={() => cancelJob(j)} disabled={canceling === j.id} className={btn + ' h-7 px-2.5'}>
                      {canceling === j.id ? <Loader2 className="h-3 w-3 animate-spin" /> : <XCircle className="h-3 w-3" />} 取消
                    </button>
                  ) : null}
                  {(j.status === 'failed' || j.status === 'interrupted') && j.type === 'scan' && j.library_id ? (
                    <button type="button" onClick={() => retry(j)} disabled={retrying === j.id} className={btn + ' h-7 px-2.5'}>
                      {retrying === j.id ? <Loader2 className="h-3 w-3 animate-spin" /> : <RefreshCw className="h-3 w-3" />} 重试
                    </button>
                  ) : null}
                </div>
                {open ? (
                  <pre className="mt-2 max-h-60 overflow-auto rounded-lg bg-bg p-3 font-mono text-[11px] leading-relaxed text-muted">
                    {j.detail ? JSON.stringify(j.detail, null, 2) : '（无 detail）'}
                  </pre>
                ) : null}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

// ─────────────────────────── 未匹配 ───────────────────────────

type UnmatchedItem = { id: number; library_id: number; library_name: string; relative_path: string; file_name: string; size_bytes: number; parsed_number?: string; parse_error?: string }

function UnmatchedTab() {
  const qc = useQueryClient()
  const [libFilter, setLibFilter] = useState('all')
  const [text, setText] = useState('')
  const [msg, setMsg] = useState('')
  const [rescanning, setRescanning] = useState<number | null>(null)
  const [createFor, setCreateFor] = useState<UnmatchedItem | null>(null)
  const [busyId, setBusyId] = useState<number | null>(null)
  const q = useQuery({ queryKey: ['unmatched'], queryFn: () => api<{ items: UnmatchedItem[] }>('/api/unmatched?limit=300') })
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const libraries = libs.data?.items ?? []
  const items = (q.data?.items ?? []).filter((it) => {
    if (libFilter !== 'all' && String(it.library_id) !== libFilter) return false
    const needle = text.trim().toLowerCase()
    if (!needle) return true
    return it.relative_path.toLowerCase().includes(needle) || it.file_name.toLowerCase().includes(needle) || (it.parse_error ?? '').toLowerCase().includes(needle)
  })
  const refreshAfterAction = () => {
    qc.invalidateQueries({ queryKey: ['unmatched'] })
    qc.invalidateQueries({ queryKey: ['libraries'] })
    qc.invalidateQueries({ queryKey: ['works'] })
  }
  const attach = async (it: UnmatchedItem) => {
    const ans = window.prompt(`把「${it.file_name}」挂到已有作品：输入作品 ID`, '')
    if (!ans) return
    const workId = Number(ans.trim())
    if (!Number.isFinite(workId) || workId <= 0) return setMsg('作品 ID 必须是数字')
    setBusyId(it.id)
    setMsg('')
    try {
      const res = await api<{ work_id: number }>(`/api/unmatched/${it.id}/attach`, { method: 'POST', body: JSON.stringify({ work_id: workId }) })
      setMsg(`已把「${it.file_name}」挂到作品 #${res.work_id}`)
      refreshAfterAction()
    } catch (e) {
      setMsg('挂载失败：' + (e as Error).message)
    } finally {
      setBusyId(null)
    }
  }
  const ignore = async (it: UnmatchedItem) => {
    if (!confirm(`忽略「${it.file_name}」？之后不再出现在未匹配列表（文件本身不动）。`)) return
    setBusyId(it.id)
    setMsg('')
    try {
      await api(`/api/unmatched/${it.id}/ignore`, { method: 'POST' })
      setMsg(`已忽略「${it.file_name}」`)
      refreshAfterAction()
    } catch (e) {
      setMsg('忽略失败：' + (e as Error).message)
    } finally {
      setBusyId(null)
    }
  }
  const rescan = async (it: UnmatchedItem) => {
    if (!confirm(`重新扫描「${it.library_name}」？只触发扫描，不会删除文件。`)) return
    setRescanning(it.library_id)
    setMsg('')
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${it.library_id}/scan`, { method: 'POST' })
      setMsg(`已启动「${it.library_name}」扫描任务 #${res.job_id}`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('重新扫描失败：' + (e as Error).message)
    } finally {
      setRescanning(null)
    }
  }
  return (
    <div>
      <PageHead title="未匹配" desc="扫描后未能识别番号或匹配到作品的视频文件。最多加载 300 条；可重新扫描所在媒体库，或到作品里手动编辑字段。" />
      <Notice text={msg} />
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <div className="relative min-w-48 flex-1 sm:max-w-72">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
          <input value={text} onChange={(e) => setText(e.target.value)} placeholder="筛选文件名 / 错误…" className={`${input} w-full pl-9`} />
        </div>
        <select value={libFilter} onChange={(e) => setLibFilter(e.target.value)} className={input} aria-label="按媒体库筛选">
          <option value="all">全部媒体库</option>
          {libraries.map((l) => <option key={l.id} value={String(l.id)}>{l.name}（{l.unmatched_count}）</option>)}
        </select>
        <span className="ml-auto text-xs text-muted">显示 {items.length} / 已加载 {(q.data?.items ?? []).length}</span>
      </div>
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : items.length === 0 ? <EmptyHint>没有未匹配文件</EmptyHint> : (
        <div className={`${panel} overflow-hidden`}>
          {items.map((it) => (
            <div key={it.id} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-white/[0.05] px-4 py-3 last:border-0">
              <div className="min-w-0 flex-1 basis-64">
                <div className="truncate text-sm">{it.file_name}</div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-dim" title={it.relative_path}>{it.relative_path}</div>
              </div>
              <span className="rounded bg-white/[0.06] px-2 py-0.5 text-[11px] text-muted">{it.library_name}</span>
              {it.size_bytes ? <span className="text-[11px] text-dim">{fmtBytes(it.size_bytes)}</span> : null}
              {it.parsed_number ? <span className="font-mono text-[11px] text-sky-300">{it.parsed_number}</span> : null}
              {it.parse_error ? <span className="max-w-48 truncate text-[11px] text-amber-300" title={it.parse_error}>{it.parse_error}</span> : <span className="text-[11px] text-dim">未识别</span>}
              <button type="button" onClick={() => rescan(it)} disabled={rescanning === it.library_id} className={`${btn} h-7 px-2.5`}>
                {rescanning === it.library_id ? <Loader2 className="h-3 w-3 animate-spin" /> : <ScanLine className="h-3 w-3" />} 重扫该库
              </button>
              <button type="button" onClick={() => attach(it)} disabled={busyId === it.id} className={`${btn} h-7 px-2.5`}>挂到已有</button>
              <button type="button" onClick={() => setCreateFor(it)} disabled={busyId === it.id} className={`${btn} h-7 px-2.5`}>新建作品</button>
              <button type="button" onClick={() => ignore(it)} disabled={busyId === it.id} className={`${btn} h-7 px-2.5`}>忽略</button>
            </div>
          ))}
        </div>
      )}
      {createFor ? (
        <UnmatchedCreateModal
          item={createFor}
          onClose={() => setCreateFor(null)}
          onDone={(msg) => {
            setCreateFor(null)
            setMsg(msg)
            refreshAfterAction()
          }}
        />
      ) : null}
    </div>
  )
}

function UnmatchedCreateModal({ item, onClose, onDone }: { item: UnmatchedItem; onClose: () => void; onDone: (msg: string) => void }) {
  const [kind, setKind] = useState('movie')
  const [title, setTitle] = useState(item.file_name.replace(/\.[^.]+$/, ''))
  const [year, setYear] = useState('')
  const [javNumber, setJavNumber] = useState(item.parsed_number ?? '')
  const [family, setFamily] = useState('censored')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      const res = await api<{ work_id: number }>(`/api/unmatched/${item.id}/create`, {
        method: 'POST',
        body: JSON.stringify({
          kind, title: title.trim(), year: Number(year) || 0,
          jav_number: kind === 'jav' ? javNumber.trim() : '',
          release_family: kind === 'jav' ? family : '',
        }),
      })
      onDone(`已新建作品 #${res.work_id} 并挂上「${item.file_name}」`)
    } catch (e) {
      setErr('新建失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open title="新建作品并挂上文件" subtitle={item.file_name} onClose={onClose}>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="block text-xs text-muted">类型
          <select value={kind} onChange={(e) => setKind(e.target.value)} className={`${input} mt-1 w-full`}>
            <option value="movie">电影</option>
            <option value="series">剧集</option>
            <option value="jav">JAV</option>
          </select>
        </label>
        <label className="block text-xs text-muted">年份
          <input value={year} onChange={(e) => setYear(e.target.value)} inputMode="numeric" className={`${input} mt-1 w-full`} />
        </label>
        <label className="block text-xs text-muted sm:col-span-2">标题
          <input value={title} onChange={(e) => setTitle(e.target.value)} className={`${input} mt-1 w-full`} />
        </label>
        {kind === 'jav' ? (
          <>
            <label className="block text-xs text-muted">番号
              <input value={javNumber} onChange={(e) => setJavNumber(e.target.value)} className={`${input} mt-1 w-full font-mono`} />
            </label>
            <label className="block text-xs text-muted">片源家族
              <select value={family} onChange={(e) => setFamily(e.target.value)} className={`${input} mt-1 w-full`}>
                <option value="censored">有码</option>
                <option value="amateur">素人</option>
                <option value="uncensored">无码</option>
                <option value="fc2">FC2</option>
                <option value="western">欧美</option>
              </select>
            </label>
          </>
        ) : null}
      </div>
      {err ? <div className="mt-2 text-xs text-red-400">{err}</div> : null}
      <div className="mt-4 flex justify-end gap-2">
        <button type="button" onClick={onClose} className={`${btn} h-9`}>取消</button>
        <button type="button" onClick={save} disabled={busy || !title.trim()} className={`${btnPrimary} h-9`}>{busy ? '保存中…' : '创建并挂上'}</button>
      </div>
    </Modal>
  )
}

// ─────────────────────────── 演员 / 标签 ───────────────────────────

const PERSON_CATEGORY_TABS: { key: string; label: string }[] = [
  { key: '', label: '全部' },
  { key: 'domestic', label: '国内演员' },
  { key: 'western', label: '欧美演员' },
  { key: 'western_adult', label: '欧美成人演员' },
  { key: 'japanese_adult', label: '日本成人演员' },
  { key: 'other', label: '其他演员' },
]
const PERSON_CATEGORY_LABELS: Record<string, string> = {
  domestic: '国内演员',
  western: '欧美演员',
  western_adult: '欧美成人演员',
  japanese_adult: '日本成人演员',
  other: '其他演员',
}

function syncPeopleUrl(category: string, text: string) {
  const url = new URL(window.location.href)
  url.searchParams.set('tab', 'people')
  if (category) url.searchParams.set('category', category)
  else url.searchParams.delete('category')
  if (text.trim()) url.searchParams.set('q', text.trim())
  else url.searchParams.delete('q')
  window.history.replaceState(null, '', url)
}

function PeopleTab() {
  const initial = new URLSearchParams(window.location.search)
  const [text, setText] = useState(() => initial.get('q') ?? '')
  const [category, setCategory] = useState(() => initial.get('category') ?? '')
  const [mergeOpen, setMergeOpen] = useState(false)
  const q = useQuery({
    queryKey: ['persons', 'admin', category],
    queryFn: () =>
      api<{ items: Person[]; categories?: Record<string, number> }>(
        `/api/persons?limit=2000${category ? `&category=${encodeURIComponent(category)}` : ''}`,
      ),
  })
  const counts = q.data?.categories ?? {}
  const total = Object.values(counts).reduce((n, v) => n + v, 0)
  const items = (q.data?.items ?? []).filter(
    (p) => !text.trim() || p.name.toLowerCase().includes(text.trim().toLowerCase()),
  )
  return (
    <div>
      <PageHead
        title="演员"
        desc="按演员类型分组查看；点进演员页可改分类、更换头像（Gfriends / 本地上传 / 图片地址，支持裁剪）。合并演员：选一个主名，把同名不同人的演员并进去（旧名会记为曾用名，之后自动归类）。"
        actions={
          <button type="button" onClick={() => setMergeOpen(true)} className={`${btn} h-8`}>
            <GitMerge className="h-3.5 w-3.5" /> 合并演员
          </button>
        }
      />
      <div className="mb-3 flex flex-wrap gap-1.5">
        {PERSON_CATEGORY_TABS.map((t) => {
          const n = t.key ? (counts[t.key] ?? 0) : total
          const active = category === t.key
          return (
            <button
              key={t.key || 'all'}
              type="button"
              onClick={() => {
                setCategory(t.key)
                syncPeopleUrl(t.key, text)
              }}
              className={`h-8 rounded-full px-3.5 text-xs transition-colors ${
                active ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
              }`}
            >
              {t.label} <span className={active ? 'opacity-70' : 'text-dim'}>{n}</span>
            </button>
          )
        })}
      </div>
      <div className="relative mb-3 max-w-72">
        <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
        <input
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            syncPeopleUrl(category, e.target.value)
          }}
          placeholder="筛选演员名…"
          className={`${input} w-full pl-9`}
        />
      </div>
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : items.length === 0 ? <EmptyHint>没有演员</EmptyHint> : (
        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-5">
          {items.map((p) => (
            <Link key={p.id} to="/person/$id" params={{ id: String(p.id) }} className={`${panel} flex items-center gap-3 p-2.5 transition-colors hover:border-white/20`}>
              {p.image_id ? (
                <img src={`/image/${p.image_id}?w=200`} alt={p.name} loading="lazy" decoding="async" className="h-11 w-11 shrink-0 rounded-full object-cover" />
              ) : (
                <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-surface2 text-sm font-semibold text-muted">{p.name.slice(0, 1)}</span>
              )}
              <span className="min-w-0">
                <span className="block truncate text-[13px] font-medium">{p.name}</span>
                <span className="block text-[11px] text-muted">{p.work_count ?? 0} 部作品</span>
                <span className="block truncate text-[10px] text-dim">{PERSON_CATEGORY_LABELS[p.category ?? ''] ?? '未分类'}</span>
              </span>
            </Link>
          ))}
        </div>
      )}
      {mergeOpen ? <PersonMergeDialog onClose={() => setMergeOpen(false)} /> : null}
    </div>
  )
}

function PersonMergeDialog({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient()
  const [target, setTarget] = useState<Person | null>(null)
  const [source, setSource] = useState<Person | null>(null)
  const [text, setText] = useState('')
  const [active, setActive] = useState<'target' | 'source'>('target')
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  const q = useQuery({
    queryKey: ['persons', 'merge-all'],
    queryFn: () => api<{ items: Person[] }>('/api/persons?limit=2000'),
  })
  const items = (q.data?.items ?? []).filter((p) => {
    if (target && p.id === target.id) return false
    if (source && p.id === source.id) return false
    const t = text.trim().toLowerCase()
    if (!t) return true
    return (
      p.name.toLowerCase().includes(t) ||
      (p.aliases ?? []).some((a) => a.toLowerCase().includes(t))
    )
  })
  const pick = (p: Person) => {
    if (active === 'target') setTarget(p)
    else setSource(p)
    setActive(active === 'target' ? 'source' : 'target')
    setText('')
  }
  const doMerge = async () => {
    if (!target || !source) return
    if (!confirm(`把「${source.name}」合并到「${target.name}」？\n「${source.name}」的作品与别名会并入「${target.name}」，旧名会记成曾用名；之后刮削/导入遇到旧名会自动归到「${target.name}」。`)) return
    setBusy(true)
    setMsg('')
    try {
      await api('/api/persons/merge', { method: 'POST', body: JSON.stringify({ source_id: source.id, target_id: target.id }) })
      setMsg(`已把「${source.name}」合并到「${target.name}」`)
      setSource(null)
      await qc.invalidateQueries({ queryKey: ['persons'] })
      await qc.invalidateQueries({ queryKey: ['person-merge-candidates'] })
    } catch (e) {
      setMsg('合并失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const slot = (label: string, p: Person | null, which: 'target' | 'source') => (
    <button
      type="button"
      onClick={() => setActive(which)}
      className={`flex min-h-[64px] w-full items-center gap-3 rounded-xl border p-3 text-left transition-colors ${
        active === which ? 'border-accent/60 bg-accent/[0.06]' : 'border-white/10 bg-bg/60 hover:border-white/25'
      }`}
    >
      <span className="shrink-0 text-[11px] text-dim">{label}</span>
      {p ? (
        <span className="flex min-w-0 items-center gap-2">
          {p.image_id ? (
            <img src={`/image/${p.image_id}?w=200`} alt="" className="h-9 w-9 shrink-0 rounded-full object-cover" />
          ) : (
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-surface2 text-xs text-muted">{p.name.slice(0, 1)}</span>
          )}
          <span className="min-w-0">
            <span className="block truncate text-sm font-medium">{p.name}</span>
            <span className="block text-[11px] text-muted">
              {p.work_count ?? 0} 部 · {PERSON_CATEGORY_LABELS[p.category ?? ''] ?? '未分类'}
            </span>
          </span>
        </span>
      ) : (
        <span className="text-xs text-dim">{active === which ? '在下面列表里点选一位演员' : '点击后从列表选择'}</span>
      )}
    </button>
  )
  return (
    <Modal open title="合并演员" subtitle="选择保留的主名（主演员）和要被并入的演员；合并后旧名作为曾用名保留" onClose={onClose} widthClass="max-w-2xl">
      <div className="space-y-3 text-xs">
        <div className="grid gap-2 sm:grid-cols-[1fr_auto_1fr] sm:items-center">
          {slot('主演员（保留）', target, 'target')}
          <ArrowRightLeft className="mx-auto hidden h-4 w-4 text-dim sm:block" />
          {slot('并入（合并后消失）', source, 'source')}
        </div>
        <div className="relative">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
          <input
            autoFocus
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={`搜索演员名或别名，为「${active === 'target' ? '主演员' : '并入演员'}」选人…`}
            className={`${input} w-full pl-9`}
          />
        </div>
        <div className={`${panel} max-h-72 overflow-y-auto p-1`}>
          {q.isLoading ? (
            <div className="p-3 text-muted">加载演员…</div>
          ) : items.length === 0 ? (
            <div className="p-3 text-dim">没有匹配的演员</div>
          ) : (
            items.slice(0, 300).map((p) => (
              <button
                key={p.id}
                type="button"
                onClick={() => pick(p)}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-white/[0.06]"
              >
                {p.image_id ? (
                  <img src={`/image/${p.image_id}?w=200`} alt="" loading="lazy" className="h-8 w-8 shrink-0 rounded-full object-cover" />
                ) : (
                  <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-surface2 text-[11px] text-muted">{p.name.slice(0, 1)}</span>
                )}
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] text-fg">{p.name}</span>
                  <span className="block truncate text-[11px] text-dim">
                    {(p.aliases ?? []).slice(0, 3).join(' / ') || PERSON_CATEGORY_LABELS[p.category ?? ''] || '未分类'}
                  </span>
                </span>
                <span className="shrink-0 text-[11px] text-muted">{p.work_count ?? 0} 部</span>
              </button>
            ))
          )}
        </div>
        {msg ? <div className="text-muted">{msg}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className={`${btn} h-9`}>
            关闭
          </button>
          <button type="button" onClick={() => void doMerge()} disabled={busy || !target || !source} className={`${btnPrimary} h-9`}>
            {busy ? '合并中…' : '确认合并'}
          </button>
        </div>
      </div>
    </Modal>
  )
}

function TagsTab() {
  const [text, setText] = useState('')
  const q = useQuery({ queryKey: ['tags', 'admin'], queryFn: () => api<{ items: Tag[] }>('/api/tags?limit=500') })
  const items = (q.data?.items ?? []).filter((t) => !text.trim() || t.name.toLowerCase().includes(text.trim().toLowerCase()))
  return (
    <div>
      <PageHead title="标签" desc="按作品数排序（最多 500 个）。点标签进入对应作品浏览页。" />
      <div className="relative mb-3 max-w-72">
        <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
        <input value={text} onChange={(e) => setText(e.target.value)} placeholder="筛选标签…" className={`${input} w-full pl-9`} />
      </div>
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : items.length === 0 ? <EmptyHint>没有标签</EmptyHint> : (
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-5">
          {items.map((t) => (
            <Link key={t.id} to="/tag/$id" params={{ id: String(t.id) }} className={`${panel} flex items-center gap-2 px-3 py-2.5 text-[13px] transition-colors hover:border-white/20`}>
              <TagIcon className="h-3.5 w-3.5 shrink-0 text-dim" />
              <span className="min-w-0 flex-1 truncate">{t.name}</span>
              <span className="rounded-full bg-white/[0.06] px-2 py-0.5 text-[11px] text-muted">{t.work_count ?? 0}</span>
            </Link>
          ))}
        </div>
      )}
    </div>
  )
}

// ─────────────────────────── 重复媒体 ───────────────────────────

type DuplicateFile = {
  id: number
  library_id: number
  library_name: string
  library_source: string
  work_id?: number
  work_title?: string
  work_kind?: string
  jav_number?: string
  poster_id?: number
  file_name: string
  relative_path: string
  size_bytes: number
  duration_sec?: number
  width?: number
  height?: number
}

type DuplicateGroup = {
  sha1: string
  count: number
  size_bytes: number
  wasted_bytes: number
  files: DuplicateFile[]
}

type DuplicateList = {
  items: DuplicateGroup[]
  total_groups: number
  total_files: number
  wasted_bytes: number
  ignored_groups?: number
}

type SettingItem = { key: string; label: string; description: string; secret: boolean; is_set: boolean; value?: string }

function SettingsTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const q = useQuery({ queryKey: ['settings'], queryFn: () => api<{ items: SettingItem[] }>('/api/settings') })
  const items = q.data?.items ?? []
  return (
    <div>
      <PageHead title="系统设置" desc="保存在数据库 setting 表；改动立即生效（TMDB key / JavBus cookie 每次请求现读）。" />
      <Notice text={msg} />
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : (
        <div className="space-y-3">
          {items.map((it) => <SettingRow key={it.key} item={it} onMsg={(m) => { setMsg(m); qc.invalidateQueries({ queryKey: ['settings'] }) }} />)}
        </div>
      )}
    </div>
  )
}

function SettingRow({ item, onMsg }: { item: SettingItem; onMsg: (m: string) => void }) {
  const [value, setValue] = useState(item.secret ? '' : (item.value ?? ''))
  const [busy, setBusy] = useState(false)
  const save = async (v: string) => {
    setBusy(true)
    try {
      await api('/api/settings', { method: 'PUT', body: JSON.stringify({ key: item.key, value: v }) })
      onMsg(v === '' ? `已清空「${item.label}」` : `已保存「${item.label}」`)
      if (item.secret) setValue('')
    } catch (e) {
      onMsg('保存失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className={`${panel} p-4`}>
      <div className="text-sm font-semibold">{item.label} <span className="ml-1 font-mono text-[11px] text-dim">{item.key}</span>
        <span className={`ml-2 rounded px-1.5 py-0.5 text-[10px] ${item.is_set ? 'bg-emerald-500/15 text-emerald-300' : 'bg-white/[0.06] text-muted'}`}>{item.is_set ? '已设置' : '未设置'}</span>
      </div>
      <div className="mt-1 text-xs text-muted">{item.description}</div>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <input
          type={item.secret ? 'password' : 'text'}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder={item.secret ? (item.is_set ? '已设置（留空保持不变）' : '未设置') : ''}
          className={`${input} min-w-64 flex-1`}
        />
        <button type="button" onClick={() => save(value)} disabled={busy || (item.secret && !value.trim())} className={`${btn} h-8`}>
          {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Save className="h-3.5 w-3.5" />} 保存
        </button>
        {item.is_set ? (
          <button type="button" onClick={() => save('')} disabled={busy} className={`${btn} h-8`}>清空</button>
        ) : null}
      </div>
    </div>
  )
}

function LogsTab() {
  const [lines, setLines] = useState(300)
  const q = useQuery({ queryKey: ['logs', lines], queryFn: () => api<{ lines: string[]; path: string; exists: boolean }>(`/api/logs?lines=${lines}`), refetchInterval: 5000 })
  const rows = q.data?.lines ?? []
  return (
    <div>
      <PageHead
        title="日志"
        desc={`服务端 slog 输出（${q.data?.path ?? ''}）。最多取最后 2000 行，每 5 秒刷新。`}
        actions={
          <div className="flex items-center gap-2">
            <select value={String(lines)} onChange={(e) => setLines(Number(e.target.value))} className={input}>
              <option value="100">100 行</option>
              <option value="300">300 行</option>
              <option value="1000">1000 行</option>
              <option value="2000">2000 行</option>
            </select>
            <button type="button" onClick={() => q.refetch()} className={`${btn} h-8`}><RefreshCw className="h-3.5 w-3.5" /> 刷新</button>
            <a href="/api/logs/archive" className={`${btn} h-8`}><Download className="h-3.5 w-3.5" /> 下载归档</a>
          </div>
        }
      />
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : rows.length === 0 ? <EmptyHint>暂无日志（{q.data?.exists === false ? '日志文件还没生成' : '空'}）</EmptyHint> : (
        <pre className="max-h-[70vh] overflow-auto rounded-xl border border-white/[0.06] bg-bg p-3 font-mono text-[11px] leading-relaxed text-muted">
          {rows.join('\n')}
        </pre>
      )}
    </div>
  )
}

function InvalidMediaTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const q = useQuery({ queryKey: ['media-invalid'], queryFn: () => api<{ items: { id: number; library_id: number; library_name: string; work_id?: number; work_title?: string; relative_path: string; file_name: string; size_bytes: number; created_at: string }[]; total: number }>('/api/media/invalid?limit=300') })
  const items = q.data?.items ?? []
  const cleanup = async () => {
    if (!confirm(`清理全部 ${q.data?.total ?? 0} 条失效媒体记录？只删文件记录（valid=0），不删作品，也不动 115/本地文件。`)) return
    setBusy(true)
    setMsg('')
    try {
      const res = await api<{ deleted: number }>('/api/media/invalid/cleanup', { method: 'POST' })
      setMsg(`已清理 ${res.deleted} 条失效媒体记录`)
      qc.invalidateQueries({ queryKey: ['media-invalid'] })
      qc.invalidateQueries({ queryKey: ['libraries'] })
    } catch (e) {
      setMsg('清理失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div>
      <PageHead title="无效媒体" desc="扫描时发现 115 / 本地已不存在的文件（valid=0）。这些记录只是墓碑，清理会删掉它们（不删作品）。" actions={<button type="button" onClick={cleanup} disabled={busy || !(q.data?.total ?? 0)} className={`${btn} h-8`}>{busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Trash2 className="h-3.5 w-3.5" />} 清理全部</button>} />
      <Notice text={msg} />
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : items.length === 0 ? <EmptyHint>没有失效媒体文件</EmptyHint> : (
        <div className={`${panel} overflow-hidden`}>
          {items.map((it) => (
            <div key={it.id} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-white/[0.05] px-4 py-3 last:border-0">
              <div className="min-w-0 flex-1 basis-64">
                <div className="truncate text-sm">{it.file_name}</div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-dim" title={it.relative_path}>{it.library_name} / {it.relative_path}</div>
              </div>
              <div className="text-right text-xs text-muted">
                <div>{fmtBytes(it.size_bytes)}</div>
                <div className="text-dim">{it.work_title ? it.work_title.slice(0, 24) : '无作品'}</div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

function DuplicatesTab() {
  const qc = useQueryClient()
  const [mode, setMode] = useState<'sha1' | 'works' | 'multidisc'>('sha1')
  const [keeps, setKeeps] = useState<Record<string, number>>({})
  const [busy, setBusy] = useState('')
  const [msg, setMsg] = useState('')
  const sha1Q = useQuery({
    queryKey: ['duplicates-media'],
    enabled: mode === 'sha1',
    queryFn: () => api<DuplicateList>('/api/duplicates/media'),
  })
  const worksQ = useQuery({
    queryKey: ['duplicates-works'],
    enabled: mode === 'works' || mode === 'multidisc',
    queryFn: () => api<WorkDuplicateList>('/api/duplicates/works'),
  })
  type GroupView = {
    key: string
    title: string
    meta: string
    count: number
    sizeBytes: number
    wastedBytes: number
    files: DuplicateFile[]
    multiDisc?: boolean
  }
  const q = mode === 'sha1' ? sha1Q : worksQ
  const data = q.data
  const groups: GroupView[] =
    mode === 'sha1'
      ? ((sha1Q.data?.items ?? []) as DuplicateGroup[]).map((g) => ({
          key: g.sha1,
          title: `${g.count} 个重复文件`,
          meta: `SHA1 ${g.sha1.slice(0, 12)} · 每个 ${fmtBytes(g.size_bytes)}`,
          count: g.count,
          sizeBytes: g.size_bytes,
          wastedBytes: g.wasted_bytes,
          files: g.files,
        }))
      : mode === 'works'
        ? ((worksQ.data?.items ?? []) as WorkDuplicateGroup[]).map((g) => ({
            key: g.key,
            title: g.title || `${g.count} 个文件`,
            meta: `${g.reason === 'same_work' ? '同一作品多个文件（疑似重复）' : '同一部影片（刮削一致）'}${g.jav_number ? ` · ${g.jav_number}` : ''} · 可释放约 ${fmtBytes(g.wasted_bytes)}`,
            count: g.count,
            sizeBytes: g.size_bytes,
            wastedBytes: g.wasted_bytes,
            files: g.files,
          }))
        : ((worksQ.data?.multi_disc_items ?? []) as WorkDuplicateGroup[]).map((g) => ({
            key: g.key,
            title: g.title || `${g.count} 个文件`,
            meta: `同一作品的多碟片/多文件（自动识别，不参与去重）${g.jav_number ? ` · ${g.jav_number}` : ''} · 共 ${fmtBytes(g.size_bytes)}`,
            count: g.count,
            sizeBytes: g.size_bytes,
            wastedBytes: 0,
            files: g.files,
            multiDisc: true,
          }))
  const ignoredCount = mode === 'sha1' ? (sha1Q.data?.ignored_groups ?? 0) : (worksQ.data?.ignored_groups ?? 0)
  const dismissKind: 'media' | 'works' = mode === 'sha1' ? 'media' : 'works'
  const keepOf = (g: GroupView): number =>
    keeps[g.key] && g.files.some((f) => f.id === keeps[g.key]) ? keeps[g.key] : (g.files[0]?.id ?? 0)
  const resolve = async (g: GroupView) => {
    const keep = keepOf(g)
    const rest = g.files.filter((f) => f.id !== keep).map((f) => f.id)
    if (!keep || rest.length === 0) return
    const tip =
      mode === 'sha1'
        ? `保留文件 #${keep}，删除同组其余 ${rest.length} 个重复文件？\n115 文件进入回收站，本地文件直接删除且不可恢复。`
        : `保留文件 #${keep}（「${g.title}」），删除同一部片子的其余 ${rest.length} 个文件？\n115 文件进入回收站，本地文件直接删除且不可恢复。`
    if (!confirm(tip)) return
    setBusy(g.key)
    setMsg('')
    try {
      const res = await api<{ ok: boolean; deleted: number; failed: number; results: { file_id: number; ok: boolean; error?: string }[] }>(
        mode === 'sha1' ? '/api/duplicates/media/resolve' : '/api/duplicates/works/resolve',
        { method: 'POST', body: JSON.stringify({ keep_file_id: keep, delete_file_ids: rest }) },
      )
      setMsg(
        res.failed === 0
          ? `已保留 #${keep}，删除 ${res.deleted} 个重复文件`
          : `完成：保留 #${keep}，删除 ${res.deleted} 个，失败 ${res.failed}（${res.results.filter((r) => !r.ok).slice(0, 2).map((r) => r.error).join('；')}）`,
      )
      await qc.invalidateQueries({ queryKey: ['duplicates-media'] })
      await qc.invalidateQueries({ queryKey: ['duplicates-works'] })
      await qc.invalidateQueries({ queryKey: ['works'] })
      await qc.invalidateQueries({ queryKey: ['libraries'] })
    } catch (e) {
      setMsg('删除失败：' + (e as Error).message)
    } finally {
      setBusy('')
    }
  }
  const dismiss = async (g: GroupView) => {
    setBusy(g.key)
    setMsg('')
    try {
      await api('/api/duplicates/dismiss', { method: 'POST', body: JSON.stringify({ kind: dismissKind, key: g.key }) })
      setMsg(g.multiDisc ? '已确认多碟片并隐藏该组' : '已标记为不是重复（全部保留），不再提示')
      await qc.invalidateQueries({ queryKey: ['duplicates-media'] })
      await qc.invalidateQueries({ queryKey: ['duplicates-works'] })
    } catch (e) {
      setMsg('操作失败：' + (e as Error).message)
    } finally {
      setBusy('')
    }
  }
  const restore = async () => {
    try {
      await api('/api/duplicates/dismiss?kind=' + dismissKind, { method: 'DELETE' })
      setMsg('已恢复显示被忽略的分组')
      await qc.invalidateQueries({ queryKey: ['duplicates-media'] })
      await qc.invalidateQueries({ queryKey: ['duplicates-works'] })
    } catch (e) {
      setMsg('恢复失败：' + (e as Error).message)
    }
  }
  return (
    <div>
      <PageHead
        title="重复媒体"
        desc="① 内容相同（SHA1 一致，多为同一文件多份拷贝）；② 同一部片子（刮削到同一身份/同一作品的重复文件）；③ 多碟片（同一作品的多段文件，不参与去重）。不是重复的分组可点「都不是重复」保留全部并隐藏。"
      />
      <div className="mb-3 flex flex-wrap items-center gap-1.5">
        {([
          { key: 'sha1', label: '内容相同（SHA1）' },
          { key: 'works', label: '同一部片子（刮削）' },
          { key: 'multidisc', label: `多碟片${worksQ.data?.multi_disc_groups ? `（${worksQ.data.multi_disc_groups}）` : ''}` },
        ] as const).map((m) => (
          <button
            key={m.key}
            type="button"
            onClick={() => {
              setMode(m.key)
              setMsg('')
            }}
            className={`h-8 rounded-full px-3.5 text-xs transition-colors ${
              mode === m.key ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
            }`}
          >
            {m.label}
          </button>
        ))}
        {ignoredCount > 0 ? (
          <button type="button" onClick={() => void restore()} className="ml-auto h-8 rounded-full border border-white/10 px-3 text-xs text-muted hover:text-fg">
            已忽略 {ignoredCount} 组 · 恢复显示
          </button>
        ) : null}
      </div>
      <Notice text={msg} />
      {data && mode !== 'multidisc' && data.total_groups > 0 ? (
        <div className="mb-4 grid grid-cols-3 gap-3">
          <div className={`${panel} p-3`}><div className="text-xs text-muted">重复分组</div><div className="mt-1 text-xl font-bold">{data.total_groups}</div></div>
          <div className={`${panel} p-3`}><div className="text-xs text-muted">重复文件</div><div className="mt-1 text-xl font-bold">{data.total_files}</div></div>
          <div className={`${panel} p-3`}><div className="text-xs text-muted">可释放空间（约）</div><div className="mt-1 text-xl font-bold">{fmtBytes(data.wasted_bytes)}</div></div>
        </div>
      ) : null}
      {mode === 'multidisc' && groups.length > 0 ? (
        <div className="mb-4 rounded-xl border border-white/10 bg-surface px-3 py-2 text-xs text-muted">
          共 {groups.length} 组多碟片/多文件作品；播放器在多碟片时支持上一碟/下一碟连播。点「确认保留全部」可从列表隐藏。
        </div>
      ) : null}
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : groups.length === 0 ? (
        <EmptyHint>
          {mode === 'sha1'
            ? '没有发现内容重复的媒体文件'
            : mode === 'works'
              ? '没有发现刮削到同一部片子的重复文件'
              : '没有发现多碟片/多文件作品'}
        </EmptyHint>
      ) : (
        <div className="space-y-4">
          {groups.map((g) => {
            const keep = keepOf(g)
            return (
              <div key={g.key} className={`${panel} p-4`}>
                <div className="mb-3 flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold">{g.title}</span>
                  <span className="text-xs text-muted">{g.meta}</span>
                  {g.multiDisc ? (
                    <button
                      type="button"
                      onClick={() => void dismiss(g)}
                      disabled={busy === g.key}
                      className="ml-auto rounded-full border border-white/15 px-3.5 py-1.5 text-xs text-muted hover:border-white/30 hover:text-fg disabled:opacity-40"
                    >
                      {busy === g.key ? '处理中…' : '确认保留全部'}
                    </button>
                  ) : (
                    <>
                      <button
                        type="button"
                        onClick={() => void dismiss(g)}
                        disabled={busy === g.key}
                        className="ml-auto rounded-full border border-white/15 px-3.5 py-1.5 text-xs text-muted hover:border-white/30 hover:text-fg disabled:opacity-40"
                      >
                        {busy === g.key ? '处理中…' : '都不是重复（全部保留）'}
                      </button>
                      <button
                        type="button"
                        onClick={() => void resolve(g)}
                        disabled={busy === g.key}
                        className="rounded-full border border-red-500/35 px-3.5 py-1.5 text-xs text-red-300 hover:border-red-400/60 disabled:opacity-40"
                      >
                        {busy === g.key ? '删除中…' : `删除其余 ${g.count - 1} 个`}
                      </button>
                    </>
                  )}
                </div>
                <div className="space-y-1.5">
                  {g.files.map((f) => {
                    const active = !g.multiDisc && keep === f.id
                    return (
                      <label
                        key={f.id}
                        className={`flex items-center gap-3 rounded-lg border px-3 py-2 transition-colors ${
                          g.multiDisc
                            ? 'cursor-default border-white/[0.06]'
                            : active
                              ? 'cursor-pointer border-accent/60 bg-accent/[0.06]'
                              : 'cursor-pointer border-white/[0.06] hover:border-white/15'
                        }`}
                      >
                        {g.multiDisc ? (
                          <span className="w-4 shrink-0 text-center text-[11px] text-dim">{f.id}</span>
                        ) : (
                          <input
                            type="radio"
                            name={`dup-${g.key}`}
                            checked={active}
                            onChange={() => setKeeps((prev) => ({ ...prev, [g.key]: f.id }))}
                            className="h-4 w-4 accent-[var(--color-accent)]"
                          />
                        )}
                        {f.poster_id ? (
                          <img src={`/image/${f.poster_id}?w=200`} alt="" loading="lazy" className="h-12 w-9 shrink-0 rounded bg-surface2 object-cover" />
                        ) : (
                          <span className="flex h-12 w-9 shrink-0 items-center justify-center rounded bg-surface2 text-[10px] text-dim">无图</span>
                        )}
                        <span className="min-w-0 flex-1">
                          <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[13px]">
                            <span className="truncate font-medium">{f.work_title || f.file_name}</span>
                            {f.work_id ? <span className="text-[11px] text-dim">作品 #{f.work_id}</span> : null}
                            {f.jav_number ? <span className="font-mono text-[11px] text-muted">{f.jav_number}</span> : null}
                          </span>
                          <span className="mt-0.5 block truncate text-[11px] text-dim">
                            {f.library_name}（{f.library_source}） · {f.relative_path}
                          </span>
                        </span>
                        <span className="shrink-0 text-right text-[11px] text-muted">
                          <span className="block">{fmtBytes(f.size_bytes)}</span>
                          {f.duration_sec ? <span className="block text-dim">{Math.round(f.duration_sec / 60)} 分钟</span> : f.width && f.height ? <span className="block text-dim">{f.width}×{f.height}</span> : null}
                        </span>
                        {g.multiDisc ? null : active ? (
                          <span className="shrink-0 rounded-full bg-accent px-2 py-0.5 text-[10px] font-medium text-white">保留</span>
                        ) : (
                          <span className="shrink-0 text-[10px] text-dim">将删除</span>
                        )}
                      </label>
                    )
                  })}
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

// ─────────────────────────── 整理 ───────────────────────────

type EmptyFolder = { path: string; cid?: string; parent_cid?: string; depth: number }
type EmptyFolderDetail = { phase?: string; library_name?: string; dirs_scanned?: number; empty_folders?: EmptyFolder[]; done?: boolean }

function OrganizeTab() {
  const qc = useQueryClient()
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const libraries = libs.data?.items ?? []
  const [msg, setMsg] = useState('')

  // ── 空文件夹检测
  const [emptyLib, setEmptyLib] = useState(0)
  const [jobId, setJobId] = useState(0)
  const [removed, setRemoved] = useState<Set<string>>(new Set())
  const [deleting, setDeleting] = useState(false)
  const job = useQuery({
    queryKey: ['job', jobId],
    enabled: jobId > 0,
    refetchInterval: (query) => {
      const j = query.state.data as Job | undefined
      return j && ['done', 'failed', 'canceled', 'interrupted'].includes(j.status) ? false : 1500
    },
    queryFn: () => api<Job>(`/api/jobs/${jobId}`),
  })
  const detail = (job.data?.detail ?? undefined) as EmptyFolderDetail | undefined
  const empties = (detail?.empty_folders ?? []).filter((f) => !removed.has(f.path))
  const running = job.data ? ['queued', 'running'].includes(job.data.status) : false
  const startCheck = async () => {
    if (!emptyLib) {
      setMsg('先选择要检测的媒体库')
      return
    }
    setMsg('')
    setRemoved(new Set())
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${emptyLib}/empty-folders/check`, { method: 'POST' })
      setJobId(res.job_id)
    } catch (e) {
      setMsg('启动检测失败：' + (e as Error).message)
    }
  }
  const deleteFolders = async (items: EmptyFolder[]) => {
    if (!items.length) return
    if (!confirm(`删除 ${items.length} 个空文件夹？\n${emptyLibSource === '115' ? '115 上会进入回收站。' : '本地磁盘上直接删除文件夹（不可恢复）。'}`)) return
    setDeleting(true)
    setMsg('')
    try {
      const res = await api<{ ok: boolean; deleted: number; failed: number; results: { path: string; ok: boolean; error?: string }[] }>(
        `/api/libraries/${emptyLib}/empty-folders/delete`,
        { method: 'POST', body: JSON.stringify({ items: items.map((f) => ({ path: f.path, cid: f.cid, parent_cid: f.parent_cid })) }) },
      )
      const okPaths = res.results.filter((r) => r.ok).map((r) => r.path)
      setRemoved((prev) => new Set([...prev, ...okPaths]))
      setMsg(
        res.failed === 0
          ? `已删除 ${res.deleted} 个空文件夹`
          : `已删除 ${res.deleted} 个，失败 ${res.failed}（${res.results.filter((r) => !r.ok).slice(0, 2).map((r) => `${r.path}: ${r.error}`).join('；')}）`,
      )
      void qc.invalidateQueries({ queryKey: ['folders'] })
    } catch (e) {
      setMsg('删除失败：' + (e as Error).message)
    } finally {
      setDeleting(false)
    }
  }
  const emptyLibSource = libraries.find((l) => l.id === emptyLib)?.source ?? ''

  // ── 批量移动
  const [srcLib, setSrcLib] = useState(0)
  const [dstLib, setDstLib] = useState(0)
  const [q, setQ] = useState('')
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const [moveBusy, setMoveBusy] = useState(false)
  const [moveMsg, setMoveMsg] = useState('')
  const src = libraries.find((l) => l.id === srcLib)
  const dst = libraries.find((l) => l.id === dstLib)
  const dstTargets = src ? libraries.filter((l) => l.source === src.source) : libraries
  const works = useInfiniteQuery({
    queryKey: ['organize-works', srcLib, q],
    enabled: srcLib > 0,
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const qs = new URLSearchParams({ library: String(srcLib), limit: '120', page: String(pageParam), sort: 'recent' })
      if (q.trim()) qs.set('q', q.trim())
      return api<WorkList>('/api/works?' + qs.toString())
    },
    getNextPageParam: (last) => (last.page * last.limit < last.total ? last.page + 1 : undefined),
  })
  const workItems = works.data?.pages.flatMap((pg) => pg.items) ?? []
  const [dstPath, setDstPath] = useState('')
  const [dstCidStack, setDstCidStack] = useState<{ cid: string; name: string }[]>([])
  const [dstFilter, setDstFilter] = useState('')
  useEffect(() => {
    if (!dst) return
    setDstPath('')
    setDstFilter('')
    setDstCidStack(dst.source === '115' && dst.root_cid ? [{ cid: dst.root_cid, name: dst.name }] : [])
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dstLib, dst?.root_cid, dst?.source])
  const currentCid = dstCidStack.length ? dstCidStack[dstCidStack.length - 1].cid : ''
  const is115 = dst?.source === '115'
  const browse115 = useQuery({
    queryKey: ['organize-browse115', currentCid],
    enabled: is115 && currentCid !== '',
    retry: false,
    queryFn: () => api<{ cid: string; dirs: { id: string; name: string }[] }>(`/api/115/browse?cid=${encodeURIComponent(currentCid)}`),
  })
  const browseFs = useQuery({
    queryKey: ['organize-browseFs', dstLib, dstPath],
    enabled: dst?.source === 'local',
    retry: false,
    queryFn: () => api<{ path: string; dirs: string[] }>(`/api/fs/browse?library_id=${dstLib}&path=${encodeURIComponent(dstPath)}`),
  })
  const allDirs: { key: string; name: string }[] = is115
    ? (browse115.data?.dirs ?? []).map((d) => ({ key: d.id, name: d.name }))
    : (browseFs.data?.dirs ?? []).map((name) => ({ key: name, name }))
  const dirs = dstFilter.trim() ? allDirs.filter((d) => d.name.toLowerCase().includes(dstFilter.trim().toLowerCase())) : allDirs
  const enterDstDir = (name: string, key: string) => {
    setDstFilter('')
    if (is115) setDstCidStack((st) => [...st, { cid: key, name }])
    else setDstPath((p) => (p ? `${p}/${name}` : name))
  }
  const dstCrumbs = is115
    ? dstCidStack
    : dst
      ? [{ cid: '', name: dst.name }, ...dstPath.split('/').filter(Boolean).map((p, i, arr) => ({ cid: arr.slice(0, i + 1).join('/'), name: p }))]
      : []
  const createDstFolder = async () => {
    const name = dstFilter.trim()
    if (!name || !dst) return
    try {
      await api('/api/folders', {
        method: 'POST',
        body: JSON.stringify(is115 ? { library_id: dstLib, parent_cid: currentCid, name } : { library_id: dstLib, parent_path: dstPath, name }),
      })
      setDstFilter('')
      if (is115) void browse115.refetch()
      else void browseFs.refetch()
    } catch (e) {
      setMoveMsg('新建文件夹失败：' + (e as Error).message)
    }
  }
  const toggleWork = (id: number) =>
    setPicked((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  const doBatchMove = async () => {
    if (!dst) {
      setMoveMsg('先选择目标媒体库')
      return
    }
    if (picked.size === 0) {
      setMoveMsg('先勾选要移动的作品')
      return
    }
    if (is115 && !currentCid) {
      setMoveMsg('目标 115 媒体库缺少 root_cid')
      return
    }
    if (!confirm(`把选中的 ${picked.size} 部作品的全部文件移动到「${dst.name} / ${dstCrumbs.map((c) => c.name).join(' / ')}」？`)) return
    setMoveBusy(true)
    setMoveMsg('移动中…')
    try {
      const body: Record<string, unknown> = {
        action: 'move',
        work_ids: [...picked],
        target_library_id: dstLib,
      }
      if (is115) body.target_cid = currentCid
      else body.target_path = dstPath
      const res = await api<{ ok: boolean; total: number; failed: number; results: { ok: boolean; error?: string }[] }>(
        '/api/works/batch',
        { method: 'POST', body: JSON.stringify(body) },
      )
      setMoveMsg(
        res.failed === 0
          ? `完成：${res.total} 个文件全部移动成功`
          : `完成：成功 ${res.total - res.failed} / ${res.total}，失败 ${res.failed}（${res.results.filter((r) => !r.ok).slice(0, 3).map((r) => r.error).join('；')}）`,
      )
      if (res.failed === 0) setPicked(new Set())
      await qc.invalidateQueries({ queryKey: ['organize-works'] })
      await qc.invalidateQueries({ queryKey: ['works'] })
      await qc.invalidateQueries({ queryKey: ['libraries'] })
    } catch (e) {
      setMoveMsg('移动失败：' + (e as Error).message)
    } finally {
      setMoveBusy(false)
    }
  }

  return (
    <div className="space-y-6">
      <PageHead title="整理" desc="库内整理工具：检测并删除空文件夹、批量移动作品到指定媒体库/文件夹。" />
      <Notice text={msg} />

      <section>
        <h3 className="mb-2 text-sm font-semibold">空文件夹</h3>
        <div className={`${panel} p-4`}>
          <div className="flex flex-wrap items-center gap-2">
            <select value={emptyLib} onChange={(e) => { setEmptyLib(Number(e.target.value)); setJobId(0); setRemoved(new Set()) }} className={`${input} min-w-44`}>
              <option value={0}>选择媒体库…</option>
              {libraries.map((l) => (
                <option key={l.id} value={l.id}>{l.name}（{l.source} · {l.video_count}）</option>
              ))}
            </select>
            <button type="button" onClick={() => void startCheck()} disabled={running || !emptyLib} className={btnPrimary}>
              {running ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ScanLine className="h-3.5 w-3.5" />}
              {running ? '检测中…' : '检测空文件夹'}
            </button>
            {running ? (
              <span className="text-xs text-muted">
                已扫描 {detail?.dirs_scanned ?? 0} 个文件夹…（115 库按接口节流逐个列目录，可能较慢；可在任务中心取消）
              </span>
            ) : job.data ? (
              <span className="text-xs text-muted">
                {job.data.status === 'failed' || job.data.status === 'canceled'
                  ? `检测${job.data.status === 'canceled' ? '已取消' : '失败'}${job.data.error ? '：' + job.data.error : ''}`
                  : `扫描 ${detail?.dirs_scanned ?? 0} 个文件夹，发现 ${(detail?.empty_folders ?? []).length} 个空文件夹`}
              </span>
            ) : null}
          </div>
          {!running && empties.length > 0 ? (
            <>
              <div className="mt-3 flex flex-wrap items-center gap-2 text-xs text-muted">
                <span>共 {empties.length} 个空文件夹（已按从深到浅排序）</span>
                <button
                  type="button"
                  onClick={() => void deleteFolders(empties)}
                  disabled={deleting}
                  className="ml-auto rounded-full border border-red-500/35 px-3 py-1 text-xs text-red-300 hover:border-red-400/60 disabled:opacity-40"
                >
                  {deleting ? '删除中…' : `删除全部 ${empties.length} 个`}
                </button>
              </div>
              <div className={`mt-2 max-h-72 overflow-y-auto rounded-lg border border-white/[0.06] bg-bg/60 p-1`}>
                {empties.map((f) => (
                  <div key={f.path} className="flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs hover:bg-white/[0.04]">
                    <FolderX className="h-3.5 w-3.5 shrink-0 text-amber-300/80" />
                    <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-muted" title={f.path}>{f.path}</span>
                    <button
                      type="button"
                      onClick={() => void deleteFolders([f])}
                      disabled={deleting}
                      className="shrink-0 rounded-full border border-red-500/30 px-2.5 py-0.5 text-[11px] text-red-300 hover:border-red-400/60 disabled:opacity-40"
                    >
                      删除
                    </button>
                  </div>
                ))}
              </div>
            </>
          ) : null}
        </div>
      </section>

      <section>
        <h3 className="mb-2 text-sm font-semibold">批量移动</h3>
        <div className={`${panel} p-4`}>
          <div className="flex flex-wrap items-center gap-2">
            <select value={srcLib} onChange={(e) => { setSrcLib(Number(e.target.value)); setPicked(new Set()); setMoveMsg('') }} className={`${input} min-w-44`}>
              <option value={0}>来源媒体库…</option>
              {libraries.map((l) => (
                <option key={l.id} value={l.id}>{l.name}（{l.source} · {l.video_count}）</option>
              ))}
            </select>
            <div className="relative min-w-48 flex-1">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
              <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="搜索片名 / 番号…" className={`${input} w-full pl-9`} />
            </div>
            <select value={dstLib} onChange={(e) => setDstLib(Number(e.target.value))} className={`${input} min-w-44`}>
              <option value={0}>目标媒体库…</option>
              {dstTargets.map((l) => (
                <option key={l.id} value={l.id}>{l.name}（{l.source}）</option>
              ))}
            </select>
          </div>
          {dst ? (
            <div className="mt-3 rounded-xl border border-white/[0.08] bg-bg/70 p-3">
              <div className="mb-2 flex flex-wrap items-center gap-1 text-xs">
                {dstCrumbs.map((c, i) => (
                  <span key={`${c.cid}-${i}`} className="flex items-center gap-1">
                    {i > 0 ? <ChevronRight className="h-3 w-3 text-dim" /> : null}
                    <button
                      type="button"
                      onClick={() => {
                        if (is115) setDstCidStack((st) => st.slice(0, i + 1))
                        else setDstPath(c.cid)
                        setDstFilter('')
                      }}
                      className={`rounded px-1.5 py-0.5 hover:bg-white/[0.06] ${i === dstCrumbs.length - 1 ? 'font-medium text-fg' : 'text-muted'}`}
                    >
                      {c.name}
                    </button>
                  </span>
                ))}
                <span className="ml-auto text-[11px] text-dim">目标位置：{dstCrumbs.map((c) => c.name).join(' / ')}</span>
              </div>
              <div className="max-h-40 space-y-0.5 overflow-y-auto rounded-lg border border-white/[0.06] bg-surface p-1">
                {dirs.length === 0 ? (
                  <div className="px-2 py-3 text-center text-[11px] text-dim">{dstFilter.trim() ? '没有匹配的文件夹' : '当前文件夹内没有子文件夹'}</div>
                ) : (
                  dirs.map((d) => (
                    <button key={d.key} type="button" onClick={() => enterDstDir(d.name, d.key)} className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs text-muted hover:bg-white/[0.06] hover:text-fg">
                      <Folder className="h-3.5 w-3.5 shrink-0 text-amber-300/75" />
                      <span className="min-w-0 flex-1 truncate">{d.name}</span>
                    </button>
                  ))
                )}
              </div>
              <div className="mt-2 flex items-center gap-2">
                <input
                  value={dstFilter}
                  onChange={(e) => setDstFilter(e.target.value)}
                  placeholder="筛选文件夹，或输入名称新建…"
                  className="h-8 min-w-0 flex-1 rounded-lg border border-white/10 bg-surface px-2.5 text-xs outline-none focus:border-white/25"
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      const exact = allDirs.find((d) => d.name.toLowerCase() === dstFilter.trim().toLowerCase())
                      if (exact) enterDstDir(exact.name, exact.key)
                      else void createDstFolder()
                    }
                  }}
                />
                <button type="button" onClick={() => void createDstFolder()} disabled={!dstFilter.trim()} className={`${btn} h-8`}>
                  <Plus className="h-3.5 w-3.5" /> 新建
                </button>
              </div>
            </div>
          ) : null}
          {srcLib > 0 ? (
            <div className="mt-3">
              <div className="mb-2 flex flex-wrap items-center gap-2 text-xs text-muted">
                <span>已选 {picked.size} 部 / 共 {works.data?.pages[0]?.total ?? 0} 部</span>
                <button
                  type="button"
                  onClick={() => setPicked(picked.size === workItems.length ? new Set() : new Set(workItems.map((w) => w.id)))}
                  className="rounded-full border border-white/10 px-2.5 py-0.5 hover:text-fg"
                >
                  {picked.size === workItems.length && workItems.length > 0 ? '取消全选' : '全选本页'}
                </button>
                <button
                  type="button"
                  onClick={() => void doBatchMove()}
                  disabled={moveBusy || picked.size === 0 || !dst}
                  className={`${btnPrimary} ml-auto h-8`}
                >
                  {moveBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ArrowRightLeft className="h-3.5 w-3.5" />}
                  {moveBusy ? '移动中…' : `移动选中（${picked.size}）`}
                </button>
                {moveMsg ? <span className="w-full text-muted">{moveMsg}</span> : null}
              </div>
              {works.isLoading ? <LoadingBox /> : workItems.length === 0 ? <EmptyHint>没有作品</EmptyHint> : (
                <div className={`${panel} max-h-96 overflow-y-auto p-1`}>
                  {workItems.map((w) => (
                    <label key={w.id} className="flex cursor-pointer items-center gap-3 rounded-lg px-2.5 py-2 text-xs hover:bg-white/[0.04]">
                      <input type="checkbox" checked={picked.has(w.id)} onChange={() => toggleWork(w.id)} className="h-4 w-4 accent-[var(--color-accent)]" />
                      {w.poster ? <img src={w.poster + '?w=200'} alt="" loading="lazy" className="h-10 w-7 shrink-0 rounded bg-surface2 object-cover" /> : <span className="h-10 w-7 shrink-0 rounded bg-surface2" />}
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-[13px] text-fg">{w.title}</span>
                        <span className="block truncate text-[11px] text-dim">
                          {[w.jav_number, w.year ? String(w.year) : '', w.kind === 'series' ? '剧集' : ''].filter(Boolean).join(' · ')}
                        </span>
                      </span>
                    </label>
                  ))}
                  {works.hasNextPage ? (
                    <div className="p-2 text-center">
                      <button type="button" onClick={() => void works.fetchNextPage()} disabled={works.isFetchingNextPage} className={`${btn} h-8`}>
                        {works.isFetchingNextPage ? '加载中…' : '加载更多'}
                      </button>
                    </div>
                  ) : null}
                </div>
              )}
            </div>
          ) : null}
        </div>
      </section>
    </div>
  )
}

type WorkDuplicateGroup = {
  key: string
  reason: string
  title: string
  kind?: string
  jav_number?: string
  count: number
  size_bytes: number
  wasted_bytes: number
  files: DuplicateFile[]
}
type WorkDuplicateList = {
  items: WorkDuplicateGroup[]
  multi_disc_items?: WorkDuplicateGroup[]
  total_groups: number
  total_files: number
  wasted_bytes: number
  multi_disc_groups?: number
  ignored_groups?: number
}

// ─────────────────────────── 刮削源 ───────────────────────────

function ScrapeTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('{}')
  const [batchLib, setBatchLib] = useState(0)
  const [batchLimit, setBatchLimit] = useState('')
  const [batchAll, setBatchAll] = useState(false)
  const [batchBusy, setBatchBusy] = useState(false)
  const sources = useQuery({ queryKey: ['scrape-sources'], queryFn: () => api<{ items: ScrapeSource[] }>('/api/scrape/sources') })
  const routing = useQuery({ queryKey: ['scrape-routing'], queryFn: () => api<Routing>('/api/scrape/routing') })
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const libraries = libs.data?.items ?? []
  const sourceList = sources.data?.items ?? []
  const clearCooldown = async (name: string) => {
    try {
      await api(`/api/scrape/sources/${name}/cooldown`, { method: 'DELETE' })
      qc.invalidateQueries({ queryKey: ['scrape-sources'] })
      setMsg(`已清除 ${name} 冷却`)
    } catch (e) {
      setMsg('失败：' + (e as Error).message)
    }
  }
  const saveRouting = async () => {
    try {
      await api('/api/scrape/routing', { method: 'PUT', body: draft })
      qc.invalidateQueries({ queryKey: ['scrape-routing'] })
      qc.invalidateQueries({ queryKey: ['scrape-sources'] })
      setEditing(false)
      setMsg('刮削路由已保存')
    } catch (e) {
      setMsg('保存失败：' + (e as Error).message)
    }
  }
  const startBatch = async () => {
    const lib = libraries.find((l) => l.id === batchLib)
    if (!lib) {
      setMsg('先选择要刮削的媒体库')
      return
    }
    const limit = batchLimit.trim() ? Number(batchLimit) : 0
    if (!Number.isFinite(limit) || limit < 0) {
      setMsg('数量上限必须是非负数字（留空 = 不限）')
      return
    }
    const scope = batchAll ? '全部作品重刮（包含已刮过的）' : '只处理还没有成功刮削记录的作品'
    if (!confirm(`给「${lib.name}」启动批量刮削？${scope}${limit ? `，最多 ${Math.floor(limit)} 部` : ''}。\n这会按各源节流/冷却与预算后台运行，不会删除源文件。`)) return
    setBatchBusy(true)
    setMsg('')
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${lib.id}/scrape`, {
        method: 'POST',
        body: JSON.stringify({ limit: Math.floor(limit), all: batchAll }),
      })
      setMsg(`已启动「${lib.name}」刮削任务 #${res.job_id}（进度看任务中心）`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('启动失败：' + (e as Error).message)
    } finally {
      setBatchBusy(false)
    }
  }
  return (
    <div className="space-y-6">
      <PageHead title="刮削源" desc="各源节流参数、冷却状态与路由优先级。冷却由后台预算/源站限流自动触发，也可手动清除。" />
      <Notice text={msg} />

      <div>
        <h3 className="mb-2 text-sm font-semibold">源状态 / 冷却</h3>
        {sources.isLoading ? <LoadingBox /> : sources.error ? <ErrorBox error={sources.error} /> : (
          <div className="grid gap-3 lg:grid-cols-2">
            {sourceList.map((s) => {
              const active = !!s.cooldown?.active
              return (
                <div key={s.name} className={`${panel} p-4`}>
                  <div className="flex items-center gap-2">
                    <span className={`h-2 w-2 rounded-full ${active ? 'bg-amber-400' : 'bg-emerald-400'}`} />
                    <span className="text-sm font-semibold">{s.name}</span>
                    <span className={`ml-auto rounded-full px-2 py-0.5 text-[10px] ${active ? 'bg-amber-500/10 text-amber-300' : 'bg-emerald-500/10 text-emerald-300'}`}>
                      {active ? '冷却中' : '正常'}
                    </span>
                  </div>
                  <div className="mt-3 grid grid-cols-3 gap-x-3 gap-y-2 text-xs">
                    <div><div className="text-dim">主机间隔</div><div className="mt-0.5 font-mono">{s.policy.host_interval_sec}s</div></div>
                    <div><div className="text-dim">搜索间隔</div><div className="mt-0.5 font-mono">{s.policy.search_interval_sec ? `${s.policy.search_interval_sec}s` : '同主机'}</div></div>
                    <div><div className="text-dim">每问预算</div><div className="mt-0.5 font-mono">{s.policy.max_requests} 次</div></div>
                    <div><div className="text-dim">403/拒绝停</div><div className="mt-0.5 font-mono">{fmtSec(s.policy.refuse_pause_sec)}</div></div>
                    <div><div className="text-dim">封顶</div><div className="mt-0.5 font-mono">{fmtSec(s.policy.refuse_cap_sec)}</div></div>
                    <div><div className="text-dim">429 限流停</div><div className="mt-0.5 font-mono">{fmtSec(s.policy.rate_limit_pause_sec)}</div></div>
                  </div>
                  {active ? (
                    <div className="mt-3 flex flex-wrap items-center gap-2 rounded-lg border border-amber-500/20 bg-amber-500/[0.06] px-3 py-2 text-xs">
                      <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-300" />
                      <span className="min-w-0 flex-1 text-amber-200">
                        冷却至 {s.cooldown!.until.replace('T', ' ').slice(0, 16)} · strikes {s.cooldown!.strikes}
                        {s.cooldown!.reason ? ` · ${s.cooldown!.reason}` : ''}
                      </span>
                      <button type="button" onClick={() => clearCooldown(s.name)} className={btn + ' h-7 px-2.5'}>清除冷却</button>
                    </div>
                  ) : null}
                </div>
              )
            })}
          </div>
        )}
      </div>

      <div>
        <h3 className="mb-2 text-sm font-semibold">批量刮削</h3>
        <div className={`${panel} p-4`}>
          <div className="flex flex-wrap items-end gap-3">
            <label className="min-w-44 flex-1 text-xs text-muted">媒体库
              <select value={batchLib} onChange={(e) => setBatchLib(Number(e.target.value))} className={`${input} mt-1 w-full`}>
                <option value={0}>选择媒体库…</option>
                {libraries.map((l) => <option key={l.id} value={l.id}>{l.name}（{l.source} · {l.video_count}）</option>)}
              </select>
            </label>
            <label className="w-32 text-xs text-muted">数量上限（留空不限）
              <input value={batchLimit} onChange={(e) => setBatchLimit(e.target.value)} inputMode="numeric" placeholder="0" className={`${input} mt-1 w-full`} />
            </label>
            <label className="flex h-9 items-center gap-2 text-xs text-muted">
              <input type="checkbox" checked={batchAll} onChange={(e) => setBatchAll(e.target.checked)} className="h-4 w-4 accent-[var(--color-accent)]" />
              全部重刮（默认只刮没成功过的）
            </label>
            <button type="button" onClick={startBatch} disabled={batchBusy} className={btnPrimary}>
              {batchBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Database className="h-3.5 w-3.5" />} 启动批量刮削
            </button>
          </div>
          <div className="mt-2 text-[11px] text-dim">后台任务，按各源 Policy、冷却与请求预算节流；17k 全库是小时级长跑，只刮少量验证可填上限。</div>
        </div>
      </div>

      <div>
        <div className="mb-2 flex items-center gap-2">
          <h3 className="text-sm font-semibold">路由与字段优先级</h3>
          {!editing ? (
            <button type="button" onClick={() => { setDraft(JSON.stringify(routing.data?.overrides ?? {}, null, 2)); setEditing(true) }} className={`${btn} ml-auto h-8`}>
              高级覆盖（JSON）
            </button>
          ) : (
            <>
              <button type="button" onClick={saveRouting} className={`${btnPrimary} ml-auto h-8`}><Save className="h-3.5 w-3.5" /> 保存</button>
              <button type="button" onClick={() => setEditing(false)} className={`${btn} h-8`}>取消</button>
            </>
          )}
        </div>
        {editing ? (
          <div className={`${panel} p-3`}>
            <textarea value={draft} onChange={(e) => setDraft(e.target.value)} spellCheck={false} className="h-52 w-full rounded-lg border border-white/10 bg-bg p-3 font-mono text-xs outline-none focus:border-white/30" />
            <div className="mt-2 text-[11px] text-dim">
              形如 {'{"routes":{"jav_censored":["r18dev","dmm","javdb"]},"priorities":{"jav_censored":{"title":["javdb"]}}}'}；留 {'{}'} 恢复默认。
            </div>
          </div>
        ) : routing.isLoading ? <LoadingBox /> : routing.error ? <ErrorBox error={routing.error} /> : (
          <div className="grid gap-3 lg:grid-cols-2">
            {(routing.data?.items ?? []).map((k) => {
              const priorityEntries = Object.entries(k.priority ?? {})
              return (
                <div key={k.kind} className={`${panel} p-4 text-xs`}>
                  <div className="mb-2 flex items-center gap-2 text-sm font-semibold">{k.kind}</div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-dim">路由</span>
                    {k.route.length ? k.route.map((s, i) => (
                      <span key={s + i} className="flex items-center gap-1.5">
                        {i > 0 ? <ChevronRight className="h-3 w-3 text-dim" /> : null}
                        <span className="rounded-md bg-white/[0.06] px-2 py-0.5 text-fg">{s}</span>
                      </span>
                    )) : <span className="text-dim">（空）</span>}
                  </div>
                  <div className="mt-3 space-y-1.5">
                    {priorityEntries.length ? priorityEntries.map(([field, list]) => (
                      <div key={field} className="flex items-start gap-2">
                        <span className="w-24 shrink-0 truncate text-dim" title={field}>{field}</span>
                        <span className="flex flex-wrap items-center gap-1">
                          {Array.isArray(list) && list.length ? list.map((s, i) => (
                            <span key={s + i} className="flex items-center gap-1">
                              {i > 0 ? <span className="text-dim">›</span> : null}
                              <span className="text-muted">{s}</span>
                            </span>
                          )) : <span className="text-dim">—</span>}
                        </span>
                      </div>
                    )) : <div className="text-dim">没有字段覆盖，使用默认优先级</div>}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}

// ─────────────────────────── 115 账号 ───────────────────────────

type AccountStatus = { configured: boolean; alive?: boolean; space?: { total: number; used: number; free: number }; error?: string }

function AccountTab() {
  const qc = useQueryClient()
  const [qr, setQr] = useState<{ uid: string; image: string } | null>(null)
  const [qrMsg, setQrMsg] = useState('')
  const [qrBusy, setQrBusy] = useState(false)
  const [cleanMsg, setCleanMsg] = useState('')
  const [cleaning, setCleaning] = useState(false)
  const status = useQuery({ queryKey: ['115-status'], queryFn: () => api<AccountStatus>('/api/115/status') })
  const st = status.data

  const startQr = async () => {
    setQrBusy(true)
    setQrMsg('')
    try {
      const r = await api<{ uid: string; image: string }>('/api/115/qr')
      setQr(r)
      setQrMsg('请用 115 App 扫码并确认登录')
    } catch (e) {
      setQrMsg('生成二维码失败：' + (e as Error).message)
    } finally {
      setQrBusy(false)
    }
  }

  useEffect(() => {
    if (!qr) return
    let stopped = false
    const timer = window.setInterval(async () => {
      try {
        const r = await api<{ status: string; message?: string }>('/api/115/qr/poll', {
          method: 'POST',
          body: JSON.stringify({ uid: qr.uid }),
        })
        if (stopped) return
        if (r.status === 'allowed') {
          stopped = true
          window.clearInterval(timer)
          setQr(null)
          setQrMsg('登录成功，已保存新的 115 Cookie')
          qc.invalidateQueries({ queryKey: ['115-status'] })
        } else if (r.status === 'scanned') {
          setQrMsg('已扫码，请在手机上确认登录…')
        } else if (r.status === 'expired' || r.status === 'canceled') {
          stopped = true
          window.clearInterval(timer)
          setQr(null)
          setQrMsg(r.status === 'expired' ? '二维码已过期，请重新生成' : '登录已取消')
        }
      } catch (e) {
        if (stopped) return
        stopped = true
        window.clearInterval(timer)
        setQr(null)
        setQrMsg('查询扫码状态失败：' + (e as Error).message)
      }
    }, 2000)
    return () => {
      stopped = true
      window.clearInterval(timer)
    }
  }, [qr, qc])

  const cleanupImages = async () => {
    if (!confirm('清理无引用图片行与磁盘孤儿文件？此操作删除孤立图片，不可恢复。')) return
    setCleaning(true)
    setCleanMsg('')
    try {
      const r = await api<{ removed_rows: number; removed_files: number; kept: number }>('/api/images/cleanup', { method: 'POST' })
      setCleanMsg(`清理完成：删除 ${r.removed_rows} 行 / ${r.removed_files} 个文件，保留 ${r.kept} 张`)
    } catch (e) {
      setCleanMsg('清理失败：' + (e as Error).message)
    } finally {
      setCleaning(false)
    }
  }

  const usedPct = st?.space ? progressPct(st.space.used, st.space.total) : 0
  const statusDot = !st ? 'bg-white/20' : st.configured ? (st.alive ? 'bg-emerald-400' : 'bg-red-400') : 'bg-white/20'
  const statusLabel = status.isLoading ? '检查中…' : !st ? '未知' : st.configured ? (st.alive ? '在线' : 'Cookie 失效') : '未配置'

  return (
    <div>
      <PageHead title="115 账号" desc="查看 115 连接状态与容量、扫码更新 Cookie，以及备份/证书/清理等系统工具。" />
      <div className="grid gap-4 xl:grid-cols-[1.2fr_1fr]">
        <div className={`${panel} p-4`}>
          <div className="flex items-center gap-2">
            <span className={`h-2 w-2 rounded-full ${statusDot}`} />
            <span className="text-sm font-semibold">115 网盘连接</span>
            <span className={`ml-auto rounded-full px-2 py-0.5 text-[10px] ${st?.configured && st.alive ? 'bg-emerald-500/10 text-emerald-300' : 'bg-white/[0.06] text-muted'}`}>
              {statusLabel}
            </span>
          </div>
          {status.isLoading ? (
            <div className="mt-4 flex items-center gap-2 rounded-lg bg-bg/60 p-3 text-xs text-muted">
              <Loader2 className="h-3.5 w-3.5 animate-spin" /> 正在检查 115 连接状态（可能需要几秒）…
            </div>
          ) : status.error ? (
            <div className="mt-4 rounded-lg border border-red-500/25 bg-red-500/[0.06] p-3 text-xs text-red-300">
              状态获取失败：{(status.error as Error).message}
            </div>
          ) : st?.space ? (
            <>
              <div className="mt-4 flex items-end justify-between text-sm">
                <span className="text-muted">已用 {fmtBytes(st.space.used)}</span>
                <span className="text-dim">总 {fmtBytes(st.space.total)} · 剩余 {fmtBytes(st.space.free)}</span>
              </div>
              <div className="mt-2 h-2 overflow-hidden rounded-full bg-white/10">
                <div className="h-full rounded-full bg-accent" style={{ width: `${usedPct}%` }} />
              </div>
              <div className="mt-1 text-right text-[11px] text-dim">{usedPct}%</div>
              {st.error ? <div className="mt-2 text-xs text-red-400">{st.error}</div> : null}
            </>
          ) : (
            <div className="mt-4 rounded-lg bg-bg/60 p-3 text-xs text-muted">
              {st?.configured ? (st.error || 'Cookie 可用但未取到容量信息') : '还没有配置 115 Cookie，可用右侧扫码登录。'}
              {st?.error ? <div className="mt-1 text-red-400">{st.error}</div> : null}
            </div>
          )}
          <div className="mt-4 grid grid-cols-2 gap-2 text-[11px] text-dim">
            <div className="rounded-lg bg-bg/60 p-2.5"><KeyRound className="mb-1 h-3.5 w-3.5" /> Cookie 存在服务端 setting 表（115.cookie）</div>
            <div className="rounded-lg bg-bg/60 p-2.5"><HardDrive className="mb-1 h-3.5 w-3.5" /> 播放/扫描均通过 Vela 自己的 115 client 限流</div>
          </div>
        </div>

        <div className={`${panel} p-4`}>
          <div className="flex items-center gap-2">
            <QrCode className="h-4 w-4 text-muted" />
            <span className="text-sm font-semibold">扫码登录 / 更新 Cookie</span>
            {qr ? <button type="button" onClick={() => { setQr(null); setQrMsg('') }} className={`${btn} ml-auto h-7 px-2.5`}>取消</button> : null}
          </div>
          {qr ? (
            <div className="mt-3 flex flex-col items-center gap-2">
              <img src={qr.image} alt="115 登录二维码" className="h-52 w-52 rounded-lg bg-white p-2" />
              <div className="text-xs text-muted">{qrMsg || '请用 115 App 扫码'}</div>
            </div>
          ) : (
            <div className="mt-2">
              <p className="text-xs leading-relaxed text-muted">生成二维码后用 115 App 扫码确认，成功后新 Cookie 写入服务端并立即生效。</p>
              <button type="button" onClick={startQr} disabled={qrBusy} className={`${btnPrimary} mt-3`}>
                {qrBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <QrCode className="h-3.5 w-3.5" />} 生成登录二维码
              </button>
              {qrMsg ? <div className="mt-2 text-xs text-muted">{qrMsg}</div> : null}
            </div>
          )}
        </div>

        <div className={`${panel} p-4 xl:col-span-2`}>
          <div className="mb-3 text-sm font-semibold">系统工具</div>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <a href="/api/backup" className={`${btn} h-10 justify-start`}><Download className="h-3.5 w-3.5" /> 下载数据库备份</a>
            <a href="/api/tls/ca.crt" className={`${btn} h-10 justify-start`}><ShieldCheck className="h-3.5 w-3.5" /> 下载自签 CA 证书</a>
            <a href="/vr" className={`${btn} h-10 justify-start`}><ExternalLink className="h-3.5 w-3.5" /> 打开 VR 轻量页</a>
            <a href="/settings/playback" className={`${btn} h-10 justify-start`}><Settings className="h-3.5 w-3.5" /> 播放设置</a>
          </div>
          <div className="mt-4 flex flex-wrap items-center gap-3 border-t border-white/[0.06] pt-4">
            <button type="button" onClick={cleanupImages} disabled={cleaning} className={btn}>
              {cleaning ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Trash2 className="h-3.5 w-3.5" />} 清理无引用图片
            </button>
            <span className="text-[11px] text-dim">删除无引用的 image 行和 images/ 下孤儿文件（含 thumb/mid 临时文件）；不可恢复。</span>
            {cleanMsg ? <span className="w-full text-xs text-muted">{cleanMsg}</span> : null}
          </div>
        </div>
      </div>
    </div>
  )
}
