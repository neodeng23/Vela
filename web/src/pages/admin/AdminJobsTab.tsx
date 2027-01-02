import { confirmAction } from '../../confirm'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, Loader2, RefreshCw, XCircle } from 'lucide-react'
import { api, type Job, type Library } from '../../api'
import { jobStatus, jobTitle, jobSummary, JobProgressBar, JobTriggerBadge } from './jobDisplay'
import { jobElapsedText, jobProgressInfo, jobProgressBadge } from '../../jobProgress'
import { useNowTick } from '../../useNow'
import { panel, btn, PageHead, Notice, LoadingBox, ErrorBox, EmptyHint } from './shared'

export function JobsTab() {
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
    running: all.filter((j) => j.status === 'running' || j.status === 'queued').length,
    failed: all.filter((j) => j.status === 'failed' || j.status === 'interrupted').length,
    done: all.filter((j) => j.status === 'done').length,
  }
  const shown = all.filter((j) => {
    if (filter === 'all') return true
    if (filter === 'failed') return j.status === 'failed' || j.status === 'interrupted'
    if (filter === 'running') return j.status === 'running' || j.status === 'queued'
    return j.status === filter
  })
  const cancelJob = async (j: Job) => {
    if (!(await confirmAction(`取消任务 #${j.id}？运行中的扫描/刮削会立即停止。`))) return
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
      const res = await api<{ job_id: number }>(`/api/jobs/${j.id}/retry`, { method: 'POST' })
      setMsg(`已重新启动${j.type === 'scrape' ? '刮削' : '扫描'}任务 #${res.job_id}`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('重试失败：' + (e as Error).message)
    } finally {
      setRetrying(null)
    }
  }
  const hasActive = all.some((j) => j.status === 'running' || j.status === 'queued')
  const now = useNowTick(hasActive)
  const filters: { key: typeof filter; label: string }[] = [
    { key: 'all', label: '全部' }, { key: 'running', label: '进行中' }, { key: 'failed', label: '失败/中断' }, { key: 'done', label: '已完成' },
  ]
  return (
    <div>
      <PageHead title="任务中心" desc="扫描与刮削后台任务（2 秒刷新一次）。失败/中断的扫描或刮削任务可一键重试（保留原参数）；本进程启动的运行中任务可点「取消」。" actions={<button type="button" onClick={() => qc.invalidateQueries({ queryKey: ['jobs'] })} className={btn}><RefreshCw className="h-3.5 w-3.5" /> 刷新</button>} />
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
            const info = jobProgressInfo(j)
            const open = expanded === j.id
            const summary = jobSummary(j)
            return (
              <div key={j.id} className={`${panel} px-4 py-3`}>
                <div className="flex items-start gap-3">
                  <Svg className={`mt-0.5 h-4 w-4 shrink-0 ${meta.spin ? 'animate-spin' : ''} ${meta.cls.split(' ')[0]}`} />
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-medium">#{j.id} {jobTitle(j, libraries)}</span>
                      <JobTriggerBadge job={j} />
                      <span className={`rounded-full px-2 py-0.5 text-[10px] ${meta.cls}`}>{meta.label}</span>
                    </div>
                    <div className={`mt-1 truncate text-xs ${j.error ? 'text-red-300' : 'text-muted'}`}>{summary || '—'}</div>
                  </div>
                  <div className="shrink-0 text-right">
                    <div className="font-mono text-sm tabular-nums">
                      {<span className="text-[11px] font-sans text-muted">{jobProgressBadge(info)}</span>}
                    </div>
                    <div className="mt-0.5 text-[10px] text-dim">{j.created_at.replace('T', ' ').slice(5, 16)}</div>
                  </div>
                </div>
                <JobProgressBar job={j} className="mt-2.5 h-1.5" />
                <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
                  {j.library_id ? <span className="text-dim">库 #{j.library_id}</span> : null}
                  {(() => {
                    const elapsed = jobElapsedText(j, now)
                    if (!elapsed) return null
                    const active = j.status === 'running' || j.status === 'queued'
                    return <span className="text-dim">{active ? `已运行 ${elapsed}` : `耗时 ${elapsed}`}</span>
                  })()}
                  {j.finished_at ? <span className="text-dim">结束 {j.finished_at.replace('T', ' ').slice(5, 16)}</span> : null}
                  <button type="button" onClick={() => setExpanded(open ? null : j.id)} className="ml-auto flex items-center gap-1 text-muted hover:text-fg">
                    详情 <ChevronDown className={`h-3.5 w-3.5 transition-transform ${open ? 'rotate-180' : ''}`} />
                  </button>
                  {j.status === 'running' ? (
                    <button type="button" onClick={() => cancelJob(j)} disabled={canceling === j.id} className={btn + ' h-7 px-2.5'}>
                      {canceling === j.id ? <Loader2 className="h-3 w-3 animate-spin" /> : <XCircle className="h-3 w-3" />} 取消
                    </button>
                  ) : null}
                  {(j.status === 'failed' || j.status === 'interrupted') &&
                  (j.type === 'scan' || j.type === 'scrape') &&
                  j.library_id ? (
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
