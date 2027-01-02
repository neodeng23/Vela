import { useEffect, useRef } from 'react'

/** What the key press carried when it reached the escape stack. */
export type EscapeContext = {
  /** True when focus was in a text field (INPUT / SELECT / TEXTAREA / contentEditable). */
  fromField: boolean
}

/** Returns true when it handled the Escape press (consumes it). */
export type EscapeHandler = (ctx: EscapeContext) => boolean

// One explicit LIFO stack for the whole app (same model as Flutter's
// ShellNavigation.addEscapeHandler): whatever registered last gets the first
// chance — a dialog or the in-page player registers after the page's back
// handler, so Escape closes it before it would leave the page. Shell owns the
// single window keydown listener that drains this stack.
const stack: EscapeHandler[] = []

export function pushEscapeHandler(handler: EscapeHandler): () => void {
  stack.push(handler)
  return () => {
    const i = stack.lastIndexOf(handler)
    if (i >= 0) stack.splice(i, 1)
  }
}

/** Runs the stack from the top down until a handler consumes Escape. */
export function runEscapeHandlers(ctx: EscapeContext): boolean {
  for (let i = stack.length - 1; i >= 0; i--) {
    if (stack[i](ctx)) return true
  }
  return false
}

/** Only for tests: drop every registered handler. */
export function resetEscapeHandlers() {
  stack.length = 0
}

export function isEditableTarget(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null
  if (!el || !el.tagName) return false
  return /^(INPUT|SELECT|TEXTAREA)$/.test(el.tagName) || el.isContentEditable === true
}

/**
 * Register an Escape handler while `enabled`. The handler may change every
 * render without re-registering: the stack calls the latest closure.
 */
export function useEscapeHandler(handler: EscapeHandler, enabled = true) {
  const ref = useRef(handler)
  ref.current = handler
  useEffect(() => {
    if (!enabled) return
    const entry: EscapeHandler = (ctx) => ref.current(ctx)
    return pushEscapeHandler(entry)
  }, [enabled])
}
