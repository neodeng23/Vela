import { useCallback, useEffect, useRef, useState } from 'react'
import type { RefObject } from 'react'

/* Monitor fullscreen (native Fullscreen API) for the web player.
 * Like Emby, the whole document goes fullscreen (documentElement, not the
 * player root) so the fullscreen state survives in-app navigation: leaving
 * the player for another page keeps the page fullscreen, and opening a video
 * again does not need another click. WebKit native video fullscreen is still
 * detected, and coarse-pointer devices lock landscape while fullscreen is
 * active (released on exit). */

type OrientationLock = ScreenOrientation & { lock?(orientation: 'landscape'): Promise<void> }

export function mobileScreen(): boolean {
  if (typeof window === 'undefined') return false
  return (
    window.matchMedia?.('(pointer: coarse)').matches ||
    /Android|iPhone|iPad|iPod/i.test(navigator.userAgent) ||
    (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
  )
}

let orientationOwner: symbol | null = null

export function lockLandscape(): () => void {
  const orientation = (typeof screen !== 'undefined' ? screen.orientation : undefined) as OrientationLock | undefined
  if (typeof orientation?.lock !== 'function' || typeof orientation?.unlock !== 'function') return () => {}
  const owner = Symbol()
  orientationOwner = owner
  const unlock = () => {
    try {
      orientation.unlock!()
    } catch {
      /* keep system orientation when hidden/denied */
    }
  }
  void (async () => {
    try {
      await orientation.lock!('landscape')
      if (orientationOwner === null) unlock()
    } catch {
      if (orientationOwner === owner) orientationOwner = null
    }
  })()
  return () => {
    if (orientationOwner !== owner) return
    orientationOwner = null
    unlock()
  }
}

type WebkitDoc = Document & { webkitFullscreenElement?: Element | null; webkitExitFullscreen?: () => Promise<void> | void }
type WebkitVideo = HTMLVideoElement & {
  webkitEnterFullscreen?: () => void
  webkitDisplayingFullscreen?: boolean
  webkitPresentationMode?: string
}

export function useMonitorFullscreen(videoRef?: RefObject<HTMLVideoElement | null>) {
  const [isFullscreen, setIsFullscreen] = useState(false)
  const releaseRef = useRef<(() => void) | undefined>(undefined)

  const active = useCallback(() => {
    if (typeof document === 'undefined') return false
    const doc = document as WebkitDoc
    const element = document.fullscreenElement ?? doc.webkitFullscreenElement
    if (element && element === document.documentElement) return true
    const v = videoRef?.current as WebkitVideo | null | undefined
    return !!v?.webkitDisplayingFullscreen || v?.webkitPresentationMode === 'fullscreen'
  }, [videoRef])

  useEffect(() => {
    const sync = () => {
      const next = active()
      setIsFullscreen(next)
      if (next) {
        if (!releaseRef.current) releaseRef.current = mobileScreen() ? lockLandscape() : () => {}
      } else {
        releaseRef.current?.()
        releaseRef.current = undefined
      }
    }
    const doc = document as WebkitDoc
    const v = videoRef?.current as WebkitVideo | null | undefined
    document.addEventListener('fullscreenchange', sync)
    document.addEventListener('webkitfullscreenchange', sync)
    v?.addEventListener('webkitbeginfullscreen', sync)
    v?.addEventListener('webkitendfullscreen', sync)
    v?.addEventListener('webkitpresentationmodechanged', sync)
    sync()
    return () => {
      document.removeEventListener('fullscreenchange', sync)
      document.removeEventListener('webkitfullscreenchange', sync)
      v?.removeEventListener('webkitbeginfullscreen', sync)
      v?.removeEventListener('webkitendfullscreen', sync)
      v?.removeEventListener('webkitpresentationmodechanged', sync)
      releaseRef.current?.()
      releaseRef.current = undefined
    }
  }, [active, videoRef])

  const toggleFullscreen = useCallback(() => {
    if (typeof document === 'undefined') return
    const el = document.documentElement as HTMLElement & { webkitRequestFullscreen?: () => Promise<void> | void }
    const v = videoRef?.current as WebkitVideo | null | undefined
    const doc = document as WebkitDoc
    const current = document.fullscreenElement ?? doc.webkitFullscreenElement
    if (current) {
      const exit = doc.exitFullscreen ?? doc.webkitExitFullscreen
      try {
        const r = exit?.call(doc)
        if (r && typeof (r as Promise<void>).catch === 'function') (r as Promise<void>).catch(() => {})
      } catch {
        /* ignore */
      }
      return
    }
    const req = el.requestFullscreen ?? el.webkitRequestFullscreen
    if (req) {
      try {
        const r = req.call(el)
        if (r && typeof (r as Promise<void>).catch === 'function') {
          ;(r as Promise<void>).catch(() => {
            try {
              v?.webkitEnterFullscreen?.()
            } catch {
              /* unsupported */
            }
          })
        }
        return
      } catch {
        /* fall through to WebKit video fullscreen */
      }
    }
    try {
      v?.webkitEnterFullscreen?.()
    } catch {
      /* unsupported */
    }
  }, [videoRef])

  return { isFullscreen, toggleFullscreen }
}
