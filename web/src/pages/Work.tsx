import { useEffect, useRef, useState } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { ChevronLeft, ChevronRight, Search as SearchIcon, X } from 'lucide-react'
import { api, type SeriesDetail, type WorkDetail, type WorkList } from '../api'
import { ScrapeDialog } from '../Scrape'
import { EmptyState, PosterGrid, PosterGridSkeleton, SectionTitle } from '../components'
import PlayerPanel from './Player'
import { episodeNeighbors } from '../episodes'
import { loadPlayPrefs, patchPlayPrefs } from '../prefs'
import { useLibraryFilter } from '../libraryFilter'
import { useAppBack } from '../useAppBack'
import { useEscapeHandler } from '../escape'
import { useAutoLoadMore } from '../infinite'
import { useSyncUrlQuery } from '../urlSync'
import { WorkHero } from './work/WorkHero'
import { MediaSources, type FileModal } from './work/MediaSources'
import { WorkEditForm } from './work/WorkEdit'
import { RenameFileDialog } from './work/RenameFileDialog'
import { MoveFileDialog } from './work/MoveFileDialog'
import { DeleteFileDialog } from './work/DeleteFileDialog'

export default function SearchPage() {
  const syncUrlQuery = useSyncUrlQuery()
  const initial = new URLSearchParams(window.location.search).get('q') ?? ''
  const [q, setQ] = useState(initial)
  const [query, setQuery] = useState(initial.trim())
  const { selected, filtered, selectedParam, libraries } = useLibraryFilter()
  const list = useInfiniteQuery({
    queryKey: ['works', 'search', query, selectedParam],
    enabled: query !== '',
    initialPageParam: 1,
    queryFn: ({ pageParam }) =>
      api<WorkList>(
        '/api/works?q=' +
          encodeURIComponent(query) +
          '&limit=120&page=' +
          String(pageParam) +
          (selectedParam ? '&library=' + encodeURIComponent(selectedParam) : ''),
      ),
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
  const submit = (value: string) => {
    const next = value.trim()
    setQuery(next)
    syncUrlQuery({ q: next || null }, { expectedPath: '/search', fresh: true, resetScroll: true })
  }
  return (
    <div className="mx-auto max-w-[1400px]">
      <section className="mb-6 rounded-2xl border border-white/[0.06] bg-gradient-to-b from-surface2 to-surface p-6 md:p-10">
        <h1 className="text-2xl font-bold tracking-tight md:text-[32px]">搜索媒体库</h1>
        <p className="mt-1.5 text-sm text-muted">输入片名、番号、演员名，在全部已入库作品里查找。</p>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            submit(q)
          }}
          className="mt-5 flex max-w-3xl items-center gap-2"
        >
          <div className="relative flex-1">
            <SearchIcon className="pointer-events-none absolute left-4 top-1/2 h-4.5 w-4.5 -translate-y-1/2 text-dim" />
            <input
              autoFocus
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="标题 / 番号 / 演员…"
              className="h-12 w-full rounded-full border border-white/10 bg-bg pl-11 pr-4 text-base outline-none transition-colors placeholder:text-dim focus:border-white/30"
            />
          </div>
          <button type="submit" className="h-12 shrink-0 rounded-full bg-accent px-6 text-sm font-medium text-white transition-colors hover:bg-accent/85">
            搜索
          </button>
        </form>
        {query === '' ? (
          <div className="mt-3 text-xs text-dim">例如：番号 SSIS-164，或演员名字</div>
        ) : filtered ? (
          <div className="mt-3 text-xs text-muted">
            媒体库筛选：{selected.length ? libraries.filter((l) => selected.includes(l.id)).map((l) => l.name).join('、') : '全部已隐藏'}
          </div>
        ) : null}
      </section>
      {query === '' ? (
        <EmptyState icon={<SearchIcon className="h-8 w-8" />} title="输入片名、番号或演员开始搜索" hint="也可以直接从顶部搜索栏搜索" />
      ) : list.isLoading ? (
        <PosterGridSkeleton count={18} />
      ) : list.error ? (
        <div className="py-8 text-sm text-red-400">搜索失败：{(list.error as Error).message}</div>
      ) : (
        <>
          <SectionTitle hint={`共 ${list.data?.pages[0]?.total ?? 0} 个结果`}>「{query}」的搜索结果</SectionTitle>
          <PosterGrid works={list.data?.pages.flatMap((p) => p.items) ?? []} />
          <div ref={setSentinel} aria-hidden className="h-px" />
          {list.isFetchingNextPage ? <div className="mt-8 flex justify-center text-sm text-muted">加载中…</div> : null}
        </>
      )}
    </div>
  )
}

export function WorkPage() {
  const params = useParams({ strict: false }) as { workId?: string }
  const workId = params.workId
  const detail = useQuery({
    queryKey: ['work', workId],
    queryFn: () => api<WorkDetail>(`/api/works/${workId}`),
  })
  const files = detail.data?.files ?? []
  const [fileModal, setFileModal] = useState<FileModal | null>(null)
  const [editing, setEditing] = useState(false)
  const [scrapeOpen, setScrapeOpen] = useState(false)
  const [autoNext, setAutoNext] = useState(() => loadPlayPrefs().autoNext)
  const isEpisode = detail.data?.kind === 'episode' && (detail.data?.series_id ?? 0) > 0
  const series = useQuery({
    queryKey: ['series', detail.data?.series_id],
    enabled: isEpisode,
    queryFn: () => api<SeriesDetail>(`/api/series/${detail.data!.series_id}`),
  })
  // The player only ever opens from an explicit click: entering a work detail
  // (link, history, refresh, or the same route with another workId) must
  // never start playback on its own.
  const [playerFileId, setPlayerFileId] = useState<number>(0)
  const [playing, setPlaying] = useState<boolean>(false)
  // 网页全屏状态放页级：切集（自动下一集 / 下一集按钮）会重建 PlayerPanel，保留它。
  const [webFullscreen, setWebFullscreen] = useState(false)
  const qc = useQueryClient()
  const navigate = useNavigate()
  // useAppBack 注册 Esc 处理（有 hook）——必须放在下面的 loading 早退之前，
  // 否则 loading → 有数据两次渲染的 hook 数量不同，React 报 #310。
  const goBack = useAppBack('/')
  // Esc = 先退播放/全屏、再按一次才返回（Emby 习惯）：播放中本 handler 注册在
  // useAppBack 之后（后注册先拿到 Esc）→ 只收起播放器；网页全屏的 useGestures
  // handler 更晚注册，先吃第一下退全屏。都不吃时才轮到 goBack。
  useEscapeHandler(() => {
    setPlaying(false)
    setPlayerFileId(0)
    setWebFullscreen(false)
    return true
  }, playing)
  const hasVideoForScroll = (detail.data?.files ?? []).some((f) => f.file_kind === 'video' && f.valid)

  useEffect(() => {
    if (!playing || !hasVideoForScroll) return
    const t = window.setTimeout(() => {
      document.getElementById('work-player')?.scrollIntoView({ behavior: 'auto', block: 'nearest' })
    }, 100)
    return () => window.clearTimeout(t)
  }, [playing, playerFileId, hasVideoForScroll])

  // Switching to another work on the same route (/work/A → /work/B) keeps
  // this component mounted: clear every per-work UI state so the next work
  // never inherits an open player.
  useEffect(() => {
    setPlaying(false)
    setPlayerFileId(0)
    setEditing(false)
    setFileModal(null)
    setScrapeOpen(false)
  }, [workId])

  // Auto-next navigates to /work/<next>?autoplay=1: open the player once the
  // work detail is loaded, then strip the query flag so closing/refresh
  // doesn't restart unexpectedly.
  const autoplayHandled = useRef<string | null>(null)
  useEffect(() => {
    if (!workId || autoplayHandled.current === workId) return
    if (detail.isLoading || !detail.data) return
    const sp = new URLSearchParams(window.location.search)
    if (sp.get('autoplay') !== '1') return
    const vids = (detail.data.files ?? []).filter((f) => f.file_kind === 'video' && f.valid)
    if (vids.length === 0) return
    autoplayHandled.current = workId
    setEditing(false)
    setPlayerFileId(vids[0]?.id || 0)
    setPlaying(true)
    sp.delete('autoplay')
    const qs = sp.toString()
    window.history.replaceState(
      window.history.state,
      '',
      window.location.pathname + (qs ? `?${qs}` : '') + window.location.hash,
    )
  }, [workId, detail.isLoading, detail.data])

  if (detail.isLoading) return <div className="py-8 text-sm text-muted">加载中…</div>
  if (detail.error) return <div className="py-8 text-sm text-red-400">加载失败：{String(detail.error)}</div>
  const w = detail.data!
  const videos = files.filter((f) => f.file_kind === 'video')
  const neighbors = isEpisode ? episodeNeighbors(series.data, w.id) : null
  const prevEpisode = neighbors?.prev ?? null
  const nextEpisode = neighbors?.next ?? null
  const hasEpisodeNav = isEpisode && (neighbors?.count ?? 0) > 1
  const playEpisode = (pos: { episode: { id: number } } | null) => {
    if (!pos) return
    void qc.invalidateQueries({ queryKey: ['work', workId] })
    if (w.series_id) void qc.invalidateQueries({ queryKey: ['series', w.series_id] })
    navigate({ href: `/work/${pos.episode.id}?autoplay=1` })
  }
  const handleEnded = () => {
    if (autoNext && nextEpisode) {
      playEpisode(nextEpisode)
      return
    }
    void qc.invalidateQueries({ queryKey: ['work', workId] })
    if (w.series_id) void qc.invalidateQueries({ queryKey: ['series', w.series_id] })
  }
  const openPlayer = (fileId?: number) => {
    setEditing(false)
    setPlayerFileId(fileId || videos[0]?.id || 0)
    setPlaying(true)
  }
  const closePlayer = () => {
    setPlaying(false)
    setPlayerFileId(0)
    setWebFullscreen(false)
  }

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center gap-2 text-xs text-muted">
        <button
          type="button"
          onClick={goBack}
          className="flex h-8 items-center gap-1 rounded-full border border-white/10 bg-surface px-3 transition-colors hover:border-white/25 hover:text-fg"
        >
          <ChevronLeft className="h-3.5 w-3.5" /> 返回
        </button>
        <Link to="/" className="hover:text-fg">首页</Link>
        {w.library_name ? (
          <>
            <ChevronRight className="h-3 w-3 text-dim" />
            {w.library_id ? (
              <Link to="/folders" search={{ library: w.library_id }} className="hover:text-fg">
                {w.library_name}
              </Link>
            ) : (
              <span>{w.library_name}</span>
            )}
          </>
        ) : null}
        {w.category_path && w.library_id ? (
          <>
            <ChevronRight className="h-3 w-3 text-dim" />
            <Link
              to="/folders"
              search={{ library: w.library_id, category: w.category_path }}
              className="hover:text-fg"
            >
              {w.category_label || w.category_path}
            </Link>
          </>
        ) : null}
        {w.series_id ? (
          <>
            <ChevronRight className="h-3 w-3 text-dim" />
            <Link to="/series/$seriesId" params={{ seriesId: String(w.series_id) }} className="hover:text-fg">
              {w.series_title || '剧集'}
            </Link>
          </>
        ) : null}
      </div>
      {playing && videos.length > 0 ? (
        <section id="work-player" className="mb-4 scroll-mt-20">
          <div className="mb-2 flex flex-wrap items-center gap-2">
            <div className="min-w-0 flex-1">
              <div className="truncate text-sm font-semibold">正在播放 · {w.title}</div>
              <div className="mt-0.5 text-[11px] text-dim">播放进度每 5 秒自动保存</div>
            </div>
            {isEpisode ? (
              <label className="flex cursor-pointer select-none items-center gap-1.5 text-[11px] text-muted">
                <input
                  type="checkbox"
                  checked={autoNext}
                  onChange={(e) => {
                    const v = e.target.checked
                    setAutoNext(v)
                    patchPlayPrefs({ autoNext: v })
                  }}
                  className="h-3.5 w-3.5 accent-current"
                />
                自动播放下一集
                {nextEpisode ? (
                  <span className="text-dim">
                    （下一集：{nextEpisode.episode.episode_number > 0
                      ? `第 ${nextEpisode.episode.episode_number} 集`
                      : nextEpisode.episode.title}）
                  </span>
                ) : null}
              </label>
            ) : null}
            <button
              type="button"
              onClick={closePlayer}
              className="flex h-9 items-center gap-1.5 rounded-full border border-white/15 px-3.5 text-xs text-muted transition-colors hover:text-fg"
            >
              <X className="h-3.5 w-3.5" /> 收起播放器
            </button>
          </div>
          <PlayerPanel
            workId={String(w.id)}
            initialFileId={playerFileId}
            onClose={closePlayer}
            onEnded={handleEnded}
            episodeNav={hasEpisodeNav}
            onPrevEpisode={prevEpisode ? () => playEpisode(prevEpisode) : undefined}
            onNextEpisode={nextEpisode ? () => playEpisode(nextEpisode) : undefined}
            episodePicker={
              isEpisode && series.data
                ? { seasons: series.data.seasons, currentEpisodeId: w.id, onSelect: playEpisode }
                : undefined
            }
            webFullscreen={webFullscreen}
            onWebFullscreenChange={setWebFullscreen}
          />
        </section>
      ) : null}
      <WorkHero work={w} videos={videos} editing={editing} onToggleEdit={() => setEditing((v) => !v)} onPlay={openPlayer} />
      {editing ? (
        <div className="mt-4">
          <WorkEditForm
            work={w}
            onDone={() => {
              setEditing(false)
              qc.invalidateQueries({ queryKey: ['work', workId] })
            }}
          />
        </div>
      ) : null}

      <MediaSources work={w} files={files} onPlay={openPlayer} onFileModal={setFileModal} onScrape={() => setScrapeOpen(true)} />

      {scrapeOpen ? (
        <ScrapeDialog
          workId={w.id}
          kind={w.kind}
          title={w.title}
          records={w.scrape_records ?? []}
          initialQuery={w.jav_number || w.title}
          onClose={() => setScrapeOpen(false)}
          onDone={() => qc.invalidateQueries({ queryKey: ['work', workId] })}
        />
      ) : null}

      {fileModal?.kind === 'rename' ? (
        <RenameFileDialog
          file={fileModal.file}
          onClose={() => setFileModal(null)}
          onDone={(res) => {
            const f = fileModal.file
            setFileModal(null)
            // Renaming re-matches on the spot: the file may now belong to
            // another work (or to none) — follow it.
            if (res?.work_changed) {
              if (res.work_id) navigate({ to: '/work/$workId', params: { workId: String(res.work_id) } })
              else navigate({ to: '/folders', search: { library: f.library_id } })
              return
            }
            qc.invalidateQueries({ queryKey: ['work', workId] })
            qc.invalidateQueries({ queryKey: ['works'] })
          }}
        />
      ) : null}
      {fileModal?.kind === 'move' ? (
        <MoveFileDialog
          file={fileModal.file}
          onClose={() => setFileModal(null)}
          onDone={() => {
            setFileModal(null)
            qc.invalidateQueries({ queryKey: ['work', workId] })
            qc.invalidateQueries({ queryKey: ['works'] })
            qc.invalidateQueries({ queryKey: ['libraries'] })
          }}
        />
      ) : null}
      {fileModal?.kind === 'delete' ? (
        <DeleteFileDialog
          file={fileModal.file}
          onClose={() => setFileModal(null)}
          onDone={(res) => {
            const f = fileModal.file
            setFileModal(null)
            // The work goes with its last file — leave the detail page.
            if (res?.work_deleted) {
              navigate({ to: '/folders', search: { library: f.library_id } })
              return
            }
            qc.invalidateQueries({ queryKey: ['work', workId] })
            qc.invalidateQueries({ queryKey: ['works'] })
            qc.invalidateQueries({ queryKey: ['libraries'] })
          }}
        />
      ) : null}
    </div>
  )
}

export function NotFound() {
  return (
    <div className="py-16 text-center">
      <div className="text-2xl font-bold">404</div>
      <div className="mt-2 text-sm text-muted">页面不存在</div>
    </div>
  )
}
