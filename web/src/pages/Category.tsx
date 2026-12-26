import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ArrowLeft, ChevronRight, Clapperboard, FolderOpen, Play, Star, Tv } from 'lucide-react'
import { api, fmtDuration, type CategoryResponse, type SeriesCard, type SeriesDetail, type WorkCard } from '../api'
import { ManualScrapeDialog } from '../Scrape'
import { ratingScale, ratingSourceLabel } from '../format'
import { EmptyState, PosterGrid, PosterGridSkeleton, SectionTitle } from '../components'
import { useLibraryFilter } from '../libraryFilter'

function backOrHome() {
  if (window.history.length > 1) window.history.back()
  else window.location.href = '/'
}

function BackRow({ links }: { links?: { label: string; href: string }[] }) {
  return (
    <div className="mb-4 flex flex-wrap items-center gap-2 text-xs text-muted">
      <button
        type="button"
        onClick={backOrHome}
        className="flex h-8 items-center gap-1 rounded-full border border-white/10 bg-surface px-3 transition-colors hover:border-white/25 hover:text-fg"
      >
        <ArrowLeft className="h-3.5 w-3.5" /> 返回
      </button>
      <Link to="/" className="hover:text-fg">首页</Link>
      {links?.map((l) => (
        <span key={l.href + l.label} className="flex items-center gap-2">
          <ChevronRight className="h-3 w-3 text-dim" />
          <a href={l.href} className="hover:text-fg">{l.label}</a>
        </span>
      ))}
    </div>
  )
}

export function SeriesPosterCard({ s }: { s: SeriesCard }) {
  return (
    <Link
      to="/series/$seriesId"
      params={{ seriesId: String(s.id) }}
      className="group block min-w-0 content-vis"
    >
      <div className="relative overflow-hidden rounded-[4px] bg-surface2">
        {s.poster ? (
          <img
            src={s.poster + '?w=300'}
            alt={s.title}
            loading="lazy"
            decoding="async"
            data-shape="portrait"
            className="poster-cover transition-transform duration-200 group-hover:scale-[1.03]"
          />
        ) : (
          <div data-shape="portrait" className="poster-cover flex flex-col items-center justify-center gap-2 bg-gradient-to-br from-surface2 to-surface p-3 text-center text-sm font-semibold text-muted">
            <Tv className="h-6 w-6 text-dim" />
            <span className="line-clamp-3">{s.title}</span>
          </div>
        )}
        <span className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 opacity-0 transition-all duration-200 group-hover:bg-black/20 group-hover:opacity-100">
          <span className="flex h-10 w-10 items-center justify-center rounded-full bg-black/70 text-white">
            <Play className="ml-0.5 h-4.5 w-4.5 fill-current" />
          </span>
        </span>
        <span className="absolute bottom-1.5 right-1.5 rounded bg-black/75 px-1.5 py-0.5 text-[11px] text-fg">
          {s.season_count} 季 · {s.episode_count} 集
        </span>
        {s.rating ? (
          <span className="absolute right-1.5 top-1.5 flex items-center gap-0.5 rounded bg-black/75 px-1.5 py-0.5 text-[11px] font-medium text-amber-400">
            <Star className="h-2.5 w-2.5 fill-current" />
            {s.rating.toFixed(1)}
          </span>
        ) : null}
      </div>
      <div className="mt-2 truncate text-[13px] font-medium leading-5 text-fg" title={s.title}>
        {s.title}
      </div>
      <div className="truncate text-xs text-muted">{[s.year ? String(s.year) : '', '剧集'].filter(Boolean).join(' · ')}</div>
    </Link>
  )
}

export function CategoryPage() {
  const params = useParams({ strict: false }) as { libraryId?: string; categoryPath?: string }
  const libraryId = Number(params.libraryId || 0)
  const categoryPath = params.categoryPath || ''
  const { libraries } = useLibraryFilter()
  const lib = libraries.find((l) => l.id === libraryId)
  const q = useQuery({
    queryKey: ['category', libraryId, categoryPath],
    enabled: libraryId > 0 && !!categoryPath,
    queryFn: () =>
      api<CategoryResponse>(
        `/api/libraries/${libraryId}/category?path=${encodeURIComponent(categoryPath)}`,
      ),
  })
  const cat = q.data?.category
  const items = q.data?.items ?? []
  const series = items.filter((it): it is SeriesCard => (it as SeriesCard).type === 'series')
  const movies = items.filter((it): it is WorkCard => (it as SeriesCard).type !== 'series')

  return (
    <div>
      <BackRow
        links={[
          { label: lib?.name || '媒体库', href: libraryId > 0 ? `/library/${libraryId}` : '/' },
          ...(cat ? [{ label: cat.label, href: `/category/${libraryId}/${encodeURIComponent(categoryPath)}` }] : []),
        ]}
      />
      <div className="mb-4 flex flex-wrap items-end gap-x-3 gap-y-2">
        <div className="mr-auto min-w-0">
          <div className="flex items-center gap-2 text-[11px] font-medium uppercase tracking-[0.16em] text-dim">
            <span>{lib?.name || '媒体库'}</span>
            <span>{cat?.kind === 'series' ? '电视剧' : cat?.kind === 'movie' ? '电影' : '分类'}</span>
          </div>
          <h1 className="mt-1 text-2xl font-bold tracking-tight md:text-[28px]">{cat?.label || categoryPath}</h1>
          {q.data ? (
            <div className="mt-1 text-xs text-muted">
              {cat?.kind === 'series'
                ? `${series.length} 部剧集 · ${cat?.episode_count ?? 0} 集`
                : `${cat?.work_count ?? items.length} 部影片`}
            </div>
          ) : null}
        </div>
        {libraryId > 0 ? (
          <a
            href={`/folders?library=${libraryId}&path=${encodeURIComponent(categoryPath)}&mode=folders`}
            className="flex h-9 items-center gap-1.5 rounded-full border border-white/10 px-4 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
          >
            <FolderOpen className="h-3.5 w-3.5" /> 目录结构
          </a>
        ) : null}
      </div>
      {q.isLoading ? (
        <PosterGridSkeleton count={18} />
      ) : q.error ? (
        <div className="rounded-xl border border-red-500/20 bg-surface p-4 text-sm text-red-400">
          加载失败：{(q.error as Error).message}
        </div>
      ) : items.length === 0 ? (
        <EmptyState icon={<Clapperboard className="h-7 w-7" />} title="这个分类里还没有内容" />
      ) : (
        <>
          {series.length > 0 ? (
            <div className="poster-grid">
              {series.map((s) => (
                <SeriesPosterCard key={s.id} s={s} />
              ))}
            </div>
          ) : null}
          {movies.length > 0 ? (
            <>
              {series.length > 0 ? <SectionTitle hint={`${movies.length} 部电影`}>电影</SectionTitle> : null}
              <PosterGrid works={movies} />
            </>
          ) : null}
        </>
      )}
    </div>
  )
}

function seasonLabel(season: { season_number: number; name?: string }): string {
  const base = season.season_number > 0 ? `第 ${season.season_number} 季` : '特别篇'
  const name = (season.name || '').trim()
  if (!name) return base
  const norm = name.replace(/\s+/g, '')
  if (norm === base.replace(/\s+/g, '') || norm === `第${season.season_number}季`) return base
  return `${base} · ${name}`
}

export function SeriesPage() {
  const params = useParams({ strict: false }) as { seriesId?: string }
  const seriesId = Number(params.seriesId || 0)
  const qc = useQueryClient()
  const [scrapeOpen, setScrapeOpen] = useState(false)
  const [seasonIdx, setSeasonIdx] = useState(0)
  const q = useQuery({
    queryKey: ['series', seriesId],
    enabled: seriesId > 0,
    queryFn: () => api<SeriesDetail>(`/api/series/${seriesId}`),
  })
  const s = q.data
  if (q.isLoading) return <div className="py-8 text-sm text-muted">加载中…</div>
  if (q.error || !s) return <div className="py-8 text-sm text-red-400">加载失败：{String(q.error)}</div>
  const heroImg = s.backdrop || s.poster
  const seasons = s.seasons
  const activeIdx = seasons.length === 0 ? 0 : Math.min(seasonIdx, seasons.length - 1)
  const activeSeason = seasons[activeIdx]
  return (
    <div>
      <BackRow
        links={[
          { label: s.library_name || '媒体库', href: s.library_id ? `/library/${s.library_id}` : '/' },
          ...(s.category_path && s.library_id
            ? [{ label: s.category_label || s.category_path, href: `/category/${s.library_id}/${encodeURIComponent(s.category_path)}` }]
            : []),
          { label: s.title, href: `/series/${s.id}` },
        ]}
      />
      <div className="relative overflow-hidden rounded-2xl border border-white/[0.06] bg-surface">
        {heroImg ? (
          <div className="absolute inset-0" aria-hidden>
            <img src={heroImg + '?w=1280'} alt="" className="h-full w-full object-cover opacity-25" />
            <div className="absolute inset-0 bg-gradient-to-t from-bg via-bg/80 to-bg/20" />
          </div>
        ) : null}
        <div className="relative flex flex-col gap-5 p-4 md:flex-row md:gap-7 md:p-7">
          <div className="w-32 shrink-0 md:w-48">
            {s.poster ? (
              <img src={s.poster + '?w=800'} alt={s.title} data-shape="portrait" className="poster-cover rounded-md" />
            ) : (
              <div data-shape="portrait" className="poster-cover flex items-center justify-center rounded-md bg-surface2 p-3 text-center text-sm text-muted">
                {s.title}
              </div>
            )}
          </div>
          <div className="min-w-0 flex-1">
            <div className="mb-2 flex flex-wrap items-center gap-2 text-[11px] font-medium uppercase tracking-[0.14em] text-fg/60">
              <span className="rounded bg-white/10 px-2 py-0.5 text-fg">剧集</span>
              {s.category_label ? <span>{s.category_label}</span> : null}
              {s.tmdb_id ? <span className="font-mono tracking-normal">{s.tmdb_id}</span> : null}
            </div>
            <h1 className="text-2xl font-bold leading-tight tracking-tight md:text-[34px]">{s.title}</h1>
            {s.original_title && s.original_title !== s.title ? (
              <div className="mt-1 text-sm text-muted">{s.original_title}</div>
            ) : null}
            <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted">
              {s.release_date ? <span>{s.release_date}</span> : s.year ? <span>{s.year}</span> : null}
              {s.critic_rating ? (
                <span
                  className="flex cursor-help items-center gap-1 text-amber-400"
                  title={`${ratingSourceLabel(s.critic_rating_source)} · 当前 ${s.critic_rating.toFixed(1)} / ${ratingScale(s.critic_rating_source)}`}
                >
                  <Star className="h-3.5 w-3.5 fill-current" /> {s.critic_rating.toFixed(1)}
                </span>
              ) : null}
              <span>{s.seasons.length} 季 · {s.episode_count} 集</span>
              {s.production_countries?.length ? <span>{s.production_countries.join(' / ')}</span> : null}
            </div>
            {s.genres?.length ? (
              <div className="mt-3 flex flex-wrap gap-1.5">
                {s.genres.map((g) => (
                  <span key={g} className="rounded-full bg-white/[0.06] px-2.5 py-1 text-xs text-muted">{g}</span>
                ))}
              </div>
            ) : null}
            {s.synopsis ? <p className="mt-3 max-w-3xl text-sm leading-relaxed text-muted">{s.synopsis}</p> : null}
            <div className="mt-4 flex flex-wrap items-center gap-2.5">
              <button
                type="button"
                onClick={() => setScrapeOpen(true)}
                className="flex h-9 items-center gap-1.5 rounded-full border border-white/15 bg-white/[0.06] px-4 text-sm text-fg transition-colors hover:bg-white/10"
              >
                刮削
              </button>
            </div>
          </div>
        </div>
      </div>

      {seasons.length === 0 ? (
        <EmptyState title="还没有剧集" hint="扫描后会自动按季/集归组" />
      ) : (
        <>
          {seasons.length > 1 ? (
            <div
              role="tablist"
              aria-label="切换季"
              className="no-scrollbar mt-6 flex items-center gap-1.5 overflow-x-auto border-b border-white/[0.06] pb-2"
            >
              {seasons.map((season, i) => {
                const active = i === activeIdx
                return (
                  <button
                    key={season.id || season.season_number}
                    type="button"
                    role="tab"
                    aria-selected={active}
                    onClick={() => setSeasonIdx(i)}
                    className={`flex h-9 shrink-0 items-center gap-2 rounded-full border px-4 text-sm transition-colors ${
                      active
                        ? 'border-transparent bg-fg font-medium text-bg'
                        : 'border-white/10 bg-surface text-muted hover:border-white/25 hover:text-fg'
                    }`}
                  >
                    <span>{seasonLabel(season)}</span>
                    <span className={`text-[11px] tabular-nums ${active ? 'text-bg/70' : 'text-dim'}`}>
                      {season.episodes.length} 集
                    </span>
                  </button>
                )
              })}
            </div>
          ) : (
            <section className="mt-6">
              <SectionTitle hint={`${activeSeason.episodes.length} 集`}>{seasonLabel(activeSeason)}</SectionTitle>
            </section>
          )}
          <div className="mt-4 grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
            {activeSeason.episodes.map((ep) => {
              const pct =
                ep.position_sec && ep.progress_duration && ep.progress_duration > 0
                  ? Math.min(100, Math.round((ep.position_sec / ep.progress_duration) * 100))
                  : 0
              const playHref = `/work/${ep.id}`
              return (
                <div
                  key={ep.id}
                  className="relative flex items-center gap-3 rounded-xl border border-white/[0.06] bg-surface px-3 py-2.5 transition-colors hover:border-white/15"
                >
                  <span className="flex h-9 w-12 shrink-0 items-center justify-center rounded-lg bg-white/[0.06] text-xs font-semibold tabular-nums text-muted">
                    {ep.episode_number > 0 ? `E${String(ep.episode_number).padStart(2, '0')}` : '—'}
                  </span>
                  <a href={playHref} className="min-w-0 flex-1">
                    <div className="truncate text-sm font-medium text-fg">{ep.title || `第 ${ep.episode_number} 集`}</div>
                    <div className="mt-0.5 flex items-center gap-2 text-[11px] text-dim">
                      {ep.duration_sec ? <span>{fmtDuration(ep.duration_sec)}</span> : null}
                      {ep.finished ? <span>已看完</span> : ep.position_sec ? <span>看到 {fmtDuration(ep.position_sec)}</span> : null}
                    </div>
                    {ep.relative_path ? (
                      <div
                        className="mt-0.5 truncate text-[11px] text-dim"
                        title={`${s.library_name || ''} / ${ep.relative_path}`}
                      >
                        实际路径：{s.library_name ? `${s.library_name} / ` : ''}{ep.relative_path}
                      </div>
                    ) : null}
                    {pct > 0 ? (
                      <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-white/10">
                        <div className="h-full rounded-full bg-accent" style={{ width: `${pct}%` }} />
                      </div>
                    ) : null}
                  </a>
                  <a
                    href={playHref}
                    aria-label={`播放第 ${ep.episode_number} 集`}
                    className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-accent text-white transition-colors hover:bg-accent/85"
                  >
                    <Play className="ml-0.5 h-4 w-4 fill-current" />
                  </a>
                </div>
              )
            })}
          </div>
        </>
      )}
      {scrapeOpen ? (
        <ManualScrapeDialog
          workId={s.id}
          kind="series"
          initialQuery={s.title}
          onClose={() => setScrapeOpen(false)}
          onDone={() => {
            void qc.invalidateQueries({ queryKey: ['series', seriesId] })
            void qc.invalidateQueries({ queryKey: ['category'] })
            void qc.invalidateQueries({ queryKey: ['works'] })
          }}
        />
      ) : null}
    </div>
  )
}
