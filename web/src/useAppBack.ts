import { useCallback } from 'react'
import { useRouter } from '@tanstack/react-router'
import { useEscapeHandler } from './escape'

/**
 * 应用内返回：只有本 SPA 自己还有上一页历史时才 history.back()；
 * 直接打开详情链接或从站外进来时退回 fallback，避免把用户带回站外页面。
 *
 * 挂上这个 hook 的页面同时把返回注册进 Esc 栈（和 Flutter 的 push 页响应
 * Esc 对等）：Esc 等同点页面的「返回」按钮，焦点在输入框里时不触发。
 */
export function useAppBack(fallback = '/') {
  const router = useRouter()
  const goBack = useCallback(() => {
    if (router.history.canGoBack()) router.history.back()
    else void router.navigate({ to: fallback })
  }, [router, fallback])
  useEscapeHandler(({ fromField }) => {
    if (fromField) return false
    goBack()
    return true
  })
  return goBack
}
