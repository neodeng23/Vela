import { useEffect, useState } from 'react'

/**
 * 滑到底自动加载下一页：IntersectionObserver（提前 600px）+ window scroll 位置兜底。
 * 返回给 sentinel 元素用的 ref 回调：`<div ref={setSentinel} />`。
 */
export function useAutoLoadMore({
  hasNextPage,
  isFetchingNextPage,
  fetchNextPage,
}: {
  hasNextPage: boolean
  isFetchingNextPage: boolean
  fetchNextPage: () => unknown
}) {
  const [sentinel, setSentinel] = useState<HTMLDivElement | null>(null)
  useEffect(() => {
    const check = () => {
      if (!hasNextPage || isFetchingNextPage) return
      const doc = document.documentElement
      if (window.innerHeight + window.scrollY >= doc.scrollHeight - 600) void fetchNextPage()
    }
    let obs: IntersectionObserver | null = null
    if (sentinel) {
      obs = new IntersectionObserver(
        (entries) => {
          if (entries.some((e) => e.isIntersecting)) check()
        },
        { rootMargin: '600px 0px' },
      )
      obs.observe(sentinel)
    }
    window.addEventListener('scroll', check, { passive: true })
    check()
    return () => {
      obs?.disconnect()
      window.removeEventListener('scroll', check)
    }
  }, [sentinel, hasNextPage, isFetchingNextPage, fetchNextPage])
  return setSentinel
}
