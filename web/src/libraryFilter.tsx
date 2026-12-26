import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, type Library } from './api'

type LibraryFilterValue = {
  libraries: Library[]
  loading: boolean
  /** Enabled library ids (explicit list). */
  selected: number[]
  /** True when at least one library is toggled off. */
  filtered: boolean
  /** CSV for the API: '' = all, '0' = none enabled. */
  selectedParam: string
  selectOnly: (id: number) => void
  toggle: (id: number) => void
  clear: () => void
  selectNone: () => void
}

const STORAGE_KEY = 'vela.librarySelection'
const DISABLED_KEY = 'vela.libraryDisabled.v2'
const LibraryFilterContext = createContext<LibraryFilterValue | null>(null)

function readIntArray(raw: string | null): number[] | null {
  if (raw === null) return null
  try {
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return [...new Set(parsed.filter((x): x is number => typeof x === 'number' && Number.isInteger(x) && x > 0))]
  } catch {
    return []
  }
}

function readDisabled(): number[] {
  try {
    return readIntArray(localStorage.getItem(DISABLED_KEY)) ?? []
  } catch {
    return []
  }
}

function persist(next: number[]) {
  try {
    localStorage.setItem(DISABLED_KEY, JSON.stringify(next))
  } catch {
    /* ignore storage failures */
  }
}

function pushServer(next: number[]) {
  void api('/api/ui/library-filter', {
    method: 'PUT',
    body: JSON.stringify({ disabled: next }),
  }).catch(() => {
    /* server unavailable: localStorage still keeps the state for this origin */
  })
}

export function LibraryFilterProvider({ children }: { children: ReactNode }) {
  const libs = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<{ items: Library[] }>('/api/libraries'),
  })
  const libraries = useMemo(() => libs.data?.items ?? [], [libs.data])
  const [disabled, setDisabled] = useState<number[]>(() => readDisabled())
  const disabledRef = useRef(disabled)
  disabledRef.current = disabled
  const dirtyRef = useRef(false)
  const migratedRef = useRef(false)
  const libKey = libraries.map((l) => l.id).join(',')

  // 服务端保存的侧栏选择（跨刷新/跨 origin/跨设备）；服务端没有记录时把本地值迁上去。
  useEffect(() => {
    let cancelled = false
    api<{ disabled: number[]; configured: boolean }>('/api/ui/library-filter')
      .then((res) => {
        if (cancelled) return
        if (dirtyRef.current) {
          pushServer(disabledRef.current)
          return
        }
        if (res.configured) {
          const next = readIntArray(JSON.stringify(res.disabled ?? [])) ?? []
          persist(next)
          setDisabled(next)
        } else {
          pushServer(disabledRef.current)
        }
      })
      .catch(() => {
        /* offline: keep localStorage value */
      })
    return () => {
      cancelled = true
    }
  }, [])

  useEffect(() => {
    if (!libs.data) return
    const ids = libraries.map((l) => l.id)
    const valid = new Set(ids)
    let next = disabledRef.current.filter((id) => valid.has(id))
    if (!migratedRef.current) {
      migratedRef.current = true
      try {
        const hasV2 = localStorage.getItem(DISABLED_KEY) !== null
        const legacy = readIntArray(localStorage.getItem(STORAGE_KEY))
        if (!hasV2 && legacy && legacy.length > 0) {
          const enabled = new Set(legacy.filter((id) => valid.has(id)))
          if (enabled.size > 0) {
            next = ids.filter((id) => !enabled.has(id))
          }
        }
        localStorage.removeItem(STORAGE_KEY)
      } catch {
        /* ignore storage failures */
      }
    }
    const changed = next.length !== disabledRef.current.length || next.some((id, i) => id !== disabledRef.current[i])
    if (changed) {
      persist(next)
      setDisabled(next)
      pushServer(next)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [libKey])

  const value = useMemo<LibraryFilterValue>(() => {
    const mutate = (fn: (prev: number[]) => number[]) => {
      dirtyRef.current = true
      setDisabled((prev) => {
        const next = [...new Set(fn(prev))].sort((a, b) => a - b)
        persist(next)
        pushServer(next)
        return next
      })
    }
    const disabledSet = new Set(disabled)
    const selected = libraries.filter((l) => !disabledSet.has(l.id)).map((l) => l.id)
    const filtered = libraries.length > 0 && selected.length !== libraries.length
    const selectedParam =
      libraries.length === 0
        ? ''
        : selected.length === 0
          ? '0'
          : disabled.length === 0
            ? ''
            : selected.join(',')
    return {
      libraries,
      loading: libs.isLoading,
      selected,
      filtered,
      selectedParam,
      selectOnly: (id) => {
        if (libraries.length === 0) return
        mutate(() => libraries.filter((l) => l.id !== id).map((l) => l.id))
      },
      toggle: (id) => {
        if (libraries.length === 0) return
        mutate((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
      },
      clear: () => {
        if (libraries.length === 0) return
        mutate(() => [])
      },
      selectNone: () => {
        if (libraries.length === 0) return
        mutate(() => libraries.map((l) => l.id))
      },
    }
  }, [libraries, libs.isLoading, disabled])

  return <LibraryFilterContext.Provider value={value}>{children}</LibraryFilterContext.Provider>
}

export function useLibraryFilter(): LibraryFilterValue {
  const ctx = useContext(LibraryFilterContext)
  if (!ctx) throw new Error('useLibraryFilter must be used inside LibraryFilterProvider')
  return ctx
}
