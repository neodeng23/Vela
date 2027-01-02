import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Activity, Clapperboard, Film, Library, RefreshCw, Star, Tv } from 'lucide-react'
import { api, fmtDuration, type LibraryCategory, type WorkDetail, type WorkList } from '../api'
import { ratingScale, ratingSourceLabel } from '../format'
import { ContinueCard, PosterGrid, PosterGridSkeleton, RowScroller, SectionTitle } from '../components'
import { useLibraryFilter } from '../libraryFilter'

type ContinueResponse = {
  items: { work_id: number; title: string; poster?: string; position_sec: number; duration_sec?: number }[]
}

// 随机推荐固定种子（sessionStorage 记住）：从作品详情按返回键回来/组件重挂载
// 仍取同一批影片、同一顺序；只有点「刷新」才换 seed。滚动位置也按同一视图签名恢复。
const HOME_SEED_KEY = 'vela.home.seed'
const HOME_SCROLL_KEY = 'vela.home.scroll'

function nextHomeSeed(): number {
  const n = Math.floor(Math.random() * 99999) + 1
  try {
    sessionStorage.setItem(HOME_SEED_KEY, String(n))
  } catch {
    /* ignore storage failures */
  }
  return n
}

function loadHomeSeed(): number {
  try {
    const n = Number(sessionStorage.getItem(HOME_SEED_KEY))
    if (Number.isInteger(n) && n > 0) return n
  } catch {
    /* ignore storage failures */
  }
  return nextHomeSeed()
}

function fmtCount(n: number): string {
  if (n >= 10_000) return (n / 10_000).toFixed(1).replace(/\.0$/, '') + ' 万'
  return n.toLocaleString('zh-CN')
}

export default function HomePage() {
  const { libraries, loading: libsLoading, selected, filtered, selectedParam } = useLibraryFilter()
  const [seed, setSeed] = useState<number>(() => loadHomeSeed())
  const singleLib = filtered && selected.length === 1 ? libraries.find((l) => l.id === selected[0]) : undefined
  const isMixed = singleLib?.kind === 'mixed'
  const randomMode = !!singleLib && !isMixed
  const libQs = selectedParam ? `&library=${encodeURIComponent(selectedParam)}` : ''
  const cont = useQuery({
    queryKey: ['continue', selectedParam],
    queryFn: () => api<ContinueResponse>('/api/continue' + (selectedParam ? `?library=${encodeURIComponent(selectedParam)}` : '')),
  })
  const categories = useQuery({
    queryKey: ['categories', singleLib?.id],
    enabled: !!singleLib && isMixed,
    queryFn: () => api<{ items: LibraryCategory[] }>(`/api/libraries/${singleLib!.id}/categories`),
  })
  const recent = useQuery({
    queryKey: ['works', randomMode ? 'random' : 'recent', selectedParam, randomMode ? seed : 0],
    enabled: !isMixed,
    queryFn: () =>
      api<WorkList>(
        randomMode
          ? `/api/works?sort=random&limit=60&seed=${seed}${libQs}`
          : `/api/works?sort=recent&limit=24${libQs}`,
      ),
  })
  const featured = recent.data?.items?.[0]
  const heroDetail = useQuery({
    queryKey: ['work', featured?.id],
    enabled: !isMixed && !!featured?.id,
    queryFn: () => api<WorkDetail>(`/api/works/${featured!.id}`),
  })

  // 从作品详情返回时恢复离开前的滚动位置（同视图签名才恢复，避免换库/换 seed 后乱跳）。
  const viewSig = `${selectedParam}|${isMixed ? 'm' : randomMode ? `r${seed}` : 'n'}`
  const scrollRestored = useRef(false)
  useEffect(() => {
    if (scrollRestored.current) return
    if (isMixed ? !categories.isSuccess : !recent.data) return
    scrollRestored.current = true
    let saved: { sig: string; y: number } | null = null
    try {
      saved = JSON.parse(sessionStorage.getItem(HOME_SCROLL_KEY) || 'null')
    } catch {
      saved = null
    }
    if (saved && saved.sig === viewSig && saved.y > 0) {
      const y = saved.y
      // 同 Folders：不用 requestAnimationFrame（后台标签页/无头会节流）。
      setTimeout(() => window.scrollTo(0, y), 0)
      setTimeout(() => {
        if (Math.abs(window.scrollY - y) > 4) window.scrollTo(0, y)
      }, 300)
    }
  }, [isMixed, categories.isSuccess, recent.data, viewSig])
  useEffect(() => {
    const onScroll = () => {
      try {
        sessionStorage.setItem(HOME_SCROLL_KEY, JSON.stringify({ sig: viewSig, y: window.scrollY }))
      } catch {
        /* ignore storage failures */
      }
    }
    window.addEventListener('scroll', onScroll, { passive: true })
    return () => window.removeEventListener('scroll', onScroll)
  }, [viewSig])

  const activeLibs = libraries.filter((l) => selected.includes(l.id))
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

  if (isMixed && singleLib) {
    const cats = categories.data?.items ?? []
    return (
      <div>
        <div className="mb-5 flex flex-wrap items-end gap-x-3 gap-y-2">
          <div className="mr-auto min-w-0">
            <div className="text-[11px] font-medium uppercase tracking-[0.16em] text-dim">媒体库 · 分类</div>
            <h1 className="mt-1 text-2xl font-bold tracking-tight md:text-[30px]">{singleLib.name}</h1>
            <p className="mt-1 text-xs text-muted">按分类浏览电影与电视剧；电视剧已按剧集/季/集归组</p>
          </div>
          <Link
            to="/folders"
            search={{ library: singleLib.id, mode: 'folders' }}
            className="flex h-9 items-center gap-1.5 rounded-full border border-white/10 px-4 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
          >
            查看目录结构
          </Link>
        </div>
        {categories.isLoading ? (
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {Array.from({ length: 6 }).map((_, i) => (
              <div key={i} className="h-36 animate-pulse rounded-2xl bg-surface" />
            ))}
          </div>
        ) : categories.error ? (
          <div className="rounded-xl border border-red-500/20 bg-surface p-4 text-sm text-red-400">
            加载分类失败：{(categories.error as Error).message}
          </div>
        ) : cats.length === 0 ? (
          <div className="rounded-xl border border-dashed border-white/10 p-6 text-sm text-muted">
            这个库下面还没有按文件夹分类的内容。
          </div>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {cats.map((c) => (
              <Link
                key={c.path}
                to="/folders"
                search={{ library: singleLib.id, category: c.path }}
                className="group relative flex min-h-[148px] flex-col justify-between overflow-hidden rounded-2xl border border-white/[0.06] bg-surface p-4 transition-colors hover:border-white/20 hover:bg-surface2"
              >
                {c.poster ? (
                  <>
                    <img
                      src={c.poster + '?w=480'}
                      alt=""
                      className="absolute inset-0 h-full w-full object-cover opacity-25 transition-transform duration-300 group-hover:scale-[1.03]" loading="lazy" decoding="async" />
                    <div className="absolute inset-0 bg-gradient-to-t from-bg via-bg/70 to-transparent" />
                  </>
                ) : null}
                <div className="relative flex items-center justify-between">
                  <span className="rounded-md bg-white/[0.08] px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-fg/80">
                    {c.kind === 'series' ? '电视剧' : c.kind === 'mixed' ? '混合' : '电影'}
                  </span>
                  {c.kind === 'series' ? (
                    <Tv className="h-4.5 w-4.5 text-muted" />
                  ) : (
                    <Film className="h-4.5 w-4.5 text-muted" />
                  )}
                </div>
                <div className="relative mt-8">
                  <div className="text-xl font-bold tracking-tight text-fg">{c.label}</div>
                  <div className="mt-1 text-xs text-muted">
                    {c.kind === 'series'
                      ? `${c.work_count} 部剧集 · ${c.episode_count ?? 0} 集`
                      : c.kind === 'mixed'
                        ? `${c.series_count ?? 0} 部剧集 · ${c.episode_count ?? 0} 集 + ${c.movie_count ?? 0} 部电影`
                        : `${c.work_count} 部影片`}
                  </div>
                </div>
              </Link>
            ))}
          </div>
        )}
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
      </div>
    )
  }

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
                  <span className="rounded bg-white/10 px-2 py-0.5 text-fg">{randomMode ? '随机推荐' : '最近入库'}</span>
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
                    <span
                      className="flex cursor-help items-center gap-1 text-amber-400"
                      title={`${ratingSourceLabel(hero.critic_rating_source)} · ${hero.critic_rating.toFixed(1)} / ${ratingScale(hero.critic_rating_source)}`}
                    >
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
                  <Link
                    to="/work/$workId"
                    params={{ workId: String(featured.id) }}
                    className="flex h-11 items-center gap-2 rounded-full bg-white px-6 text-sm font-semibold text-bg transition-colors hover:bg-white/90"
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
          <div className="mt-1.5 text-xl font-bold md:text-2xl">{libsLoading ? '—' : activeLibs.length}{filtered ? <span className="text-sm font-normal text-muted"> / {libraries.length}</span> : null}</div>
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
          hint={
            recent.data
              ? randomMode
                ? `共 ${fmtCount(recent.data.total)} 部 · 随机展示 ${recent.data.items.length} 部`
                : `共 ${fmtCount(recent.data.total)} 部`
              : undefined
          }
          action={
            randomMode ? (
              <button
                type="button"
                onClick={() => setSeed(nextHomeSeed())}
                disabled={recent.isFetching}
                className="flex h-8 items-center gap-1.5 rounded-full border border-white/10 bg-surface px-3.5 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg disabled:opacity-60"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${recent.isFetching ? 'animate-spin' : ''}`} />
                刷新
              </button>
            ) : undefined
          }
        >
          {randomMode ? '影片' : '最近添加'}
        </SectionTitle>
        {recent.isLoading ? <PosterGridSkeleton count={12} /> : <PosterGrid works={recent.data?.items ?? []} />}
      </section>
    </div>
  )
}
