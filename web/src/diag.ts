// 客户端播放诊断日志：把播放相关事件批量 POST 到 /api/client-log，
// 服务端追加写入 <dataDir>/logs/client.log。头显（PICO 浏览器）没法开
// devtools，播放卡顿/黑屏/退出全屏等现场全靠这里回传。

type DiagEvent = Record<string, unknown>

const MAX_QUEUE = 200
let queue: DiagEvent[] = []
let timer: ReturnType<typeof setTimeout> | null = null

function flush(useBeacon = false) {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
  if (queue.length === 0) return
  const events = queue
  queue = []
  const body = JSON.stringify({ events })
  if (useBeacon && typeof navigator !== 'undefined' && typeof navigator.sendBeacon === 'function') {
    try {
      if (navigator.sendBeacon('/api/client-log', new Blob([body], { type: 'application/json' }))) return
    } catch {
      /* fall through to fetch */
    }
  }
  void fetch('/api/client-log', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body,
    keepalive: true,
  }).catch(() => {})
}

/** 记录一条播放诊断事件（自动批量上报，约 2s 内 flush 一次）。 */
export function diagLog(tag: string, data?: Record<string, unknown>) {
  if (typeof window === 'undefined') return
  queue.push({ t: Math.round(performance.now()), ev: tag, ...(data ?? {}) })
  if (queue.length > MAX_QUEUE) queue.splice(0, queue.length - MAX_QUEUE)
  if (!timer) timer = window.setTimeout(() => flush(), 2000)
}

if (typeof window !== 'undefined') {
  window.addEventListener('pagehide', () => flush(true))
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') flush(true)
  })
}
