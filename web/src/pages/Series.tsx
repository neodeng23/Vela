import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { ArrowLeft, ChevronRight, Play, Star, X } from 'lucide-react'
import { api, fmtDuration, type SeriesDetail, type SeriesEpisode, type WorkDetail } from '../api'
import { ManualScrapeDialog } from '../Scrape'
import { ratingScale, ratingSourceLabel } from '../format'
import { EmptyState, SectionTitle } from '../components'
import { useAppBack } from '../useAppBack'
import PlayerPanel from './Player'
import { episodeNeighbors } from '../episodes'
import { loadPlayPrefs, patchPlayPrefs } from '../prefs'

function BackRow({ links }: { links?: { label: string; href: string }[] }) {
  const navigate = useNavigate()
  const goBack = useAppBack('/')
  return (
    <div className="mb-4 flex flex-wrap items-center gap-2 text-xs text-muted">
      <button
        type="button"
        onClick={goBack}
        className="flex h-8 items-center gap-1 rounded-full border border-white/10 bg-surface px-3 transition-colors hover:border-white/25 hover:text-fg"
      >
        <ArrowLeft className="h-3.5 w-3.5" /> 返回
      </button>
      <Link to="/" className="hover:text-fg">首页</Link>
      {links?.map((l) => (
        <span key={l.href + l.label} className="flex items-center gap-2">
          <ChevronRight className="h-3 w-3 text-dim" />
          <button type="button" onClick={() => navigate({ href: l.href })} className="hover:text-fg">
            {l.label}
          </button>
        </span>
      ))}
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

function episodeLabel(ep: SeriesEpisode): string {
  const t = (ep.title || '').trim()
  if (t) return t
  return ep.episode_number > 0 ? `第 ${ep.episode_number} 集` : '剧集'
}

export function SeriesPage() {
  const params = useParams({ strict: false }) as { seriesId?: string }
  const seriesId = Number(params.seriesId || 0)
  const qc = useQueryClient()
  const [scrapeOpen, setScrapeOpen] = useState(false)
  // 记住选中季（按剧集 id）与滚动位置：从某集的作品页返回时回到原来的季与位置。
  const seasonStoreKey = `vela.series.season.${seriesId}`
  const scrollStoreKey = `vela.series.scroll.${seriesId}`
  const pickSeason = (i: number) => {
    setSeasonIdx(i)
    try {
      sessionStorage.setItem(seasonStoreKey, String(i))
    } catch {
      /* ignore storage failures */
    }
  }
  const [seasonIdx, setSeasonIdx] = useState(() => {
    try {
      const n = Number(sessionStorage.getItem(`vela.series.season.${seriesId}`))
      return Number.isInteger(n) && n >= 0 ? n : 0
    } catch {
      return 0
    }
  })
  const q = useQuery({
    queryKey: ['series', seriesId],
    enabled: seriesId > 0,
    queryFn: () => api<SeriesDetail>(`/api/series/${seriesId}`),
  })
  const viewSig = `${seriesId}|${seasonIdx}`
  const scrollRestored = useRef(false)
  // 点某一集直接在本页内嵌播放（与 Windows 客户端一致），不再跳单集详情页。
  const [playingEp, setPlayingEp] = useState<SeriesEpisode | null>(null)
  // 网页全屏状态放父级：切集时 PlayerPanel 按 key 重建，这样新一集仍保持网页全屏
  //（原生全屏走 documentElement，本来就跨切集存活）。
  const [webFullscreen, setWebFullscreen] = useState(false)
  const [autoNext, setAutoNext] = useState(() => loadPlayPrefs().autoNext)
  // 同一路由切换另一部剧（/series/55 → /series/66）组件会复用：重置已选季与滚动恢复。
  const prevSeriesId = useRef(seriesId)
  useEffect(() => {
    if (prevSeriesId.current === seriesId) return
    prevSeriesId.current = seriesId
    scrollRestored.current = false
    setPlayingEp(null)
    try {
      const n = Number(sessionStorage.getItem(`vela.series.season.${seriesId}`))
      setSeasonIdx(Number.isInteger(n) && n >= 0 ? n : 0)
    } catch {
      setSeasonIdx(0)
    }
  }, [seriesId])

  const playWorkId = playingEp ? String(playingEp.id) : ''
  const playDetail = useQuery({
    queryKey: ['work', playWorkId],
    enabled: playWorkId !== '',
    queryFn: () => api<WorkDetail>(`/api/works/${playWorkId}`),
  })
  const playVideos = (playDetail.data?.files ?? []).filter((f) => f.valid && f.file_kind === 'video')
  const playFile = playingEp
    ? (playVideos.find((f) => f.id === playingEp.file_id) ?? playVideos[0] ?? null)
    : null
  const scrollToPlayer = () => {
    window.setTimeout(() => {
      document.getElementById('series-player')?.scrollIntoView({ behavior: 'auto', block: 'nearest' })
    }, 60)
  }
  const playEpisode = (ep: SeriesEpisode) => {
    setPlayingEp((cur) => (cur && cur.id === ep.id ? cur : ep))
    scrollToPlayer()
  }
  const playEpisodeAt = (pos: { episode: SeriesEpisode; seasonIndex: number }) => {
    if (pos.seasonIndex !== seasonIdx) pickSeason(pos.seasonIndex)
    playEpisode(pos.episode)
  }
  // 从「继续观看」进来（?episode=<单集 work id>）：数据到齐后直接播这一集。
  const initialEpisodeRef = useRef<number>(
    Number(new URLSearchParams(window.location.search).get('episode') || 0),
  )
  useEffect(() => {
    const want = initialEpisodeRef.current
    if (!want || !q.data) return
    for (let si = 0; si < q.data.seasons.length; si++) {
      const ep = q.data.seasons[si].episodes.find((e) => e.id === want)
      if (ep) {
        initialEpisodeRef.current = 0
        playEpisodeAt({ episode: ep, seasonIndex: si })
        return
      }
    }
  }, [q.data])
  const stopPlayback = () => {
    if (playingEp) void qc.invalidateQueries({ queryKey: ['work', String(playingEp.id)] })
    setPlayingEp(null)
    setWebFullscreen(false)
    void qc.invalidateQueries({ queryKey: ['series', seriesId] })
  }

  useEffect(() => {
    if (scrollRestored.current || !q.data) return
    scrollRestored.current = true
    let saved: { sig: string; y: number } | null = null
    try {
      saved = JSON.parse(sessionStorage.getItem(scrollStoreKey) || 'null')
    } catch {
      saved = null
    }
    if (saved && saved.sig === viewSig && saved.y > 0) {
      const y = saved.y
      setTimeout(() => window.scrollTo(0, y), 0)
      setTimeout(() => {
        if (Math.abs(window.scrollY - y) > 4) window.scrollTo(0, y)
      }, 300)
    }
  }, [q.data, scrollStoreKey, viewSig])
  useEffect(() => {
    const onScroll = () => {
      try {
        sessionStorage.setItem(scrollStoreKey, JSON.stringify({ sig: viewSig, y: window.scrollY }))
      } catch {
        /* ignore storage failures */
      }
    }
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [scrollStoreKey, viewSig])
  const s = q.data
  if (q.isLoading) return <div className="py-8 text-sm text-muted">加载中…</div>
  if (q.error || !s) return <div className="py-8 text-sm text-red-400">加载失败：{String(q.error)}</div>
  const heroImg = s.backdrop || s.poster
  const seasons = s.seasons
  const activeIdx = seasons.length === 0 ? 0 : Math.min(seasonIdx, seasons.length - 1)
  const activeSeason = seasons[activeIdx]
  const firstEp = seasons.flatMap((se) => se.episodes).find((ep) => ep.id > 0) ?? null
  const neighbors = playingEp ? episodeNeighbors(s, playingEp.id) : null
  const prevEp = neighbors?.prev ?? null
  const nextEp = neighbors?.next ?? null
  const playError = !playingEp
    ? ''
    : playDetail.error
      ? `加载这一集失败：${String(playDetail.error)}`
      : playDetail.data && playVideos.length === 0
        ? '这一集没有可播放的媒体文件'
        : ''
  const handleEnded = () => {
    if (playingEp) void qc.invalidateQueries({ queryKey: ['work', String(playingEp.id)] })
    void qc.invalidateQueries({ queryKey: ['series', seriesId] })
    if (autoNext && nextEp) playEpisodeAt(nextEp)
  }
  return (
    <div>
      <BackRow
        links={[
          { label: s.library_name || '媒体库', href: s.library_id ? `/library/${s.library_id}` : '/' },
          ...(s.category_path && s.library_id
            ? [{ label: s.category_label || s.category_path, href: `/folders?library=${s.library_id}&category=${encodeURIComponent(s.category_path)}` }]
            : []),
          { label: s.title, href: `/series/${s.id}` },
        ]}
      />
      {playingEp ? (
        <section id="series-player" className="mb-4 scroll-mt-20">
          {playError ? (
            <div className="flex items-center gap-2 rounded-xl border border-white/[0.08] bg-surface px-3.5 py-2.5 text-xs text-muted">
              <span className="min-w-0 flex-1">{playError}</span>
              <button
                type="button"
                onClick={stopPlayback}
                className="flex h-8 items-center rounded-full border border-white/15 px-3 text-xs text-muted transition-colors hover:text-fg"
              >
                关闭
              </button>
            </div>
          ) : !playDetail.data ? (
            <div className="rounded-xl border border-white/[0.08] bg-surface px-3.5 py-3 text-xs text-muted">
              正在载入「{episodeLabel(playingEp)}」…
            </div>
          ) : playFile ? (
            <>
              <div className="mb-2 flex flex-wrap items-center gap-2">
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm font-semibold">正在播放 · {episodeLabel(playingEp)}</div>
                  <div className="mt-0.5 text-[11px] text-dim">播放进度每 5 秒自动保存</div>
                </div>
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
                  {nextEp ? <span className="text-dim">（下一集：{episodeLabel(nextEp.episode)}）</span> : null}
                </label>
                <button
                  type="button"
                  onClick={stopPlayback}
                  className="flex h-9 items-center gap-1.5 rounded-full border border-white/15 px-3.5 text-xs text-muted transition-colors hover:text-fg"
                >
                  <X className="h-3.5 w-3.5" /> 收起播放器
                </button>
              </div>
              <PlayerPanel
                key={`${playingEp.id}-${playFile.id}`}
                workId={String(playingEp.id)}
                initialFileId={playFile.id}
                onClose={stopPlayback}
                onEnded={handleEnded}
                episodeNav={(neighbors?.count ?? 0) > 1}
                onPrevEpisode={prevEp ? () => playEpisodeAt(prevEp) : undefined}
                onNextEpisode={nextEp ? () => playEpisodeAt(nextEp) : undefined}
                episodePicker={{ seasons: s.seasons, currentEpisodeId: playingEp.id, onSelect: playEpisodeAt }}
                webFullscreen={webFullscreen}
                onWebFullscreenChange={setWebFullscreen}
              />
            </>
          ) : null}
        </section>
      ) : null}
      <div className="relative overflow-hidden rounded-2xl border border-white/[0.06] bg-surface">
        {heroImg ? (
          <div className="absolute inset-0" aria-hidden>
            <img src={heroImg + '?w=1280'} alt="" className="h-full w-full object-cover opacity-25" loading="lazy" decoding="async" />
            <div className="absolute inset-0 bg-gradient-to-t from-bg via-bg/80 to-bg/20" />
          </div>
        ) : null}
        <div className="relative flex flex-col gap-5 p-4 md:flex-row md:gap-7 md:p-7">
          <div className="w-32 shrink-0 md:w-48">
            {s.poster ? (
              <img src={s.poster + '?w=800'} alt={s.title} data-shape="portrait" className="poster-cover rounded-md" loading="lazy" decoding="async" />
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
              {firstEp ? (
                <button
                  type="button"
                  onClick={() => playEpisode(firstEp)}
                  className="flex h-9 items-center gap-1.5 rounded-full bg-accent px-4 text-sm font-medium text-white transition-colors hover:bg-accent/85"
                >
                  <Play className="h-4 w-4 fill-current" /> 播放第一集
                </button>
              ) : null}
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
                    onClick={() => pickSeason(i)}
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
              return (
                <div
                  key={ep.id}
                  role="button"
                  tabIndex={0}
                  onClick={() => playEpisode(ep)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      playEpisode(ep)
                    }
                  }}
                  className="relative flex cursor-pointer items-center gap-3 rounded-xl border border-white/[0.06] bg-surface px-3 py-2.5 text-left transition-colors hover:border-white/15"
                >
                  <span className="relative flex h-[54px] w-24 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-white/[0.06] text-xs font-semibold tabular-nums text-muted">
                    {ep.poster ? (
                      <img
                        src={ep.poster + '?w=320'}
                        alt=""
                        loading="lazy"
                        decoding="async"
                        className="absolute inset-0 h-full w-full object-cover"
                      />
                    ) : null}
                    <span
                      className={
                        ep.poster
                          ? 'relative rounded bg-black/70 px-1.5 py-0.5 text-[11px] text-white'
                          : 'relative'
                      }
                    >
                      {ep.episode_number > 0 ? `E${String(ep.episode_number).padStart(2, '0')}` : '—'}
                    </span>
                  </span>
                  <div className="min-w-0 flex-1">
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
                  </div>
                  <button
                    type="button"
                    aria-label={`播放第 ${ep.episode_number} 集`}
                    onClick={(e) => {
                      e.stopPropagation()
                      playEpisode(ep)
                    }}
                    className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-accent text-white transition-colors hover:bg-accent/85"
                  >
                    <Play className="ml-0.5 h-4 w-4 fill-current" />
                  </button>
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
