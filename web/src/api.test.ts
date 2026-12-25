import { describe, expect, it } from 'vitest'
import { fmtClock } from './api'

describe('fmtClock', () => {
  it('formats short durations', () => {
    expect(fmtClock(0)).toBe('0:00')
    expect(fmtClock(65)).toBe('1:05')
    expect(fmtClock(3599)).toBe('59:59')
  })
  it('formats hours', () => {
    expect(fmtClock(3600)).toBe('1:00:00')
    expect(fmtClock(3661)).toBe('1:01:01')
  })
  it('handles invalid values', () => {
    expect(fmtClock(undefined)).toBe('0:00')
    expect(fmtClock(NaN)).toBe('0:00')
    expect(fmtClock(-5)).toBe('0:00')
  })
})
