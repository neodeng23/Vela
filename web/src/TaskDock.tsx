import { confirmAction } from './confirm'
import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { ChevronDown, ChevronUp, Loader2, X } from 'lucide-react'
import { api, type Job, type Library } from './api'
import { finishedJobsBetween, isActiveJob, jobElapsedText, jobPollIntervalMs, jobProgressBadge, jobProgressInfo } from './jobProgress'
import { useNowTick } from './useNow'
import { JobProgressBar, jobStatus, jobSummary, jobTitle, JobTriggerBadge } from './pages/admin/jobDisplay'

const COLLAPSE_KEY = 'vela.taskDockCollapsed'
const RECENT_MS = 8000
const REFRESH_KEYS: string[][] = [
  ['libraries'],
  ['works'],
  ['content-works'],
  ['categories'],
  ['library-categories'],
  ['continue'],
  ['tags'],
  ['folders'],
  ['entity-tags'],
  ['unmatched'],
  ['media-invalid'],
  ['thumbs'],
]

function readCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSE_KEY) === '1'
  } catch {
    return false
  }
}

type RecentEntry = { job: Job; expires: number }

/**
 * Floating bottom-right task panel shown on every page while background jobs
 * (scan / scrape / organize) are running. Finished jobs stay for a few seconds
 * with their result so completion/failure is visible from any page; finishing
 * also refreshes cached library/data queries. Collapsible to a compact pill.
 */
export function TaskDock() {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [collapsed, setCollapsed] = useState(readCollapsed)
  const [recent, setRecent] = useState<RecentEntry[]>([])
  const [canceling, setCanceling] = useState<number | null>(null)
  const [error, setError] = useState('')
  const seenRef = useRef<Set<number> | null>(null)
  const activeIdsRef = useRef<Set<number>>(new Set())

  const jobs = useQuery({
    queryKey: ['jobs'],
    queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'),
    // Fast poll only while a job is active; idle falls back to 30s. Job-start
    // actions invalidate ['jobs'] immediately, so the dock still wakes at once.
    refetchInterval: (query) => jobPollIntervalMs((query.state.data?.items ?? []).some(isActiveJob)),
  })
  const libs = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<{ items: Library[] }>('/api/libraries'),
    staleTime: 60_000,
    refetchInterval: 60_000,
  })

  useEffect(() => {
    if (!jobs.data) return
    const list = jobs.data.items ?? []
    if (seenRef.current === null) {
      seenRef.current = new Set(list.map((j) => j.id))
      activeIdsRef.current = new Set(list.filter(isActiveJob).map((j) => j.id))
      return
    }
    const finished = finishedJobsBetween(seenRef.current, activeIdsRef.current, list)
    seenRef.current = new Set(list.map((j) => j.id))
    activeIdsRef.current = new Set(list.filter(isActiveJob).map((j) => j.id))
    if (finished.length > 0) {
      const now = Date.now()
      setRecent((prev) => {
        const map = new Map(prev.map((r) => [r.job.id, r]))
        for (const j of finished) map.set(j.id, { job: j, expires: now + RECENT_MS })
        return Array.from(map.values()).slice(-5)
      })
      // Job completion changes library counts / content lists; refresh cached pages.
      for (const key of REFRESH_KEYS) void qc.invalidateQueries({ queryKey: key })
    }
  }, [jobs.data, qc])

  useEffect(() => {
    if (recent.length === 0) return
    const timer = window.setInterval(() => {
      const now = Date.now()
      setRecent((prev) => {
        const next = prev.filter((r) => r.expires > now)
        return next.length === prev.length ? prev : next
      })
    }, 500)
    return () => window.clearInterval(timer)
  }, [recent.length])

  const toggle = () => {
    setCollapsed((v) => {
      const next = !v
      try {
        localStorage.setItem(COLLAPSE_KEY, next ? '1' : '0')
      } catch {
        /* ignore storage failures */
      }
      return next
    })
  }
  const openTasks = () => {
    void navigate({ to: '/admin', search: { tab: 'jobs' } })
  }
  const dismissRecent = (id: number) => setRecent((prev) => prev.filter((r) => r.job.id !== id))
  const cancelJob = async (job: Job) => {
    if (!(await confirmAction(`取消任务 #${job.id}「${jobTitle(job, libraries)}」？已处理的部分不会回滚。`))) return
    setCanceling(job.id)
    setError('')
    try {
      await api(`/api/jobs/${job.id}/cancel`, { method: 'POST' })
      await qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setError('取消失败：' + ((e as Error)?.message ?? String(e)))
    } finally {
      setCanceling(null)
    }
  }

  const active = (jobs.data?.items ?? []).filter(isActiveJob)
  const now = useNowTick(active.length > 0)
  if (active.length === 0 && recent.length === 0) return null
  const libraries = libs.data?.items ?? []
  const displayCount = active.length + recent.length
  const firstRecent = recent[0]?.job
  const firstRecentMeta = firstRecent ? jobStatus(firstRecent.status) : null
  const RecentIcon = firstRecentMeta?.Icon
  const recentColor =
    firstRecent?.status === 'failed'
      ? 'text-red-300'
      : firstRecent?.status === 'interrupted' || firstRecent?.status === 'canceled'
        ? 'text-amber-300'
        : 'text-emerald-300'
  const firstActive = active[0]
  const firstActiveInfo = firstActive ? jobProgressInfo(firstActive) : null

  if (collapsed) {
    const hasActive = active.length > 0
    const title = hasActive
      ? active.length === 1
        ? `${jobTitle(firstActive, libraries)} · ${jobProgressBadge(firstActiveInfo!)}`
        : `${active.length} 个任务运行中`
      : firstRecent
        ? `${jobTitle(firstRecent, libraries)} · ${firstRecentMeta!.label}`
        : ''
    const Icon = hasActive ? Loader2 : RecentIcon
    return (
      <div data-task-dock="collapsed" className="fixed bottom-20 right-3 z-50 md:bottom-4 md:right-4">
        <div className="flex max-w-[calc(100vw-24px)] items-center rounded-full border border-white/15 bg-surface/95 text-xs text-fg shadow-2xl backdrop-blur">
          <button
            type="button"
            onClick={openTasks}
            className="flex min-w-0 items-center gap-2 rounded-l-full py-2 pl-3.5 pr-2 text-left transition-colors hover:bg-white/[0.05]"
          >
            {Icon ? (
              <Icon
                className={`h-3.5 w-3.5 shrink-0 ${
                  hasActive ? 'animate-spin text-accent' : recentColor
                }`}
              />
            ) : null}
            <span className="truncate font-medium">{title}</span>
            <span className="shrink-0 text-[10px] text-muted">任务中心</span>
          </button>
          <button
            type="button"
            onClick={toggle}
            aria-label="展开后台任务"
            className="rounded-r-full py-2 pl-1.5 pr-3 text-muted transition-colors hover:text-fg"
          >
            <ChevronUp className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    )
  }

  return (
    <div data-task-dock="expanded" className="fixed bottom-20 right-3 z-50 w-[min(340px,calc(100vw-24px))] md:bottom-4 md:right-4">
      <div className="overflow-hidden rounded-2xl border border-white/15 bg-surface/95 shadow-2xl backdrop-blur">
        <div className="flex items-center gap-2 border-b border-white/[0.06] px-3.5 py-2.5">
          {active.length > 0 ? (
            <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-accent" />
          ) : RecentIcon ? (
            <RecentIcon className={`h-3.5 w-3.5 shrink-0 ${recentColor}`} />
          ) : null}
          <span className="text-xs font-semibold text-fg">后台任务</span>
          <span className="rounded-full bg-white/[0.08] px-1.5 py-0.5 text-[10px] text-muted">{displayCount}</span>
          <div className="ml-auto flex items-center gap-1">
            <button
              type="button"
              onClick={openTasks}
              className="rounded-full px-2 py-0.5 text-[11px] text-muted transition-colors hover:bg-white/[0.08] hover:text-fg"
            >
              任务中心
            </button>
            <button
              type="button"
              onClick={toggle}
              aria-label="缩小后台任务弹窗"
              className="flex h-6 w-6 items-center justify-center rounded-full text-muted transition-colors hover:bg-white/[0.08] hover:text-fg"
            >
              <ChevronDown className="h-4 w-4" />
            </button>
          </div>
        </div>
        <div className="max-h-[45vh] space-y-3 overflow-y-auto px-3.5 py-3">
          {error ? <div className="truncate text-[11px] text-red-400">{error}</div> : null}
          {active.map((job) => {
            const info = jobProgressInfo(job)
            const elapsed = jobElapsedText(job, now)
            return (
              <div key={job.id}>
                <div className="flex items-center gap-2 text-xs">
                  <span className="min-w-0 flex-1 truncate font-medium text-fg">{jobTitle(job, libraries)}</span>
                  <JobTriggerBadge job={job} />
                  <span className="shrink-0 font-mono text-[11px] text-muted">
                    {jobProgressBadge(info)}
                  </span>
                  <button
                    type="button"
                    onClick={() => cancelJob(job)}
                    disabled={canceling === job.id}
                    className="shrink-0 rounded px-1.5 py-0.5 text-[10px] text-muted transition-colors hover:bg-white/[0.08] hover:text-red-300 disabled:opacity-40"
                  >
                    {canceling === job.id ? '取消中…' : '取消'}
                  </button>
                </div>
                <div className="mt-1 truncate text-[11px] text-muted">
                  {info.label}
                  {info.detail ? ` · ${info.detail}` : ''}
                  {elapsed ? ` · 已运行 ${elapsed}` : ''}
                </div>
                <JobProgressBar job={job} className="mt-1.5 h-1.5" />
              </div>
            )
          })}
          {recent.length > 0 ? (
            <div className="space-y-2.5">
              {active.length > 0 ? <div className="text-[10px] uppercase tracking-wider text-dim">刚刚结束</div> : null}
              {recent.map(({ job }) => {
                const meta = jobStatus(job.status)
                const Svg = meta.Icon
                const summary = jobSummary(job)
                const elapsed = jobElapsedText(job, now)
                const summaryLine = [summary, elapsed ? `耗时 ${elapsed}` : ''].filter(Boolean).join(' · ')
                return (
                  <div key={job.id}>
                    <div className="flex items-center gap-2 text-xs">
                      <Svg className={`h-3.5 w-3.5 shrink-0 ${meta.cls.split(' ')[0]}`} />
                      <span className="min-w-0 flex-1 truncate font-medium text-fg">{jobTitle(job, libraries)}</span>
                  <JobTriggerBadge job={job} />
                      <span className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] ${meta.cls}`}>{meta.label}</span>
                      <button
                        type="button"
                        aria-label="关闭任务结果"
                        onClick={() => dismissRecent(job.id)}
                        className="shrink-0 rounded p-0.5 text-muted transition-colors hover:bg-white/[0.08] hover:text-fg"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </div>
                    {summaryLine ? (
                      <div className={`mt-1 truncate text-[11px] ${job.status === 'failed' ? 'text-red-300' : 'text-muted'}`}>
                        {summaryLine}
                      </div>
                    ) : null}
                  </div>
                )
              })}
            </div>
          ) : null}
        </div>
      </div>
    </div>
  )
}
