import { describe, expect, it } from 'vitest'
import { finishedJobsBetween, formatElapsed, isActiveJob, jobElapsedText, jobPollIntervalMs, jobProgressBadge, jobProgressInfo } from './jobProgress'

describe('jobProgressInfo', () => {
  it('shows indeterminate progress while scan is preparing/listing without a total', () => {
    const info = jobProgressInfo({ type: 'scan', status: 'running', detail: { phase: 'starting', done: 0, total: 0 } })
    expect(info.indeterminate).toBe(true)
    expect(info.pct).toBeNull()
    expect(info.label).toContain('准备扫描')

    const listing = jobProgressInfo({ type: 'scan', status: 'running', detail: { phase: 'listing', done: 0, total: 0 } })
    expect(listing.indeterminate).toBe(true)
    expect(listing.label).toContain('列出文件')
  })

  it('reports real percentage for scan listing/confirming/processing', () => {
    const listing = jobProgressInfo({ type: 'scan', status: 'running', detail: { phase: 'listing', done: 1150, total: 2300 } })
    expect(listing).toMatchObject({ pct: 50, indeterminate: false, stageText: '阶段 1/4' })
    expect(listing.label).toBe('正在列出文件 1150/2300')

    const listingLocal = jobProgressInfo({ type: 'scan', status: 'running', detail: { phase: 'listing', done: 400, total: 0 } })
    expect(listingLocal).toMatchObject({ pct: null, indeterminate: true })
    expect(listingLocal.label).toBe('正在列出文件（已发现 400 个）')

    const dirs = jobProgressInfo({ type: 'scan', status: 'running', detail: { phase: 'dirs', done: 12, total: 298 } })
    expect(dirs).toMatchObject({ pct: 4, indeterminate: false, stageText: '阶段 2/4' })
    expect(dirs.label).toBe('正在解析目录 12/298')

    const confirming = jobProgressInfo({ type: 'scan', status: 'running', detail: { phase: 'confirming', done: 2, total: 6 } })
    expect(confirming).toMatchObject({ pct: 33, indeterminate: false })
    expect(confirming.label).toBe('正在确认消失文件 2/6')

    const videos = jobProgressInfo({ type: 'scan', status: 'running', detail: { phase: 'videos', done: 3, total: 10 } })
    expect(videos).toMatchObject({ pct: 30, indeterminate: false })
    expect(videos.label).toBe('处理视频 3/10')
  })

  it('shows scrape progress as 0/N from the very start and indeterminate when total is unknown', () => {
    const started = jobProgressInfo({
      type: 'scrape',
      status: 'running',
      progress: 0,
      detail: { phase: 'scraping', done: 0, total: 20, ok: 0, not_found: 0 },
    })
    expect(started).toMatchObject({ pct: 0, indeterminate: false })
    expect(started.label).toBe('正在刮削 0/20')

    const mid = jobProgressInfo({
      type: 'scrape',
      status: 'running',
      detail: { phase: 'scraping', done: 5, total: 20, ok: 3, not_found: 1, skipped: 1, errors: 0 },
    })
    expect(mid).toMatchObject({ pct: 25, indeterminate: false })
    expect(mid.detail).toBe('成功 3 · 未找到 1 · 跳过 1')

    const preparing = jobProgressInfo({ type: 'scrape', status: 'running', detail: { phase: 'starting' } })
    expect(preparing.indeterminate).toBe(true)
    expect(preparing.label).toContain('准备刮削')
  })

  it('shows thumbs preview generation progress and the playback-waiting state', () => {
    const running = jobProgressInfo({ type: 'thumbs', status: 'running', detail: { phase: 'running', done: 24, total: 240 } })
    expect(running).toMatchObject({ pct: 10, indeterminate: false })
    expect(running.label).toContain('时间轴预览')
    const waiting = jobProgressInfo({ type: 'thumbs', status: 'running', detail: { phase: 'waiting', done: 24, total: 240 } })
    expect(waiting.pct).toBe(10)
    expect(waiting.label).toContain('等待播放')
    const queued = jobProgressInfo({ type: 'thumbs', status: 'queued', detail: { phase: 'queued', done: 0, total: 240 } })
    expect(queued.label).toContain('时间轴预览')
  })

  it('shows organize scanning as indeterminate with directory count', () => {
    const info = jobProgressInfo({ type: 'organize', status: 'running', detail: { phase: 'scanning', dirs_scanned: 12 } })
    expect(info.indeterminate).toBe(true)
    expect(info.label).toContain('12 个目录')
  })

  it('uses job progress for finished jobs and classifies active states', () => {
    const done = jobProgressInfo({ type: 'scan', status: 'done', progress: 1, detail: { new: 1 } })
    expect(done).toMatchObject({ pct: 100, indeterminate: false })
    expect(isActiveJob({ status: 'running' })).toBe(true)
    expect(isActiveJob({ status: 'queued' })).toBe(true)
    expect(isActiveJob({ status: 'done' })).toBe(false)
  })

  it('detects jobs that finish between polls only once', () => {
    const items = [
      { id: 1, status: 'done' },
      { id: 2, status: 'running' },
      { id: 3, status: 'failed' },
    ]
    // job 1 was seen active; job 3 appeared and finished between two polls.
    const finished = finishedJobsBetween(new Set([1, 2]), new Set([1, 2]), items)
    expect(finished.map((j) => j.id)).toEqual([1, 3])
    // job 2 is still active; job 1 is now known terminal -> not reported again.
    expect(finishedJobsBetween(new Set([1, 2, 3]), new Set([2]), items).map((j) => j.id)).toEqual([])
  })

  it('formats elapsed runtime for active and finished jobs', () => {
    expect(formatElapsed(0)).toBe('0 秒')
    expect(formatElapsed(59)).toBe('59 秒')
    expect(formatElapsed(60)).toBe('1 分')
    expect(formatElapsed(138)).toBe('2 分 18 秒')
    expect(formatElapsed(3660)).toBe('1 小时 1 分')
    const start = Date.parse('2026-12-30T03:00:00Z')
    expect(jobElapsedText({ started_at: '2026-12-30T03:00:00Z' }, start + 138_000)).toBe('2 分 18 秒')
    expect(
      jobElapsedText(
        { started_at: '2026-12-30T03:00:00Z', finished_at: '2026-12-30T03:02:18Z' },
        start + 999_000,
      ),
    ).toBe('2 分 18 秒')
    expect(jobElapsedText({}, start)).toBe('')
  })


  it('polls TaskDock fast only while a job is active', () => {
    expect(jobPollIntervalMs(true)).toBe(2000)
    expect(jobPollIntervalMs(false)).toBe(30000)
  })

  it('shows scan stage badge instead of global percentage while active', () => {
    const info = jobProgressInfo({ type: 'scan', status: 'running', detail: { phase: 'dirs', done: 3, total: 12 } })
    expect(jobProgressBadge(info)).toBe('阶段 2/4')
    const scrape = jobProgressInfo({ type: 'scrape', status: 'running', detail: { phase: 'scraping', done: 1, total: 4 } })
    expect(jobProgressBadge(scrape)).toBe('25%')
  })
})
