import { useRef } from 'react'
import { loadPlayPrefs } from '../../prefs'

/** 播放器内跨 hook 共享的 ref：video/容器元素、续播与进度状态、播放偏好快照。 */
export function usePlayerRefs() {
  const videoRef = useRef<HTMLVideoElement>(null)
  const containerRef = useRef<HTMLDivElement>(null)
  const resumedRef = useRef(false)
  const pendingSeekRef = useRef(0)
  const prefAppliedRef = useRef(false)
  const resumeResolvedRef = useRef(true)
  const resumePromptShownRef = useRef(false)
  const showControlsRef = useRef(true)
  const prefsRef = useRef(loadPlayPrefs())
  return {
    videoRef,
    containerRef,
    resumedRef,
    pendingSeekRef,
    prefAppliedRef,
    resumeResolvedRef,
    resumePromptShownRef,
    showControlsRef,
    prefsRef,
  }
}

export type PlayerRefs = ReturnType<typeof usePlayerRefs>
