import { useCallback } from 'react'
import type { PlayerRefs } from './usePlayerRefs'

/** 截帧并设为作品封面。 */
export function useScreenshot({
  workId,
  setNotice,
  setError,
  refs,
}: {
  workId: string
  setNotice: (v: string) => void
  setError: (v: string) => void
  refs: PlayerRefs
}) {
  const { videoRef } = refs
  const screenshot = useCallback(() => {
    const v = videoRef.current
    if (!v || !v.videoWidth) return
    const canvas = document.createElement('canvas')
    canvas.width = v.videoWidth
    canvas.height = v.videoHeight
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    try {
      ctx.drawImage(v, 0, 0, canvas.width, canvas.height)
    } catch {
      setError('当前视频源不允许截帧')
      return
    }
    canvas.toBlob(async (blob) => {
      if (!blob) return
      try {
        const fd = new FormData()
        fd.append('file', blob, `vela-${workId}-${Math.floor(v.currentTime || 0)}.png`)
        const res = await fetch(`/api/works/${workId}/cover`, { method: 'POST', body: fd })
        if (!res.ok) throw new Error((await res.text()).slice(0, 120))
        setNotice('已设为封面')
        window.setTimeout(() => setNotice(''), 2500)
      } catch (e) {
        setError('设为封面失败：' + (e as Error).message)
      }
    }, 'image/png')
  }, [workId])
  return { screenshot }
}
