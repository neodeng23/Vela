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
