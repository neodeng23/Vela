import { useRouter } from '@tanstack/react-router'

/**
 * 应用内返回：只有本 SPA 自己还有上一页历史时才 history.back()；
 * 直接打开详情链接或从站外进来时退回 fallback，避免把用户带回站外页面。
 */
export function useAppBack(fallback = '/') {
  const router = useRouter()
  return () => {
    if (router.history.canGoBack()) router.history.back()
    else void router.navigate({ to: fallback })
  }
}
