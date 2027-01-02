import { beforeEach, describe, expect, it } from 'vitest'
import { isEditableTarget, pushEscapeHandler, resetEscapeHandlers, runEscapeHandlers } from './escape'

describe('escape stack', () => {
  beforeEach(() => resetEscapeHandlers())

  it('runs handlers last-in first-out and stops at the first consumer', () => {
    const calls: string[] = []
    pushEscapeHandler(() => {
      calls.push('page-back')
      return true
    })
    pushEscapeHandler(() => {
      calls.push('dialog')
      return true
    })
    pushEscapeHandler(() => {
      calls.push('fullscreen')
      return false
    })
    expect(runEscapeHandlers({ fromField: false })).toBe(true)
    expect(calls).toEqual(['fullscreen', 'dialog'])
  })

  it('returns false when every handler declines', () => {
    pushEscapeHandler(() => false)
    expect(runEscapeHandlers({ fromField: false })).toBe(false)
  })

  it('unregisters a handler (dialog closed) so Escape falls through again', () => {
    const calls: string[] = []
    pushEscapeHandler(() => {
      calls.push('back')
      return true
    })
    const off = pushEscapeHandler(() => {
      calls.push('dialog')
      return true
    })
    off()
    expect(runEscapeHandlers({ fromField: false })).toBe(true)
    expect(calls).toEqual(['back'])
  })

  it('every handler only runs once per press', () => {
    let n = 0
    pushEscapeHandler(() => {
      n++
      return false
    })
    runEscapeHandlers({ fromField: false })
    expect(n).toBe(1)
  })
})

describe('isEditableTarget', () => {
  it('flags inputs/selects/textareas/contentEditable, ignores the rest', () => {
    expect(isEditableTarget({ tagName: 'INPUT' } as unknown as EventTarget)).toBe(true)
    expect(isEditableTarget({ tagName: 'TEXTAREA' } as unknown as EventTarget)).toBe(true)
    expect(isEditableTarget({ tagName: 'SELECT' } as unknown as EventTarget)).toBe(true)
    expect(isEditableTarget({ tagName: 'DIV', isContentEditable: true } as unknown as EventTarget)).toBe(true)
    expect(isEditableTarget({ tagName: 'DIV' } as unknown as EventTarget)).toBe(false)
    expect(isEditableTarget(null)).toBe(false)
  })
})
