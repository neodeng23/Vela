import { useCallback, useEffect, useRef, useState } from 'react'
import { api, type ThumbsMeta } from '../../api'

/** 进度条时间轴预览：只读已生成的雪碧图元数据，悬停时按需读取，不触发生成。 */
export function useThumbs({ fileId }: { fileId: number }) {
  const [thumbMeta, setThumbMeta] = useState<ThumbsMeta | null>(null)
  const [thumbHover, setThumbHover] = useState<number | null>(null)
  const lastTryRef = useRef(0)

  const fetchThumbs = useCallback(async () => {
    if (!fileId) return
    try {
      setThumbMeta(await api<ThumbsMeta>(`/api/files/${fileId}/thumbs`))
    } catch {
      setThumbMeta(null)
    }
  }, [fileId])

  useEffect(() => {
    setThumbMeta(null)
    setThumbHover(null)
    lastTryRef.current = 0
    void fetchThumbs()
  }, [fileId, fetchThumbs])

  const onSeekHover = useCallback(
    (e: React.MouseEvent<HTMLInputElement>) => {
      const rect = e.currentTarget.getBoundingClientRect()
      const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width))
      setThumbHover(ratio)
      if (thumbMeta?.ready) return
      // 还没生成好：最多每秒重读一次元数据（生成完成后悬停即可看到）。
      const now = Date.now()
      if (now - lastTryRef.current < 1000) return
      lastTryRef.current = now
      void fetchThumbs()
    },
    [fetchThumbs, thumbMeta],
  )
  return { thumbMeta, thumbHover, setThumbHover, onSeekHover }
}
