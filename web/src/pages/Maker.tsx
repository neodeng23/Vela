import { useInfiniteQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { api, type WorkList } from '../api'
import { useAutoLoadMore } from '../infinite'
import { PosterGrid } from '../components'
import { useLibraryFilter } from '../libraryFilter'
import { useAppBack } from '../useAppBack'

/**
 * 片商页：/maker?name=<片商> —— 该片商的全部作品（跟随侧栏媒体库选择）。
 * 片商名里常见「/」（如 ムチムッチ/妄想族），所以用查询参数而不是路径参数。
 */
export default function MakerPage() {
  const name = new URLSearchParams(window.location.search).get('name') || ''
  const { selectedParam, filtered, clear: clearLibraryFilter } = useLibraryFilter()
  const goBack = useAppBack('/')
  const works = useInfiniteQuery({
    queryKey: ['maker-works', name, selectedParam],
    enabled: !!name,
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const qs = new URLSearchParams({ maker: name, limit: '120', page: String(pageParam) })
      if (selectedParam) qs.set('library', selectedParam)
      return api<WorkList>(`/api/works?${qs.toString()}`)
    },
    getNextPageParam: (last) => {
      const loaded = last.page * last.limit
      return loaded < last.total ? last.page + 1 : undefined
    },
  })
  const setSentinel = useAutoLoadMore({
    hasNextPage: works.hasNextPage,
    isFetchingNextPage: works.isFetchingNextPage,
    fetchNextPage: works.fetchNextPage,
  })
  const total = works.data?.pages[0]?.total ?? 0
  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center gap-2 text-xs text-muted">
        <button
          type="button"
          data-vela-back
          onClick={goBack}
          className="flex h-8 items-center gap-1 rounded-full border border-white/10 bg-surface px-3 transition-colors hover:border-white/25 hover:text-fg"
        >
          <ChevronLeft className="h-3.5 w-3.5" /> 返回
        </button>
      </div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <span className="rounded-full bg-white/[0.06] px-2.5 py-0.5 text-xs text-dim">片商</span>
        <h1 className="text-xl font-bold">{name || '片商'}</h1>
        {works.data ? <span className="text-xs text-muted">共 {total} 部</span> : null}
      </div>
      {!name ? (
        <div className="py-8 text-sm text-muted">缺少片商参数。</div>
      ) : works.isLoading ? (
        <div className="py-8 text-sm text-muted">加载中…</div>
      ) : works.data && total === 0 && filtered ? (
        <div className="py-8 text-sm text-muted">
          当前媒体库筛选下没有作品。
          <button
            type="button"
            onClick={clearLibraryFilter}
            className="ml-2 text-fg underline underline-offset-2 hover:text-accent"
          >
            显示全部媒体库
          </button>
        </div>
      ) : works.data && total === 0 ? (
        <div className="py-8 text-sm text-muted">这个片商还没有作品。</div>
      ) : works.data ? (
        <PosterGrid works={works.data.pages.flatMap((p) => p.items)} />
      ) : null}
      <div ref={setSentinel} aria-hidden className="h-px" />
      {works.isFetchingNextPage ? <div className="mt-8 flex justify-center text-sm text-muted">加载中…</div> : null}
    </div>
  )
}
