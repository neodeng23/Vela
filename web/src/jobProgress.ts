export type JobLike = {
  type: string
  status: string
  progress?: number
  detail?: unknown
  error?: string
}

export type JobProgressInfo = {
  /** 0-100, or null when indeterminate (unknown total). */
  pct: number | null
  indeterminate: boolean
  label: string
  detail: string
  /** Scan only: stage badge such as "阶段 2/4"; replaces a global % while active. */
  stageText?: string
}

function clampPct(done: unknown, total: unknown): number | null {
  if (typeof done !== 'number' || typeof total !== 'number' || total <= 0) return null
  return Math.max(0, Math.min(100, Math.round((done / total) * 100)))
}

function scrapeStats(d: Record<string, unknown>): string {
  const parts: string[] = []
  const pairs: [string, string][] = [
    ['ok', '成功'],
    ['not_found', '未找到'],
    ['skipped', '跳过'],
    ['errors', '错误'],
  ]
  for (const [key, label] of pairs) {
    const n = d[key]
    if (typeof n === 'number' && n > 0) parts.push(`${label} ${n}`)
  }
  return parts.join(' · ')
}

/** Human-readable phase label, progress percent and indeterminate flag for any job. */
export function jobProgressInfo(job: JobLike): JobProgressInfo {
  const d =
    job.detail && typeof job.detail === 'object' && !Array.isArray(job.detail)
      ? (job.detail as Record<string, unknown>)
      : {}
  const phase = typeof d.phase === 'string' ? d.phase : ''
  const done = typeof d.done === 'number' ? d.done : null
  const total = typeof d.total === 'number' ? d.total : null
  const pct = clampPct(done, total)
  const active = job.status === 'running' || job.status === 'queued'
  if (!active) {
    const raw = Number.isFinite(job.progress) ? Math.max(0, Math.min(1, job.progress ?? 0)) : 0
    return { pct: Math.round(raw * 100), indeterminate: false, label: '', detail: '' }
  }
  const doneTotal = pct !== null && done !== null && total !== null ? ` ${done}/${total}` : ''

  if (job.type === 'scan') {
    // Scan runs several qualitatively different stages; a single percentage
    // would jump back to 0 on each new stage and mislead. Keep the bar on the
    // current phase and show the stage badge instead of a global %.
    const stageOf = (p: string): string | undefined => {
      if (p === 'listing') return '阶段 1/4'
      if (p === 'dirs') return '阶段 2/4'
      if (p === 'confirming' || p === 'starting') return '阶段 3/4'
      if (p === 'videos' || p === 'probe_retry' || p === 'files') return '阶段 4/4'
      return undefined
    }
    const withStage = (info: Omit<JobProgressInfo, 'stageText'>): JobProgressInfo => ({
      ...info,
      stageText: stageOf(phase),
    })
    if (phase === 'listing') {
      if (pct !== null) return withStage({ pct, indeterminate: false, label: `正在列出文件${doneTotal}`, detail: '' })
      if (done !== null && done > 0) {
        return withStage({ pct: null, indeterminate: true, label: `正在列出文件（已发现 ${done} 个）`, detail: '' })
      }
      return withStage({ pct: null, indeterminate: true, label: '正在列出文件…', detail: '' })
    }
    if (phase === 'dirs') {
      if (pct !== null) return withStage({ pct, indeterminate: false, label: `正在解析目录${doneTotal}`, detail: '' })
      return withStage({ pct: null, indeterminate: true, label: '正在解析目录…', detail: '' })
    }
    if (phase === 'confirming') {
      if (pct !== null) return withStage({ pct, indeterminate: false, label: `正在确认消失文件${doneTotal}`, detail: '' })
      return withStage({ pct: null, indeterminate: true, label: '正在确认消失文件…', detail: '' })
    }
    if (phase === 'videos' || phase === 'probe_retry' || phase === 'files') {
      const label = phase === 'videos' ? '处理视频' : phase === 'probe_retry' ? '重试探测' : '处理附属文件'
      if (pct !== null) return withStage({ pct, indeterminate: false, label: `${label}${doneTotal}`, detail: '' })
      return withStage({ pct: null, indeterminate: true, label: `${label}…`, detail: '' })
    }
    // starting / unknown phase: total known after reconciliation is real progress;
    // total 0 means still enumerating/reconciling -> indeterminate.
    if (pct !== null) return withStage({ pct, indeterminate: false, label: `准备扫描${doneTotal}`, detail: '' })
    return withStage({ pct: null, indeterminate: true, label: '正在准备扫描…', detail: '' })
  }

  if (job.type === 'scrape') {
    const detail = scrapeStats(d)
    if (pct !== null) {
      return { pct, indeterminate: false, label: `正在刮削${doneTotal}`, detail }
    }
    if (phase === 'scraping' && total !== null && total > 0) {
      return { pct: 0, indeterminate: false, label: `正在刮削 0/${total}`, detail }
    }
    return {
      pct: null,
      indeterminate: true,
      label: phase === 'starting' || phase === '' ? '正在准备刮削…' : '正在刮削…',
      detail,
    }
  }

  if (job.type === 'frame_cover') {
    const parts: string[] = []
    for (const [key, label] of [['ok', '成功'], ['skipped', '跳过'], ['failed', '失败']] as [string, string][]) {
      const n = d[key]
      if (typeof n === 'number' && n > 0) parts.push(`${label} ${n}`)
    }
    const detail = parts.join(' · ')
    if (pct !== null) return { pct, indeterminate: false, label: `正在截帧${doneTotal}`, detail }
    if (phase === 'running' && total !== null && total > 0) {
      return { pct: 0, indeterminate: false, label: `正在截帧 0/${total}`, detail }
    }
    return {
      pct: null,
      indeterminate: true,
      label: phase === 'starting' || phase === '' ? '正在准备截帧…' : '正在截帧…',
      detail,
    }
  }

  if (job.type === 'thumbs') {
    if (phase === 'waiting') {
      return {
        pct: pct,
        indeterminate: pct === null,
        label: '等待播放停止后继续生成…',
        detail: '',
      }
    }
    if (pct !== null) return { pct, indeterminate: false, label: `正在生成时间轴预览${doneTotal}`, detail: '' }
    return { pct: null, indeterminate: true, label: phase === 'starting' || phase === '' ? '正在准备生成时间轴预览…' : '正在生成时间轴预览…', detail: '' }
  }

  if (job.type === 'organize') {
    const scanned = typeof d.dirs_scanned === 'number' ? d.dirs_scanned : null
    return {
      pct: null,
      indeterminate: true,
      label:
        phase === 'starting'
          ? '正在准备检查…'
          : scanned !== null
            ? `正在检查空文件夹（已扫 ${scanned} 个目录）`
            : '正在检查空文件夹…',
      detail: '',
    }
  }

  if (pct !== null) {
    return { pct, indeterminate: false, label: phase || '处理中', detail: '' }
  }
  const raw = Number.isFinite(job.progress) ? Math.max(0, Math.min(1, job.progress ?? 0)) : 0
  if (raw > 0) return { pct: Math.round(raw * 100), indeterminate: false, label: '处理中', detail: '' }
  return { pct: null, indeterminate: true, label: '处理中…', detail: '' }
}

export function isActiveJob(job: Pick<JobLike, 'status'>): boolean {
  return job.status === 'running' || job.status === 'queued'
}

const TERMINAL_JOB_STATUSES = new Set(['done', 'failed', 'interrupted', 'canceled'])

/**
 * Jobs that just finished since the previous poll: an active job that is now
 * terminal, or a brand new job id that already ended between two polls.
 */
export function finishedJobsBetween<T extends { id: number; status: string }>(
  prevSeen: Set<number>,
  prevActive: Set<number>,
  items: T[],
): T[] {
  return items.filter(
    (j) =>
      !isActiveJob(j) &&
      TERMINAL_JOB_STATUSES.has(j.status) &&
      (prevActive.has(j.id) || !prevSeen.has(j.id)),
  )
}

export type JobTiming = {
  created_at?: string
  started_at?: string
  finished_at?: string
}

export function formatElapsed(sec: number): string {
  const s = Math.max(0, Math.round(sec))
  if (s < 60) return `${s} 秒`
  if (s < 3600) {
    const m = Math.floor(s / 60)
    const r = s % 60
    return r > 0 ? `${m} 分 ${r} 秒` : `${m} 分`
  }
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  return m > 0 ? `${h} 小时 ${m} 分` : `${h} 小时`
}

/** Elapsed runtime for an active job, or total duration once finished. */
export function jobElapsedText(job: JobTiming, nowMs: number = Date.now()): string {
  const startRaw = job.started_at || job.created_at
  if (!startRaw) return ''
  const start = Date.parse(startRaw)
  if (!Number.isFinite(start)) return ''
  const end = job.finished_at ? Date.parse(job.finished_at) : NaN
  const endMs = Number.isFinite(end) ? end : nowMs
  return formatElapsed(Math.max(0, (endMs - start) / 1000))
}


export const ACTIVE_JOB_POLL_MS = 2000
export const IDLE_JOB_POLL_MS = 30000

/** TaskDock poll cadence: 2s while a job is active, 30s idle (actions invalidate immediately). */
export function jobPollIntervalMs(hasActive: boolean): number {
  return hasActive ? ACTIVE_JOB_POLL_MS : IDLE_JOB_POLL_MS
}

/** Badge text beside an active task: scan shows its stage, others show %/status. */
export function jobProgressBadge(info: JobProgressInfo): string {
  if (info.stageText) return info.stageText
  return info.indeterminate ? '进行中' : `${info.pct ?? 0}%`
}
