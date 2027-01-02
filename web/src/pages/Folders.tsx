import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowUp, Check, ChevronRight, Folder, FolderOpen, ImagePlus, Play, RefreshCw, Trash2, Upload, ZoomIn } from 'lucide-react'
import {
  api,
  fmtDuration,
  type FolderBrowse,
  type FolderCoverCandidates,
  type FolderDir,
  type FolderFile,
  type MakerCount,
  type Tag,
  type WorkCard,
  type WorkFile,
  type WorkList,
} from '../api'
import { EmptyState, PosterGrid, PosterGridSkeleton, SectionTitle } from '../components'
import { fmtBytes } from '../format'
import { Modal } from '../Modal'
import { useLibraryFilter } from '../libraryFilter'
import { useAutoLoadMore } from '../infinite'
import { TagFilterBar } from '../TagFilter'
import { MakerFilterBar } from '../MakerFilter'
import { ScrapeDialog } from '../Scrape'
import { useSyncUrlQuery } from '../urlSync'
import { ImageLightbox } from './ImageLightbox'
import { useEscapeHandler } from '../escape'
import { RenameFileDialog } from './work/RenameFileDialog'
import { MoveFileDialog } from './work/MoveFileDialog'
import { DeleteFileDialog } from './work/DeleteFileDialog'

function parseIdList(raw: string | null): number[] {
  if (!raw) return []
  const out: number[] = []
  for (const part of raw.split(',')) {
    const n = Number(part.trim())
    if (Number.isInteger(n) && n > 0 && !out.includes(n)) out.push(n)
  }
  return out
}

const CONTENT_SCROLL_KEY = 'vela.folders.scroll'
const FOLDER_SCROLL_KEY = 'vela.folders.folderScroll'

function FolderCoverDialog({
  libId,
  dir,
  onClose,
  onDone,
}: {
  libId: number
  dir: FolderDir
  onClose: () => void
  onDone: () => void
}) {
  const [selectedWork, setSelectedWork] = useState<number>(dir.cover_mode === 'work' ? dir.cover_work_id || 0 : 0)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [preview, setPreview] = useState('')
  const fileRef = useRef<HTMLInputElement | null>(null)

  const candidates = useQuery({
    queryKey: ['folder-cover-candidates', libId, dir.path],
    queryFn: () =>
      api<FolderCoverCandidates>(
        `/api/libraries/${libId}/folders/media?path=${encodeURIComponent(dir.path)}`,
      ),
  })

  useEffect(() => {
    if (!file) {
      setPreview('')
      return
    }
    const url = URL.createObjectURL(file)
    setPreview(url)
    return () => URL.revokeObjectURL(url)
  }, [file])

  const useWorkCover = async () => {
    if (!selectedWork) return
    setBusy(true)
    setErr('')
    try {
      await api(`/api/libraries/${libId}/folder-cover`, {
        method: 'PUT',
        body: JSON.stringify({ path: dir.path, work_id: selectedWork }),
      })
      onDone()
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const uploadCover = async () => {
    if (!file) return
    setBusy(true)
    setErr('')
    try {
      const fd = new FormData()
      fd.append('path', dir.path)
      fd.append('file', file)
      const res = await fetch(`/api/libraries/${libId}/folder-cover`, { method: 'POST', body: fd })
      if (!res.ok) {
        let msg = `HTTP ${res.status}`
        try {
          const j = await res.json()
          if (j && typeof j.error === 'string') msg = j.error
        } catch {
          // keep HTTP status
        }
        throw new Error(msg)
      }
      onDone()
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const clearCover = async () => {
    setBusy(true)
    setErr('')
    try {
      await api(`/api/libraries/${libId}/folder-cover?path=${encodeURIComponent(dir.path)}`, {
        method: 'DELETE',
      })
      onDone()
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const items = candidates.data?.items ?? []

  return (
    <Modal
      open
      title="设置文件夹封面"
      subtitle={dir.name}
      onClose={onClose}
      widthClass="max-w-2xl"
    >
      <div className="space-y-5">
        {dir.cover ? (
          <div className="flex items-center gap-3 rounded-xl border border-white/[0.08] bg-bg/60 p-3">
            <img src={dir.cover} alt="" className="h-16 w-28 shrink-0 rounded-lg object-cover" loading="lazy" decoding="async" />
            <div className="min-w-0 flex-1">
              <div className="text-xs font-medium text-fg">当前封面</div>
              <div className="mt-0.5 text-[11px] text-dim">
                {dir.cover_mode === 'custom' ? '自定义图片' : '来自文件夹里的影片封面'}
              </div>
            </div>
            <button
              type="button"
              onClick={() => void clearCover()}
              disabled={busy}
              className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full border border-red-500/30 px-3 text-xs text-red-300 hover:border-red-400/60 disabled:opacity-40"
            >
              <Trash2 className="h-3.5 w-3.5" /> 清除封面
            </button>
          </div>
        ) : null}

        <div>
          <div className="mb-2 flex items-center justify-between">
            <h3 className="text-sm font-semibold">用文件夹里的影片封面</h3>
            {candidates.isFetching ? <span className="text-[11px] text-dim">读取中…</span> : null}
          </div>
          {candidates.error ? (
            <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] px-3 py-2 text-xs text-red-300">
              读取候选失败：{(candidates.error as Error).message}
            </div>
          ) : items.length === 0 && !candidates.isLoading ? (
            <div className="rounded-lg border border-dashed border-white/10 px-3 py-4 text-xs text-dim">
              这个文件夹里的视频还没有可用的海报封面（先刮削出海报，或在下面上传自定义封面）。
            </div>
          ) : (
            <div className="grid max-h-64 grid-cols-4 gap-2 overflow-y-auto pr-1 sm:grid-cols-6">
              {items.map((item) => {
                const active = selectedWork === item.work_id
                return (
                  <button
                    key={`${item.kind}-${item.work_id}`}
                    type="button"
                    onClick={() => setSelectedWork(item.work_id)}
                    title={item.title}
                    className={`group overflow-hidden rounded-lg border text-left transition-colors ${
                      active ? 'border-accent bg-accent/10' : 'border-white/10 bg-bg hover:border-white/25'
                    }`}
                  >
                    <span className="relative block aspect-video overflow-hidden bg-surface2">
                      <img
                        src={item.poster}
                        alt={item.title}
                        loading="lazy"
                        decoding="async"
                        className="h-full w-full object-cover"
                      />
                      {active ? (
                        <span className="absolute right-1.5 top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-accent text-white">
                          <Check className="h-3 w-3" />
                        </span>
                      ) : null}
                    </span>
                    <span className="block truncate px-1.5 py-1 text-[11px] text-muted">{item.title}</span>
                  </button>
                )
              })}
            </div>
          )}
          <div className="mt-3 flex justify-end">
            <button
              type="button"
              onClick={() => void useWorkCover()}
              disabled={busy || !selectedWork}
              className="h-9 rounded-full bg-accent px-5 text-xs font-medium text-white disabled:opacity-40"
            >
              {busy ? '保存中…' : '设为封面'}
            </button>
          </div>
        </div>

        <div className="rounded-xl border border-white/[0.08] bg-bg/60 p-4">
          <h3 className="mb-3 text-sm font-semibold">自定义封面</h3>
          <div className="flex flex-wrap items-center gap-3">
            {preview ? (
              <img src={preview} alt="" className="h-16 w-28 rounded-lg object-cover" loading="lazy" decoding="async" />
            ) : (
              <div className="flex h-16 w-28 items-center justify-center rounded-lg border border-dashed border-white/10 text-dim">
                <ImagePlus className="h-5 w-5" />
              </div>
            )}
            <div className="flex flex-wrap items-center gap-2">
              <input
                ref={fileRef}
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0] || null
                  setFile(f)
                  e.target.value = ''
                }}
              />
              <button
                type="button"
                onClick={() => fileRef.current?.click()}
                className="inline-flex h-9 items-center gap-1.5 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg"
              >
                <Upload className="h-3.5 w-3.5" /> 选择本地图片
              </button>
              <button
                type="button"
                onClick={() => void uploadCover()}
                disabled={busy || !file}
                className="inline-flex h-9 items-center gap-1.5 rounded-full bg-fg px-4 text-xs font-medium text-bg disabled:opacity-40"
              >
                {busy ? '上传中…' : '上传并设为封面'}
              </button>
            </div>
          </div>
          <div className="mt-2 text-[11px] text-dim">JPG / PNG / WebP / GIF，≤ 16 MB；显示时按 16:9 裁切填充。</div>
        </div>

        {err ? (
          <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] px-3 py-2 text-xs text-red-300">{err}</div>
        ) : null}
      </div>
    </Modal>
  )
}

function FolderCard({
  dir,
  onOpen,
  onEditCover,
}: {
  dir: FolderDir
  onOpen: () => void
  onEditCover: () => void
}) {
  return (
    <div className="group relative overflow-hidden rounded-xl border border-white/[0.06] bg-surface transition-colors hover:border-white/20">
      <button type="button" onClick={onOpen} className="block w-full text-left">
        <div className="relative aspect-video overflow-hidden bg-surface2">
          {dir.cover ? (
            <img
              src={dir.cover}
              alt=""
              loading="lazy"
              decoding="async"
              className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.03]"
            />
          ) : (
            <div className="flex h-full items-center justify-center text-dim">
              <FolderOpen className="h-10 w-10 text-accent/60" />
            </div>
          )}
          <span className="absolute left-2 top-2 flex h-7 w-7 items-center justify-center rounded-md bg-black/65 text-accent">
            <Folder className="h-4 w-4" />
          </span>
          <span className="absolute bottom-2 right-2 rounded bg-black/70 px-1.5 py-0.5 text-[11px] text-fg">
            {dir.count} 个文件
          </span>
        </div>
        <div className="px-3 py-2.5">
          <div className="truncate text-sm font-medium text-fg" title={dir.name}>
            {dir.name}
          </div>
          <div className="mt-0.5 text-[11px] text-dim">
            {dir.work_count > 0 ? `${dir.work_count} 部作品 · ${dir.count} 个文件` : `${dir.count} 个文件`}
          </div>
        </div>
      </button>
      <button
        type="button"
        onClick={(e) => {
          e.preventDefault()
          e.stopPropagation()
          onEditCover()
        }}
        title="设置封面"
        className="absolute right-2 top-2 flex h-7 items-center gap-1 rounded-full border border-white/15 bg-black/65 px-2.5 text-[11px] text-white transition-opacity hover:bg-black/80 md:opacity-0 md:group-hover:opacity-100 md:focus:opacity-100"
      >
        <ImagePlus className="h-3.5 w-3.5" /> 封面
      </button>
    </div>
  )
}

type ContentSort =
  | 'recent'
  | 'added'
  | 'release'
  | 'title'
  | 'year'
  | 'rating'
  | 'duration'
  | 'watched'
  | 'climax'
  | 'played'
  | 'random'

const CONTENT_SORTS: { key: ContentSort; label: string }[] = [
  { key: 'recent', label: '最近更新' },
  { key: 'added', label: '入库时间' },
  { key: 'release', label: '发行时间' },
  { key: 'title', label: '标题' },
  { key: 'year', label: '年份' },
  { key: 'rating', label: '评分' },
  { key: 'duration', label: '时长' },
  { key: 'watched', label: '观看时长' },
  { key: 'climax', label: '高潮次数' },
  { key: 'played', label: '最近播放' },
  { key: 'random', label: '随机' },
]


// 内容 · 影片模式：去掉目录结构，直接平铺所选媒体库的影片，支持多种排序
// （含带种子的随机：点刷新换一批）与标签筛选（无码破解固定在最左第一个）。
function ContentWorks({ libId, libKind, singleLibrary }: { libId: number; libKind?: string; singleLibrary?: boolean }) {
  const replaceFoldersQuery = useSyncUrlQuery()
  const initial = useRef(new URLSearchParams(window.location.search)).current
  const initialSort: ContentSort = CONTENT_SORTS.some((s) => s.key === initial.get('sort'))
    ? (initial.get('sort') as ContentSort)
    : 'added'
  const [sort, setSort] = useState<ContentSort>(initialSort)
  const [order, setOrder] = useState<'asc' | 'desc'>(initial.get('order') === 'asc' ? 'asc' : 'desc')
  const [seed, setSeed] = useState<number>(() => {
    const n = Number(initial.get('seed'))
    return Number.isInteger(n) && n > 0 ? n : Math.floor(Math.random() * 99999) + 1
  })
  const [tagIds, setTagIds] = useState<number[]>(() => parseIdList(initial.get('tag_ids')))
  const [maker, setMaker] = useState<string>(() => initial.get('maker') || '')
  const [category, setCategory] = useState<string>(() => initial.get('category') || '')
  // 收藏 / 已看筛选：'' 全部 | '1' 是 | '0' 否（与 /api/works 的 favorite/watched 参数一致）
  const [favorite, setFavorite] = useState<string>(() => {
    const v = initial.get('favorite')
    return v === '1' || v === '0' ? v : ''
  })
  const [watched, setWatched] = useState<string>(() => {
    const v = initial.get('watched')
    return v === '1' || v === '0' ? v : ''
  })
  // 播放体检筛选：'' 全部 | '1' 只看有问题（与 /api/works 的 play_check 参数一致）
  const [playCheck, setPlayCheck] = useState<string>(() => (initial.get('play_check') === '1' ? '1' : ''))
  // 从作品详情返回时按 URL 里的 pages 补齐已加载页数，再恢复滚动位置。
  const targetPages = useRef(Math.max(1, Math.min(50, Number(initial.get('pages')) || 1)))
  const scrollRestored = useRef(false)
  const firstLib = useRef(libId)
  const qc = useQueryClient()
  const [ctxMenu, setCtxMenu] = useState<{ work: WorkCard; x: number; y: number } | null>(null)
  const [scrapeWork, setScrapeWork] = useState<WorkCard | null>(null)
  useEffect(() => {
    if (!ctxMenu) return
    const close = () => setCtxMenu(null)
    window.addEventListener('pointerdown', close)
    window.addEventListener('scroll', close, true)
    window.addEventListener('keydown', close)
    return () => {
      window.removeEventListener('pointerdown', close)
      window.removeEventListener('scroll', close, true)
      window.removeEventListener('keydown', close)
    }
  }, [ctxMenu])
  const viewSig = `${libId}|${sort}|${sort === 'random' ? seed : 0}|${order}|${tagIds.join('.')}|${maker}|${category}|${favorite}|${watched}|${playCheck}`

  // 视图重置统一入口：清页数/滚动恢复标记/sessionStorage 并显式回顶。
  // URL 同步走 resetScroll:false，回顶由这里显式执行，不被后续 URL 导航覆盖。
  const resetViewForFilter = useCallback(() => {
    targetPages.current = 1
    scrollRestored.current = false
    try {
      sessionStorage.removeItem(CONTENT_SCROLL_KEY)
    } catch {
      /* ignore storage failures */
    }
    window.scrollTo(0, 0)
  }, [])

  // 切换媒体库（库胶囊、侧栏切换或侧栏改动导致的自动换库都会改 libId）：
  // 重置标签/收藏已看筛选/随机种子/分页并回到顶部。
  useEffect(() => {
    if (firstLib.current === libId) return
    firstLib.current = libId
    setTagIds([])
    setMaker('')
    setCategory('')
    setFavorite('')
    setWatched('')
    setPlayCheck('')
    setSeed(Math.floor(Math.random() * 99999) + 1)
    resetViewForFilter()
  }, [libId, resetViewForFilter])

  // 影视库（mixed）在只选这一个库时显示分类 tab；多库同选时自动隐藏
  const showCategories = libKind === 'mixed' && !!singleLibrary
  const categories = useQuery({
    queryKey: ['library-categories', libId],
    enabled: showCategories && libId > 0,
    queryFn: () => api<{ items: { path: string; label: string; work_count: number }[] }>(`/api/libraries/${libId}/categories`),
  })
  useEffect(() => {
    if (!showCategories && category) setCategory('')
  }, [showCategories, category])
  // 影视库不做高潮次数（详情页也不显示）
  const sorts = CONTENT_SORTS.filter((s) => !(s.key === 'climax' && libKind === 'mixed'))
  useEffect(() => {
    if (libKind === 'mixed' && sort === 'climax') setSort('added')
  }, [libKind, sort])

  const list = useInfiniteQuery({
    queryKey: ['content-works', libId, sort, sort === 'random' ? 0 : order, sort === 'random' ? seed : 0, tagIds.join(','), maker, category, favorite, watched, playCheck],
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const qs = new URLSearchParams({ sort, limit: '120', page: String(pageParam) })
      if (libId > 0) qs.set('library', String(libId))
      if (sort === 'random') qs.set('seed', String(seed))
      else if (order === 'asc') qs.set('order', 'asc')
      if (tagIds.length) qs.set('tag_ids', tagIds.join(','))
      if (maker) qs.set('maker', maker)
      if (category) qs.set('category', category)
      if (favorite) qs.set('favorite', favorite)
      if (watched) qs.set('watched', watched)
      if (playCheck) qs.set('play_check', playCheck)
      return api<WorkList>('/api/works?' + qs.toString())
    },
    getNextPageParam: (last) => {
      const loaded = last.page * last.limit
      return loaded < last.total ? last.page + 1 : undefined
    },
  })
  // 标签数字 = 当前筛选（媒体库/分类/收藏/已看）下的面料计数（服务端按同一套
  // /api/works 过滤条件算，排除标签维度自身）
  const tagFacetQs = new URLSearchParams({ library: String(libId) })
  if (category) tagFacetQs.set('category', category)
  if (favorite) tagFacetQs.set('favorite', favorite)
  if (watched) tagFacetQs.set('watched', watched)
  if (playCheck) tagFacetQs.set('play_check', playCheck)
  if (maker) tagFacetQs.set('maker', maker)
  const tags = useQuery({
    queryKey: ['tags', 'library', tagFacetQs.toString()],
    enabled: libId > 0,
    queryFn: () => api<{ items: Tag[] }>('/api/tags?' + tagFacetQs.toString()),
  })
  // 片商数字 = 当前筛选（媒体库/分类/收藏/已看/标签）下的作品数（服务端排除片商自身）
  const makerFacetQs = new URLSearchParams({ library: String(libId) })
  if (category) makerFacetQs.set('category', category)
  if (favorite) makerFacetQs.set('favorite', favorite)
  if (watched) makerFacetQs.set('watched', watched)
  if (playCheck) makerFacetQs.set('play_check', playCheck)
  if (tagIds.length) makerFacetQs.set('tag_ids', tagIds.join(','))
  const makers = useQuery({
    queryKey: ['maker-facets', makerFacetQs.toString()],
    enabled: libId > 0,
    queryFn: () => api<{ items: MakerCount[] }>('/api/makers?' + makerFacetQs.toString()),
  })
  const items = list.data?.pages.flatMap((p) => p.items) ?? []
  const total = list.data?.pages[0]?.total ?? 0
  const loadedPages = list.data?.pages.length ?? 0
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = list

  // 补齐返回前已加载的页数
  useEffect(() => {
    if (!list.data || list.isFetchingNextPage) return
    if (loadedPages < targetPages.current && list.hasNextPage) void fetchNextPage()
  }, [list.data, list.isFetchingNextPage, loadedPages, list.hasNextPage, fetchNextPage])

  // 内容视图状态写进 URL：返回/刷新都能回到原来的排序、标签、随机种子与页数。
  // resetScroll: false —— 滑到底加载下一页（loadedPages 变化）绝不能把页面弹回顶部；
  // 切排序/标签/收藏筛选本身由下方 resetViewForFilter 显式回到顶部。
  useEffect(() => {
    replaceFoldersQuery(
      {
        sort: sort === 'random' ? null : sort,
        order: sort !== 'random' && order === 'asc' ? 'asc' : null,
        seed: sort === 'random' ? String(seed) : null,
        tag_ids: tagIds.length ? tagIds.join(',') : null,
        maker: maker || null,
        category: showCategories && category ? category : null,
        favorite: favorite || null,
        watched: watched || null,
        play_check: playCheck || null,
        pages: loadedPages > 1 ? String(loadedPages) : null,
      },
      { expectedPath: '/folders', resetScroll: false },
    )
  }, [sort, order, seed, tagIds, maker, category, favorite, watched, playCheck, showCategories, loadedPages, replaceFoldersQuery])

  // 数据到位后恢复滚动位置（从作品详情返回时回到原来的位置）
  useEffect(() => {
    if (scrollRestored.current || !list.data) return
    if (loadedPages < targetPages.current) return
    scrollRestored.current = true
    let saved: { sig: string; y: number } | null = null
    try {
      saved = JSON.parse(sessionStorage.getItem(CONTENT_SCROLL_KEY) || 'null')
    } catch {
      saved = null
    }
    if (saved && saved.sig === viewSig && saved.y > 0) {
      const y = saved.y
      // 不用 requestAnimationFrame：后台标签页/无头环境会节流；直接等布局后再试一次。
      setTimeout(() => window.scrollTo(0, y), 0)
      setTimeout(() => {
        if (Math.abs(window.scrollY - y) > 4) window.scrollTo(0, y)
      }, 300)
    }
  }, [list.data, loadedPages, viewSig])

  // 记录滚动位置（直接写入，不用 rAF 节流——后台标签页/无头环境 rAF 会被暂停）
  useEffect(() => {
    const onScroll = () => {
      try {
        sessionStorage.setItem(CONTENT_SCROLL_KEY, JSON.stringify({ sig: viewSig, y: window.scrollY }))
      } catch {
        /* ignore storage failures */
      }
    }
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [viewSig])

  // 滑到底自动加载下一页（IntersectionObserver + scroll 位置兜底）
  const setSentinel = useAutoLoadMore({ hasNextPage, isFetchingNextPage, fetchNextPage })

  const changeSort = (v: ContentSort) => {
    resetViewForFilter()
    setSort(v)
  }
  const toggleOrder = () => {
    resetViewForFilter()
    setOrder((o) => (o === 'asc' ? 'desc' : 'asc'))
  }
  const toggleTag = (id: number) => {
    resetViewForFilter()
    setTagIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }
  const clearTags = () => {
    resetViewForFilter()
    setTagIds([])
  }
  const pickMaker = (next: string) => {
    if (next === maker) return
    resetViewForFilter()
    setMaker(next)
  }
  const pickCategory = (next: string) => {
    if (next === category) return
    resetViewForFilter()
    setCategory(next)
  }
  const pickFavorite = (next: string) => {
    if (next === favorite) return
    resetViewForFilter()
    setFavorite(next)
  }
  const pickWatched = (next: string) => {
    if (next === watched) return
    resetViewForFilter()
    setWatched(next)
  }
  const pickPlayCheck = (next: string) => {
    if (next === playCheck) return
    resetViewForFilter()
    setPlayCheck(next)
  }
  const refresh = () => {
    resetViewForFilter()
    if (sort === 'random') {
      setSeed(Math.floor(Math.random() * 99999) + 1)
    } else {
      void qc.invalidateQueries({ queryKey: ['content-works', libId] })
    }
  }
  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <select
          value={sort}
          onChange={(e) => changeSort(e.target.value as ContentSort)}
          aria-label="排序方式"
          className="h-9 rounded-full border border-white/10 bg-surface px-3 text-[13px] text-muted outline-none focus:border-white/25"
        >
          {sorts.map((s) => (
            <option key={s.key} value={s.key}>
              {s.label}
            </option>
          ))}
        </select>
        {sort !== 'random' ? (
          <button
            type="button"
            onClick={toggleOrder}
            aria-label={order === 'asc' ? '升序' : '降序'}
            className="flex h-9 items-center gap-1 rounded-full border border-white/10 px-3.5 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
          >
            {order === 'asc' ? '↑ 升序' : '↓ 降序'}
          </button>
        ) : null}
        <button
          type="button"
          onClick={refresh}
          className="flex h-9 items-center gap-1.5 rounded-full border border-white/10 px-4 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${list.isFetching ? 'animate-spin' : ''}`} /> 刷新
        </button>
        {[
          { label: '收藏', value: favorite, pick: pickFavorite, options: [['', '全部'], ['1', '已收藏'], ['0', '未收藏']] as [string, string][] },
          { label: '已看', value: watched, pick: pickWatched, options: [['', '全部'], ['1', '已看'], ['0', '未看']] as [string, string][] },
          { label: '播放检查', value: playCheck, pick: pickPlayCheck, options: [['', '全部'], ['1', '有问题']] as [string, string][] },
        ].map((g) => (
          <div
            key={g.label}
            role="group"
            aria-label={`${g.label}筛选`}
            className="flex h-9 items-center gap-0.5 rounded-full border border-white/10 bg-surface pl-0.5 pr-0.5 text-xs"
          >
            {g.options.map(([v, lab]) => (
              <button
                key={v}
                type="button"
                onClick={() => g.pick(v)}
                aria-pressed={g.value === v}
                className={`h-8 rounded-full px-2.5 transition-colors ${
                  g.value === v ? 'bg-fg font-medium text-bg' : 'text-muted hover:text-fg'
                }`}
              >
                {lab}
              </button>
            ))}
          </div>
        ))}
        <span className="text-xs text-muted">共 {total} 部</span>
      </div>
      {showCategories && (categories.data?.items.length ?? 0) > 0 ? (
        <div className="no-scrollbar -mx-1 mb-3 flex items-center gap-1.5 overflow-x-auto px-1">
          <button
            type="button"
            onClick={() => pickCategory('')}
            aria-pressed={category === ''}
            className={`h-8 shrink-0 rounded-full px-3.5 text-xs transition-colors ${
              category === '' ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
            }`}
          >
            全部
          </button>
          {(categories.data?.items ?? []).map((c) => (
            <button
              key={c.path}
              type="button"
              onClick={() => pickCategory(c.path)}
              aria-pressed={category === c.path}
              className={`h-8 shrink-0 rounded-full px-3.5 text-xs transition-colors ${
                category === c.path ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
              }`}
            >
              {c.label}
              <span className="ml-1 text-[10px] tabular-nums opacity-70">{c.work_count}</span>
            </button>
          ))}
        </div>
      ) : null}
      <MakerFilterBar
        makers={makers.data?.items ?? []}
        selected={maker}
        onPick={pickMaker}
      />
      <TagFilterBar
        tags={tags.data?.items ?? []}
        selected={tagIds}
        onClear={clearTags}
        onToggle={toggleTag}
      />
      {list.isLoading ? (
        <PosterGridSkeleton count={18} />
      ) : list.error ? (
        <div className="rounded-xl border border-red-500/20 bg-surface p-4 text-sm text-red-400">
          加载失败：{(list.error as Error).message}
        </div>
      ) : (
        <PosterGrid
          works={items}
          onWorkContextMenu={(e, w) => {
            e.preventDefault()
            setCtxMenu({ work: w, x: Math.min(e.clientX, window.innerWidth - 140), y: Math.min(e.clientY, window.innerHeight - 60) })
          }}
        />
      )}
      {ctxMenu ? (
        <div
          role="menu"
          className="fixed z-50 min-w-[120px] overflow-hidden rounded-lg border border-white/10 bg-surface py-1 shadow-xl"
          style={{ left: ctxMenu.x, top: ctxMenu.y }}
        >
          <button
            type="button"
            role="menuitem"
            onPointerDown={(e) => e.stopPropagation()}
            onClick={() => {
              const w = ctxMenu.work
              setCtxMenu(null)
              setScrapeWork(w)
            }}
            className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs text-fg hover:bg-surface2"
          >
            刮削
          </button>
        </div>
      ) : null}
      {scrapeWork ? (
        <ScrapeDialog
          workId={scrapeWork.id}
          kind={scrapeWork.kind}
          title={scrapeWork.title}
          records={[]}
          initialQuery={scrapeWork.jav_number || scrapeWork.title}
          onClose={() => setScrapeWork(null)}
          onDone={() => {
            void qc.invalidateQueries({ queryKey: ['content-works'] })
          }}
        />
      ) : null}
      <div ref={setSentinel} aria-hidden className="h-px" />
      {list.isFetchingNextPage ? (
        <div className="mt-8 flex justify-center text-sm text-muted">加载中…</div>
      ) : null}
    </div>
  )
}

export default function FoldersPage() {
  const { libraries, selected, filtered, loading, selectOnly } = useLibraryFilter()
  const initial = new URLSearchParams(window.location.search)
  const initialLibrary = useRef(Number(initial.get('library') || 0)).current
  const [mode, setMode] = useState<'works' | 'folders'>(() =>
    initial.get('mode') === 'folders' || (!!initial.get('path') && initial.get('mode') !== 'works') ? 'folders' : 'works',
  )
  const [libId, setLibId] = useState<number>(() => initialLibrary)
  const [path, setPath] = useState<string>(() => initial.get('path') || '')
  const folderScrollRestored = useRef(false)
  const [coverDir, setCoverDir] = useState<FolderDir | null>(null)
  const [imageFileId, setImageFileId] = useState<number | null>(null)
  const [imageModal, setImageModal] = useState<{ kind: 'move' | 'rename' | 'delete'; file: FolderFile } | null>(null)
  // 右下角「回到顶部」按钮：滚离顶部后才出现。
  const [showBackTop, setShowBackTop] = useState(false)
  useEffect(() => {
    const onScroll = () => setShowBackTop(window.scrollY > 480)
    onScroll()
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [])
  const queryClient = useQueryClient()
  const activeLibs = filtered ? libraries.filter((l) => selected.includes(l.id)) : libraries
  const lib = activeLibs.find((l) => l.id === libId)

  useEffect(() => {
    if (loading) return
    // 带 library 参数的入口（分类卡 / 影片面包屑）固定在该库，等下面的
    // selectOnly 把侧栏切过去再参与「当前库是否在 scope 里」的判断。
    if (initialLibrary > 0 && libId === initialLibrary && libraries.some((l) => l.id === libId)) return
    if (!libId || !activeLibs.some((l) => l.id === libId)) {
      setLibId(activeLibs[0]?.id || 0)
      setPath('')
    }
  }, [activeLibs, libId, loading, initialLibrary, libraries])

  // 入口（/folders?library=8[&category=欧美剧集]）：把侧栏切到只选中该库，
  // 跟媒体库页 /library/{id} 一样——否则 works 列表用的是侧栏里原来选中的库。
  // 只在 libId 变化时跑一次，不覆盖用户之后在侧栏的多选。
  useEffect(() => {
    if (loading || libraries.length === 0 || libId <= 0) return
    if (!libraries.some((l) => l.id === libId)) return
    if (!(selected.length === 1 && selected[0] === libId)) selectOnly(libId)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [libId, loading, libraries.length])

  const q = useQuery({
    queryKey: ['folders', libId, path],
    enabled: libId > 0 && mode === 'folders',
    queryFn: () => api<FolderBrowse>(`/api/libraries/${libId}/folders?path=${encodeURIComponent(path)}`),
  })
  const data = q.data
  const imageFiles = (data?.files ?? []).filter((f) => f.kind === 'image')
  const imageIndex = imageFileId == null ? -1 : imageFiles.findIndex((f) => f.file_id === imageFileId)
  const lightboxFile = imageIndex >= 0 ? imageFiles[imageIndex] : null
  const imageModalFile = imageModal?.file ?? null

  useEffect(() => {
    setImageFileId(null)
    setImageModal(null)
  }, [libId, path])
  useEffect(() => {
    if (imageFileId == null || !data) return
    if (!data.files.some((f) => f.kind === 'image' && f.file_id === imageFileId)) setImageFileId(null)
  }, [data, imageFileId])

  const refreshFolder = () => {
    void queryClient.invalidateQueries({ queryKey: ['folders', libId, path] })
  }
  const toWorkFile = (f: FolderFile): WorkFile => ({
    id: f.file_id,
    library_id: libId,
    file_kind: 'image',
    relative_path: f.relative_path,
    file_name: f.file_name,
    size_bytes: f.size_bytes ?? 0,
    valid: 1,
  })
  const afterImageRemoved = (removedId: number) => {
    const idx = imageFiles.findIndex((f) => f.file_id === removedId)
    const next = imageFiles[idx + 1] ?? imageFiles[idx - 1]
    setImageFileId(next ? next.file_id : null)
  }
  // 文件夹模式的滚动恢复（返回时回到离开前的目录位置；按 库+路径 做签名校验）。
  const folderViewSig = `${libId}|${path}`
  useEffect(() => {
    if (mode !== 'folders') return
    const onScroll = () => {
      try {
        sessionStorage.setItem(FOLDER_SCROLL_KEY, JSON.stringify({ sig: folderViewSig, y: window.scrollY }))
      } catch {
        /* ignore storage failures */
      }
    }
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [mode, folderViewSig])
  useEffect(() => {
    if (mode !== 'folders' || !data || folderScrollRestored.current) return
    folderScrollRestored.current = true
    let saved: { sig: string; y: number } | null = null
    try {
      saved = JSON.parse(sessionStorage.getItem(FOLDER_SCROLL_KEY) || 'null')
    } catch {
      saved = null
    }
    if (saved && saved.sig === folderViewSig && saved.y > 0) {
      const y = saved.y
      setTimeout(() => window.scrollTo(0, y), 0)
      setTimeout(() => {
        if (Math.abs(window.scrollY - y) > 4) window.scrollTo(0, y)
      }, 300)
    }
  }, [mode, data, folderViewSig])

  const replaceFoldersQuery = useSyncUrlQuery()
  // 切媒体库 / 目录路径 / 显示模式属于视图切换，保持回到顶部的原有行为。
  const syncUrl = (libraryId: number, path: string, mode: 'works' | 'folders', resetContent = false) => {
    replaceFoldersQuery(
      {
        library: libraryId > 0 ? String(libraryId) : null,
        path: path || null,
        mode: mode !== 'works' ? mode : null,
        ...(resetContent
          ? { sort: null, order: null, seed: null, tag_ids: null, category: null, favorite: null, watched: null, play_check: null, pages: null }
          : {}),
      },
      { expectedPath: '/folders', resetScroll: true },
    )
  }

  const goLib = (id: number) => {
    folderScrollRestored.current = false
    setLibId(id)
    setPath('')
    syncUrl(id, '', mode, true)
  }
  const goPath = (next: string) => {
    folderScrollRestored.current = false
    setPath(next)
    syncUrl(libId, next, mode)
  }
  const switchMode = (next: 'works' | 'folders') => {
    folderScrollRestored.current = false
    setMode(next)
    syncUrl(libId, next === 'works' ? '' : path, next)
  }
  // Esc = 文件夹模式返回上一级（等同目录条上的「返回上一级」按钮）。
  useEscapeHandler(({ fromField }) => {
    if (fromField || mode !== 'folders' || !path) return false
    const idx = path.lastIndexOf('/')
    goPath(idx > 0 ? path.slice(0, idx) : '')
    return true
  })

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-end gap-x-3 gap-y-2">
        <div className="mr-auto min-w-0">
          <div className="text-[11px] font-medium uppercase tracking-[0.16em] text-dim">媒体库</div>
          <h1 className="mt-1 flex items-center gap-2 text-2xl font-bold tracking-tight md:text-[28px]">
            <FolderOpen className="h-6 w-6 text-accent" /> 内容
          </h1>
          <p className="mt-1 text-xs text-muted">
            {mode === 'works' ? '去掉目录结构，直接平铺影片；支持排序、随机与标签筛选' : '仓库内部实际目录结构（按扫描到的媒体文件生成）'}
          </p>
        </div>
        <div className="flex items-center gap-1 rounded-full border border-white/10 bg-surface p-1" role="group" aria-label="内容显示模式">
          <button
            type="button"
            onClick={() => switchMode('works')}
            aria-pressed={mode === 'works'}
            className={`h-8 rounded-full px-3.5 text-xs transition-colors ${
              mode === 'works' ? 'bg-fg font-medium text-bg' : 'text-muted hover:text-fg'
            }`}
          >
            影片
          </button>
          <button
            type="button"
            onClick={() => switchMode('folders')}
            aria-pressed={mode === 'folders'}
            className={`h-8 rounded-full px-3.5 text-xs transition-colors ${
              mode === 'folders' ? 'bg-fg font-medium text-bg' : 'text-muted hover:text-fg'
            }`}
          >
            文件夹
          </button>
        </div>
      </div>

      {activeLibs.length > 1 ? (
        <div className="no-scrollbar -mx-1 mb-4 flex items-center gap-1.5 overflow-x-auto px-1">
          {activeLibs.map((l) => (
            <button
              key={l.id}
              type="button"
              onClick={() => goLib(l.id)}
              className={`h-8 shrink-0 rounded-full px-3.5 text-xs transition-colors ${
                l.id === libId ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
              }`}
            >
              {l.name}
            </button>
          ))}
        </div>
      ) : null}

      {loading ? (
        <div className="py-8 text-sm text-muted">加载中…</div>
      ) : activeLibs.length === 0 || libId === 0 ? (
        <EmptyState icon={<Folder className="h-7 w-7" />} title="没有可浏览的媒体库" hint="先在左侧打开至少一个媒体库" />
      ) : mode === 'works' ? (
        initialLibrary > 0 && libId > 0 && !(selected.length === 1 && selected[0] === libId) ? (
          <div className="py-8 text-sm text-muted">加载中…</div>
        ) : (
          <ContentWorks libId={libId} libKind={lib?.kind} singleLibrary={activeLibs.length === 1} />
        )
      ) : (
        <>
          <div className="mb-4 flex flex-wrap items-center gap-1.5 rounded-xl border border-white/[0.06] bg-surface px-3 py-2 text-xs text-muted">
            {path ? (
              <button
                type="button"
                onClick={() => {
                  const idx = path.lastIndexOf('/')
                  goPath(idx > 0 ? path.slice(0, idx) : '')
                }}
                className="flex items-center gap-1 rounded-full border border-white/10 px-2.5 py-1 text-muted transition-colors hover:border-white/25 hover:text-fg"
              >
                <ChevronRight className="h-3 w-3 rotate-180" /> 返回上一级
              </button>
            ) : null}
            <button type="button" onClick={() => goPath('')} className="rounded px-1.5 py-0.5 hover:bg-white/[0.06] hover:text-fg">
              {lib?.name || data?.library_name || '根目录'}
            </button>
            {data?.segments?.map((seg) => (
              <span key={seg.path} className="flex items-center gap-1.5">
                <ChevronRight className="h-3 w-3 text-dim" />
                <button
                  type="button"
                  onClick={() => goPath(seg.path)}
                  className="max-w-[220px] truncate rounded px-1.5 py-0.5 hover:bg-white/[0.06] hover:text-fg"
                  title={seg.name}
                >
                  {seg.name}
                </button>
              </span>
            ))}
            <button
              type="button"
              onClick={() => q.refetch()}
              className="ml-auto flex h-8 items-center gap-1.5 rounded-full border border-white/10 px-3 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${q.isFetching ? 'animate-spin' : ''}`} /> 刷新
            </button>
          </div>

          {q.isLoading ? (
            <div className="py-8 text-sm text-muted">加载文件夹…</div>
          ) : q.error ? (
            <div className="rounded-xl border border-red-500/20 bg-surface p-4 text-sm text-red-400">
              加载失败：{(q.error as Error).message}
            </div>
          ) : !data || (data.dirs.length === 0 && data.files.length === 0) ? (
            <EmptyState icon={<Folder className="h-7 w-7" />} title="这个文件夹是空的" />
          ) : (
            <>
              {data.dirs.length > 0 ? (
                <>
                  <SectionTitle hint={`${data.dirs.length} 个文件夹`}>子文件夹</SectionTitle>
                  <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4">
                    {data.dirs.map((d) => (
                      <FolderCard
                        key={d.path}
                        dir={d}
                        onOpen={() => goPath(d.path)}
                        onEditCover={() => setCoverDir(d)}
                      />
                    ))}
                  </div>
                </>
              ) : null}

              {data.files.length > 0 ? (
                <>
                  <SectionTitle hint={`${data.files.length} 个文件`}>媒体</SectionTitle>
                  <div className="poster-grid">
                    {data.files.map((f) => {
                      if (f.kind === 'image') {
                        const imgShape = f.cover_shape === 'portrait' ? 'portrait' : 'landscape'
                        const meta = [f.width && f.height ? `${f.width}×${f.height}` : '', f.size_bytes ? fmtBytes(f.size_bytes) : '']
                          .filter(Boolean)
                          .join(' · ')
                        return (
                          <button
                            key={f.file_id}
                            type="button"
                            onClick={() => setImageFileId(f.file_id)}
                            className="group block min-w-0 content-vis text-left"
                            title="点击放大查看"
                          >
                            <div className="relative overflow-hidden rounded-[4px] bg-surface2">
                              {f.poster ? (
                                <img
                                  src={f.poster + '?w=300'}
                                  alt={f.file_name}
                                  loading="lazy"
                                  decoding="async"
                                  data-shape={imgShape}
                                  data-fit="contain"
                                  className="poster-cover transition-transform duration-200 group-hover:scale-[1.03]"
                                />
                              ) : (
                                <div data-shape={imgShape} className="poster-cover flex items-center justify-center bg-surface2 p-2 text-center text-xs text-dim">
                                  {f.file_name}
                                </div>
                              )}
                              <span className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 opacity-0 transition-all duration-200 group-hover:bg-black/20 group-hover:opacity-100">
                                <span className="flex h-10 w-10 items-center justify-center rounded-full bg-black/70 text-white">
                                  <ZoomIn className="h-5 w-5" />
                                </span>
                              </span>
                            </div>
                            <div className="mt-2 truncate text-[13px] font-medium leading-5 text-fg" title={f.file_name}>
                              {f.title || f.file_name}
                            </div>
                            <div className="truncate text-xs text-muted" title={f.file_name}>
                              {meta || f.file_name}
                            </div>
                          </button>
                        )
                      }
                      const shape = f.cover_shape === 'landscape' ? 'landscape' : 'portrait'
                      const displayTitle = f.series_title ? `${f.series_title} · ${f.title}` : f.title
                      return (
                        <Link
                          key={f.file_id}
                          to="/work/$workId"
                          params={{ workId: String(f.work_id) }}
                          className="group block min-w-0 content-vis"
                        >
                          <div className="relative overflow-hidden rounded-[4px] bg-surface2">
                            {f.poster ? (
                              <img
                                src={f.poster + '?w=300'}
                                alt={displayTitle}
                                loading="lazy"
                                decoding="async"
                                data-shape={shape}
                                className="poster-cover transition-transform duration-200 group-hover:scale-[1.03]"
                              />
                            ) : (
                              <div data-shape={shape} className="poster-cover flex items-center justify-center bg-surface2 p-2 text-center text-xs text-dim">
                                {displayTitle.slice(0, 18)}
                              </div>
                            )}
                            <span className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 opacity-0 transition-all duration-200 group-hover:bg-black/20 group-hover:opacity-100">
                              <span className="flex h-10 w-10 items-center justify-center rounded-full bg-black/70 text-white">
                                <Play className="ml-0.5 h-4.5 w-4.5 fill-current" />
                              </span>
                            </span>
                            {f.duration_sec ? (
                              <span className="absolute bottom-1.5 right-1.5 rounded bg-black/75 px-1.5 py-0.5 text-[11px] text-fg">
                                {fmtDuration(f.duration_sec)}
                              </span>
                            ) : null}
                          </div>
                          <div className="mt-2 truncate text-[13px] font-medium leading-5 text-fg" title={displayTitle}>
                            {displayTitle}
                          </div>
                          <div className="truncate text-xs text-muted" title={f.file_name}>
                            {f.file_name}
                          </div>
                        </Link>
                      )
                    })}
                  </div>
                </>
              ) : null}
            </>
          )}
        </>
      )}

      {coverDir && libId > 0 ? (
        <FolderCoverDialog
          libId={libId}
          dir={coverDir}
          onClose={() => setCoverDir(null)}
          onDone={() => {
            setCoverDir(null)
            void queryClient.invalidateQueries({ queryKey: ['folders', libId, path] })
          }}
        />
      ) : null}

      {lightboxFile ? (
        <ImageLightbox
          files={imageFiles}
          index={imageIndex}
          keyboardEnabled={imageModal === null}
          onIndexChange={(i) => setImageFileId(imageFiles[i]?.file_id ?? null)}
          onClose={() => setImageFileId(null)}
          onMove={(f) => setImageModal({ kind: 'move', file: f })}
          onRename={(f) => setImageModal({ kind: 'rename', file: f })}
          onDelete={(f) => setImageModal({ kind: 'delete', file: f })}
        />
      ) : null}

      {imageModal && imageModalFile ? (
        imageModal.kind === 'rename' ? (
          <RenameFileDialog
            file={toWorkFile(imageModalFile)}
            onClose={() => setImageModal(null)}
            onDone={() => {
              setImageModal(null)
              refreshFolder()
            }}
          />
        ) : imageModal.kind === 'move' ? (
          <MoveFileDialog
            file={toWorkFile(imageModalFile)}
            onClose={() => setImageModal(null)}
            onDone={() => {
              const removedId = imageModalFile.file_id
              setImageModal(null)
              afterImageRemoved(removedId)
              refreshFolder()
            }}
          />
        ) : (
          <DeleteFileDialog
            file={toWorkFile(imageModalFile)}
            image
            onClose={() => setImageModal(null)}
            onDone={() => {
              const removedId = imageModalFile.file_id
              setImageModal(null)
              afterImageRemoved(removedId)
              refreshFolder()
            }}
          />
        )
      ) : null}
      <button
        type="button"
        aria-label="回到顶部"
        title="回到顶部"
        onClick={() => window.scrollTo({ top: 0, behavior: 'smooth' })}
        className={`back-to-top fixed bottom-6 right-6 z-30 flex h-11 w-11 items-center justify-center rounded-full border border-white/15 bg-surface/95 text-fg shadow-lg transition-all hover:bg-surface2 ${
          showBackTop ? 'opacity-100' : 'pointer-events-none translate-y-2 opacity-0'
        }`}
      >
        <ArrowUp className="h-5 w-5" />
      </button>
    </div>
  )
}
