import { useCallback, useEffect } from 'react'
import { api, type WorkDetail } from '../../api'
import { RESUME_PROMPT_TIMEOUT_MS, resolvePlaybackResumePosition } from '../../resume'
import type { PlayerRefs } from './usePlayerRefs'

/** 续播弹窗（继续播放 / 从头播放）与播放进度保存。 */
export function useResume({
  workId,
  fileId,
  detail,
  resumePrompt,
  setResumePrompt,
  refs,
}: {
  workId: string
  fileId: number
  detail: { data?: WorkDetail }
  resumePrompt: number | null
  setResumePrompt: (v: number | null) => void
  refs: PlayerRefs
}) {
  const { videoRef, prefsRef, resumedRef, pendingSeekRef, resumeResolvedRef, resumePromptShownRef } = refs
  // Resume from saved progress: start at 0 and offer a bottom-left prompt like
  // SakuraMedia (resume / start over, auto-dismiss after 8s -> start over).
  // Explicit preserved time after audio/file/source switches seeks without a prompt.
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const onMeta = () => {
      const prefs = prefsRef.current
      v.volume = prefs.volume
      v.muted = prefs.muted
      v.playbackRate = prefs.rate
      if (resumedRef.current) return
      resumedRef.current = true
      const pending = pendingSeekRef.current
      pendingSeekRef.current = 0
      if (pending > 5) {
        if (!Number.isFinite(v.duration) || pending < v.duration - 1) {
          v.currentTime = pending
        }
        return
      }
      if (resumePromptShownRef.current) return
      const pr = detail.data?.progress
      if (!pr || pr.finished) return
      const dur =
        pr.duration_sec ||
        (Number.isFinite(v.duration) ? Math.floor(v.duration) : 0) ||
        detail.data?.duration_sec ||
        0
      const pos = resolvePlaybackResumePosition(pr.position_sec, dur)
      if (pos != null && (!Number.isFinite(v.duration) || pos < v.duration - 2)) {
        resumePromptShownRef.current = true
        resumeResolvedRef.current = false
        setResumePrompt(pos)
      }
    }
    v.addEventListener('loadedmetadata', onMeta)
    return () => v.removeEventListener('loadedmetadata', onMeta)
  }, [detail.data?.progress, detail.data?.duration_sec, fileId])

  // Resume prompt auto-dismisses to "start over" after 8s (SakuraMedia default).
  useEffect(() => {
    if (resumePrompt == null) return
    const t = window.setTimeout(() => {
      resumeResolvedRef.current = true
      setResumePrompt(null)
    }, RESUME_PROMPT_TIMEOUT_MS)
    return () => window.clearTimeout(t)
  }, [resumePrompt])

  const resolveResumePrompt = useCallback((seekToSaved: boolean) => {
    const pos = resumePrompt
    if (pos == null) return
    resumeResolvedRef.current = true
    setResumePrompt(null)
    if (seekToSaved) {
      const v = videoRef.current
      if (!v) return
      v.currentTime = pos
      v.play().catch(() => {})
    }
  }, [resumePrompt])

  // Save play progress every 5s, on pause and at end.
  useEffect(() => {
    if (!fileId || !workId) return
    const save = (finished: boolean) => {
      const v = videoRef.current
      if (!v) return
      if (!resumeResolvedRef.current) return
      const pos = Math.floor(v.currentTime || 0)
      if (pos <= 0 && !finished) return
      const dur = Math.floor(v.duration || 0)
      api(`/api/progress/${workId}`, {
        method: 'PUT',
        body: JSON.stringify({ media_file_id: fileId, position_sec: pos, duration_sec: dur, finished }),
      }).catch(() => {})
    }
    const timer = window.setInterval(() => {
      const v = videoRef.current
      if (v && !v.paused && !v.ended) save(false)
    }, 5000)
    const v = videoRef.current
    const onPause = () => save(v?.ended ?? false)
    const onEnded = () => save(true)
    v?.addEventListener('pause', onPause)
    v?.addEventListener('ended', onEnded)
    return () => {
      window.clearInterval(timer)
      v?.removeEventListener('pause', onPause)
      v?.removeEventListener('ended', onEnded)
      const pos = Math.floor(v?.currentTime || 0)
      if (resumeResolvedRef.current && pos > 0 && !v?.ended) {
        api(`/api/progress/${workId}`, {
          method: 'PUT',
          body: JSON.stringify({ media_file_id: fileId, position_sec: pos, duration_sec: Math.floor(v?.duration || 0), finished: false }),
        }).catch(() => {})
      }
    }
  }, [fileId, workId])
  return { resolveResumePrompt }
}
