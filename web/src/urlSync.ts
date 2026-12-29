import { useCallback } from 'react'
import { useNavigate } from '@tanstack/react-router'

/**
 * 用 TanStack Router 的 replace 通道把查询参数同步进当前页面 URL。
 *
 * 不要直接调 window.history.replaceState(null, ...)：@tanstack/history 劫持了原生
 * replaceState，外部调用会被当成一次 REPLACE 导航并在渲染后执行默认 resetScroll
 * （window.scrollTo({top: 0})），同时传 null 会清空 history.state 里的
 * __TSR_key / __TSR_index 索引。走 navigate 后由 router 自己维护历史状态与索引，
 * 并由 resetScroll 显式决定是否回顶（分页加载更多传 false，筛选/导航按需要传 true）。
 */
export function useSyncUrlQuery() {
  const navigate = useNavigate()
  return useCallback(
    (
      updates: Record<string, string | null>,
      opts: { expectedPath?: string; fresh?: boolean; resetScroll?: boolean } = {},
    ) => {
      const { expectedPath, fresh = false, resetScroll = false } = opts
      const pathname = window.location.pathname
      // 只改写当前目标页的 URL：路由正在切到别的页面（pending）时不能把地址栏拉回来
      if (expectedPath && pathname !== expectedPath) return
      const qs = fresh ? new URLSearchParams() : new URLSearchParams(window.location.search)
      for (const [k, v] of Object.entries(updates)) {
        if (v == null || v === '') qs.delete(k)
        else qs.set(k, v)
      }
      const qstr = qs.toString()
      const hash = window.location.hash
      const nextHref = `${pathname}${qstr ? `?${qstr}` : ''}${hash}`
      const currentHref = `${pathname}${window.location.search}${hash}`
      if (nextHref === currentHref) return
      void navigate({ href: nextHref, replace: true, resetScroll, ignoreBlocker: true })
    },
    [navigate],
  )
}
