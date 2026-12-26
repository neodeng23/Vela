import { AlertTriangle, CheckCircle2, Clock, Loader2, XCircle } from 'lucide-react'
import type { Job, Library } from '../../api'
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
    case 'queued':
      return { label: '排队中', cls: 'text-muted bg-white/[0.06]', Icon: Clock }
    default:
      return { label: status, cls: 'text-muted bg-white/[0.06]', Icon: Clock }
  }
}

export function jobTitle(j: Job, libraries: Library[]): string {
  const type = j.type === 'scan' ? '扫描' : j.type === 'scrape' ? '刮削' : j.type
  const lib = j.library_id ? libraries.find((l) => l.id === j.library_id) : undefined
  return `${type}${lib ? ` · ${lib.name}` : ''}`
}

export function jobSummary(j: Job): string {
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

export function JobMini({ job, libraries }: { job: Job; libraries: Library[] }) {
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
