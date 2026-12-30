import { useEffect, useRef } from 'react'
import type { Plan } from '../../api'
import { diagLog } from '../../diag'
import type { PlayerRefs } from './usePlayerRefs'

// 115 服务暂时异常（/stream 与 HLS 分片返回 503）时的重试节奏：弹窗提示，
// 每 5 秒重试一次，115 恢复后自动继续播放。
const UPSTREAM_RETRY_MS = 5000

/** 把 plan 的播放源挂到 video 元素（range/remux 直放或 hls.js），并监听直放失败回退转码。 */
export function useHls({
  plan,
  fallbackToTranscode,
  setError,
  setUpstreamDown,
  refs,
}: {
  plan: { data?: Plan }
  fallbackToTranscode: () => void
  setError: (v: string) => void
  setUpstreamDown: (down: boolean) => void
  refs: PlayerRefs
}) {
  const { videoRef } = refs
  const hlsRef = useRef<{ destroy: () => void } | null>(null)
  // Attach the planned source (direct/remux range or HLS) to the video element.
  useEffect(() => {
    const v = videoRef.current
    const p = plan.data
    if (!v || !p || !p.src || p.processing) return
    let cancelled = false
    let retryTimer: number | undefined
    const cleanup = () => {
      if (retryTimer) window.clearTimeout(retryTimer)
      retryTimer = undefined
      if (hlsRef.current) {
        hlsRef.current.destroy()
        hlsRef.current = null
      }
    }
    cleanup()
    setError('')
    if (p.protocol === 'hls') {
      import('hls.js').then(({ default: Hls }) => {
        if (cancelled) return
        if (!Hls.isSupported()) {
          setError('浏览器不支持 HLS 播放')
          return
        }
        const hls = new Hls({
          maxBufferLength: 30,
          maxBufferSize: 60_000_000,
          // On-demand segment transcoding can sit behind a short per-source
          // queue; hls.js 1.7's default 10s TTFB aborts a segment that the
          // server is still encoding (fragLoadTimeOut). Keep a generous
          // first-byte window while retries still recover transient errors.
          fragLoadPolicy: {
            default: {
              maxTimeToFirstByteMs: 30_000,
              maxLoadTimeMs: 120_000,
              timeoutRetry: { maxNumRetry: 4, retryDelayMs: 0, maxRetryDelayMs: 0 },
              errorRetry: { maxNumRetry: 6, retryDelayMs: 1_000, maxRetryDelayMs: 8_000 },
            },
          },
        })
        hlsRef.current = hls
        hls.loadSource(p.src!)
        hls.attachMedia(v)
        hls.on(Hls.Events.MANIFEST_PARSED, () => {
          diagLog('hls', { fileIdHint: p.src, ev: 'manifest' })
          if (!cancelled) v.play().catch(() => {})
        })
        // 分片能加载 = 115 已恢复，关掉提示。
        hls.on(Hls.Events.FRAG_LOADED, () => setUpstreamDown(false))
        hls.on(Hls.Events.ERROR, (_evt, data) => {
          diagLog('hls', {
            ev: 'error',
            errType: data.type,
            details: data.details,
            fatal: !!data.fatal,
            status: data.response?.code,
            url: data.url || data.frag?.url || data.context?.url || '',
          })
          if (data.response?.code === 503) {
            // 115 服务暂时异常：弹窗提示。非致命错误由 hls.js 按自己的
            // errorRetry 重试；致命后由我们每 5 秒 startLoad 继续重试。
            setUpstreamDown(true)
            if (data.fatal) {
              if (retryTimer) window.clearTimeout(retryTimer)
              retryTimer = window.setTimeout(() => {
                retryTimer = undefined
                if (!cancelled) hls.startLoad()
              }, UPSTREAM_RETRY_MS)
            }
            return
          }
          if (data.fatal) setError('HLS 播放失败：' + (data.details || data.type))
        })
      })
    } else {
      v.src = p.src
      v.load()
      v.play().catch(() => {})
    }
    return () => {
      cancelled = true
      cleanup()
    }
  }, [plan.data?.src, plan.data?.protocol, plan.data?.processing])

  // Direct-play failure watch (mirrors Peach decode-support.ts watchDecoding):
  // error codes 3/4 (decode / src unsupported), or a silent black screen after
  // 4s of visible playback (time advances while decoded frames = 0 / width 0),
  // marks this file as undecodable on this page and re-plans with decode=''
  // so the server serves HLS transcode. Scope: current page, per file.
  // 直放（range）拿不到 HTTP 状态码：video error 后用 1 字节 Range 探 /stream，
  // 503 = 115 服务暂时异常 → 弹窗 + 5 秒后从当前进度重试，不算解码失败。
  useEffect(() => {
    const v = videoRef.current
    const p = plan.data
    if (!v || !p?.src || p.processing) return
    let cancelled = false
    let done = false
    let timer: number | undefined
    let reloadTimer: number | undefined
    let startedAt = 0
    const isHls = p.protocol === 'hls'
    const fail = (reason: string) => {
      if (done || cancelled) return
      done = true
      if (timer) window.clearTimeout(timer)
      if (isHls) setError('视频解码失败：' + reason)
      else fallbackToTranscode()
    }
    const scheduleDirectReload = () => {
      if (reloadTimer) window.clearTimeout(reloadTimer)
      reloadTimer = window.setTimeout(() => {
        reloadTimer = undefined
        if (cancelled || done) return
        const pos = v.currentTime > 0 ? v.currentTime : 0
        const onMeta = () => {
          v.removeEventListener('loadedmetadata', onMeta)
          if (pos > 0 && Math.abs(v.currentTime - pos) > 1) {
            try {
              v.currentTime = pos
            } catch {
              /* ignore */
            }
          }
        }
        v.addEventListener('loadedmetadata', onMeta)
        v.src = p.src!
        v.load()
        v.play().catch(() => {})
      }, UPSTREAM_RETRY_MS)
    }
    const onErr = () => {
      const code = v.error?.code
      if (code == null) return
      if (isHls) {
        if (code === 3 || code === 4) fail('MediaError ' + code)
        return
      }
      fetch(p.src!, { headers: { Range: 'bytes=0-1' } })
        .then((r) => {
          if (cancelled || done) return
          if (r.status === 503) {
            setUpstreamDown(true)
            scheduleDirectReload()
            return
          }
          if (code === 3 || code === 4) fail('MediaError ' + code)
        })
        .catch(() => {
          if (!cancelled && !done && (code === 3 || code === 4)) fail('MediaError ' + code)
        })
    }
    const onPlaying = () => {
      setUpstreamDown(false)
      if (done || timer) return
      startedAt = v.currentTime
      timer = window.setTimeout(() => {
        timer = undefined
        if (done || cancelled || v.paused || v.ended) return
        if (document.visibilityState !== 'visible') return
        if (v.currentTime - startedAt < 1) return
        const q = typeof v.getVideoPlaybackQuality === 'function' ? v.getVideoPlaybackQuality() : null
        const frames = q ? q.totalVideoFrames : null
        if ((frames !== null && frames === 0) || !v.videoWidth) fail('静默黑屏（0 帧）')
        else done = true
      }, 4000)
    }
    v.addEventListener('error', onErr)
    v.addEventListener('playing', onPlaying)
    return () => {
      cancelled = true
      if (timer) window.clearTimeout(timer)
      if (reloadTimer) window.clearTimeout(reloadTimer)
      v.removeEventListener('error', onErr)
      v.removeEventListener('playing', onPlaying)
    }
  }, [plan.data?.src, plan.data?.protocol, plan.data?.processing, fallbackToTranscode])
}
