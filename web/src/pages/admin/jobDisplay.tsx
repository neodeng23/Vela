import { AlertTriangle, CheckCircle2, Clock, Loader2, XCircle } from 'lucide-react'
import type { Job, Library } from '../../api'
import { jobProgressBadge, jobProgressInfo } from '../../jobProgress'
import type { Icon } from './shared'

export function jobStatus(status: string): { label: string; cls: string; Icon: Icon; spin?: boolean } {
  switch (status) {
    case 'running':
      return { label: '进行中', cls: 'text-sky-300 bg-sky-500/10', Icon: Loader2, spin: true }
    case 'done':
      return { label: '完成', cls: 'text-emerald-300 bg-emerald-500/10', Icon: CheckCircle2 }
    case 'failed':
      return { label: '失败', cls: 'text-red-300 bg-red-500/10', Icon: XCircle }
    case 'interrupted':
      return { label: '已中断', cls: 'text-amber-300 bg-amber-500/10', Icon: AlertTriangle }
    case 'canceled':
      return { label: '已取消', cls: 'text-amber-300 bg-amber-500/10', Icon: AlertTriangle }
    case 'queued':
      return { label: '排队中', cls: 'text-muted bg-white/[0.06]', Icon: Clock }
    default:
      return { label: status, cls: 'text-muted bg-white/[0.06]', Icon: Clock }
  }
}

/** True when the job was started by the interval scheduler (detail.trigger). */
export function jobIsScheduled(j: Job): boolean {
  const d = j.detail
  return !!d && typeof d === 'object' && !Array.isArray(d) && (d as Record<string, unknown>).trigger === 'schedule'
}

/** Small 「定时」 chip shown next to a job started by the scheduler. */
export function JobTriggerBadge({ job }: { job: Job }) {
  if (!jobIsScheduled(job)) return null
  return (
    <span title="由定时调度启动" className="shrink-0 rounded-full bg-white/[0.06] px-2 py-0.5 text-[10px] text-muted">
      定时
    </span>
  )
}

export function jobTitle(j: Job, libraries: Library[]): string {
  const type = j.type === 'scan' ? '扫描' : j.type === 'scrape' ? '刮削' : j.type === 'frame_cover' ? '截帧' : j.type === 'thumbs' ? '时间轴预览' : j.type === 'organize' ? '整理' : j.type
  const lib = j.library_id ? libraries.find((l) => l.id === j.library_id) : undefined
  return `${type}${lib ? ` · ${lib.name}` : ''}`
}

export function jobSummary(j: Job): string {
  if (j.error) return j.error
  const d = j.detail
  if (!d || typeof d !== 'object') return ''
  const o = d as Record<string, unknown>
  if (j.status === 'running' || j.status === 'queued') {
    const info = jobProgressInfo(j)
    return [info.label, info.detail].filter(Boolean).join(' · ')
  }
  if (j.type === 'scrape') {
    const parts: string[] = []
    for (const [k, label] of [
      ['ok', '成功'],
      ['not_found', '未找到'],
      ['skipped', '跳过'],
      ['errors', '错误'],
    ] as [string, string][]) {
      if (typeof o[k] === 'number') parts.push(`${label} ${o[k]}`)
    }
    if (parts.length) return parts.join(' · ')
  }
  const pairs: [string, string][] = [
    ['new', '新增'], ['changed', '变更'], ['vanished', '移除'], ['moved', '移动'],
    ['matched', '匹配'], ['unmatched', '未匹配'],
    ['probe_failed', '探测失败'], ['probe_risk', '探测风控'], ['ok', '成功'],
    ['not_found', '未找到'], ['skipped', '跳过'], ['failed', '失败'], ['errors', '错误'],
    ['dirs_scanned', '已扫目录'], ['empty_folders', '空文件夹'],
  ]
  const parts: string[] = []
  for (const [k, label] of pairs) {
    if (typeof o[k] === 'number') parts.push(`${label} ${o[k]}`)
    else if (Array.isArray(o[k])) parts.push(`${label} ${o[k].length}`)
  }
  if (parts.length) return parts.join(' · ')
  if (typeof o.phase === 'string') return `阶段 ${o.phase}`
  return JSON.stringify(o).slice(0, 140)
}

/** Shared progress bar: animated indeterminate stripe when the task has no known total. */
export function JobProgressBar({ job, className = '' }: { job: Job; className?: string }) {
  const info = jobProgressInfo(job)
  const color =
    job.status === 'failed' ? 'bg-red-400' : job.status === 'interrupted' ? 'bg-amber-400' : 'bg-accent'
  return (
    <div
      className={`overflow-hidden rounded-full bg-white/10 ${className}`}
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={info.indeterminate ? undefined : (info.pct ?? 0)}
    >
      {info.indeterminate ? (
        <div className={`vela-progress-indeterminate h-full w-2/5 rounded-full ${color}`} />
      ) : (
        <div
          className={`h-full rounded-full transition-[width] duration-300 ${color}`}
          style={{ width: `${info.pct ?? 0}%` }}
        />
      )}
    </div>
  )
}

export function JobMini({ job, libraries }: { job: Job; libraries: Library[] }) {
  const meta = jobStatus(job.status)
  const info = jobProgressInfo(job)
  const Svg = meta.Icon
  return (
    <div className="rounded-lg px-2 py-2 text-xs hover:bg-white/[0.03]">
      <div className="flex items-center gap-2.5">
        <Svg className={`h-3.5 w-3.5 shrink-0 ${meta.spin ? 'animate-spin' : ''} ${meta.cls.split(' ')[0]}`} />
        <span className="min-w-0 flex-1 truncate">
          <span className="text-dim">#{job.id}</span> {jobTitle(job, libraries)}
          {info.label ? <span className="ml-2 text-muted">{info.label}</span> : null}
        </span>
        <span className="shrink-0 text-dim">{jobProgressBadge(info)}</span>
      </div>
      <div className="mt-1.5 pl-6">
        <JobProgressBar job={job} className="h-1" />
      </div>
    </div>
  )
}
