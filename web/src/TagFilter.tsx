import { useEffect, useRef, useState } from 'react'
import { ChevronDown, ChevronUp } from 'lucide-react'
import type { Tag } from './api'

export const DECRACK_TAG_NAME = '无码破解'
const TAG_ROW_H = 32
const TAG_GAP = 6
const TAG_COLLAPSED_H = TAG_ROW_H * 2 + TAG_GAP

export function sortContentTags(tags: Tag[]): Tag[] {
  return [...tags].sort((a, b) => {
    const pa = a.name === DECRACK_TAG_NAME ? 0 : 1
    const pb = b.name === DECRACK_TAG_NAME ? 0 : 1
    if (pa !== pb) return pa - pb
    return (b.work_count ?? 0) - (a.work_count ?? 0)
  })
}

export function TagFilterBar({
  tags,
  selected,
  onToggle,
  onClear,
}: {
  tags: Tag[]
  selected: number[]
  onToggle: (id: number) => void
  onClear: () => void
}) {
  const [expanded, setExpanded] = useState(false)
  const [overflow, setOverflow] = useState(false)
  const boxRef = useRef<HTMLDivElement | null>(null)
  const items = sortContentTags(tags)

  useEffect(() => {
    const el = boxRef.current
    if (!el) return
    const check = () => setOverflow(el.scrollHeight > TAG_COLLAPSED_H + 1)
    check()
    const ro = new ResizeObserver(check)
    ro.observe(el)
    return () => ro.disconnect()
  }, [items.length, selected.length])

  if (items.length === 0) return null
  return (
    <div className="mb-4">
      <div
        ref={boxRef}
        className="flex flex-wrap gap-1.5"
        style={expanded ? undefined : { maxHeight: TAG_COLLAPSED_H, overflow: 'hidden' }}
      >
        <button
          type="button"
          onClick={onClear}
          className={`h-8 shrink-0 rounded-full px-3 text-xs transition-colors ${
            selected.length === 0 ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
          }`}
        >
          全部标签
        </button>
        {items.map((t) => {
          const active = selected.includes(t.id)
          return (
            <button
              key={t.id}
              type="button"
              onClick={() => onToggle(t.id)}
              aria-pressed={active}
              className={`h-8 shrink-0 rounded-full px-3 text-xs transition-colors ${
                active
                  ? 'bg-fg font-medium text-bg'
                  : t.name === DECRACK_TAG_NAME
                    ? 'border border-accent/40 text-accent hover:border-accent/70'
                    : 'border border-white/10 text-muted hover:text-fg'
              }`}
            >
              {t.name}
              {t.work_count ? <span className="ml-1 text-[10px] tabular-nums opacity-70">{t.work_count}</span> : null}
            </button>
          )
        })}
      </div>
      {overflow ? (
        <div className="mt-1.5 flex justify-center">
          <button
            type="button"
            onClick={() => setExpanded((v) => !v)}
            aria-expanded={expanded}
            aria-label={expanded ? '收起标签' : '展开全部标签'}
            className="flex h-6 w-12 items-center justify-center rounded-full border border-white/10 text-muted transition-colors hover:border-white/25 hover:text-fg"
          >
            {expanded ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
          </button>
        </div>
      ) : null}
    </div>
  )
}
