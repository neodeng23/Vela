import { useCallback, useEffect, useRef, useState } from 'react'
import type { PlayerRefs } from './usePlayerRefs'

export const RATES = [0.5, 0.75, 1, 1.25, 1.5, 2]

/** 播放控制：控件显隐、播放/暂停、跳转、静音。 */
export function usePlaybackControls({
  refs,
  playing,
  setCurrent,
  setResumePrompt,
}: {
  refs: PlayerRefs
  playing: boolean
  setCurrent: (v: number) => void
  setResumePrompt: (v: number | null) => void
}) {
  const { videoRef, showControlsRef, resumeResolvedRef } = refs
  const [showControls, setShowControls] = useState(true)
  const hideTimer = useRef<number | null>(null)
  showControlsRef.current = showControls
  const poke = useCallback(() => {
    setShowControls(true)
    if (hideTimer.current) window.clearTimeout(hideTimer.current)
    hideTimer.current = window.setTimeout(() => {
      const v = videoRef.current
      if (v && !v.paused && !v.ended) setShowControls(false)
    }, 3000)
  }, [])

  useEffect(() => {
    poke()
    return () => {
      if (hideTimer.current) window.clearTimeout(hideTimer.current)
    }
  }, [poke, playing])

  const togglePlay = useCallback(() => {
    const v = videoRef.current
    if (!v) return
    if (v.paused || v.ended) {
      v.play().catch(() => {})
    } else {
      v.pause()
    }
    poke()
  }, [poke])

  const seekTo = useCallback((t: number) => {
    const v = videoRef.current
    if (!v) return
    if (!resumeResolvedRef.current) {
      resumeResolvedRef.current = true
      setResumePrompt(null)
    }
    const max = isFinite(v.duration) ? v.duration : t
    const next = Math.max(0, Math.min(max, t))
    v.currentTime = next
    setCurrent(next)
  }, [])

  const seekBy = useCallback(
    (delta: number) => {
      const v = videoRef.current
      if (!v) return
      seekTo((v.currentTime || 0) + delta)
    },
    [seekTo],
  )

  const toggleMute = useCallback(() => {
    const v = videoRef.current
    if (!v) return
    if (v.muted && v.volume === 0) {
      v.volume = 0.5
      v.muted = false
    } else {
      v.muted = !v.muted
    }
  }, [])
  return { showControls, setShowControls, poke, togglePlay, seekTo, seekBy, toggleMute }
}
