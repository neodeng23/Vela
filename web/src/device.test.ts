import { afterEach, describe, expect, it, vi } from 'vitest'
import { getDeviceProfile, probeBrowserDecode, resetDeviceProfileForTest } from './device'

afterEach(() => {
  vi.unstubAllGlobals()
  resetDeviceProfileForTest()
})

describe('getDeviceProfile', () => {
  it('desktop gets full width and bitrate', () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)' })
    const p = getDeviceProfile()
    expect(p.mobile).toBe(false)
    expect(p.tablet).toBe(false)
    expect(p.touch).toBe(false)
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
  it('tablet (iPad / Android tablet) is touch + capped', () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X)', maxTouchPoints: 5 })
    let p = getDeviceProfile()
    expect(p.tablet).toBe(true)
    expect(p.mobile).toBe(true)
    expect(p.touch).toBe(true)
    expect(p.maxBitrate).toBe(10_000_000)
    resetDeviceProfileForTest()
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (Linux; Android 14; SM-X710)', maxTouchPoints: 5 })
    p = getDeviceProfile()
    expect(p.tablet).toBe(true)
    expect(p.touch).toBe(true)
  })
  it('tablet in desktop-site mode is still touch + capped via coarse pointer', () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/142.0.0.0 Safari/537.36', maxTouchPoints: 5 })
    vi.stubGlobal('window', {
      matchMedia: (q: string) => ({ matches: q.includes('coarse'), media: q, addListener() {}, removeListener() {} }),
      screen: { width: 3200, height: 2136 },
    })
    const p = getDeviceProfile()
    expect(p.tablet).toBe(true)
    expect(p.mobile).toBe(true)
    expect(p.touch).toBe(true)
    expect(p.maxBitrate).toBe(10_000_000)
    expect(p.maxWidth).toBe(1920)
  })
  it('tablet in desktop-site mode with fine pointer is still touch + capped', () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/142.0.0.0 Safari/537.36', maxTouchPoints: 5 })
    vi.stubGlobal('window', {
      matchMedia: (q: string) => ({ matches: false, media: q, addListener() {}, removeListener() {} }),
      screen: { width: 3200, height: 2136 },
    })
    const p = getDeviceProfile()
    expect(p.tablet).toBe(true)
    expect(p.mobile).toBe(true)
    expect(p.touch).toBe(true)
    expect(p.maxBitrate).toBe(10_000_000)
    expect(p.maxWidth).toBe(1920)
  })
  it('headset has no flat bitrate cap (server applies codec rule via device=headset)', () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (X11; Linux x86_64) Pico Neo 4' })
    const p = getDeviceProfile()
    expect(p.headset).toBe(true)
    expect(p.mobile).toBe(true)
    expect(p.maxBitrate).toBe(0)
    expect(p.maxWidth).toBe(0)
    expect(p.posterWidth).toBe(200)
  })
})

describe('probeBrowserDecode', () => {
  it('confirms canPlayType with mediaCapabilities (rejects unsupported HEVC 10-bit)', async () => {
    const canPlay = vi.fn((type: string) => (type.includes('hvc1') || type.includes('hev1') ? 'probably' : ''))
    vi.stubGlobal('document', { createElement: () => ({ canPlayType: canPlay }) })
    const decodingInfo = vi.fn(async (config: { video: { contentType: string } }) => ({
      supported: !config.video.contentType.includes('hvc1.2.4'),
    }))
    vi.stubGlobal('navigator', { mediaCapabilities: { decodingInfo } })
    expect(await probeBrowserDecode()).toBe('hevc,hev1')
    expect(decodingInfo).toHaveBeenCalledWith({
      type: 'file',
      video: { contentType: expect.stringContaining('hvc1.1.6'), width: 1920, height: 1080, bitrate: 8_000_000, framerate: 30 },
    })
  })
})
