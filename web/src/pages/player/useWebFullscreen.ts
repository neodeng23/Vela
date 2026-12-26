import { useCallback, useEffect, useState } from 'react'

/** 网页全屏（铺满浏览器窗口，不用 Fullscreen API）；开启时锁 body 滚动。 */
export function useWebFullscreen({ poke }: { poke: () => void }) {
  const [webFullscreen, setWebFullscreen] = useState(false)
  // Webpage fullscreen (Peach fill mode): player fills the browser viewport
  // without the Fullscreen API or hiding browser chrome. ESC / button exits.
  const toggleWebFullscreen = useCallback(() => {
    setWebFullscreen((v) => !v)
    poke()
  }, [poke])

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
