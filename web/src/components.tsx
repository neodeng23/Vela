import { useState } from 'react'
import { Link, Outlet, useRouterState } from '@tanstack/react-router'
import {
  ChevronLeft,
  ChevronRight,
  Clapperboard,
  Home,
  Library as LibraryIcon,
  PanelLeftClose,
  PanelLeftOpen,
  Play,
  PlayCircle,
  Search,
  Settings,
  Star,
} from 'lucide-react'
import type { WorkCard } from './api'
import { getDeviceProfile } from './device'
import { fmtClock, fmtDuration } from './api'
import { useLibraryFilter } from './libraryFilter'

const navLink =
  'flex h-9 items-center gap-2 rounded-full px-3.5 text-sm text-muted transition-colors hover:bg-white/[0.06] hover:text-fg'

function HeaderSearch() {
  const [q, setQ] = useState('')
  return (
    <form
      className="relative hidden w-64 md:block lg:w-80"
      onSubmit={(e) => {
        e.preventDefault()
        const v = q.trim()
        window.location.href = v ? `/search?q=${encodeURIComponent(v)}` : '/search'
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

function CollapsedLibraryRail({ onExpand }: { onExpand: () => void }) {
  const { libraries, loading, selected, toggle } = useLibraryFilter()
  return (
    <div className="flex flex-col items-center gap-1.5">
      <button
        type="button"
        onClick={onExpand}
        title="展开媒体库栏"
        aria-label="展开媒体库栏"
        className="group flex h-10 w-10 items-center justify-center rounded-xl border border-white/[0.08] bg-surface text-muted transition-colors hover:border-white/20 hover:bg-surface2 hover:text-fg"
      >
        <PanelLeftOpen className="h-4.5 w-4.5" />
      </button>
      <div className="h-px w-7 bg-white/[0.08]" />
      <div className="flex flex-col items-center gap-1.5" role="group" aria-label="媒体库显示开关">
        {loading
          ? Array.from({ length: 6 }).map((_, i) => (
              <div key={i} className="h-10 w-10 animate-pulse rounded-xl bg-surface" />
            ))
          : libraries.map((l) => {
              const enabled = selected.includes(l.id)
              const glyph = libraryGlyph(l.name)
              return (
                <button
                  key={l.id}
                  type="button"
                  onClick={() => toggle(l.id)}
                  aria-pressed={enabled}
                  aria-label={`${l.name} 媒体库：${enabled ? '已显示，点击隐藏' : '已隐藏，点击显示'}`}
                  title={`${l.name} · ${l.video_count} 个视频（${enabled ? '已显示，点击隐藏' : '已隐藏，点击显示'}）`}
                  className={`relative flex h-10 w-10 items-center justify-center rounded-xl border font-semibold transition-colors ${
                    enabled
                      ? 'border-accent/50 bg-accent/15 text-fg hover:border-accent/80'
                      : 'border-white/[0.06] bg-surface/50 text-dim opacity-55 hover:opacity-90'
                  }`}
                >
                  <span className={glyph.length >= 3 ? 'text-[9px] tracking-tight' : glyph.length === 2 ? 'text-[11px]' : 'text-[13px]'}>
                    {glyph}
                  </span>
                  {enabled ? <span className="absolute -right-0.5 -top-0.5 h-2 w-2 rounded-full bg-accent" /> : null}
                </button>
              )
            })}
      </div>
    </div>
  )
}

function LibrarySidebar({ onCollapse }: { onCollapse?: () => void }) {
  const { libraries, loading, selected, filtered, selectOnly, toggle, clear } = useLibraryFilter()
  const totalVideos = libraries.reduce((n, l) => n + l.video_count, 0)
  return (
    <div className="rounded-xl border border-white/[0.06] bg-surface p-2.5">
      <div className="flex items-center justify-between gap-1 px-2 pb-1.5 pt-1">
        <span className="text-[10px] font-semibold uppercase tracking-[0.18em] text-dim">媒体库</span>
        <div className="flex items-center gap-1">
          {filtered ? (
            <button type="button" onClick={clear} className="text-[11px] text-muted hover:text-fg">
              全部
            </button>
          ) : null}
          {onCollapse ? (
            <button
              type="button"
              onClick={onCollapse}
              title="收起媒体库栏"
              aria-label="收起媒体库栏"
              className="flex h-6 w-6 items-center justify-center rounded-md text-muted transition-colors hover:bg-white/[0.06] hover:text-fg"
            >
              <PanelLeftClose className="h-3.5 w-3.5" />
            </button>
          ) : null}
        </div>
      </div>
      <button
        type="button"
        onClick={clear}
        className={`flex h-9 w-full items-center gap-2 rounded-lg px-2 text-left text-[13px] transition-colors ${
          !filtered ? 'bg-white/[0.08] font-medium text-fg' : 'text-muted hover:bg-white/[0.04] hover:text-fg'
        }`}
      >
        <LibraryIcon className={`h-3.5 w-3.5 ${!filtered ? 'text-accent' : ''}`} />
        <span className="min-w-0 flex-1 truncate">全部媒体库</span>
        <span className="text-[11px] text-dim">{libraries.length}</span>
      </button>
      <div className="mt-0.5 space-y-0.5">
        {loading
          ? Array.from({ length: 5 }).map((_, i) => <div key={i} className="h-8 animate-pulse rounded-lg bg-white/[0.04]" />)
          : libraries.map((l) => {
              const active = selected.includes(l.id)
              return (
                <div
                  key={l.id}
                  className={`flex items-center gap-1.5 rounded-lg py-1 pl-1.5 pr-2 transition-colors ${
                    active ? 'bg-white/[0.08]' : 'hover:bg-white/[0.04]'
                  }`}
                >
                  <input
                    type="checkbox"
                    checked={active}
                    onChange={() => toggle(l.id)}
                    aria-label={`多选 ${l.name}`}
                    title="多选"
                    className="h-3.5 w-3.5 shrink-0 accent-[var(--color-accent)]"
                  />
                  <button
                    type="button"
                    onClick={() => selectOnly(l.id)}
                    title={`只看「${l.name}」`}
                    className={`min-w-0 flex-1 truncate text-left text-[13px] ${
                      active ? 'font-medium text-fg' : 'text-muted hover:text-fg'
                    }`}
                  >
                    {l.name}
                  </button>
                  <span className="shrink-0 text-[11px] tabular-nums text-dim">{l.video_count}</span>
                </div>
              )
            })}
      </div>
      {!loading && libraries.length > 0 ? (
        <div className="mt-2 border-t border-white/[0.06] px-2 pb-1 pt-2 text-[10px] leading-relaxed text-dim">
          点名称单库切换 · 勾选框逐个开关 · 共 {totalVideos.toLocaleString('zh-CN')} 个视频
        </div>
      ) : null}
    </div>
  )
}

function LibraryRail() {
  const { libraries, loading, selected, filtered, selectOnly, toggle, clear } = useLibraryFilter()
  return (
    <div className="no-scrollbar -mx-1 flex items-center gap-1.5 overflow-x-auto px-1 pb-1">
      <button
        type="button"
        onClick={clear}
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
                  onChange={() => toggle(l.id)}
                  aria-label={`多选 ${l.name}`}
                  className="h-3.5 w-3.5 accent-[var(--color-accent)]"
                />
                <button type="button" onClick={() => selectOnly(l.id)} className="max-w-28 truncate">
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
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const [sidebarCollapsed, setSidebarCollapsed] = useState(readSidebarCollapsed)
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
        <div className="mx-auto flex h-16 w-full max-w-[1760px] items-center gap-3 px-4 md:gap-8 md:px-8">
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
        <main className="mx-auto w-full max-w-[1760px] flex-1 px-4 pb-28 pt-5 md:px-8 md:pb-12 md:pt-7">
          <Outlet />
        </main>
      ) : (
        <div className="mx-auto flex w-full max-w-[1900px] flex-1 gap-6 px-4 pb-28 pt-5 md:px-8 md:pb-12 md:pt-7">
          <aside
            className={`hidden shrink-0 transition-[width] duration-200 lg:block ${
              sidebarCollapsed ? 'w-12' : 'w-52'
            }`}
          >
            <div className="sticky top-24">
              {sidebarCollapsed ? (
                <CollapsedLibraryRail onExpand={toggleSidebar} />
              ) : (
                <LibrarySidebar onCollapse={toggleSidebar} />
              )}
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
        <MobileNavItem to="/search" label="搜索" icon={<Search className="h-4.5 w-4.5" />} />
        <MobileNavItem to="/admin" label="管理" icon={<Settings className="h-4.5 w-4.5" />} />
      </nav>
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

export function PosterCard({
  work,
  selectable = false,
  selected = false,
  onToggle,
}: {
  work: WorkCard
  selectable?: boolean
  selected?: boolean
  onToggle?: () => void
}) {
  const posterW = getDeviceProfile().posterWidth
  const coverShape = work.cover_shape === 'landscape' ? 'landscape' : 'portrait'
  const progress =
    work.position_sec && work.progress_duration && work.progress_duration > 0
      ? Math.min(100, Math.round((work.position_sec / work.progress_duration) * 100))
      : 0
  const body = (
    <>
      <div className={`relative overflow-hidden rounded-[4px] bg-surface2 ${selected ? 'ring-2 ring-accent' : ''}`}>
        {work.poster ? (
          <img
            src={work.poster + '?w=' + posterW}
            alt={work.title}
            loading="lazy"
            decoding="async"
            data-shape={coverShape}
            className="poster-cover transition-transform duration-200 group-hover:scale-[1.03]"
          />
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
          <span className="absolute right-1.5 top-1.5 flex items-center gap-0.5 rounded bg-black/75 px-1.5 py-0.5 text-[11px] font-medium text-amber-400">
            <Star className="h-2.5 w-2.5 fill-current" />
            {work.rating.toFixed(1)}
          </span>
        ) : null}
        {work.duration_sec ? (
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
        {[work.jav_number, work.year ? String(work.year) : ''].filter(Boolean).join(' · ') || work.release_family || ''}
      </div>
    </>
  )
  if (selectable) {
    return (
      <button type="button" onClick={onToggle} className="group block min-w-0 content-vis text-left">
        {body}
      </button>
    )
  }
  return (
    <Link to="/work/$workId" params={{ workId: String(work.id) }} className="group block min-w-0 content-vis">
      {body}
    </Link>
  )
}

export function PosterGrid({ works }: { works: WorkCard[] }) {
  if (!works.length) {
    return <EmptyState icon={<PlayCircle className="h-7 w-7" />} title="这里还没有内容" hint="换个媒体库或搜索其他关键词试试" />
  }
  return (
    <div className="poster-grid">
      {works.map((w) => (
        <PosterCard key={w.id} work={w} />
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
  item: { work_id: number; title: string; poster?: string; position_sec: number; duration_sec?: number }
}) {
  const pct =
    item.duration_sec && item.duration_sec > 0
      ? Math.min(100, Math.round((item.position_sec / item.duration_sec) * 100))
      : 0
  return (
    <a
      href={`/work/${item.work_id}?play=1`}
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
    </a>
  )
}
