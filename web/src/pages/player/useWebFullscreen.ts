import { useCallback, useEffect, useState } from 'react'

/** 网页全屏（铺满浏览器窗口，不用 Fullscreen API）；开启时锁 body 滚动。
 *
 * 可受控：传 value + onChange 时状态由父级持有 —— 剧集切集时 PlayerPanel 会按
 * key 重建，父级（Series）记住 webFullscreen 才能让新一集保持网页全屏。 */
export function useWebFullscreen({
  poke,
  value,
  onChange,
}: {
  poke: () => void
  value?: boolean
  onChange?: (v: boolean) => void
}) {
  const controlled = value !== undefined
  const [inner, setInner] = useState(false)
  const webFullscreen = controlled ? value : inner
  const setWebFullscreen = useCallback(
    (next: boolean) => {
      if (controlled) onChange?.(next)
      else setInner(next)
    },
    [controlled, onChange],
  )
  // Webpage fullscreen (Peach fill mode): player fills the browser viewport
  // without the Fullscreen API or hiding browser chrome. ESC / button exits.
  const toggleWebFullscreen = useCallback(() => {
    setWebFullscreen(!webFullscreen)
    poke()
  }, [setWebFullscreen, webFullscreen, poke])

  useEffect(() => {
    if (!webFullscreen) return
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.body.style.overflow = prev
    }
  }, [webFullscreen])
  return { webFullscreen, setWebFullscreen, toggleWebFullscreen }
}
