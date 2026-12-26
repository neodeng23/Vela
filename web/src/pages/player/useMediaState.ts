import { useEffect } from 'react'
import { patchPlayPrefs } from '../../prefs'
import type { PlayerRefs } from './usePlayerRefs'

/** video 元素事件 → React 状态同步，以及记住的音量/静音/倍速的应用。 */
export function useMediaState({
  refs,
  setShowControls,
  setError,
  setPlaying,
  setCurrent,
  setDuration,
  setVolume,
  setMuted,
  setRate,
}: {
  refs: PlayerRefs
  setShowControls: (v: boolean) => void
  setError: (v: string) => void
  setPlaying: (v: boolean) => void
  setCurrent: (v: number) => void
  setDuration: (v: number) => void
  setVolume: (v: number) => void
  setMuted: (v: boolean) => void
  setRate: (v: number) => void
}) {
  const { videoRef, prefsRef } = refs
  // Media element state → React state.
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const onTime = () => setCurrent(v.currentTime || 0)
    const onDur = () => setDuration(isFinite(v.duration) ? v.duration : 0)
    const onPlay = () => setPlaying(true)
    const onPause = () => {
      setPlaying(false)
      setShowControls(true)
    }
    const onEnded = () => {
      setPlaying(false)
      setShowControls(true)
    }
    const onVol = () => {
      setVolume(v.volume)
      setMuted(v.muted)
      prefsRef.current = patchPlayPrefs({ volume: v.volume, muted: v.muted })
    }
    const onRate = () => {
      setRate(v.playbackRate)
      prefsRef.current = patchPlayPrefs({ rate: v.playbackRate })
    }
    const onErr = () => {
      const code = v.error?.code
      setError(code ? `视频播放出错（MediaError ${code}）` : '视频播放出错')
    }
    v.addEventListener('timeupdate', onTime)
    v.addEventListener('durationchange', onDur)
    v.addEventListener('loadedmetadata', onDur)
    v.addEventListener('play', onPlay)
    v.addEventListener('playing', onPlay)
    v.addEventListener('pause', onPause)
    v.addEventListener('ended', onEnded)
    v.addEventListener('volumechange', onVol)
    v.addEventListener('ratechange', onRate)
    v.addEventListener('error', onErr)
    return () => {
      v.removeEventListener('timeupdate', onTime)
      v.removeEventListener('durationchange', onDur)
      v.removeEventListener('loadedmetadata', onDur)
      v.removeEventListener('play', onPlay)
      v.removeEventListener('playing', onPlay)
      v.removeEventListener('pause', onPause)
      v.removeEventListener('ended', onEnded)
      v.removeEventListener('volumechange', onVol)
      v.removeEventListener('ratechange', onRate)
      v.removeEventListener('error', onErr)
    }
  }, [])

  // Apply remembered volume/mute/rate as soon as the element exists, before metadata.
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const p = prefsRef.current
    v.volume = Math.max(0, Math.min(1, p.volume))
    v.muted = p.muted
    v.playbackRate = p.rate
  }, [])
}
