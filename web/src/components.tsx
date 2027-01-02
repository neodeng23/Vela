import { useEffect, useState, type MouseEvent } from 'react'
import { TaskDock } from './TaskDock'
import { Link, Outlet, useNavigate, useRouter, useRouterState } from '@tanstack/react-router'
import {
  ChevronLeft,
  ChevronRight,
  Clapperboard,
  FolderOpen,
  Home,
  PanelLeftClose,
  PanelLeftOpen,
  RotateCcw,
  SquareX,
  Play,
  PlayCircle,
  Search,
  Settings,
  Star,
} from 'lucide-react'
import type { WorkCard } from './api'
import { getDeviceProfile } from './device'
import { fmtClock, fmtDuration } from './api'
import { ratingScale, ratingSourceLabel } from './format'
import { useLibraryFilter } from './libraryFilter'

const navLink =
  'flex h-9 items-center gap-2 rounded-full px-3.5 text-sm text-muted transition-colors hover:bg-white/[0.06] hover:text-fg'

function HeaderSearch() {
  const [q, setQ] = useState('')
  const navigate = useNavigate()
  return (
    <form
      className="relative hidden w-64 md:block lg:w-80"
      onSubmit={(e) => {
        e.preventDefault()
        const v = q.trim()
        // 走 SPA 导航，不要整页重载（返回键才能回到搜索前的页面状态）。
        navigate({ href: v ? `/search?q=${encodeURIComponent(v)}` : '/search' })
      }}
    >
      <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-dim" />
      <input
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder="搜索片名 / 番号 / 演员"
        aria-label="搜索片名、番号或演员"
        className="h-9 w-full rounded-full border border-white/10 bg-surface pl-9 pr-9 text-[13px] text-fg outline-none transition-colors placeholder:text-dim focus:border-white/25"
      />
      <span className="pointer-events-none absolute right-3 top-1/2 hidden -translate-y-1/2 rounded border border-white/10 px-1 text-[10px] text-dim lg:block">
        ↵
      </span>
    </form>
  )
}


function libraryGlyph(name: string): string {
  const chars = Array.from(name.trim())
  return chars.length <= 3 ? chars.join('') : chars[0]
}

// 在影片详情页改变左侧媒体库显示状态时回到首页（详情页不属于任何单个库的列表）。
function useLibraryToggleOnDetail() {
  const pathname = useRouterState({ select: (s) => (s.resolvedLocation ?? s.location).pathname })
  const router = useRouter()
  return (fn: () => void) => {
    fn()
    if (pathname.startsWith('/work/')) router.navigate({ to: '/' })
  }
}

function LibrarySideRail({
  expanded,
  onToggleExpand,
}: {
  expanded: boolean
  onToggleExpand: () => void
}) {
  const { libraries, loading, selected, filtered, toggle, clear, selectNone, selectOnly } = useLibraryFilter()
  const onDetail = useLibraryToggleOnDetail()
  const glyphClass = (glyph: string) =>
    glyph.length >= 3 ? 'text-[9px] tracking-tight' : glyph.length === 2 ? 'text-[11px]' : 'text-[13px]'
  return (
    <div
      className={
        expanded
          ? 'flex w-max max-w-[220px] flex-col items-stretch gap-1.5'
          : 'flex w-12 flex-col items-center gap-1.5'
      }
    >
      <button
        type="button"
        onClick={onToggleExpand}
        aria-label={expanded ? '收起媒体库栏' : '展开媒体库栏'}
        className={`group flex h-10 shrink-0 items-center rounded-xl border border-white/[0.08] bg-surface text-muted transition-colors hover:border-white/20 hover:bg-surface2 hover:text-fg ${
          expanded ? 'w-full gap-2 whitespace-nowrap px-3' : 'w-10 justify-center'
        }`}
      >
        {expanded ? (
          <>
            <PanelLeftClose className="h-4 w-4 shrink-0" />
            <span className="min-w-0 flex-1 truncate text-left text-xs font-medium">收起媒体库</span>
          </>
        ) : (
          <PanelLeftOpen className="h-4.5 w-4.5" />
        )}
      </button>
      <div className={`h-px bg-white/[0.08] ${expanded ? 'w-full' : 'w-7'}`} />
      {/* 两个按键常驻（不按条件消失）：双击媒体库时第一下会改状态，若按键随状态
          出现/消失，列表整体下移，双击第二下就点到别的行。不可用时置灰禁用。 */}
      <button
        type="button"
        onClick={() => onDetail(clear)}
        disabled={!filtered}
        aria-label="显示全部媒体库"
        className={`flex h-8 shrink-0 items-center justify-center rounded-lg border border-white/[0.06] text-dim transition-colors hover:border-white/15 hover:text-fg disabled:pointer-events-none disabled:opacity-35 ${
          expanded ? 'w-full gap-1.5 whitespace-nowrap px-3 text-[11px]' : 'w-10'
        }`}
      >
        <RotateCcw className="h-3.5 w-3.5" />
        {expanded ? <span>全部显示</span> : null}
      </button>
      <button
        type="button"
        onClick={() => onDetail(selectNone)}
        disabled={selected.length === 0}
        aria-label="全不选"
        className={`flex h-8 shrink-0 items-center justify-center rounded-lg border border-white/[0.06] text-dim transition-colors hover:border-white/15 hover:text-fg disabled:pointer-events-none disabled:opacity-35 ${
          expanded ? 'w-full gap-1.5 whitespace-nowrap px-3 text-[11px]' : 'w-10'
        }`}
      >
        <SquareX className="h-3.5 w-3.5" />
        {expanded ? <span>全不选</span> : null}
      </button>
      <div className={`flex flex-col gap-1.5 ${expanded ? 'w-full items-stretch' : 'w-full items-center'}`} role="group" aria-label="媒体库显示开关">
        {loading
          ? Array.from({ length: 6 }).map((_, i) => (
              <div
                key={i}
                className={`h-10 animate-pulse rounded-xl bg-surface ${expanded ? 'w-full' : 'w-10'}`}
              />
            ))
          : libraries.map((l) => {
              const enabled = selected.includes(l.id)
              const glyph = libraryGlyph(l.name)
              return (
                <button
                  key={l.id}
                  type="button"
                  onClick={() => onDetail(() => toggle(l.id))}
                  onDoubleClick={() => onDetail(() => selectOnly(l.id))}
                  aria-pressed={enabled}
                  aria-label={`${l.name} 媒体库`}
                  className={`relative flex h-10 shrink-0 items-center rounded-xl border font-semibold transition-colors ${
                    expanded ? 'w-full gap-2.5 whitespace-nowrap px-3 text-left' : 'w-10 justify-center'
                  } ${
                    enabled
                      ? 'border-accent/50 bg-accent/15 text-fg hover:border-accent/80'
                      : 'border-white/[0.06] bg-surface/50 text-dim opacity-55 hover:opacity-90'
                  }`}
                >
                  <span
                    className={`flex shrink-0 items-center justify-center whitespace-nowrap ${expanded ? 'w-6' : ''} ${glyphClass(glyph)}`}
                  >
                    {glyph}
                  </span>
                  {expanded ? (
                    <>
                      {glyph !== l.name.trim() ? (
                        <span className="min-w-0 flex-1 truncate text-[13px] font-medium">{l.name}</span>
                      ) : (
                        <span className="min-w-0 flex-1" />
                      )}
                      <span className="shrink-0 text-[11px] tabular-nums text-dim">{l.video_count}</span>
                    </>
                  ) : null}
                  {enabled ? <span className="absolute -right-0.5 -top-0.5 h-2 w-2 rounded-full bg-accent" /> : null}
                </button>
              )
            })}
      </div>
    </div>
  )
}

function LibraryRail() {
  const { libraries, loading, selected, filtered, selectOnly, toggle, clear } = useLibraryFilter()
  const onDetail = useLibraryToggleOnDetail()
  return (
    <div className="no-scrollbar -mx-1 flex items-center gap-1.5 overflow-x-auto px-1 pb-1">
      <button
        type="button"
        onClick={() => onDetail(clear)}
        className={`h-8 shrink-0 rounded-full px-3 text-xs transition-colors ${
          !filtered ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted'
        }`}
      >
        全部
      </button>
      {loading
        ? Array.from({ length: 4 }).map((_, i) => <div key={i} className="h-8 w-16 shrink-0 animate-pulse rounded-full bg-surface" />)
        : libraries.map((l) => {
            const active = selected.includes(l.id)
            return (
              <div
                key={l.id}
                className={`flex h-8 shrink-0 items-center gap-1 rounded-full border px-2 text-xs ${
                  active ? 'border-transparent bg-fg font-medium text-bg' : 'border-white/10 text-muted'
                }`}
              >
                <input
                  type="checkbox"
                  checked={active}
                  onChange={() => onDetail(() => toggle(l.id))}
                  aria-label={`多选 ${l.name}`}
                  className="h-3.5 w-3.5 accent-[var(--color-accent)]"
                />
                <button type="button" onClick={() => onDetail(() => selectOnly(l.id))} className="max-w-28 truncate">
                  {l.name}
                </button>
              </div>
            )
          })}
    </div>
  )
}

function MobileNavItem({ to, label, icon }: { to: string; label: string; icon: React.ReactNode }) {
  return (
    <Link
      to={to}
      activeOptions={{ exact: to === '/' }}
      className="flex h-11 min-w-16 flex-col items-center justify-center gap-0.5 rounded-full px-3 text-[11px] text-muted transition-colors"
      activeProps={{ className: 'bg-white/10 text-fg' }}
    >
      {icon}
      <span>{label}</span>
    </Link>
  )
}

const SIDEBAR_KEY = 'vela.sidebarCollapsed'

function readSidebarCollapsed(): boolean {
  try {
    return localStorage.getItem(SIDEBAR_KEY) === '1'
  } catch {
    return false
  }
}

export function Shell() {
  const pathname = useRouterState({ select: (s) => (s.resolvedLocation ?? s.location).pathname })
  const [sidebarCollapsed, setSidebarCollapsed] = useState(readSidebarCollapsed)
  // Esc = 返回：页面顶部有「返回」按钮（data-vela-back）时，Esc 等同点击它。
  // 弹窗（role=dialog）或其他自己处理 Esc 的地方（灯箱、播放器网页全屏）先走，
  // 所以延到下一个宏任务再确认没有 defaultPrevented / 弹窗还开着才返回。
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      const t = e.target as HTMLElement | null
      if (t && (/^(INPUT|SELECT|TEXTAREA)$/.test(t.tagName) || t.isContentEditable)) return
      window.setTimeout(() => {
        if (e.defaultPrevented) return
        if (document.querySelector('[role="dialog"]')) return
        const back = document.querySelector<HTMLElement>('[data-vela-back]')
        if (back && !back.hasAttribute('disabled')) back.click()
      }, 0)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  const toggleSidebar = () =>
    setSidebarCollapsed((v) => {
      const next = !v
      try {
        localStorage.setItem(SIDEBAR_KEY, next ? '1' : '0')
      } catch {
        /* ignore storage failures */
      }
      return next
    })
  return (
    <div className="flex min-h-screen flex-col">
      <header className="sticky top-0 z-30 border-b border-white/[0.06] bg-bg/95">
        <div className="flex h-16 w-full items-center gap-3 px-4 md:gap-8 md:px-8">
          <Link to="/" className="flex shrink-0 items-center gap-2 text-lg font-bold tracking-tight">
            <span className="flex h-8 w-8 items-center justify-center rounded-md bg-accent/15">
              <Clapperboard className="h-4.5 w-4.5 text-accent" />
            </span>
            <span className="hidden sm:inline">Vela</span>
          </Link>
          <nav className="hidden items-center gap-1 md:flex">
            <Link to="/" activeOptions={{ exact: true }} className={navLink} activeProps={{ className: 'bg-white/[0.06] text-fg' }}>
              <Home className="h-4 w-4" />
              首页
            </Link>
            <Link to="/folders" className={navLink} activeProps={{ className: 'bg-white/[0.06] text-fg' }}>
              <FolderOpen className="h-4 w-4" />
              内容
            </Link>
            <Link to="/search" className={navLink} activeProps={{ className: 'bg-white/[0.06] text-fg' }}>
              <Search className="h-4 w-4" />
              搜索
            </Link>
          </nav>
          <div className="ml-auto flex items-center gap-2">
            <HeaderSearch />
            <Link to="/search" aria-label="搜索" className="flex h-9 w-9 items-center justify-center rounded-full text-muted hover:bg-white/[0.06] hover:text-fg md:hidden">
              <Search className="h-4.5 w-4.5" />
            </Link>
            <Link to="/admin" className={navLink + ' hidden md:flex'} activeProps={{ className: 'bg-white/[0.06] text-fg' }}>
              <Settings className="h-4 w-4" />
              管理区
            </Link>
            <Link to="/admin" aria-label="管理区" className="flex h-9 w-9 items-center justify-center rounded-full text-muted hover:bg-white/[0.06] hover:text-fg md:hidden">
              <Settings className="h-4.5 w-4.5" />
            </Link>
          </div>
        </div>
      </header>
      {pathname.startsWith('/admin') ? (
        <main className="w-full flex-1 px-4 pb-28 pt-5 md:px-8 md:pb-12 md:pt-7">
          <Outlet />
        </main>
      ) : (
        <div className="flex w-full flex-1 gap-6 px-4 pb-28 pt-5 md:px-8 md:pb-12 md:pt-7">
          <aside
            className={`hidden shrink-0 lg:block ${sidebarCollapsed ? 'w-12' : 'w-max'}`}
          >
            <div className="sticky top-24">
              <LibrarySideRail expanded={!sidebarCollapsed} onToggleExpand={toggleSidebar} />
            </div>
          </aside>
          <main className="min-w-0 flex-1">
            <div className="mb-4 lg:hidden">
              <LibraryRail />
            </div>
            <Outlet />
          </main>
        </div>
      )}
      <nav
        aria-label="主导航"
        className="fixed bottom-4 left-1/2 z-40 flex -translate-x-1/2 items-center gap-1 rounded-full border border-white/10 bg-surface px-2 py-1.5 shadow-2xl md:hidden"
      >
        <MobileNavItem to="/" label="首页" icon={<Home className="h-4.5 w-4.5" />} />
        <MobileNavItem to="/folders" label="内容" icon={<FolderOpen className="h-4.5 w-4.5" />} />
        <MobileNavItem to="/search" label="搜索" icon={<Search className="h-4.5 w-4.5" />} />
        <MobileNavItem to="/admin" label="管理" icon={<Settings className="h-4.5 w-4.5" />} />
      </nav>
      <TaskDock />
    </div>
  )
}

export function SectionTitle({
  children,
  action,
  hint,
}: {
  children: React.ReactNode
  action?: React.ReactNode
  hint?: React.ReactNode
}) {
  return (
    <div className="mb-3 mt-9 flex flex-wrap items-center gap-x-3 gap-y-1 first:mt-0">
      <h2 className="text-[17px] font-semibold tracking-wide text-fg">{children}</h2>
      {hint ? <span className="text-xs text-dim">{hint}</span> : null}
      {action ? <div className="ml-auto">{action}</div> : null}
    </div>
  )
}

export function EmptyState({
  icon,
  title,
  hint,
  action,
}: {
  icon?: React.ReactNode
  title: string
  hint?: string
  action?: React.ReactNode
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-white/10 px-6 py-12 text-center">
      {icon ? <div className="text-dim">{icon}</div> : null}
      <div className="text-sm text-muted">{title}</div>
      {hint ? <div className="text-xs text-dim">{hint}</div> : null}
      {action ? <div className="mt-2">{action}</div> : null}
    </div>
  )
}

const FRAME_ASPECT: Record<string, number> = { portrait: 2 / 3, landscape: 3 / 2 }

export function PosterCard({
  work,
  selectable = false,
  selected = false,
  onToggle,
  shape,
  onContextMenu,
}: {
  work: WorkCard
  selectable?: boolean
  selected?: boolean
  onToggle?: () => void
  shape?: 'portrait' | 'landscape'
  onContextMenu?: (e: MouseEvent<HTMLElement>) => void
}) {
  const posterW = getDeviceProfile().posterWidth
  const coverShape = shape ?? (work.cover_shape === 'landscape' ? 'landscape' : 'portrait')
  // 图片比例和卡片框差太多（超过 ~1.35 倍）时用 contain 显示整图 + 模糊底，避免硬裁或卡片高矮不齐
  const aspect = work.poster_aspect ?? 0
  const frame = FRAME_ASPECT[coverShape]
  const fit = aspect > 0 && (aspect / frame > 1.35 || frame / aspect > 1.35) ? 'contain' : 'cover'
  const progress =
    work.position_sec && work.progress_duration && work.progress_duration > 0
      ? Math.min(100, Math.round((work.position_sec / work.progress_duration) * 100))
      : 0
  const body = (
    <>
      <div className={`relative overflow-hidden rounded-[4px] bg-surface2 ${selected ? 'ring-2 ring-accent' : ''}`}>
        {work.poster ? (
          <>
            {fit === 'contain' ? (
              <img src={work.poster + '?w=' + posterW} alt="" aria-hidden className="poster-fill-blur" loading="lazy" decoding="async" />
            ) : null}
            <img
              src={work.poster + '?w=' + posterW}
              alt={work.title}
              loading="lazy"
              decoding="async"
              data-shape={coverShape}
              data-fit={fit}
              className="poster-cover transition-transform duration-200 group-hover:scale-[1.03]"
            />
          </>
        ) : (
          <div data-shape={coverShape} className="poster-cover flex items-center justify-center bg-surface2 p-2 text-center text-xs text-dim">
            {work.title.slice(0, 18)}
          </div>
        )}
        <span className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 opacity-0 transition-all duration-200 group-hover:bg-black/20 group-hover:opacity-100">
          <span className="flex h-10 w-10 items-center justify-center rounded-full bg-black/70 text-white">
            <Play className="ml-0.5 h-4.5 w-4.5 fill-current" />
          </span>
        </span>
        {selectable ? (
          <span
            className={`absolute left-1.5 top-1.5 flex h-5 w-5 items-center justify-center rounded border text-[11px] ${
              selected ? 'border-accent bg-accent text-white' : 'border-white/50 bg-black/60 text-transparent'
            }`}
          >
            ✓
          </span>
        ) : null}
        {work.rating ? (
          <span
            className="absolute right-1.5 top-1.5 flex cursor-help items-center gap-0.5 rounded bg-black/75 px-1.5 py-0.5 text-[11px] font-medium text-amber-400"
          >
            <Star className="h-2.5 w-2.5 fill-current" />
            {work.rating.toFixed(1)}
          </span>
        ) : null}
        {work.kind === 'series' && work.episode_count ? (
          <span className="absolute bottom-1.5 right-1.5 rounded bg-black/75 px-1.5 py-0.5 text-[11px] text-fg">
            {work.season_count || 1} 季 · {work.episode_count} 集
          </span>
        ) : work.duration_sec ? (
          <span className="absolute bottom-1.5 right-1.5 rounded bg-black/75 px-1.5 py-0.5 text-[11px] text-fg">
            {fmtDuration(work.duration_sec)}
          </span>
        ) : null}
        {progress > 0 ? (
          <span className="absolute inset-x-0 bottom-0 h-1 bg-white/20">
            <span className="block h-full bg-accent" style={{ width: `${progress}%` }} />
          </span>
        ) : null}
      </div>
      <div className="mt-2 truncate text-[13px] font-medium leading-5 text-fg" title={work.title}>
        {work.title}
      </div>
      <div className="truncate text-xs text-muted">
        {[work.jav_number, work.year ? String(work.year) : '', work.kind === 'series' ? '剧集' : ''].filter(Boolean).join(' · ') || work.region_label || ''}
      </div>
    </>
  )
  if (selectable) {
    return (
      <button type="button" onClick={onToggle} onContextMenu={onContextMenu} className="group block min-w-0 content-vis text-left">
        {body}
      </button>
    )
  }
  if (work.kind === 'series') {
    return (
      <Link
        to="/series/$seriesId"
        params={{ seriesId: String(work.id) }}
        onContextMenu={onContextMenu}
        className="group block min-w-0 content-vis"
      >
        {body}
      </Link>
    )
  }
  return (
    <Link
      to="/work/$workId"
      params={{ workId: String(work.id) }}
      onContextMenu={onContextMenu}
      className="group block min-w-0 content-vis"
    >
      {body}
    </Link>
  )
}

export function PosterGrid({
  works,
  onWorkContextMenu,
}: {
  works: WorkCard[]
  /** Right-click on a card (used by the content page: 刮削 opens the dialog). */
  onWorkContextMenu?: (e: MouseEvent<HTMLElement>, work: WorkCard) => void
}) {
  if (!works.length) {
    return <EmptyState icon={<PlayCircle className="h-7 w-7" />} title="这里还没有内容" hint="换个媒体库或搜索其他关键词试试" />
  }
  // 整个网格统一一种卡片形状（按多数封面形状决定），竖屏/横屏异形封面在框内 contain 显示
  let landscape = 0
  let portrait = 0
  for (const w of works) {
    if (w.cover_shape === 'landscape') landscape++
    else portrait++
  }
  const shape: 'portrait' | 'landscape' = landscape > portrait ? 'landscape' : 'portrait'
  return (
    <div className="poster-grid">
      {works.map((w) => (
        <PosterCard
          key={w.id}
          work={w}
          shape={shape}
          onContextMenu={onWorkContextMenu ? (e) => onWorkContextMenu(e, w) : undefined}
        />
      ))}
    </div>
  )
}

export function PosterGridSkeleton({ count = 18 }: { count?: number }) {
  return (
    <div className="poster-grid" aria-hidden>
      {Array.from({ length: count }).map((_, i) => (
        <div key={i} className="animate-pulse">
          <div data-shape="portrait" className="poster-cover rounded-[4px] bg-surface" />
          <div className="mt-2 h-3.5 w-5/6 rounded bg-surface" />
          <div className="mt-1.5 h-3 w-1/2 rounded bg-surface" />
        </div>
      ))}
    </div>
  )
}

export function RowScroller({ children }: { children: React.ReactNode }) {
  const [el, setEl] = useState<HTMLDivElement | null>(null)
  const scroll = (dir: number) => {
    el?.scrollBy({ left: dir * Math.max(320, el.clientWidth * 0.8), behavior: 'smooth' })
  }
  return (
    <div className="group/row relative">
      <button
        type="button"
        aria-label="向左滚动"
        onClick={() => scroll(-1)}
        className="absolute -left-3 top-[28%] z-10 hidden h-9 w-9 -translate-y-1/2 items-center justify-center rounded-full border border-white/10 bg-bg/95 text-fg shadow-lg transition-opacity hover:bg-surface2 md:flex md:opacity-0 md:group-hover/row:opacity-100"
      >
        <ChevronLeft className="h-5 w-5" />
      </button>
      <div ref={setEl} className="no-scrollbar flex gap-3 overflow-x-auto pb-1">
        {children}
      </div>
      <button
        type="button"
        aria-label="向右滚动"
        onClick={() => scroll(1)}
        className="absolute -right-3 top-[28%] z-10 hidden h-9 w-9 -translate-y-1/2 items-center justify-center rounded-full border border-white/10 bg-bg/95 text-fg shadow-lg transition-opacity hover:bg-surface2 md:flex md:opacity-0 md:group-hover/row:opacity-100"
      >
        <ChevronRight className="h-5 w-5" />
      </button>
    </div>
  )
}

export function ContinueCard({
  item,
}: {
  item: {
    work_id: number
    title: string
    poster?: string
    position_sec: number
    duration_sec?: number
    kind?: string
    series_id?: number
  }
}) {
  const pct =
    item.duration_sec && item.duration_sec > 0
      ? Math.min(100, Math.round((item.position_sec / item.duration_sec) * 100))
      : 0
  // 剧集单集：不进单集详情页，直接打开所属剧集页并续播这一集（?episode=<work id>）。
  // 注意：TanStack Router 会把字符串 search 值 JSON 序列化（'1' → %221%22），
  // 而页面用 URLSearchParams 直接读原始数字，所以这里必须传 number。
  const asEpisode = item.kind === 'episode' && (item.series_id ?? 0) > 0
  const linkProps = asEpisode
    ? {
        to: '/series/$seriesId' as const,
        params: { seriesId: String(item.series_id) },
        search: { episode: item.work_id },
      }
    : {
        to: '/work/$workId' as const,
        params: { workId: String(item.work_id) },
        // 与 Flutter 一致：继续观看点进去直接开播（详情页 + 自动播放）。
        search: { autoplay: 1 },
      }
  return (
    <Link
      {...linkProps}
      className="group block w-56 shrink-0 md:w-64"
    >
      <div className="relative aspect-video overflow-hidden rounded-lg bg-surface2">
        {item.poster ? (
          <img
            src={item.poster + '?w=480'}
            alt={item.title}
            loading="lazy"
            decoding="async"
            className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.03]"
          />
        ) : (
          <div className="flex h-full items-center justify-center text-dim">
            <PlayCircle className="h-8 w-8" />
          </div>
        )}
        <span className="absolute inset-0 flex items-center justify-center bg-black/20 opacity-0 transition-opacity group-hover:opacity-100">
          <PlayCircle className="h-10 w-10 text-white" />
        </span>
        {pct > 0 ? (
          <span className="absolute inset-x-0 bottom-0 h-1 bg-white/25">
            <span className="block h-full bg-accent" style={{ width: `${pct}%` }} />
          </span>
        ) : null}
      </div>
      <div className="mt-2 truncate text-[13px] font-medium">{item.title}</div>
      <div className="mt-0.5 text-xs text-muted">
        看到 {fmtClock(item.position_sec)}
        {item.duration_sec ? ` · 共 ${fmtDuration(item.duration_sec)}` : ''}
      </div>
    </Link>
  )
}
