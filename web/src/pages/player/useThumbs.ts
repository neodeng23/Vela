import { useCallback, useEffect, useRef, useState } from 'react'
import { api, type ThumbsMeta } from '../../api'

/** 进度条时间轴预览缩略图：按需请求、生成中轮询、悬停位置。 */
export function useThumbs({ fileId }: { fileId: number }) {
  const [thumbMeta, setThumbMeta] = useState<ThumbsMeta | null>(null)
  const [thumbHover, setThumbHover] = useState<number | null>(null)
  const thumbReqRef = useRef(false)
  const fetchThumbs = useCallback(
    async (generate: boolean) => {
      if (!fileId) return
      try {
        const m = await api<ThumbsMeta>(`/api/files/${fileId}/thumbs${generate ? '?generate=1' : ''}`)
        setThumbMeta(m)
      } catch {
        setThumbMeta(null)
      }
    },
    [fileId],
  )

  useEffect(() => {
    setThumbMeta(null)
    setThumbHover(null)
    thumbReqRef.current = false
  }, [fileId])

  useEffect(() => {
    if (thumbHover == null || !thumbMeta || thumbMeta.ready || !thumbMeta.generating) return
    const t = window.setTimeout(() => {
      void fetchThumbs(false)
    }, 2000)
    return () => window.clearTimeout(t)
  }, [thumbHover, thumbMeta, fetchThumbs])

  const onSeekHover = useCallback(
    (e: React.MouseEvent<HTMLInputElement>) => {
      const rect = e.currentTarget.getBoundingClientRect()
      const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width))
      setThumbHover(ratio)
      if (!thumbReqRef.current) {
        thumbReqRef.current = true
        void fetchThumbs(true)
      } else if (thumbMeta && !thumbMeta.ready && !thumbMeta.generating) {
        void fetchThumbs(false)
      }
    },
    [fetchThumbs, thumbMeta],
  )
  return { thumbMeta, thumbHover, setThumbHover, onSeekHover }
}
