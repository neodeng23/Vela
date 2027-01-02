import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ChevronDown, ExternalLink, Library as LibraryIcon, Loader2, Plus, Save, ScanLine, Sparkles } from 'lucide-react'
import { confirmAction } from '../../confirm'
import { api, type Job, type Library } from '../../api'
import { panel, btn, btnPrimary, input, PageHead, Notice, LoadingBox, ErrorBox, EmptyHint, progressPct } from './shared'
import { JobProgressBar, JobTriggerBadge } from './jobDisplay'
import { jobProgressInfo, jobProgressBadge } from '../../jobProgress'
import { fmtLocalDateTime } from '../../format'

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

export function LibrariesTab({ onOpenUnmatched }: { onOpenUnmatched?: (libId: number) => void }) {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const [showCreate, setShowCreate] = useState(false)
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const jobs = useQuery({ queryKey: ['jobs'], queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'), refetchInterval: 2000 })
  const libraries = libs.data?.items ?? []
  const activeByLib = useMemo(() => {
    const out: Record<number, { scan?: Job; scrape?: Job }> = {}
    for (const j of jobs.data?.items ?? []) {
      if (j.status !== 'running' && j.status !== 'queued') continue
      if (!j.library_id || (j.type !== 'scan' && j.type !== 'scrape')) continue
      const slot = (out[j.library_id] ??= {})
      if (j.type === 'scan') slot.scan = j
      else slot.scrape = j
    }
    return out
  }, [jobs.data])
  const scan = async (l: Library) => {
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${l.id}/scan`, { method: 'POST' })
      setMsg(`已启动「${l.name}」扫描任务 #${res.job_id}（进度看任务中心）`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('扫描失败：' + (e as Error).message)
    }
  }
  // all=false 只刮没有成功刮削记录的作品；all=true 全量重刮（弹窗确认）。
  const scrape = async (l: Library, all: boolean) => {
    if (all) {
      const ok = await confirmAction({
        title: '全部重刮',
        message: `给「${l.name}」全部重刮？库里所有作品都会按路由重新刮一遍，耗时较长。`,
        confirmText: '全部重刮',
        danger: true,
      })
      if (!ok) return
    }
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${l.id}/scrape`, {
        method: 'POST',
        body: JSON.stringify({ all }),
      })
      setMsg(
        all
          ? `已启动「${l.name}」全部重刮任务 #${res.job_id}（进度看任务中心）`
          : `已启动「${l.name}」刮削任务 #${res.job_id}（只刮缺失的，进度看任务中心）`,
      )
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('刮削启动失败：' + (e as Error).message)
    }
  }
  return (
    <div>
      <PageHead
        title="媒体库"
        desc="管理 115 与本地媒体库。扫描只在你点「扫描」或设定的定时到点时执行，不自动监听本地目录；定时到点会先扫描，扫描发现新片后自动把该库没刮过的作品刮一遍。"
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
            <LibraryCard key={l.id} l={l} scanning={Boolean(activeByLib[l.id]?.scan)} scraping={Boolean(activeByLib[l.id]?.scrape)} scanJob={activeByLib[l.id]?.scan} scrapeJob={activeByLib[l.id]?.scrape} onScan={() => scan(l)} onScrape={(all) => scrape(l, all)} onOpenUnmatched={() => onOpenUnmatched?.(l.id)} onMsg={setMsg} />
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
        <label className="block text-xs text-muted">定时（分钟，0=关；到点扫描，有新片自动刮削）
          <input value={interval} onChange={(e) => setInterval(e.target.value)} inputMode="numeric" className={`${input} mt-1 w-full`} placeholder="例如 1440（每天）" />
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

function LibraryCard({ l, scanning, scraping, scanJob, scrapeJob, onScan, onScrape, onOpenUnmatched, onMsg }: { l: Library; scanning: boolean; scraping: boolean; scanJob?: Job; scrapeJob?: Job; onScan: () => void; onScrape: (all: boolean) => void; onOpenUnmatched: () => void; onMsg: (m: string) => void }) {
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
        <button
          type="button"
          onClick={onOpenUnmatched}
          className="block rounded-md px-1 text-left transition-colors hover:bg-white/[0.05]"
        >
          <div className={`text-base font-semibold ${l.unmatched_count > 0 ? 'text-amber-300' : ''}`}>{l.unmatched_count.toLocaleString('zh-CN')}</div>
          <div className="text-[10px] text-dim">未匹配</div>
        </button>
      </div>
      <div className="mt-2.5 flex items-center gap-2">
        <div className="h-1 flex-1 overflow-hidden rounded-full bg-white/10"><div className="h-full rounded-full bg-accent" style={{ width: `${pct}%` }} /></div>
        <span className="text-[11px] text-dim">{pct}%</span>
      </div>

      {scanJob || scrapeJob ? (
        <div className="mt-2.5 space-y-2 rounded-lg border border-white/[0.06] bg-bg/60 px-2.5 py-2">
          {scanJob ? <ActiveJobRow job={scanJob} /> : null}
          {scrapeJob ? <ActiveJobRow job={scrapeJob} /> : null}
        </div>
      ) : null}

      <div className="mt-3 flex flex-wrap items-center gap-2">
        <label className="flex items-center gap-1.5 text-xs text-muted" title="保存后从这一刻起算：每个间隔到点时先扫描；扫描发现新片后自动刮一遍未刮过的作品">
          定时
          <input value={intervalMin} onChange={(e) => setIntervalMin(e.target.value)} inputMode="numeric" className="h-8 w-14 rounded-lg border border-white/10 bg-bg px-2 text-right text-xs outline-none focus:border-white/30" />
          分钟
        </label>
        <label className="flex items-center gap-1.5 text-xs text-muted">
          产地
          <select value={region} onChange={(e) => setRegion(e.target.value)} className="h-8 rounded-lg border border-white/10 bg-bg px-2 text-xs outline-none focus:border-white/30">
            {REGION_OPTIONS.map(([v, label]) => <option key={v} value={v}>{label}</option>)}
          </select>
        </label>
        <button type="button" onClick={save} disabled={saving} className={`${btn} h-8`}>
          {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Save className="h-3.5 w-3.5" />} 保存
        </button>
        <ScrapeMenu scraping={scraping} onScrape={onScrape} />
        <button type="button" onClick={onScan} disabled={scanning} className={`${btn} h-8 border-white/20 text-fg`}>
          {scanning ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ScanLine className="h-3.5 w-3.5" />}
          {scanning ? '扫描中…' : '扫描'}
        </button>
      </div>
      {l.next_scheduled_at ? (
        <div className="mt-2 text-[11px] text-dim">下次定时（扫描，有新片自动刮削）：{fmtLocalDateTime(l.next_scheduled_at)}</div>
      ) : null}
    </div>
  )
}


function ScrapeMenu({ scraping, onScrape }: { scraping: boolean; onScrape: (all: boolean) => void }) {
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement | null>(null)
  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])
  return (
    <div ref={ref} className="relative ml-auto">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        disabled={scraping}
        title="默认只刮没有成功刮削记录的作品；也可选全部重刮"
        className={`${btn} h-8 border-white/20 text-fg`}
      >
        {scraping ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Sparkles className="h-3.5 w-3.5" />}
        {scraping ? '刮削中…' : '刮削'}
        <ChevronDown className="h-3.5 w-3.5" />
      </button>
      {open ? (
        <div className="absolute right-0 top-full z-30 mt-1 w-48 rounded-lg border border-white/10 bg-surface p-1 shadow-xl">
          <button
            type="button"
            onClick={() => {
              setOpen(false)
              onScrape(false)
            }}
            className="block w-full rounded px-2.5 py-1.5 text-left text-xs text-fg hover:bg-white/[0.06]"
          >
            刮未刮过的（默认）
          </button>
          <button
            type="button"
            onClick={() => {
              setOpen(false)
              onScrape(true)
            }}
            className="block w-full rounded px-2.5 py-1.5 text-left text-xs text-amber-200 hover:bg-white/[0.06]"
          >
            全部重刮…
          </button>
        </div>
      ) : null}
    </div>
  )
}

function ActiveJobRow({ job }: { job: Job }) {
  const info = jobProgressInfo(job)
  const label = job.type === 'scan' ? '扫描' : '刮削'
  return (
    <div>
      <div className="flex items-center gap-2 text-[11px]">
        <span className="shrink-0 font-medium text-fg">{label}</span>
        <JobTriggerBadge job={job} />
        <span className="min-w-0 flex-1 truncate text-muted">
          {info.label}{info.detail ? ` · ${info.detail}` : ''}
        </span>
        <span className="shrink-0 font-mono text-[11px] text-muted">
          {jobProgressBadge(info)}
        </span>
      </div>
      <JobProgressBar job={job} className="mt-1.5 h-1.5" />
    </div>
  )
}
