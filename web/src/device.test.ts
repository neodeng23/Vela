import { afterEach, describe, expect, it, vi } from 'vitest'
import { getDeviceProfile, resetDeviceProfileForTest } from './device'

afterEach(() => {
  vi.unstubAllGlobals()
  resetDeviceProfileForTest()
})

describe('getDeviceProfile', () => {
  it('desktop gets full width and bitrate', () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)' })
    const p = getDeviceProfile()
    expect(p.mobile).toBe(false)
    expect(p.headset).toBe(false)
    expect(p.maxBitrate).toBe(0)
    expect(p.maxWidth).toBe(0)
    expect(p.posterWidth).toBe(300)
  })
  it('mobile gets caps', () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) Mobile' })
    const p = getDeviceProfile()
    expect(p.mobile).toBe(true)
    expect(p.maxBitrate).toBe(10_000_000)
    expect(p.maxWidth).toBe(1920)
  })
  it('headset gets lower caps', () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (X11; Linux x86_64) Pico Neo 4' })
    const p = getDeviceProfile()
    expect(p.headset).toBe(true)
    expect(p.maxBitrate).toBe(8_000_000)
    expect(p.posterWidth).toBe(200)
  })
})
