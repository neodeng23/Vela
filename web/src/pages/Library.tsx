import { confirmAction } from '../confirm'
import { useEffect, useState } from 'react'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { CheckSquare, Search, X } from 'lucide-react'
import { api, type WorkList } from '../api'
import { Modal } from '../Modal'
import { EmptyState, PosterCard, PosterGrid, PosterGridSkeleton } from '../components'
import { useLibraryFilter } from '../libraryFilter'
import { useAutoLoadMore } from '../infinite'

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
  const [tagOpen, setTagOpen] = useState(false)
  const [tagText, setTagText] = useState('')
  const [busy, setBusy] = useState(false)
  const [yearMin, setYearMin] = useState('')
  const [yearMax, setYearMax] = useState('')
  const [ratingMin, setRatingMin] = useState('')
  const [favOnly, setFavOnly] = useState(false)
  const [watched, setWatched] = useState('all')
  const { libraries: allLibs, selected: picked, filtered, selectedParam, selectOnly, loading: libsLoading } = useLibraryFilter()

  useEffect(() => {
    // 等媒体库列表加载完再单选：列表为空时 selectOnly 会把 disabled 算成 []（= 全选），
    // 刷新库页时媒体库选择就被清成全部了。
    if (libsLoading || allLibs.length === 0) return
    const id = Number(libraryId || 0)
    if (id > 0 && !(picked.length === 1 && picked[0] === id)) selectOnly(id)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [libraryId, libsLoading, allLibs.length])

  const list = useInfiniteQuery({
    queryKey: ['works', 'library', selectedParam, sort, query, yearMin, yearMax, ratingMin, favOnly, watched],
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const qs = new URLSearchParams({ sort, limit: '120', page: String(pageParam) })
      if (selectedParam) qs.set('library', selectedParam)
      if (query) qs.set('q', query)
      if (yearMin) qs.set('year_min', yearMin)
      if (yearMax) qs.set('year_max', yearMax)
      if (ratingMin) qs.set('rating_min', ratingMin)
      if (favOnly) qs.set('favorite', '1')
      if (watched !== 'all') qs.set('watched', watched)
      return api<WorkList>('/api/works?' + qs.toString())
    },
    getNextPageParam: (last) => {
      const loaded = last.page * last.limit
      return loaded < last.total ? last.page + 1 : undefined
    },
  })
  const setSentinel = useAutoLoadMore({
    hasNextPage: list.hasNextPage,
    isFetchingNextPage: list.isFetchingNextPage,
    fetchNextPage: list.fetchNextPage,
  })
  const items = list.data?.pages.flatMap((p) => p.items) ?? []
  const total = list.data?.pages[0]?.total ?? 0
  const activeLibs = allLibs.filter((l) => picked.includes(l.id))
  const single = picked.length === 1 ? allLibs.find((l) => l.id === picked[0]) : undefined
  const title = !filtered ? '全部媒体库' : picked.length === 0 ? '未显示任何媒体库' : single ? single.name : `已选 ${picked.length} 个媒体库`
  const videoCount = activeLibs.reduce((n, l) => n + l.video_count, 0)
  const matchedCount = activeLibs.reduce((n, l) => n + l.matched_count, 0)
  const unmatchedCount = activeLibs.reduce((n, l) => n + l.unmatched_count, 0)
  const badge = 'rounded-md bg-white/[0.06] px-1.5 py-0.5 text-[10px] uppercase tracking-wide text-muted'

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
    if (!(await confirmAction(tip))) return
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

  const runBatchTag = async (op: 'add' | 'remove') => {
    const ids = [...selected]
    const tag = tagText.trim()
    if (!ids.length) {
      setBatchMsg('先选中作品')
      return
    }
    if (!tag) {
      setBatchMsg('填入标签名')
      return
    }
    setBusy(true)
    setBatchMsg('处理中…')
    try {
      const res = await api<BatchResult>('/api/works/batch', {
        method: 'POST',
        body: JSON.stringify({ action: 'tag', tag_operation: op, tag, work_ids: ids }),
      })
      setBatchMsg(
        res.failed === 0
          ? `已给 ${res.total} 部作品${op === 'add' ? '加上' : '移除'}标签「${tag}」`
          : `部分失败：成功 ${res.total - res.failed}/${res.total}，失败 ${res.failed}`,
      )
      if (res.failed === 0) {
        setTagOpen(false)
        setTagText('')
      }
      await qc.invalidateQueries({ queryKey: ['works'] })
      await qc.invalidateQueries({ queryKey: ['tags'] })
    } catch (e) {
      setBatchMsg('失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const runBatchWatched = async (watched: boolean) => {
    const ids = [...selected]
    if (!ids.length) {
      setBatchMsg('先选中作品')
      return
    }
    setBusy(true)
    setBatchMsg('处理中…')
    try {
      const res = await api<BatchResult>('/api/works/batch', {
        method: 'POST',
        body: JSON.stringify({ action: 'watched', watched, work_ids: ids }),
      })
      setBatchMsg(
        res.failed === 0
          ? `已把 ${res.total} 部作品标记为${watched ? '已看' : '未看'}`
          : `部分失败：成功 ${res.total - res.failed}/${res.total}，失败 ${res.failed}`,
      )
      await qc.invalidateQueries({ queryKey: ['works'] })
      if (res.failed === 0) setSelected(new Set())
    } catch (e) {
      setBatchMsg('失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const runBatchScrape = async () => {
    const ids = [...selected]
    if (!ids.length) {
      setBatchMsg('先选中作品')
      return
    }
    const ok = await confirmAction({
      title: '批量刮削',
      message: `给选中的 ${ids.length} 部作品按路由重新刮削？会起一个刮削任务，进度看任务中心。`,
      confirmText: '开始刮削',
    })
    if (!ok) return
    setBusy(true)
    setBatchMsg('处理中…')
    try {
      const res = await api<{ job_id?: number; total?: number }>('/api/works/batch', {
        method: 'POST',
        body: JSON.stringify({ action: 'scrape', work_ids: ids }),
      })
      setBatchMsg(`已启动刮削任务 #${res.job_id ?? '?'}（${res.total ?? ids.length} 部，进度看任务中心）`)
      await qc.invalidateQueries({ queryKey: ['jobs'] })
      setSelected(new Set())
    } catch (e) {
      setBatchMsg('失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-end gap-x-3 gap-y-2">
        <div className="mr-auto min-w-0">
          <div className="flex items-center gap-2 text-[11px] font-medium uppercase tracking-[0.16em] text-dim">
            <span>媒体库</span>
            {single ? (
              <>
                <span>{single.source}</span>
                <span>{single.kind}</span>
              </>
            ) : (
              <span>{picked.length > 1 ? `${picked.length} 个已选` : '全部'}</span>
            )}
          </div>
          <h1 className="mt-1 truncate text-2xl font-bold tracking-tight md:text-[28px]">{title}</h1>
          <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted">
            <span>共 {total} 部</span>
            {single ? (
              <span>
                · {single.video_count} 个视频 · {single.matched_count} 已匹配 ·{' '}
                <a
                  href={`/admin?tab=unmatched&library=${single.id}`}
                  className="text-amber-300 underline decoration-dotted underline-offset-2 hover:text-amber-200"
                >
                  {single.unmatched_count} 未匹配
                </a>
              </span>
            ) : (
              <span>
                · {videoCount} 个视频 · {matchedCount} 已匹配 ·{' '}
                {picked.length === 1 ? (
                  <a
                    href={`/admin?tab=unmatched&library=${picked[0]}`}
                    className="text-amber-300 underline decoration-dotted underline-offset-2 hover:text-amber-200"
                  >
                    {unmatchedCount} 未匹配
                  </a>
                ) : (
                  <>{unmatchedCount} 未匹配</>
                )}
              </span>
            )}
            {picked.length > 1 ? (
              <span className={badge}>{activeLibs.map((l) => l.name).join(' / ')}</span>
            ) : null}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <form
            onSubmit={(e) => {
              e.preventDefault()
              setQuery(q.trim())
            }}
            className="relative"
          >
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-dim" />
            <input
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="在所选媒体库内搜索…"
              className="h-9 w-44 rounded-full border border-white/10 bg-surface pl-9 pr-8 text-[13px] outline-none placeholder:text-dim focus:border-white/25 md:w-56"
            />
            {q !== query && q ? (
              <button
                type="submit"
                className="absolute right-2 top-1/2 -translate-y-1/2 rounded-full bg-white/10 px-1.5 text-[10px] text-muted"
              >
                确定
              </button>
            ) : null}
          </form>
          <select
            value={sort}
            onChange={(e) => setSort(e.target.value as SortKey)}
            aria-label="排序方式"
            className="h-9 rounded-full border border-white/10 bg-surface px-3 text-[13px] text-muted outline-none focus:border-white/25"
          >
            <option value="recent">最近添加</option>
            <option value="title">按标题</option>
            <option value="year">按年份</option>
            <option value="rating">按评分</option>
          </select>
          <input value={yearMin} onChange={(e) => setYearMin(e.target.value.replace(/[^0-9]/g, '').slice(0, 4))} placeholder="年份≥" inputMode="numeric" aria-label="最小年份"
            className="h-9 w-20 rounded-full border border-white/10 bg-surface px-3 text-[13px] outline-none placeholder:text-dim focus:border-white/25" />
          <input value={yearMax} onChange={(e) => setYearMax(e.target.value.replace(/[^0-9]/g, '').slice(0, 4))} placeholder="年份≤" inputMode="numeric" aria-label="最大年份"
            className="h-9 w-20 rounded-full border border-white/10 bg-surface px-3 text-[13px] outline-none placeholder:text-dim focus:border-white/25" />
          <select value={ratingMin} onChange={(e) => setRatingMin(e.target.value)} aria-label="最低评分"
            className="h-9 rounded-full border border-white/10 bg-surface px-3 text-[13px] text-muted outline-none focus:border-white/25">
            <option value="">评分不限</option>
            <option value="6">评分 ≥6</option>
            <option value="7">评分 ≥7</option>
            <option value="8">评分 ≥8</option>
          </select>
          <button type="button" onClick={() => setFavOnly((v) => !v)}
            className={`h-9 rounded-full border px-3 text-[13px] transition-colors ${favOnly ? 'border-amber-400/50 bg-amber-400/10 text-amber-300' : 'border-white/10 text-muted hover:text-fg'}`}>
            ★ 收藏
          </button>
          <select value={watched} onChange={(e) => setWatched(e.target.value)} aria-label="观看状态"
            className="h-9 rounded-full border border-white/10 bg-surface px-3 text-[13px] text-muted outline-none focus:border-white/25">
            <option value="all">已看状态</option>
            <option value="1">已看</option>
            <option value="0">未看</option>
          </select>
          <button
            type="button"
            onClick={() => (selecting ? exitSelect() : setSelecting(true))}
            className={`flex h-9 items-center gap-1.5 rounded-full px-4 text-[13px] transition-colors ${
              selecting ? 'bg-fg text-bg' : 'border border-white/10 text-muted hover:text-fg'
            }`}
          >
            {selecting ? <X className="h-3.5 w-3.5" /> : <CheckSquare className="h-3.5 w-3.5" />}
            {selecting ? '退出批量' : '批量操作'}
          </button>
        </div>
      </div>

      {selecting ? (
        <div className="mb-4 flex flex-wrap items-center gap-2 rounded-xl border border-white/10 bg-surface p-3 text-xs">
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
          <span className="mx-1 h-4 w-px bg-white/10" />
          <span className="text-muted">移动到</span>
          <select
            value={targetLib}
            onChange={(e) => setTargetLib(Number(e.target.value))}
            className="h-8 rounded-full border border-white/10 bg-bg px-3 text-xs"
          >
            <option value={0}>选择目标库…</option>
            {allLibs.map((l) => (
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
          <span className="mx-1 h-4 w-px bg-white/10" />
          <button
            onClick={runBatchScrape}
            disabled={busy || selected.size === 0}
            className="rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg disabled:opacity-40"
          >
            批量刮削
          </button>
          <button
            onClick={() => setTagOpen(true)}
            disabled={busy || selected.size === 0}
            className="rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg disabled:opacity-40"
          >
            加标签…
          </button>
          <button
            onClick={() => runBatchWatched(true)}
            disabled={busy || selected.size === 0}
            className="rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg disabled:opacity-40"
          >
            标记已看
          </button>
          <button
            onClick={() => runBatchWatched(false)}
            disabled={busy || selected.size === 0}
            className="rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg disabled:opacity-40"
          >
            标记未看
          </button>
          {busy ? <span className="text-muted">处理中…</span> : null}
          {batchMsg ? <span className="text-muted">{batchMsg}</span> : null}
        </div>
      ) : batchMsg ? (
        <div className="mb-3 rounded-lg border border-white/10 bg-surface px-3 py-2 text-xs text-muted">{batchMsg}</div>
      ) : null}

      {list.isLoading || libsLoading ? (
        <PosterGridSkeleton count={18} />
      ) : selecting ? (
        items.length ? (
          <div className="poster-grid">
            {items.map((w) => (
              <PosterCard key={w.id} work={w} selectable selected={selected.has(w.id)} onToggle={() => toggle(w.id)} />
            ))}
          </div>
        ) : (
          <EmptyState title="这里还没有内容" hint="换个媒体库或换个关键词" />
        )
      ) : (
        <PosterGrid works={items} />
      )}
      <div ref={setSentinel} aria-hidden className="h-px" />
      {list.isFetchingNextPage ? (
        <div className="mt-8 flex justify-center text-sm text-muted">加载中…</div>
      ) : null}
      {tagOpen ? (
        <Modal open title="批量标签" onClose={() => setTagOpen(false)} widthClass="max-w-md">
          <div className="text-xs text-muted">给已选的 {selected.size} 部作品加减同一个标签</div>
          <input
            autoFocus
            value={tagText}
            onChange={(e) => setTagText(e.target.value)}
            placeholder="标签名"
            className="mt-2 h-9 w-full rounded-lg border border-white/10 bg-bg px-2.5 text-sm outline-none focus:border-white/30"
          />
          <div className="mt-4 flex justify-end gap-2">
            <button
              type="button"
              onClick={() => void runBatchTag('remove')}
              disabled={busy || !tagText.trim()}
              className="h-8 rounded-full border border-white/10 px-4 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg disabled:opacity-40"
            >
              移除该标签
            </button>
            <button
              type="button"
              onClick={() => void runBatchTag('add')}
              disabled={busy || !tagText.trim()}
              className="h-8 rounded-full bg-fg px-4 text-xs font-medium text-bg disabled:opacity-40"
            >
              加上该标签
            </button>
          </div>
        </Modal>
      ) : null}
    </div>
  )
}
