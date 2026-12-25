import { useState } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { api, type Library, type WorkList } from '../api'
import { PosterCard, PosterGrid } from '../components'

type SortKey = 'recent' | 'title' | 'year' | 'rating'

type BatchResult = {
  ok: boolean
  total: number
  failed: number
  results: { work_id: number; file_id: number; file_name: string; ok: boolean; error?: string }[]
}

export default function LibraryPage() {
  const params = useParams({ strict: false }) as { libraryId?: string }
  const libraryId = params.libraryId
  const qc = useQueryClient()
  const [sort, setSort] = useState<SortKey>('recent')
  const [q, setQ] = useState('')
  const [query, setQuery] = useState('')
  const [selecting, setSelecting] = useState(false)
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [targetLib, setTargetLib] = useState(0)
  const [batchMsg, setBatchMsg] = useState('')
  const [busy, setBusy] = useState(false)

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

  const toggle = (id: number) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  const exitSelect = () => {
    setSelecting(false)
    setSelected(new Set())
    setBatchMsg('')
  }

  const runBatch = async (action: 'delete' | 'move') => {
    const ids = [...selected]
    if (!ids.length) {
      setBatchMsg('先选中作品')
      return
    }
    if (action === 'move' && !targetLib) {
      setBatchMsg('先选择目标媒体库')
      return
    }
    const tip =
      action === 'delete'
        ? `删除 ${ids.length} 部作品的全部媒体文件？（115 进回收站，本地直接删文件；作品记录保留）`
        : `把 ${ids.length} 部作品的全部媒体文件移动到目标库根目录？`
    if (!confirm(tip)) return
    setBusy(true)
    setBatchMsg('处理中…')
    try {
      const res = await api<BatchResult>('/api/works/batch', {
        method: 'POST',
        body: JSON.stringify({
          action,
          work_ids: ids,
          target_library_id: action === 'move' ? targetLib : undefined,
        }),
      })
      setBatchMsg(
        res.failed === 0
          ? `完成：${res.total} 个文件全部成功`
          : `完成：成功 ${res.total - res.failed} / ${res.total}，失败 ${res.failed}（${res.results
              .filter((r) => !r.ok)
              .slice(0, 3)
              .map((r) => r.error)
              .join('；')}）`,
      )
      await qc.invalidateQueries({ queryKey: ['works'] })
      await qc.invalidateQueries({ queryKey: ['libraries'] })
      if (res.failed === 0) setSelected(new Set())
    } catch (e) {
      setBatchMsg('失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }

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
        <button
          onClick={() => (selecting ? exitSelect() : setSelecting(true))}
          className={`h-9 rounded-full px-4 text-sm ${
            selecting ? 'bg-fg text-bg' : 'border border-white/15 text-muted hover:text-fg'
          }`}
        >
          {selecting ? '退出批量' : '批量操作'}
        </button>
      </div>

      {selecting ? (
        <div className="mb-4 flex flex-wrap items-center gap-2 rounded-lg border border-white/10 bg-surface p-2.5 text-xs">
          <span className="text-muted">已选 {selected.size} 部</span>
          <button
            onClick={() => setSelected(new Set(items.map((w) => w.id)))}
            className="rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg"
          >
            全选已加载
          </button>
          <button onClick={() => setSelected(new Set())} className="rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg">
            清空
          </button>
          <span className="ml-2 text-muted">移动到</span>
          <select
            value={targetLib}
            onChange={(e) => setTargetLib(Number(e.target.value))}
            className="h-8 rounded border border-white/10 bg-bg px-2 text-xs"
          >
            <option value={0}>选择目标库…</option>
            {(lib.data?.items ?? []).map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}（{l.source}）
              </option>
            ))}
          </select>
          <button
            onClick={() => runBatch('move')}
            disabled={busy || selected.size === 0}
            className="rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg disabled:opacity-40"
          >
            批量移动
          </button>
          <button
            onClick={() => runBatch('delete')}
            disabled={busy || selected.size === 0}
            className="rounded-full border border-red-500/40 px-3 py-1 text-red-400 disabled:opacity-40"
          >
            批量删除
          </button>
          {busy ? <span className="text-muted">处理中…</span> : null}
          {batchMsg ? <span className="text-muted">{batchMsg}</span> : null}
        </div>
      ) : batchMsg ? (
        <div className="mb-3 text-xs text-muted">{batchMsg}</div>
      ) : null}

      <div className="mb-3 text-xs text-muted">共 {total} 部</div>
      {selecting ? (
        items.length ? (
          <div className="poster-grid">
            {items.map((w) => (
              <PosterCard
                key={w.id}
                work={w}
                selectable
                selected={selected.has(w.id)}
                onToggle={() => toggle(w.id)}
              />
            ))}
          </div>
        ) : (
          <div className="py-10 text-sm text-muted">这里还没有内容</div>
        )
      ) : (
        <PosterGrid works={items} />
      )}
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
