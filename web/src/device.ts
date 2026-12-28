import { useMemo } from 'react'

export type DeviceProfile = {
  mobile: boolean
  tablet: boolean
  headset: boolean
  touch: boolean
  maxBitrate: number
  maxWidth: number
  posterWidth: number
}

let cached: DeviceProfile | null = null

/** Client device profile: drives default bitrate/width caps, poster size and touch layout. */
export function getDeviceProfile(): DeviceProfile {
  if (cached) return cached
  const ua = typeof navigator !== 'undefined' ? navigator.userAgent || '' : ''
  const touchPoints =
    typeof navigator !== 'undefined' && typeof navigator.maxTouchPoints === 'number' ? navigator.maxTouchPoints : 0
  const headset = /Pico|OculusBrowser|Quest|VR/i.test(ua)
  const iPadOS = /Macintosh/i.test(ua) && touchPoints > 1
  const coarse =
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(pointer: coarse)').matches
  const screenLong =
    typeof window !== 'undefined' && window.screen
      ? Math.max(window.screen.width || 0, window.screen.height || 0)
      : 0
  // Android Chrome/小米平板 can request the desktop site: the UA then looks
  // like desktop Linux and (on some builds) pointer is reported as fine. A
  // large touch screen is still a tablet; without the 1080p/10Mbps caps the
  // server transcodes 4K HEVC to 4K H.264, which takes longer than hls.js's
  // time-to-first-byte budget.
  const bigTouch = touchPoints > 0 && screenLong >= 1024
  const tablet = /iPad/i.test(ua) || iPadOS || (/Android/i.test(ua) && !/Mobile/i.test(ua)) || bigTouch
  const mobile = headset || tablet || /Android|iPhone|iPod|Mobile/i.test(ua) || (coarse && touchPoints > 0)
  cached = {
    mobile,
    tablet,
    headset,
    touch: touchPoints > 0 || coarse || mobile,
    // Headset: no flat bitrate/width cap — the server's headset rule
    // (H.264 8-bit ≤4096 direct-plays, anything else transcodes to
    // 1920/8M) is codec-based and sent via `device=headset`. A flat cap
    // here forced every 4K VR file through on-demand transcoding, which
    // made each seek wait for a freshly encoded segment.
    maxBitrate: headset ? 0 : mobile ? 10_000_000 : 0,
    maxWidth: headset ? 0 : mobile ? 1920 : 0,
    posterWidth: headset ? 200 : 300,
  }
  return cached
}

export function useDeviceProfile(): DeviceProfile {
  return useMemo(() => getDeviceProfile(), [])
}

/* HEVC capability probe. Mirrors Peach decode-support.ts: canPlayType is only
 * a first filter; when navigator.mediaCapabilities exists, ask decodingInfo at
 * a realistic 1080p/8Mbps/30fps profile. Android/小米平板 Chrome often answers
 * canPlayType optimistically while hardware cannot decode 10-bit HEVC, so
 * trusting canPlayType alone sends HEVC originals that render black. */
const HEVC_MAIN = 'hvc1.1.6.L153.B0'
const HEVC_MAIN10 = 'hvc1.2.4.L153.B0'
const HEVC_HEV1 = 'hev1.1.6.L153.B0'

let decodeProbe: Promise<string> | null = null

async function canDecode(video: HTMLVideoElement, codec: string): Promise<boolean> {
  const type = `video/mp4; codecs="${codec}"`
  try {
    if (!video.canPlayType(type)) return false
  } catch {
    return false
  }
  const capabilities = (navigator as Navigator & { mediaCapabilities?: MediaCapabilities }).mediaCapabilities
  if (typeof capabilities?.decodingInfo !== 'function') return true
  try {
    const result = await capabilities.decodingInfo({
      type: 'file',
      video: { contentType: type, width: 1920, height: 1080, bitrate: 8_000_000, framerate: 30 },
    })
    return !!result.supported
  } catch {
    return false
  }
}

/** Report decodable HEVC profiles ("hevc,hevc10,hev1") or '' (server transcodes). */
export function probeBrowserDecode(): Promise<string> {
  if (!decodeProbe) {
    decodeProbe = (async () => {
      if (typeof document === 'undefined') return ''
      const v = document.createElement('video')
      if (!(await canDecode(v, HEVC_MAIN))) return ''
      const out = ['hevc']
      if (await canDecode(v, HEVC_MAIN10)) out.push('hevc10')
      if (await canDecode(v, HEVC_HEV1)) out.push('hev1')
      return out.join(',')
    })()
  }
  return decodeProbe
}

export function resetDeviceProfileForTest(): void {
  cached = null
  decodeProbe = null
}
