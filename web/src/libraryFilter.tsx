import { createContext, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, type Library } from './api'

type LibraryFilterValue = {
  libraries: Library[]
  loading: boolean
  selected: number[]
  selectedParam: string
  selectOnly: (id: number) => void
  toggle: (id: number) => void
  clear: () => void
}

const STORAGE_KEY = 'vela.librarySelection'
const LibraryFilterContext = createContext<LibraryFilterValue | null>(null)

function readStored(): number[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return [...new Set(parsed.filter((x): x is number => typeof x === 'number' && Number.isInteger(x) && x > 0))]
  } catch {
    return []
  }
}

function persist(next: number[]) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
  } catch {
    /* ignore storage failures */
  }
}

export function LibraryFilterProvider({ children }: { children: ReactNode }) {
  const libs = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<{ items: Library[] }>('/api/libraries'),
  })
  const libraries = useMemo(() => libs.data?.items ?? [], [libs.data])
  const [selected, setSelected] = useState<number[]>(() => readStored())
  const libKey = libraries.map((l) => l.id).join(',')

  useEffect(() => {
    if (!libs.data) return
    const valid = new Set(libraries.map((l) => l.id))
    const cleaned = selected.filter((id) => valid.has(id))
    if (cleaned.length !== selected.length) {
      setSelected(cleaned)
      persist(cleaned)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [libKey])

  const value = useMemo<LibraryFilterValue>(() => {
    const update = (next: number[]) => {
      const uniq = [...new Set(next)]
      persist(uniq)
      setSelected(uniq)
    }
    return {
      libraries,
      loading: libs.isLoading,
      selected,
      selectedParam: selected.join(','),
      selectOnly: (id) => update([id]),
      toggle: (id) => update(selected.includes(id) ? selected.filter((x) => x !== id) : [...selected, id]),
      clear: () => update([]),
    }
  }, [libraries, libs.isLoading, selected])

  return <LibraryFilterContext.Provider value={value}>{children}</LibraryFilterContext.Provider>
}

export function useLibraryFilter(): LibraryFilterValue {
  const ctx = useContext(LibraryFilterContext)
  if (!ctx) throw new Error('useLibraryFilter must be used inside LibraryFilterProvider')
  return ctx
}
