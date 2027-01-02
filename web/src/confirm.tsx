import { useEffect, useState } from 'react'
import { Modal } from './Modal'

/**
 * 页面内确认弹窗（替代浏览器原生 confirm）。
 *
 * `confirmAction('删除？')` / `confirmAction({ title, message, confirmText, danger })`
 * 返回 Promise<boolean>；用户点确定 true，取消 / 关闭 / Esc / 点遮罩 false。
 * 宿主 <ConfirmHost /> 挂在 Shell 里（全站一份），弹窗本身进 escape 栈
 * （Esc 只是关弹窗，不会连带触发返回）。
 */
export type ConfirmOptions = {
  title?: string
  message: string
  confirmText?: string
  cancelText?: string
  /** 危险操作：确定按钮用红色。 */
  danger?: boolean
}

type Pending = ConfirmOptions & { resolve: (ok: boolean) => void }

let pending: Pending | null = null
const listeners = new Set<(p: Pending | null) => void>()

function emit() {
  for (const l of listeners) l(pending)
}

export function confirmAction(opts: string | ConfirmOptions): Promise<boolean> {
  const o: ConfirmOptions = typeof opts === 'string' ? { message: opts } : opts
  return new Promise((resolve) => {
    // 上一张还没回话的确认框按取消处理（不留悬挂的 Promise）。
    if (pending) pending.resolve(false)
    pending = { ...o, resolve }
    emit()
  })
}

/** Mounted once by Shell. Renders the pending confirm as a Modal. */
export function ConfirmHost() {
  const [p, setP] = useState<Pending | null>(pending)
  useEffect(() => {
    listeners.add(setP)
    setP(pending)
    return () => {
      listeners.delete(setP)
    }
  }, [])
  if (!p) return null
  const close = (ok: boolean) => {
    const cur = pending
    pending = null
    emit()
    cur?.resolve(ok)
  }
  return (
    <Modal open onClose={() => close(false)} title={p.title ?? '确认'} widthClass="max-w-md">
      <div className="whitespace-pre-wrap text-sm leading-relaxed text-fg">{p.message}</div>
      <div className="mt-5 flex justify-end gap-2">
        <button
          type="button"
          onClick={() => close(false)}
          className="h-8 rounded-full border border-white/10 px-4 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
        >
          {p.cancelText ?? '取消'}
        </button>
        <button
          type="button"
          onClick={() => close(true)}
          className={
            p.danger
              ? 'h-8 rounded-full bg-red-500 px-4 text-xs font-medium text-white transition-colors hover:bg-red-400'
              : 'h-8 rounded-full bg-fg px-4 text-xs font-medium text-bg transition-colors hover:opacity-90'
          }
        >
          {p.confirmText ?? '确定'}
        </button>
      </div>
    </Modal>
  )
}
