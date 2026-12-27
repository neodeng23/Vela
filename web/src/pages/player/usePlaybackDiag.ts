import { useEffect } from 'react'
import type { Plan } from '../../api'
import { diagLog } from '../../diag'
import type { PlayerRefs } from './usePlayerRefs'

type VideoStat = Record<string, unknown>

function videoStat(v: HTMLVideoElement, extra: VideoStat = {}): VideoStat {
  const q = typeof v.getVideoPlaybackQuality === 'function' ? v.getVideoPlaybackQuality() : null
  let buf = 0
  try {
    if (v.buffered.length > 0) buf = Math.max(0, v.buffered.end(v.buffered.length - 1) - v.currentTime)
  } catch {
    /* ignore */
  }
  return {
    t: +v.currentTime.toFixed(1),
    dur: Number.isFinite(v.duration) ? +v.duration.toFixed(1) : 0,
    rs: v.readyState,
    paused: v.paused,
    buf: +buf.toFixed(1),
    w: v.videoWidth,
    h: v.videoHeight,
    dropped: q?.droppedVideoFrames ?? 0,
    frames: q?.totalVideoFrames ?? 0,
    hidden: typeof document !== 'undefined' && document.visibilityState !== 'visible',
    ...extra,
  }
}

const VIDEO_EVENTS = [
  'loadstart',
  'loadedmetadata',
  'canplay',
  'playing',
  'waiting',
  'stalled',
  'seeking',
  'seeked',
  'ended',
  'error',
  'pause',
]

/** 播放诊断：把 plan、video 事件、卡顿与每 5 秒心跳上报到 /api/client-log。 */
export function usePlaybackDiag({
  fileId,
  plan,
  refs,
}: {
  fileId: number
  plan?: Plan
  refs: PlayerRefs
}) {
  const { videoRef } = refs
  useEffect(() => {
    if (!fileId) return
    diagLog('plan', {
      fileId,
      level: plan?.level,
      protocol: plan?.protocol,
      reason: plan?.reason,
    })
  }, [fileId, plan?.level, plan?.protocol, plan?.reason])

  useEffect(() => {
    const v = videoRef.current
    if (!v || !fileId) return
    const handlers: Array<[string, EventListener]> = VIDEO_EVENTS.map((ev) => {
      const fn: EventListener = () => {
        diagLog('video', {
          fileId,
          ev,
          ...videoStat(v),
          ...(v.error ? { errCode: v.error.code, errMsg: v.error.message } : {}),
        })
      }
      v.addEventListener(ev, fn)
      return [ev, fn]
    })
    const hb = window.setInterval(() => {
      if (!v.paused) diagLog('hb', { fileId, ...videoStat(v) })
    }, 5000)
    return () => {
      for (const [ev, fn] of handlers) v.removeEventListener(ev, fn)
      window.clearInterval(hb)
    }
  }, [videoRef, fileId])
}
