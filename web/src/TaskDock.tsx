import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronDown, ChevronUp, Loader2 } from 'lucide-react'
import { api, type Job, type Library } from './api'
import { isActiveJob, jobProgressInfo } from './jobProgress'
import { JobProgressBar, jobTitle } from './pages/admin/jobDisplay'

const COLLAPSE_KEY = 'vela.taskDockCollapsed'

function readCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSE_KEY) === '1'
  } catch {
    return false
  }
}

/**
 * Floating bottom-right task panel shown on every page while background jobs
 * (scan / scrape / organize) are running. Can be collapsed to a compact pill
 * and expanded again; the choice is remembered in localStorage.
 */
export function TaskDock() {
  const [collapsed, setCollapsed] = useState(readCollapsed)
  const jobs = useQuery({
    queryKey: ['jobs'],
    queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'),
    refetchInterval: 2000,
  })
  const libs = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<{ items: Library[] }>('/api/libraries'),
    staleTime: 60_000,
    refetchInterval: 60_000,
  })
  const active = (jobs.data?.items ?? []).filter(isActiveJob)
  if (active.length === 0) return null
  const libraries = libs.data?.items ?? []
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
  const first = active[0]
  const firstInfo = jobProgressInfo(first)
  const firstTitle = jobTitle(first, libraries)

  if (collapsed) {
    return (
      <div className="fixed bottom-20 right-3 z-50 md:bottom-4 md:right-4">
        <button
          type="button"
          onClick={toggle}
          aria-label="展开后台任务"
          className="flex max-w-[calc(100vw-24px)] items-center gap-2 rounded-full border border-white/15 bg-surface/95 px-3.5 py-2 text-xs text-fg shadow-2xl backdrop-blur transition-colors hover:border-white/30"
        >
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-accent" />
          <span className="truncate font-medium">
            {active.length === 1
              ? `${firstTitle}${firstInfo.pct !== null ? ` ${firstInfo.pct}%` : ' · 进行中'}`
              : `${active.length} 个任务运行中`}
          </span>
          {active.length === 1 && firstInfo.indeterminate ? (
            <span className="hidden shrink-0 text-[10px] text-muted sm:inline">{firstInfo.label}</span>
          ) : null}
          <ChevronUp className="h-3.5 w-3.5 shrink-0 text-muted" />
        </button>
      </div>
    )
  }

  return (
    <div className="fixed bottom-20 right-3 z-50 w-[min(340px,calc(100vw-24px))] md:bottom-4 md:right-4">
      <div className="overflow-hidden rounded-2xl border border-white/15 bg-surface/95 shadow-2xl backdrop-blur">
        <div className="flex items-center gap-2 border-b border-white/[0.06] px-3.5 py-2.5">
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-accent" />
          <span className="text-xs font-semibold text-fg">后台任务</span>
          <span className="rounded-full bg-white/[0.08] px-1.5 py-0.5 text-[10px] text-muted">{active.length}</span>
          <button
            type="button"
            onClick={toggle}
            aria-label="缩小后台任务弹窗"
            className="ml-auto flex h-6 w-6 items-center justify-center rounded-full text-muted transition-colors hover:bg-white/[0.08] hover:text-fg"
          >
            <ChevronDown className="h-4 w-4" />
          </button>
        </div>
        <div className="max-h-[45vh] space-y-3 overflow-y-auto px-3.5 py-3">
          {active.map((job) => {
            const info = jobProgressInfo(job)
            return (
              <div key={job.id}>
                <div className="flex items-center gap-2 text-xs">
                  <span className="min-w-0 flex-1 truncate font-medium text-fg">{jobTitle(job, libraries)}</span>
                  <span className="shrink-0 font-mono text-[11px] text-muted">
                    {info.indeterminate ? '进行中' : `${info.pct ?? 0}%`}
                  </span>
                </div>
                <div className="mt-1 truncate text-[11px] text-muted">
                  {info.label}{info.detail ? ` · ${info.detail}` : ''}
                </div>
                <JobProgressBar job={job} className="mt-1.5 h-1.5" />
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}
