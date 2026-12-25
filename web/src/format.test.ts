import { describe, expect, it } from 'vitest'
import { fmtBytes } from './format'

describe('fmtBytes', () => {
  it('always formats xx.xx with a suitable unit', () => {
    expect(fmtBytes(1024 ** 4 * 2.5)).toBe('2.50 TB')
    expect(fmtBytes(1024 ** 3 * 5.25)).toBe('5.25 GB')
    expect(fmtBytes(1024 ** 2 * 123.4)).toBe('123.40 MB')
    expect(fmtBytes(1024 * 512)).toBe('512.00 KB')
    expect(fmtBytes(0)).toBe('0.00 B')
  })
  it('rolls over at 1024 so values never grow past three digits', () => {
    expect(fmtBytes(1024 ** 3 - 1)).toBe('1024.00 MB')
    expect(fmtBytes(1024 ** 4)).toBe('1.00 TB')
  })
})
