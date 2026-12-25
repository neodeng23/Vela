import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Activity, ChevronRight, Clapperboard, Library, Play, Star } from 'lucide-react'
import { api, fmtDuration, type Library as LibraryType, type WorkDetail, type WorkList } from '../api'
import { ContinueCard, PosterGrid, PosterGridSkeleton, RowScroller, SectionTitle } from '../components'
import { useLibraryFilter } from '../libraryFilter'

type ContinueResponse = {
  items: { work_id: number; title: string; poster?: string; position_sec: number; duration_sec?: number }[]
}

function fmtCount(n: number): string {
  if (n >= 10_000) return (n / 10_000).toFixed(1).replace(/\.0$/, '') + ' 万'
  return n.toLocaleString('zh-CN')
}

export default function HomePage() {
  const { libraries, loading: libsLoading, selected, selectedParam } = useLibraryFilter()
  const libQs = selectedParam ? `&library=${encodeURIComponent(selectedParam)}` : ''
  const cont = useQuery({
    queryKey: ['continue', selectedParam],
    queryFn: () => api<ContinueResponse>('/api/continue' + (selectedParam ? `?library=${encodeURIComponent(selectedParam)}` : '')),
  })
  const recent = useQuery({
    queryKey: ['works', 'recent', selectedParam],
    queryFn: () => api<WorkList>('/api/works?sort=recent&limit=24' + libQs),
  })
  const featured = recent.data?.items?.[0]
  const heroDetail = useQuery({
    queryKey: ['work', featured?.id],
    enabled: !!featured?.id,
    queryFn: () => api<WorkDetail>(`/api/works/${featured!.id}`),
  })

  const activeLibs = selected.length ? libraries.filter((l) => selected.includes(l.id)) : libraries
  const totalVideos = activeLibs.reduce((n, l) => n + l.video_count, 0)
  const matched = activeLibs.reduce((n, l) => n + l.matched_count, 0)
  const unmatched = activeLibs.reduce((n, l) => n + l.unmatched_count, 0)
  const pct = totalVideos > 0 ? Math.round((matched / totalVideos) * 100) : 0
  const hero = heroDetail.data
  const heroPoster = hero?.images?.find((i) => i.kind === 'backdrop') ?? hero?.images?.find((i) => i.kind === 'poster')
  const heroImg = heroPoster
    ? `/image/${heroPoster.id}?w=1280`
    : featured?.poster
      ? featured.poster + '?w=1280'
      : undefined

  return (
    <div>
      {featured ? (
        <section className="relative overflow-hidden rounded-2xl border border-white/[0.06] bg-surface">
          <div className="relative flex min-h-[380px] md:min-h-[480px]">
            {heroImg ? (
              <img
                src={heroImg}
                alt={hero?.title ?? featured.title}
                className="absolute inset-0 h-full w-full object-cover"
                fetchPriority="high"
              />
            ) : (
              <div className="absolute inset-0 bg-gradient-to-br from-surface2 via-surface to-bg" />
            )}
            <div className="absolute inset-0 bg-gradient-to-r from-bg via-bg/80 to-bg/10" />
            <div className="absolute inset-0 bg-gradient-to-t from-bg via-bg/10 to-transparent" />
            <div className="relative z-10 flex w-full flex-col justify-end p-5 md:p-10">
              <div className="max-w-3xl">
                <div className="mb-2 flex flex-wrap items-center gap-2 text-[11px] font-medium uppercase tracking-[0.14em] text-fg/70">
                  <span className="rounded bg-white/10 px-2 py-0.5 text-fg">最近入库</span>
                  {hero?.kind ? <span>{hero.kind}</span> : null}
                  {hero?.jav_number ? <span>{hero.jav_number}</span> : null}
                </div>
                <h1 className="text-2xl font-bold leading-tight tracking-tight text-white md:text-[40px] md:leading-[1.15]">
                  {hero?.title ?? featured.title}
                </h1>
                <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-fg/75">
                  {hero?.year ? <span>{hero.year}</span> : null}
                  {hero?.release_date ? <span>{hero.release_date}</span> : null}
                  {hero?.critic_rating ? (
                    <span className="flex items-center gap-1 text-amber-400">
                      <Star className="h-3.5 w-3.5 fill-current" />
                      {hero.critic_rating.toFixed(1)}
                    </span>
                  ) : null}
                  {hero?.duration_sec ? <span>{fmtDuration(hero.duration_sec)}</span> : null}
                  {hero?.maker ? <span>{hero.maker}</span> : null}
                </div>
                {hero?.synopsis ? (
                  <p className="mt-3 line-clamp-2 max-w-2xl text-sm leading-relaxed text-fg/70">{hero.synopsis}</p>
                ) : null}
                <div className="mt-5 flex flex-wrap items-center gap-2.5">
                  <a
                    href={`/work/${featured.id}?play=1`}
                    className="flex h-11 items-center gap-2 rounded-full bg-white px-6 text-sm font-semibold text-bg transition-colors hover:bg-white/90"
                  >
                    <Play className="h-4 w-4 fill-current" />
                    立即播放
                  </a>
                  <Link
                    to="/work/$workId"
                    params={{ workId: String(featured.id) }}
                    className="flex h-11 items-center gap-2 rounded-full border border-white/15 bg-white/10 px-5 text-sm font-medium text-fg transition-colors hover:bg-white/15"
                  >
                    查看详情
                  </Link>
                </div>
              </div>
            </div>
          </div>
        </section>
      ) : recent.isLoading ? (
        <div className="min-h-[380px] animate-pulse rounded-2xl border border-white/[0.06] bg-surface md:min-h-[480px]" />
      ) : (
        <section className="flex min-h-[280px] flex-col justify-end rounded-2xl border border-white/[0.06] bg-gradient-to-br from-surface2 via-surface to-bg p-6 md:p-10">
          <div className="flex items-center gap-2 text-xs font-medium uppercase tracking-[0.16em] text-muted">
            <Clapperboard className="h-4 w-4 text-accent" />
            Vela
          </div>
          <h1 className="mt-3 text-3xl font-bold tracking-tight md:text-[40px]">你的媒体库</h1>
          <p className="mt-2 max-w-xl text-sm leading-relaxed text-muted">
            汇总 115 网盘与本地目录，自动扫描入库、刮削元数据、支持多音轨/字幕与 WebXR 播放。
          </p>
        </section>
      )}

      <div className="mt-4 grid grid-cols-2 gap-3 md:grid-cols-4">
        <div className="rounded-xl border border-white/[0.06] bg-surface p-4">
          <div className="flex items-center gap-1.5 text-xs text-muted"><Clapperboard className="h-3.5 w-3.5" />作品</div>
          <div className="mt-1.5 text-xl font-bold md:text-2xl">{recent.data ? fmtCount(recent.data.total) : '—'}</div>
          <div className="mt-0.5 text-[11px] text-dim">已入库影片 / 条目</div>
        </div>
        <div className="rounded-xl border border-white/[0.06] bg-surface p-4">
          <div className="flex items-center gap-1.5 text-xs text-muted"><Library className="h-3.5 w-3.5" />媒体库</div>
          <div className="mt-1.5 text-xl font-bold md:text-2xl">{libsLoading ? '—' : activeLibs.length}{selected.length ? <span className="text-sm font-normal text-muted"> / {libraries.length}</span> : null}</div>
          <div className="mt-0.5 text-[11px] text-dim">{libsLoading ? '加载中…' : `${fmtCount(totalVideos)} 个视频文件`}</div>
        </div>
        <div className="rounded-xl border border-white/[0.06] bg-surface p-4">
          <div className="flex items-center gap-1.5 text-xs text-muted"><Activity className="h-3.5 w-3.5" />匹配率</div>
          <div className="mt-1.5 text-xl font-bold md:text-2xl">{libsLoading ? '—' : pct + '%'}</div>
          <div className="mt-0.5 h-1.5 overflow-hidden rounded-full bg-white/10">
            <div className="h-full rounded-full bg-accent" style={{ width: `${pct}%` }} />
          </div>
        </div>
        <div className="rounded-xl border border-white/[0.06] bg-surface p-4">
          <div className="flex items-center gap-1.5 text-xs text-muted"><Star className="h-3.5 w-3.5" />待处理</div>
          <div className="mt-1.5 text-xl font-bold md:text-2xl">{libsLoading ? '—' : fmtCount(unmatched)}</div>
          <div className="mt-0.5 text-[11px] text-dim">未匹配文件 · {fmtCount(matched)} 已匹配</div>
        </div>
      </div>

      {cont.data && cont.data.items.length > 0 ? (
        <section>
          <SectionTitle hint={`${cont.data.items.length} 部待续播`}>继续观看</SectionTitle>
          <RowScroller>
            {cont.data.items.map((it) => (
              <ContinueCard key={it.work_id} item={it} />
            ))}
          </RowScroller>
        </section>
      ) : null}

      <section>
        <SectionTitle
          hint={selected.length ? `已筛选 ${selected.length} 个媒体库` : undefined}
          action={
            <Link to="/admin" className="flex items-center gap-0.5 text-xs text-muted hover:text-fg">
              管理媒体库 <ChevronRight className="h-3.5 w-3.5" />
            </Link>
          }
        >
          媒体库
        </SectionTitle>
        {libsLoading ? (
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-5">
            {Array.from({ length: 5 }).map((_, i) => (
              <div key={i} className="h-28 animate-pulse rounded-xl bg-surface" />
            ))}
          </div>
        ) : libraries.length ? (
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-5">
            {libraries.map((lib) => {
              const p = lib.video_count > 0 ? Math.round((lib.matched_count / lib.video_count) * 100) : 0
              return (
                <Link
                  key={lib.id}
                  to="/library/$libraryId"
                  params={{ libraryId: String(lib.id) }}
                  className={`group rounded-xl border bg-surface p-4 transition-colors hover:border-white/20 hover:bg-surface2 ${selected.includes(lib.id) ? 'border-accent/50' : 'border-white/[0.06]'}`}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <div className="truncate text-[15px] font-semibold">{lib.name}</div>
                      <div className="mt-0.5 truncate text-[11px] text-dim">
                        {lib.source} · {lib.kind}
                        {lib.root_path ? ` · ${lib.root_path}` : ''}
                      </div>
                    </div>
                    <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-white/[0.05] text-muted">
                      <Library className="h-3.5 w-3.5" />
                    </span>
                  </div>
                  <div className="mt-3 flex items-baseline gap-1.5 text-sm">
                    <span className="font-semibold">{fmtCount(lib.video_count)}</span>
                    <span className="text-xs text-muted">视频</span>
                    <span className="ml-auto text-xs text-muted">{p}% 匹配</span>
                  </div>
                  <div className="mt-2 h-1 overflow-hidden rounded-full bg-white/10">
                    <div className="h-full rounded-full bg-accent" style={{ width: `${p}%` }} />
                  </div>
                  <div className="mt-1.5 flex justify-between text-[11px] text-dim">
                    <span>{fmtCount(lib.matched_count)} 匹配</span>
                    <span>{fmtCount(lib.unmatched_count)} 未匹配</span>
                  </div>
                </Link>
              )
            })}
          </div>
        ) : (
          <div className="rounded-xl border border-dashed border-white/10 p-6 text-sm text-muted">还没有媒体库，去管理区创建第一个。</div>
        )}
      </section>

      <section>
        <SectionTitle hint={recent.data ? `共 ${fmtCount(recent.data.total)} 部` : undefined}>最近添加</SectionTitle>
        {recent.isLoading ? <PosterGridSkeleton count={12} /> : <PosterGrid works={recent.data?.items ?? []} />}
      </section>
    </div>
  )
}
