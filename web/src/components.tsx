import { Link, Outlet } from '@tanstack/react-router'
import { Clapperboard, Home, Search, Settings, PlayCircle } from 'lucide-react'
import type { WorkCard } from './api'
import { getDeviceProfile } from './device'
import { fmtDuration } from './api'

function NavItem({ to, label, icon }: { to: string; label: string; icon: React.ReactNode }) {
  return (
    <Link
      to={to}
      className="flex flex-col items-center gap-0.5 px-4 py-1 text-xs text-muted transition-colors hover:text-fg [&.active]:text-fg"
    >
      {icon}
      <span>{label}</span>
    </Link>
  )
}

export function Shell() {
  return (
    <div className="flex min-h-screen flex-col pb-16 md:pb-0">
      <header className="sticky top-0 z-20 border-b border-white/5 bg-bg">
        <div className="mx-auto flex h-14 max-w-[1760px] items-center gap-6 px-4">
          <Link to="/" className="flex items-center gap-2 text-lg font-bold tracking-tight">
            <Clapperboard className="h-5 w-5 text-accent" />
            Vela
          </Link>
          <nav className="hidden items-center gap-5 text-sm text-muted md:flex">
            <Link to="/" className="hover:text-fg">
              首页
            </Link>
            <Link to="/search" className="hover:text-fg">
              搜索
            </Link>
            <Link to="/admin" className="hover:text-fg">
              管理
            </Link>
          </nav>
        </div>
      </header>
      <main className="mx-auto w-full max-w-[1760px] flex-1 px-4 py-5">
        <Outlet />
      </main>
      <nav className="fixed inset-x-0 bottom-0 z-20 flex h-16 items-center justify-around border-t border-white/5 bg-bg md:hidden">
        <NavItem to="/" label="首页" icon={<Home className="h-5 w-5" />} />
        <NavItem to="/search" label="搜索" icon={<Search className="h-5 w-5" />} />
        <NavItem to="/admin" label="管理" icon={<Settings className="h-5 w-5" />} />
      </nav>
    </div>
  )
}

export function SectionTitle({ children }: { children: React.ReactNode }) {
  return <h2 className="mb-3 mt-8 text-base font-semibold tracking-wide text-fg first:mt-0">{children}</h2>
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
  const progress =
    work.position_sec && work.progress_duration && work.progress_duration > 0
      ? Math.min(100, Math.round((work.position_sec / work.progress_duration) * 100))
      : 0
  const body = (
    <>
      <div className={`relative overflow-hidden rounded ${selected ? 'ring-2 ring-accent' : ''}`}>
        {work.poster ? (
          <img
            src={work.poster + '?w=' + posterW}
            alt={work.title}
            loading="lazy"
            decoding="async"
            className="poster-v transition-transform duration-200 group-hover:scale-[1.03]"
          />
        ) : (
          <div className="poster-v flex items-center justify-center bg-surface2 p-2 text-center text-xs text-muted">
            {work.title.slice(0, 18)}
          </div>
        )}
        {selectable ? (
          <span
            className={`absolute left-1 top-1 flex h-5 w-5 items-center justify-center rounded border text-[11px] ${
              selected ? 'border-accent bg-accent text-white' : 'border-white/40 bg-black/60 text-transparent'
            }`}
          >
            ✓
          </span>
        ) : null}
        {work.rating ? (
          <span className="absolute right-1 top-1 rounded bg-black/75 px-1 text-[11px] font-medium text-amber-400">
            ★ {work.rating.toFixed(1)}
          </span>
        ) : null}
        {work.duration_sec ? (
          <span className="absolute bottom-1 right-1 rounded bg-black/75 px-1 text-[11px] text-fg">
            {fmtDuration(work.duration_sec)}
          </span>
        ) : null}
        {progress > 0 ? (
          <span className="absolute inset-x-0 bottom-0 h-1 bg-white/20">
            <span className="block h-full bg-accent" style={{ width: `${progress}%` }} />
          </span>
        ) : null}
      </div>
      <div className="mt-1.5 truncate text-[13px] font-medium text-fg" title={work.title}>
        {work.title}
      </div>
      <div className="truncate text-xs text-muted">
        {work.jav_number || (work.year ? String(work.year) : '')}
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
  if (!works.length) return <div className="py-10 text-sm text-muted">这里还没有内容</div>
  return (
    <div className="poster-grid">
      {works.map((w) => (
        <PosterCard key={w.id} work={w} />
      ))}
    </div>
  )
}

export function ContinueCard({ item }: { item: { work_id: number; title: string; poster?: string; position_sec: number; duration_sec?: number } }) {
  const pct = item.duration_sec && item.duration_sec > 0 ? Math.min(100, Math.round((item.position_sec / item.duration_sec) * 100)) : 0
  return (
    <Link
      to="/watch/$workId"
      params={{ workId: String(item.work_id) }}
      className="group block w-44 shrink-0 md:w-52"
    >
      <div className="relative aspect-video overflow-hidden rounded bg-surface2">
        {item.poster ? (
          <img
            src={item.poster + '?w=480'}
            alt={item.title}
            loading="lazy"
            decoding="async"
            className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.03]"
          />
        ) : (
          <div className="flex h-full items-center justify-center text-muted">
            <PlayCircle className="h-8 w-8" />
          </div>
        )}
        <span className="absolute inset-0 flex items-center justify-center bg-black/25 opacity-0 transition-opacity group-hover:opacity-100">
          <PlayCircle className="h-10 w-10 text-white" />
        </span>
        {pct > 0 ? (
          <span className="absolute inset-x-0 bottom-0 h-1 bg-white/25">
            <span className="block h-full bg-accent" style={{ width: `${pct}%` }} />
          </span>
        ) : null}
      </div>
      <div className="mt-1.5 truncate text-[13px]">{item.title}</div>
    </Link>
  )
}
