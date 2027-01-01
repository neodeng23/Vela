import { useEffect, useRef, useState } from 'react'
import { ChevronDown, ChevronUp } from 'lucide-react'
import type { MakerCount } from './api'

const ROW_H = 32
const GAP = 6
const COLLAPSED_H = ROW_H * 2 + GAP

/**
 * 片商筛选条：两行折叠 + 展开/收起，单选（一个作品只有一个片商）。
 * 排序沿用服务端给的 work_count 降序。点已选中的片商 = 取消筛选。
 */
export function MakerFilterBar({
  makers,
  selected,
  onPick,
}: {
  makers: MakerCount[]
  selected: string
  onPick: (name: string) => void
}) {
  const [expanded, setExpanded] = useState(false)
  const [overflow, setOverflow] = useState(false)
  const boxRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const el = boxRef.current
    if (!el) return
    const check = () => setOverflow(el.scrollHeight > COLLAPSED_H + 1)
    check()
    const ro = new ResizeObserver(check)
    ro.observe(el)
    return () => ro.disconnect()
  }, [makers.length, selected])

  if (makers.length === 0) return null
  return (
    <div className="mb-4">
      <div
        ref={boxRef}
        className="flex flex-wrap gap-1.5"
        style={expanded ? undefined : { maxHeight: COLLAPSED_H, overflow: 'hidden' }}
        role="group"
        aria-label="片商筛选"
      >
        <button
          type="button"
          onClick={() => onPick('')}
          className={`h-8 shrink-0 rounded-full px-3 text-xs transition-colors ${
            selected === '' ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
          }`}
        >
          全部片商
        </button>
        {makers.map((m) => {
          const active = selected === m.name
          return (
            <button
              key={m.name}
              type="button"
              onClick={() => onPick(active ? '' : m.name)}
              aria-pressed={active}
              title={m.name}
              className={`h-8 max-w-[260px] shrink-0 truncate rounded-full px-3 text-xs transition-colors ${
                active ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
              }`}
            >
              {m.name}
              {m.work_count ? <span className="ml-1 text-[10px] tabular-nums opacity-70">{m.work_count}</span> : null}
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
            aria-label={expanded ? '收起片商' : '展开全部片商'}
            className="flex h-6 w-12 items-center justify-center rounded-full border border-white/10 text-muted transition-colors hover:border-white/25 hover:text-fg"
          >
            {expanded ? <ChevronUp className="h-3.5 w-3.5" /> : <ChevronDown className="h-3.5 w-3.5" />}
          </button>
        </div>
      ) : null}
    </div>
  )
}
