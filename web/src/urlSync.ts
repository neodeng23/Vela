import { useCallback } from 'react'
import { useNavigate } from '@tanstack/react-router'

export interface SyncUrlOptions {
  expectedPath?: string
  fresh?: boolean
  resetScroll?: boolean
}

function trimTrailingSlash(pathname: string): string {
  return pathname.replace(/\/+$/, '') || '/'
}

/**
 * 计算要 replace 到的目标 href；返回 null 表示无需同步（目标页不匹配或 URL 已相同）。
 * 抽成纯函数便于单测尾斜杠、fresh、hash 保留等行为。
 */
export function nextSyncedHref(
  location: { pathname: string; search: string; hash: string },
  updates: Record<string, string | null>,
  opts: Pick<SyncUrlOptions, 'expectedPath' | 'fresh'> = {},
): string | null {
  const { expectedPath, fresh = false } = opts
  const { pathname, search, hash } = location
  // 只改写当前目标页的 URL：路由正在切到别的页面（pending）时不能把地址栏拉回来；
  // TanStack 匹配时忽略尾斜杠（/folders/ 与 /folders 是同一页），比较前也要归一化。
  if (expectedPath && trimTrailingSlash(pathname) !== trimTrailingSlash(expectedPath)) return null
  const qs = fresh ? new URLSearchParams() : new URLSearchParams(search)
  for (const [k, v] of Object.entries(updates)) {
    if (v == null || v === '') qs.delete(k)
    else qs.set(k, v)
  }
  const qstr = qs.toString()
  const nextHref = `${pathname}${qstr ? `?${qstr}` : ''}${hash}`
  const currentHref = `${pathname}${search}${hash}`
  if (nextHref === currentHref) return null
  return nextHref
}

/**
 * 用 TanStack Router 的 replace 通道把查询参数同步进当前页面 URL。
 *
 * 不要直接调 window.history.replaceState(null, ...)：@tanstack/history 劫持了原生
 * replaceState，外部调用会被当成一次 REPLACE 导航并在渲染后执行默认 resetScroll
 * （window.scrollTo({top: 0})），同时传 null 会清空 history.state 里的
 * __TSR_key / __TSR_index 索引。走 navigate 后由 router 自己维护历史状态与索引，
 * 并由 resetScroll 显式决定是否回顶（分页加载更多传 false，筛选/导航按需要传 true）。
 * hashScrollIntoView: false 是必须的：router 的锚点 scrollIntoView 在 resetScroll
 * 判断之外，URL 里的 hash 不应在分页/筛选同步时把页面拉去锚点。
 */
export function useSyncUrlQuery() {
  const navigate = useNavigate()
  return useCallback(
    (updates: Record<string, string | null>, opts: SyncUrlOptions = {}) => {
      const { expectedPath, fresh = false, resetScroll = false } = opts
      const nextHref = nextSyncedHref(
        { pathname: window.location.pathname, search: window.location.search, hash: window.location.hash },
        updates,
        { expectedPath, fresh },
      )
      if (nextHref == null) return
      void navigate({
        href: nextHref,
        replace: true,
        resetScroll,
        hashScrollIntoView: false,
        ignoreBlocker: true,
      })
    },
    [navigate],
  )
}
