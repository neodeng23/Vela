import { useMemo } from 'react'

export type DeviceProfile = {
  mobile: boolean
  headset: boolean
  maxBitrate: number
  maxWidth: number
  posterWidth: number
}

let cached: DeviceProfile | null = null

/** Client device profile: drives default bitrate/width caps and poster size. */
export function getDeviceProfile(): DeviceProfile {
  if (cached) return cached
  const ua = typeof navigator !== 'undefined' ? navigator.userAgent : ''
  const headset = /Pico|OculusBrowser|Quest|VR/i.test(ua)
  const mobile = headset || /Android|iPhone|iPad|iPod|Mobile/i.test(ua)
  cached = {
    mobile,
    headset,
    maxBitrate: headset ? 8_000_000 : mobile ? 10_000_000 : 0,
    maxWidth: headset || mobile ? 1920 : 0,
    posterWidth: headset ? 200 : 300,
  }
  return cached
}

export function useDeviceProfile(): DeviceProfile {
  return useMemo(() => getDeviceProfile(), [])
}

/** Probe what the browser can decode directly via <video>.canPlayType. */
export function detectBrowserDecode(): string {
  if (typeof document === 'undefined') return ''
  const v = document.createElement('video')
  const out: string[] = []
  if (v.canPlayType('video/mp4; codecs="hvc1.1.6.L153.B0"')) out.push('hevc')
  if (v.canPlayType('video/mp4; codecs="hvc1.2.4.L153.B0"')) out.push('hevc10')
  return out.join(',')
}

export function resetDeviceProfileForTest(): void {
  cached = null
}
