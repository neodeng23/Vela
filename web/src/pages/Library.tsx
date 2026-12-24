import { useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { api, type Library, type WorkList } from '../api'
import { PosterGrid } from '../components'

type SortKey = 'recent' | 'title' | 'year' | 'rating'

export default function LibraryPage() {
  const params = useParams({ strict: false }) as { libraryId?: string }
  const libraryId = params.libraryId
  const [sort, setSort] = useState<SortKey>('recent')
  const [q, setQ] = useState('')
  const [query, setQuery] = useState('')

  const lib = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<{ items: Library[] }>('/api/libraries'),
  })
  const list = useInfiniteQuery({
    queryKey: ['works', 'library', libraryId, sort, query],
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const qs = new URLSearchParams({ sort, limit: '120', page: String(pageParam) })
      if (libraryId) qs.set('library', libraryId)
      if (query) qs.set('q', query)
      return api<WorkList>('/api/works?' + qs.toString())
    },
    getNextPageParam: (last) => {
      const loaded = last.page * last.limit
      return loaded < last.total ? last.page + 1 : undefined
    },
  })
  const items = list.data?.pages.flatMap((p) => p.items) ?? []
  const total = list.data?.pages[0]?.total ?? 0
  const name = lib.data?.items.find((l) => String(l.id) === libraryId)?.name ?? '媒体库'

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <h1 className="mr-auto text-xl font-bold">{name}</h1>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            setQuery(q.trim())
          }}
        >
          <input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="在库内搜索…"
            className="h-9 w-44 rounded-md border border-white/10 bg-surface px-3 text-sm outline-none focus:border-white/30 md:w-56"
          />
        </form>
        <select
          value={sort}
          onChange={(e) => setSort(e.target.value as SortKey)}
          className="h-9 rounded-md border border-white/10 bg-surface px-2 text-sm outline-none"
        >
          <option value="recent">最近添加</option>
          <option value="title">标题</option>
          <option value="year">年份</option>
          <option value="rating">评分</option>
        </select>
      </div>
      <div className="mb-3 text-xs text-muted">共 {total} 部</div>
      <PosterGrid works={items} />
      {list.hasNextPage ? (
        <button
          onClick={() => list.fetchNextPage()}
          disabled={list.isFetchingNextPage}
          className="mx-auto mt-6 block rounded-full border border-white/15 px-6 py-2 text-sm text-muted hover:text-fg disabled:opacity-50"
        >
          {list.isFetchingNextPage ? '加载中…' : '加载更多'}
        </button>
      ) : null}
    </div>
  )
}
