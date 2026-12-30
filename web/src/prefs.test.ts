import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DEFAULT_PREFS, loadPlayPrefs, patchPlayPrefs, resetPlayPrefs } from './prefs'

const store = new Map<string, string>()
beforeEach(() => {
  store.clear()
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
  })
})
afterEach(() => vi.unstubAllGlobals())

describe('play prefs', () => {
  it('returns defaults when empty', () => {
    expect(loadPlayPrefs()).toEqual(DEFAULT_PREFS)
  })
  it('patches and persists', () => {
    const p = patchPlayPrefs({ subtitleSize: 28, rememberTracks: false })
    expect(p.subtitleSize).toBe(28)
    expect(loadPlayPrefs().rememberTracks).toBe(false)
    expect(loadPlayPrefs().subtitleColor).toBe(DEFAULT_PREFS.subtitleColor)
  })
  it('volume and muted persist across loads', () => {
    patchPlayPrefs({ volume: 0.4, muted: true })
    const p = loadPlayPrefs()
    expect(p.volume).toBe(0.4)
    expect(p.muted).toBe(true)
  })
  it('resets and tolerates bad json', () => {
    store.set('vela.playPrefs', '{bad')
    expect(loadPlayPrefs()).toEqual(DEFAULT_PREFS)
    patchPlayPrefs({ volume: 0.3 })
    expect(resetPlayPrefs()).toEqual(DEFAULT_PREFS)
  })

  it('persists auto-next preference', () => {
    expect(loadPlayPrefs().autoNext).toBe(true)
    patchPlayPrefs({ autoNext: false })
    expect(loadPlayPrefs().autoNext).toBe(false)
    expect(resetPlayPrefs().autoNext).toBe(true)
  })
})
