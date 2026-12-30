import { describe, expect, it } from 'vitest'
import { ApiError, fmtClock, isUpstreamUnavailable } from './api'

describe('isUpstreamUnavailable', () => {
  it('matches 503 with code=115_unavailable', () => {
    expect(isUpstreamUnavailable(new ApiError(503, '115 服务暂时异常，请稍后重试', '115_unavailable'))).toBe(true)
  })
  it('rejects other errors', () => {
    expect(isUpstreamUnavailable(new ApiError(503, '115 is not configured'))).toBe(false)
    expect(isUpstreamUnavailable(new ApiError(502, 'x', '115_unavailable'))).toBe(false)
    expect(isUpstreamUnavailable(new Error('boom'))).toBe(false)
    expect(isUpstreamUnavailable(null)).toBe(false)
  })
})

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
