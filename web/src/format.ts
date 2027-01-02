const SIZE_UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'] as const

/** Single platform-wide size formatter: always xx.xx + unit, 1024-based. */
export function fmtBytes(n?: number): string {
  if (n == null || !Number.isFinite(n) || n < 0) return '0.00 B'
  let value = n
  let idx = 0
  while (value >= 1024 && idx < SIZE_UNITS.length - 1) {
    value /= 1024
    idx++
  }
  return `${value.toFixed(2)} ${SIZE_UNITS[idx]}`
}

/** Human-readable source label for a work's critic_rating (field_owners). */
export function ratingSourceLabel(source?: string): string {
  if (!source) return '评分来源未知'
  if (source === 'user') return '手动设置的评分'
  if (source === 'scrape:tmdb') return 'TMDB 用户评分（10 分制）'
  if (source === 'scrape:javdb') return 'JavDB 用户评分（5 分制）'
  if (source === 'scrape:dmm') return 'DMM 评分'
  if (source === 'scrape:r18dev') return 'r18.dev 评分'
  if (source.startsWith('import:')) return `导入自 ${source.slice('import:'.length)}`
  if (source.startsWith('scrape:')) return `刮削自 ${source.slice('scrape:'.length)}`
  return source
}

/** Rating scale: JavDB scores are 5-point, TMDB is 10-point. */
export function ratingScale(source?: string): number {
  return source === 'scrape:javdb' ? 5 : 10
}

/** RFC3339 时间戳 → 本地「MM-DD HH:mm」；无效返回原串。 */
export function fmtLocalDateTime(iso?: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}
