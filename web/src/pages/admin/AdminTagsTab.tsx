import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Search, Tag as TagIcon } from 'lucide-react'
import { api, type Tag } from '../../api'
import { panel, input, PageHead, LoadingBox, ErrorBox, EmptyHint } from './shared'

export function TagsTab() {
  const [text, setText] = useState('')
  const q = useQuery({ queryKey: ['tags', 'admin'], queryFn: () => api<{ items: Tag[] }>('/api/tags?limit=500') })
  const items = (q.data?.items ?? []).filter((t) => !text.trim() || t.name.toLowerCase().includes(text.trim().toLowerCase()))
  return (
    <div>
      <PageHead title="标签" desc="按作品数排序（最多 500 个）。点标签进入对应作品浏览页。" />
      <div className="relative mb-3 max-w-72">
        <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
        <input value={text} onChange={(e) => setText(e.target.value)} placeholder="筛选标签…" className={`${input} w-full pl-9`} />
      </div>
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : items.length === 0 ? <EmptyHint>没有标签</EmptyHint> : (
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-5">
          {items.map((t) => (
            <Link key={t.id} to="/tag/$id" params={{ id: String(t.id) }} className={`${panel} flex items-center gap-2 px-3 py-2.5 text-[13px] transition-colors hover:border-white/20`}>
              <TagIcon className="h-3.5 w-3.5 shrink-0 text-dim" />
              <span className="min-w-0 flex-1 truncate">{t.name}</span>
              <span className="rounded-full bg-white/[0.06] px-2 py-0.5 text-[11px] text-muted">{t.work_count ?? 0}</span>
            </Link>
          ))}
        </div>
      )}
    </div>
  )
}
