import { useCallback, useEffect, useRef, useState } from 'react'
import { fmtClock } from '../../api'
import { useEscapeHandler } from '../../escape'
import {
  DOUBLE_TAP_MS,
  DOUBLE_TAP_SEEK_SECONDS,
  HOLD_DELAY_MS,
  HOLD_PLAYBACK_RATE,
  clampSeekTime,
  doubleTapZone,
  swipeSeekTarget,
} from '../../gestures'
import type { PlayerRefs } from './usePlayerRefs'

/** 触屏手势（点按/双击/滑动/长按/音量）与键盘快捷键。 */
export function useGestures({
  refs,
  touch,
  isFullscreen,
  webFullscreen,
  setWebFullscreen,
  toggleWebFullscreen,
  setShowControls,
  poke,
  seekTo,
  togglePlay,
  seekBy,
  toggleMute,
  toggleFullscreen,
  screenshot,
}: {
  refs: PlayerRefs
  touch: boolean
  isFullscreen: boolean
  webFullscreen: boolean
  setWebFullscreen: (v: boolean) => void
  toggleWebFullscreen: () => void
  setShowControls: (v: boolean) => void
  poke: () => void
  seekTo: (t: number) => void
  togglePlay: () => void
  seekBy: (delta: number) => void
  toggleMute: () => void
  toggleFullscreen: () => void
  screenshot: () => void
}) {
  const { videoRef, containerRef, showControlsRef } = refs
  const [gestureHint, setGestureHint] = useState('')
  const hintTimerRef = useRef<number | null>(null)
  const showGestureHint = useCallback((text: string, hideMs: number) => {
    if (hintTimerRef.current) window.clearTimeout(hintTimerRef.current)
    hintTimerRef.current = null
    setGestureHint(text)
    if (hideMs > 0) {
      hintTimerRef.current = window.setTimeout(() => {
        setGestureHint('')
        hintTimerRef.current = null
      }, hideMs)
    }
  }, [])

  const hideGestureHintSoon = useCallback((delay = 600) => {
    if (hintTimerRef.current) window.clearTimeout(hintTimerRef.current)
    hintTimerRef.current = window.setTimeout(() => {
      setGestureHint('')
      hintTimerRef.current = null
    }, delay)
  }, [])

  // Tablet / touch gestures (mirrors Peach touch-controls.ts):
  // - single tap: show/hide controls
  // - double tap left/right 35%: seek -/+10s; center: play/pause
  // - horizontal drag: preview seek, seek only on release (avoids re-buffering)
  // - long press 500ms: temporary 2x speed, restore on release
  // - vertical drag in fullscreen on right half: volume
  useEffect(() => {
    if (!touch) return
    const root = containerRef.current
    const v = videoRef.current
    if (!root || !v) return
    type Gesture = {
      id: number
      x: number
      y: number
      w: number
      h: number
      from: number
      volume: number
      muted: boolean
      axis: '' | 'seek' | 'volume' | 'hold' | 'scroll'
      moved: boolean
      rate?: number
      to?: number
      visible: boolean
    }
    let g: Gesture | null = null
    let holdTimer: number | undefined
    let tapTimer: number | undefined
    let lastTap: { at: number; zone: number } | null = null
    const pointers = new Set<number>()
    const onSurface = (target: EventTarget | null) =>
      !(target instanceof Element && target.closest('button, a, input, select, textarea, label, [role="button"], [role="slider"], [data-player-controls]'))
    const clearHint = () => {
      if (hintTimerRef.current) window.clearTimeout(hintTimerRef.current)
      hintTimerRef.current = null
      setGestureHint('')
    }
    const cancel = () => {
      clearTimeout(holdTimer)
      clearTimeout(tapTimer)
      lastTap = null
      if (g?.rate !== undefined) v.playbackRate = g.rate
      if (g?.axis === 'volume') {
        v.volume = g.volume
        v.muted = g.muted
      }
      g = null
      pointers.clear()
      clearHint()
    }
    const onDown = (e: PointerEvent) => {
      if (e.pointerType === 'mouse') return
      if (!onSurface(e.target)) return
      pointers.add(e.pointerId)
      if (pointers.size > 1) {
        cancel()
        return
      }
      const rect = root.getBoundingClientRect()
      g = {
        id: e.pointerId,
        x: e.clientX,
        y: e.clientY,
        w: Math.max(rect.width, 1),
        h: Math.max(rect.height, 1),
        from: v.currentTime,
        volume: v.volume,
        muted: v.muted,
        axis: '',
        moved: false,
        visible: showControlsRef.current,
      }
      try {
        root.setPointerCapture?.(e.pointerId)
      } catch {
        /* capture unsupported */
      }
      poke()
      holdTimer = window.setTimeout(() => {
        if (!g || g.axis) return
        if (v.paused || v.ended) return
        clearTimeout(tapTimer)
        lastTap = null
        g.axis = 'hold'
        g.rate = v.playbackRate
        v.playbackRate = Math.max(HOLD_PLAYBACK_RATE, g.rate)
        showGestureHint(`${v.playbackRate}× 倍速播放中`, 0)
      }, HOLD_DELAY_MS)
    }
    const onMove = (e: PointerEvent) => {
      const cur = g
      if (!cur || cur.id !== e.pointerId) return
      const dx = e.clientX - cur.x
      const dy = e.clientY - cur.y
      if (Math.max(Math.abs(dx), Math.abs(dy)) < 12) return
      cur.moved = true
      if (!cur.axis) {
        clearTimeout(holdTimer)
        clearTimeout(tapTimer)
        lastTap = null
        const full = isFullscreen || webFullscreen
        const rect = root.getBoundingClientRect()
        if (Math.abs(dx) > Math.abs(dy) * 1.2) cur.axis = 'seek'
        else if (full && cur.x - rect.left > rect.width / 2) cur.axis = 'volume'
        else cur.axis = 'scroll'
      }
      if (cur.axis === 'seek') {
        if (e.cancelable) e.preventDefault()
        const total = isFinite(v.duration) ? v.duration : 0
        const target = swipeSeekTarget(cur.from, dx, cur.w, total)
        if (target === null) {
          cur.to = undefined
          showGestureHint('时长未知', 0)
          return
        }
        cur.to = target
        const delta = target - cur.from
        showGestureHint(`${delta >= 0 ? '快进' : '快退'} ${fmtClock(Math.abs(delta))} → ${fmtClock(target)}`, 0)
      } else if (cur.axis === 'volume') {
        if (e.cancelable) e.preventDefault()
        const vol = Math.max(0, Math.min(1, cur.volume - dy / cur.h))
        v.volume = vol
        v.muted = vol === 0
        const supported = Math.abs(v.volume - vol) < 0.01
        showGestureHint(supported ? `音量 ${Math.round(v.volume * 100)}%` : '请使用设备音量键', 0)
      }
    }
    const onUp = (e: PointerEvent) => {
      const cur = g
      if (!cur || cur.id !== e.pointerId) return
      pointers.delete(e.pointerId)
      clearTimeout(holdTimer)
      g = null
      try {
        root.releasePointerCapture?.(e.pointerId)
      } catch {
        /* already released */
      }
      if (cur.rate !== undefined) v.playbackRate = cur.rate
      if (cur.axis === 'seek') {
        if (cur.to != null) {
          seekTo(cur.to)
          showGestureHint(`已定位到 ${fmtClock(cur.to)}`, 800)
        } else {
          setGestureHint('')
        }
        return
      }
      if (cur.axis === 'hold' || cur.axis === 'volume') {
        hideGestureHintSoon(700)
        return
      }
      if (cur.axis === 'scroll') {
        setGestureHint('')
        return
      }
      if (cur.moved) return
      const rect = root.getBoundingClientRect()
      const zone = doubleTapZone(cur.x, rect.left, rect.width)
      if (lastTap && Date.now() - lastTap.at < DOUBLE_TAP_MS && lastTap.zone === zone) {
        clearTimeout(tapTimer)
        lastTap = null
        if (zone !== 0) {
          const total = isFinite(v.duration) ? v.duration : 0
          const target = clampSeekTime((v.currentTime || 0) + zone * DOUBLE_TAP_SEEK_SECONDS, total)
          seekTo(target)
          showGestureHint(`${zone > 0 ? '快进' : '快退'} ${DOUBLE_TAP_SEEK_SECONDS} 秒 · ${fmtClock(target)}`, 900)
        } else {
          togglePlay()
        }
      } else {
        clearTimeout(tapTimer)
        lastTap = { at: Date.now(), zone }
        tapTimer = window.setTimeout(() => {
          lastTap = null
          if (!v.paused && !v.ended && cur.visible) setShowControls(false)
          else poke()
        }, DOUBLE_TAP_MS)
      }
    }
    const onCancel = () => cancel()
    const onVisibility = () => {
      if (document.hidden) cancel()
    }
    root.addEventListener('pointerdown', onDown)
    root.addEventListener('pointermove', onMove, { passive: false })
    window.addEventListener('pointerup', onUp)
    window.addEventListener('pointercancel', onCancel)
    document.addEventListener('visibilitychange', onVisibility)
    v.addEventListener('emptied', onCancel)
    return () => {
      root.removeEventListener('pointerdown', onDown)
      root.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      window.removeEventListener('pointercancel', onCancel)
      document.removeEventListener('visibilitychange', onVisibility)
      v.removeEventListener('emptied', onCancel)
      clearTimeout(holdTimer)
      clearTimeout(tapTimer)
    }
  }, [touch, isFullscreen, webFullscreen, poke, seekTo, togglePlay, showGestureHint, hideGestureHintSoon])

  // Keyboard shortcuts (ignore while typing in inputs/selects).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null
      if (el && (/^(INPUT|SELECT|TEXTAREA)$/.test(el.tagName) || el.isContentEditable)) return
      const k = e.key
      if (k === 'w' || k === 'W') {
        e.preventDefault()
        toggleWebFullscreen()
      } else if (k === ' ' || k === 'k' || k === 'K') {
        e.preventDefault()
        togglePlay()
      } else if (k === 'ArrowLeft') {
        e.preventDefault()
        seekBy(-10)
      } else if (k === 'ArrowRight') {
        e.preventDefault()
        seekBy(10)
      } else if (k === 'f' || k === 'F') {
        e.preventDefault()
        toggleFullscreen()
      } else if (k === 'm' || k === 'M') {
        e.preventDefault()
        toggleMute()
      } else if (k === 'c' || k === 'C') {
        if (!e.metaKey && !e.ctrlKey) {
          e.preventDefault()
          screenshot()
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [togglePlay, seekBy, toggleFullscreen, toggleMute, screenshot, webFullscreen, toggleWebFullscreen])
  // Esc = 退出网页全屏（注册进 escape 栈：网页全屏时后注册，先拿到 Esc，
  // 不会落到页面级的「返回」）。
  useEscapeHandler(({ fromField }) => {
    if (fromField || !webFullscreen) return false
    setWebFullscreen(false)
    return true
  })
  return { gestureHint }
}
