export type PlayPrefs = {
  subtitleSize: number
  subtitleColor: string
  subtitleBackground: string
  rememberTracks: boolean
  defaultSubtitleLanguage: string
  volume: number
  muted: boolean
  rate: number
  autoNext: boolean
}

const STORAGE_KEY = 'vela.playPrefs'

export const DEFAULT_PREFS: PlayPrefs = {
  subtitleSize: 22,
  subtitleColor: '#ffffff',
  subtitleBackground: 'rgba(0,0,0,0.65)',
  rememberTracks: true,
  defaultSubtitleLanguage: 'zh',
  volume: 1,
  muted: false,
  rate: 1,
  autoNext: true,
}

export function loadPlayPrefs(): PlayPrefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return { ...DEFAULT_PREFS }
    const parsed = JSON.parse(raw) as Partial<PlayPrefs>
    return { ...DEFAULT_PREFS, ...parsed }
  } catch {
    return { ...DEFAULT_PREFS }
  }
}

export function savePlayPrefs(prefs: PlayPrefs): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(prefs))
  } catch {
    /* storage unavailable */
  }
}

export function patchPlayPrefs(patch: Partial<PlayPrefs>): PlayPrefs {
  const next = { ...loadPlayPrefs(), ...patch }
  savePlayPrefs(next)
  return next
}

export function resetPlayPrefs(): PlayPrefs {
  savePlayPrefs({ ...DEFAULT_PREFS })
  return { ...DEFAULT_PREFS }
}
