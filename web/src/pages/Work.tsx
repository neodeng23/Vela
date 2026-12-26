import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ChevronLeft, ChevronRight, Folder, FolderPlus, History, Loader2, Play, Search as SearchIcon, Star, Trash2, X } from 'lucide-react'
import { api, fmtDuration, type Library, type ScrapeCandidate, type ScrapePreview, type ScrapeSource, type WorkDetail, type WorkFile, type WorkList } from '../api'
import { EmptyState, PosterGrid, PosterGridSkeleton, SectionTitle } from '../components'
import PlayerPanel from './Player'
import { Modal } from '../Modal'
import { fmtBytes } from '../format'
import { useLibraryFilter } from '../libraryFilter'
import { resolvePlaybackResumePosition } from '../resume'

const KIND_LABELS: Record<string, string> = { movie: '电影', series: '剧集', episode: '单集' }

export default function SearchPage() {
  const initial = new URLSearchParams(window.location.search).get('q') ?? ''
  const [q, setQ] = useState(initial)
  const [query, setQuery] = useState(initial.trim())
  const { selected, filtered, selectedParam, libraries } = useLibraryFilter()
  const list = useQuery({
    queryKey: ['works', 'search', query, selectedParam],
    enabled: query !== '',
    queryFn: () =>
      api<WorkList>(
        '/api/works?q=' +
          encodeURIComponent(query) +
          '&limit=120' +
          (selectedParam ? '&library=' + encodeURIComponent(selectedParam) : ''),
      ),
  })
  const submit = (value: string) => {
    const next = value.trim()
    setQuery(next)
    const url = next ? `/search?q=${encodeURIComponent(next)}` : '/search'
    window.history.replaceState(null, '', url)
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
          <SectionTitle hint={`共 ${list.data?.total ?? 0} 个结果`}>「{query}」的搜索结果</SectionTitle>
          <PosterGrid works={list.data?.items ?? []} />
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
  const [fileModal, setFileModal] = useState<{ kind: 'rename' | 'move' | 'delete'; file: WorkFile } | null>(null)
  const [editing, setEditing] = useState(false)
  const [playerFileId, setPlayerFileId] = useState<number>(() => Number(new URLSearchParams(window.location.search).get('file') || 0))
  const [playing, setPlaying] = useState<boolean>(() => new URLSearchParams(window.location.search).get('play') === '1')
  const qc = useQueryClient()
  const hasVideoForScroll = (detail.data?.files ?? []).some((f) => f.file_kind === 'video' && f.valid)

  useEffect(() => {
    if (!playing || !hasVideoForScroll) return
    const t = window.setTimeout(() => {
      document.getElementById('work-player')?.scrollIntoView({ behavior: 'auto', block: 'nearest' })
    }, 100)
    return () => window.clearTimeout(t)
  }, [playing, playerFileId, hasVideoForScroll])

  if (detail.isLoading) return <div className="py-8 text-sm text-muted">加载中…</div>
  if (detail.error) return <div className="py-8 text-sm text-red-400">加载失败：{String(detail.error)}</div>
  const w = detail.data!
  const coverShape = w.cover_shape === 'landscape' ? 'landscape' : 'portrait'
  const coverFrame = coverShape === 'landscape' ? 'w-full max-w-[28rem] shrink-0 md:w-[26rem]' : 'w-32 shrink-0 md:w-48'
  const poster = w.images?.find((i) => i.kind === 'poster')
  const persons = (w.persons ?? []).filter((p, i, arr) => arr.findIndex((x) => x.person_id === p.person_id) === i)
  const videos = files.filter((f) => f.file_kind === 'video')
  const resumePosition = w.progress && !w.progress.finished
    ? resolvePlaybackResumePosition(
        w.progress.position_sec,
        w.progress.duration_sec || w.duration_sec || 0,
      )
    : null
  const setPlayerUrl = (play: boolean, fileId?: number) => {
    const q = play ? `?play=1${fileId ? `&file=${fileId}` : ''}` : ''
    window.history.replaceState(null, '', `/work/${w.id}${q}`)
  }
  const openPlayer = (fileId?: number) => {
    setEditing(false)
    setPlayerFileId(fileId || videos[0]?.id || 0)
    setPlaying(true)
    setPlayerUrl(true, fileId || videos[0]?.id || 0)
  }
  const closePlayer = () => {
    setPlaying(false)
    setPlayerUrl(false)
  }
  const goBack = () => {
    if (window.history.length > 1) window.history.back()
    else window.location.href = '/'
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
            <span>{w.library_name}</span>
          </>
        ) : null}
        {w.category_path && w.library_id ? (
          <>
            <ChevronRight className="h-3 w-3 text-dim" />
            <Link
              to="/category/$libraryId/$categoryPath"
              params={{ libraryId: String(w.library_id), categoryPath: w.category_path }}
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
            <button
              type="button"
              onClick={closePlayer}
              className="flex h-9 items-center gap-1.5 rounded-full border border-white/15 px-3.5 text-xs text-muted transition-colors hover:text-fg"
            >
              <X className="h-3.5 w-3.5" /> 收起播放器
            </button>
          </div>
          <PlayerPanel workId={String(w.id)} initialFileId={playerFileId} />
        </section>
      ) : null}
      <div className="relative overflow-hidden rounded-2xl border border-white/[0.06] bg-surface">
        {(w.images?.find((i) => i.kind === 'backdrop') ?? poster) ? (
          <div className="absolute inset-0" aria-hidden>
            <img
              src={`/image/${(w.images?.find((i) => i.kind === 'backdrop') ?? poster)!.id}?w=1280`}
              alt=""
              className="h-full w-full object-cover opacity-30"
              loading="eager"
              decoding="async"
            />
            <div className="absolute inset-0 bg-gradient-to-t from-bg via-bg/75 to-bg/20" />
          </div>
        ) : null}
        <div className="relative flex flex-col gap-5 p-4 md:flex-row md:gap-7 md:p-7">
          <div className={coverFrame}>
            {poster ? (
              <img
                src={`/image/${poster.id}?w=800`}
                alt={w.title}
                data-shape={coverShape}
                className="poster-cover rounded-md"
              />
            ) : (
              <div
                data-shape={coverShape}
                className="poster-cover flex items-center justify-center rounded-md bg-surface p-2 text-center text-xs text-muted"
              >
                {w.title}
              </div>
            )}
          </div>
          <div className="min-w-0 flex-1">
            <div className="mb-2 flex flex-wrap items-center gap-2 text-[11px] font-medium uppercase tracking-[0.14em] text-fg/60">
              {w.kind && w.kind !== 'jav' ? <span className="rounded bg-white/10 px-2 py-0.5 text-fg">{KIND_LABELS[w.kind] ?? w.kind}</span> : null}
              {w.jav_number ? <span className="font-mono tracking-normal">{w.jav_number}</span> : null}
              {w.region_label ? <span>{w.region_label}</span> : null}
            </div>
            <h1 className="text-2xl font-bold leading-tight tracking-tight md:text-[34px]">
              {w.kind === 'episode' && w.series_title ? `${w.series_title} · ${w.title}` : w.title}
            </h1>
            {w.original_title ? <div className="mt-1 text-sm text-muted">{w.original_title}</div> : null}
            <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted">
              {w.release_date ? <span>{w.release_date}</span> : w.year ? <span>{w.year}</span> : null}
              {w.critic_rating ? (
                <span className="flex items-center gap-1 text-amber-400"><Star className="h-3.5 w-3.5 fill-current" /> {w.critic_rating.toFixed(1)}</span>
              ) : null}
              {w.duration_sec ? <span>{fmtDuration(w.duration_sec)}</span> : null}
              {w.maker ? <span>{w.maker}</span> : null}
              {w.series_name ? <span>{w.series_name}</span> : null}
              {w.director ? <span>导演 {w.director}</span> : null}
            </div>
            {w.synopsis ? <p className="mt-3 line-clamp-4 max-w-3xl text-sm leading-relaxed text-muted">{w.synopsis}</p> : null}
            {videos.length > 0 ? (
              <div className="mt-3 space-y-0.5 text-xs leading-relaxed text-dim">
                {videos.map((f) => {
                  const libName = f.library_name || w.library_name
                  return (
                    <div key={f.id} className="break-all">
                      <span className="mr-1.5">实际路径</span>
                      <span className="text-muted">{libName ? `${libName} / ` : ''}{f.relative_path}</span>
                    </div>
                  )
                })}
              </div>
            ) : null}
            <div className="mt-4 flex flex-wrap items-center gap-2.5">
              {videos.length > 0 ? (
                <button
                  type="button"
                  onClick={() => openPlayer(videos[0].id)}
                  className="flex h-10 items-center gap-2 rounded-full bg-white px-5 text-sm font-semibold text-bg transition-colors hover:bg-white/90"
                >
                  {resumePosition != null ? (
                    <>
                      <History className="h-4 w-4" /> 继续播放
                    </>
                  ) : (
                    <>
                      <Play className="h-4 w-4 fill-current" /> 播放
                    </>
                  )}
                </button>
              ) : null}
              <button
                type="button"
                onClick={() => setEditing((v) => !v)}
                className="flex h-10 items-center gap-1.5 rounded-full border border-white/15 bg-white/[0.06] px-4 text-sm text-fg transition-colors hover:bg-white/10"
              >
                {editing ? '取消编辑' : '编辑字段'}
              </button>
            </div>
            <UserDims work={w} onChanged={() => qc.invalidateQueries({ queryKey: ['work', String(w.id)] })} />
            {w.kind === 'jav' || (w.tags && w.tags.length > 0) ? (
              <div className="mt-4 flex flex-wrap items-center gap-1.5">
                <span className="mr-1 text-[11px] text-dim">标签</span>
                {w.kind === 'jav' ? (
                  <DecrackToggle work={w} onChanged={() => qc.invalidateQueries({ queryKey: ['work', String(w.id)] })} />
                ) : null}
                {(w.tags ?? [])
                  .filter((t) => t.name !== DECRACK_TAG)
                  .map((t) => (
                    <Link key={t.id} to="/tag/$id" params={{ id: String(t.id) }} className="rounded-full bg-white/[0.06] px-2.5 py-1 text-xs text-muted hover:text-fg">
                      {t.name}
                    </Link>
                  ))}
              </div>
            ) : null}
            {persons.length > 0 ? (
              <div className="mt-3 flex flex-wrap items-center gap-2">
                <span className="mr-1 text-xs text-dim">演员</span>
                {persons.map((p) => (
                  <Link
                    key={p.person_id + p.role}
                    to="/person/$id"
                    params={{ id: String(p.person_id) }}
                    className="flex items-center gap-2 rounded-full bg-white/[0.06] py-1 pl-1 pr-3.5 text-sm text-muted transition-colors hover:bg-white/[0.1] hover:text-fg"
                  >
                    {p.image_id ? (
                      <img
                        src={`/image/${p.image_id}?w=96`}
                        alt=""
                        className="h-11 w-11 rounded-full object-cover"
                        loading="lazy"
                        decoding="async"
                      />
                    ) : (
                      <span className="flex h-11 w-11 items-center justify-center rounded-full bg-white/10 text-xs text-dim">
                        {p.name.slice(0, 1)}
                      </span>
                    )}
                    {p.name}
                  </Link>
                ))}
              </div>
            ) : null}
          </div>
        </div>
      </div>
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

      <SectionTitle hint="选择投影、查看文件操作或播放">媒体源（{files.length}）</SectionTitle>
      <div className="overflow-hidden rounded-xl border border-white/[0.06]">
        {files.map((f) => (
          <div key={f.id} className="border-b border-white/5 last:border-0">
            <div className="flex flex-wrap items-center gap-2 bg-surface px-3 py-2.5">
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm">{f.file_name}</div>
                <div
                  className="truncate text-xs text-muted"
                  title={`${f.library_name || w.library_name || ''} / ${f.relative_path}`}
                >
                  实际路径：{(f.library_name || w.library_name) ? `${f.library_name || w.library_name} / ` : ''}{f.relative_path} · {fmtBytes(f.size_bytes)}
                </div>
              </div>
              <select
                value={f.projection || 'flat'}
                onChange={async (e) => {
                  try {
                    await api(`/api/files/${f.id}/projection`, {
                      method: 'PATCH',
                      body: JSON.stringify({ projection: e.target.value }),
                    })
                    qc.invalidateQueries({ queryKey: ['work', workId] })
                  } catch (err) {
                    alert(String(err))
                  }
                }}
                title="VR 投影"
                className="h-7 rounded border border-white/10 bg-bg px-1.5 text-xs text-muted"
              >
                <option value="flat">平面</option>
                <option value="equirect180">球面 180</option>
                <option value="equirect360">球面 360</option>
                <option value="stereo_sbs">3D 左右</option>
                <option value="stereo_tb">3D 上下</option>
              </select>
              {f.file_kind === 'video' ? (
                <button
                  type="button"
                  onClick={() => openPlayer(f.id)}
                  className="rounded-full bg-accent px-4 py-1.5 text-xs font-medium text-white"
                >
                  播放
                </button>
              ) : null}
              <button
                type="button"
                onClick={() => setFileModal({ kind: 'rename', file: f })}
                className="rounded-full border border-white/15 px-3 py-1.5 text-xs text-muted hover:text-fg"
              >
                改名
              </button>
              <button
                type="button"
                onClick={() => setFileModal({ kind: 'move', file: f })}
                className="rounded-full border border-white/15 px-3 py-1.5 text-xs text-muted hover:text-fg"
              >
                移动到
              </button>
              <button
                type="button"
                onClick={() => setFileModal({ kind: 'delete', file: f })}
                className="rounded-full border border-red-500/30 px-3 py-1.5 text-xs text-red-400 hover:border-red-400/60"
              >
                删除
              </button>
            </div>
          </div>
        ))}
      </div>

      <ScrapeBox workId={w.id} kind={w.kind} title={w.title} records={w.scrape_records ?? []} />

      {fileModal?.kind === 'rename' ? (
        <RenameFileDialog
          file={fileModal.file}
          onClose={() => setFileModal(null)}
          onDone={() => {
            setFileModal(null)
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
          onDone={() => {
            setFileModal(null)
            qc.invalidateQueries({ queryKey: ['work', workId] })
            qc.invalidateQueries({ queryKey: ['works'] })
            qc.invalidateQueries({ queryKey: ['libraries'] })
          }}
        />
      ) : null}
    </div>
  )
}

function WorkEditForm({ work, onDone }: { work: WorkDetail; onDone: () => void }) {
  const [form, setForm] = useState({
    title: work.title ?? '',
    original_title: work.original_title ?? '',
    year: work.year ? String(work.year) : '',
    release_date: work.release_date ?? '',
    synopsis: work.synopsis ?? '',
    jav_number: work.jav_number ?? '',
    maker: work.maker ?? '',
    label: work.label ?? '',
    director: work.director ?? '',
    series_name: work.series_name ?? '',
    release_family: work.release_family ?? '',
    critic_rating: work.critic_rating ? String(work.critic_rating) : '',
  })
  const initial = useRef(form)
  const [msg, setMsg] = useState('')
  const [saving, setSaving] = useState(false)
  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>) =>
    setForm((f) => ({ ...f, [k]: e.target.value }))
  const save = async () => {
    const body: Record<string, unknown> = {}
    for (const k of Object.keys(form) as (keyof typeof form)[]) {
      if (form[k] === initial.current[k]) continue
      if (k === 'year') body[k] = form.year ? Number(form.year) : 0
      else if (k === 'critic_rating') body[k] = form.critic_rating ? Number(form.critic_rating) : 0
      else body[k] = form[k]
    }
    if (Object.keys(body).length === 0) {
      setMsg('没有改动')
      return
    }
    setSaving(true)
    setMsg('')
    try {
      await api(`/api/works/${work.id}`, { method: 'PATCH', body: JSON.stringify(body) })
      onDone()
    } catch (e) {
      setMsg((e as Error).message)
    } finally {
      setSaving(false)
    }
  }
  const inputCls = 'h-8 w-full rounded border border-white/10 bg-bg px-2 text-sm'
  const labelCls = 'text-xs text-muted'
  return (
    <div className="mt-3 rounded-lg border border-white/10 bg-bg/60 p-3">
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="space-y-1"><div className={labelCls}>标题</div><input className={inputCls} value={form.title} onChange={set('title')} /></label>
        <label className="space-y-1"><div className={labelCls}>原名</div><input className={inputCls} value={form.original_title} onChange={set('original_title')} /></label>
        <label className="space-y-1"><div className={labelCls}>番号</div><input className={inputCls} value={form.jav_number} onChange={set('jav_number')} /></label>
        <label className="space-y-1"><div className={labelCls}>年份</div><input className={inputCls} value={form.year} onChange={set('year')} inputMode="numeric" /></label>
        <label className="space-y-1"><div className={labelCls}>发行日期（YYYY-MM-DD）</div><input className={inputCls} value={form.release_date} onChange={set('release_date')} /></label>
        <label className="space-y-1"><div className={labelCls}>评分（0-10）</div><input className={inputCls} value={form.critic_rating} onChange={set('critic_rating')} inputMode="decimal" /></label>
        <label className="space-y-1"><div className={labelCls}>制作商</div><input className={inputCls} value={form.maker} onChange={set('maker')} /></label>
        <label className="space-y-1"><div className={labelCls}>厂牌</div><input className={inputCls} value={form.label} onChange={set('label')} /></label>
        <label className="space-y-1"><div className={labelCls}>导演</div><input className={inputCls} value={form.director} onChange={set('director')} /></label>
        <label className="space-y-1"><div className={labelCls}>系列</div><input className={inputCls} value={form.series_name} onChange={set('series_name')} /></label>
        <label className="space-y-1">
          <div className={labelCls}>分类 family</div>
          <select className={inputCls} value={form.release_family} onChange={set('release_family')}>
            <option value="">未设置</option>
            <option value="censored">有码</option>
            <option value="amateur">素人</option>
            <option value="uncensored">无码</option>
            <option value="fc2">FC2</option>
            <option value="western">欧美</option>
          </select>
        </label>
        <label className="space-y-1 sm:col-span-2">
          <div className={labelCls}>简介</div>
          <textarea rows={3} className="w-full rounded border border-white/10 bg-bg px-2 py-1.5 text-sm" value={form.synopsis} onChange={set('synopsis')} />
        </label>
      </div>
      <div className="mt-3 flex items-center gap-3">
        <button onClick={save} disabled={saving} className="rounded-full bg-accent px-4 py-1.5 text-xs font-medium text-white disabled:opacity-40">
          {saving ? '保存中…' : '保存字段'}
        </button>
        <span className="text-xs text-muted">修改过的字段会标记为用户所有，刮削不会覆盖</span>
        {msg ? <span className="text-xs text-red-400">{msg}</span> : null}
      </div>
    </div>
  )
}

const FIELD_LABELS: Record<string, string> = {
  title: '标题',
  original_title: '原名',
  release_date: '发行日期',
  end_date: '结束日期',
  duration_sec: '时长',
  synopsis: '简介',
  critic_rating: '评分',
  tagline: '宣传语',
  official_rating: '分级',
  homepage_url: '官网',
  status: '状态',
  maker: '制作商',
  label: '厂牌',
  director: '导演',
  series_name: '系列',
  genres: '类型',
  production_companies: '制作公司',
  production_countries: '产地',
  actors: '演员',
  tags: '标签',
  cover: '封面',
  imdb_id: 'IMDb',
  tmdb_id: 'TMDB',
  external_ids: '外部 ID',
}

function fmtPreviewValue(v: unknown): string {
  if (v === null || v === undefined || v === '') return '（空）'
  if (Array.isArray(v)) return v.length ? v.map((x) => (typeof x === 'object' ? JSON.stringify(x) : String(x))).join('、') : '（空）'
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

function ScrapeBox({
  workId,
  kind,
  title,
  records,
}: {
  workId: number
  kind: string
  title: string
  records: { source: string; status: string; scraped_at: string }[]
}) {
  const [url, setUrl] = useState('')
  const [source, setSource] = useState('')
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState('')
  const [preview, setPreview] = useState<ScrapePreview | null>(null)
  const [checked, setChecked] = useState<Record<string, boolean>>({})
  const [manualOpen, setManualOpen] = useState(false)
  const isFilm = kind === 'movie' || kind === 'series'
  const sources = useQuery({
    queryKey: ['scrape-sources'],
    queryFn: () => api<{ items: ScrapeSource[] }>('/api/scrape/sources'),
  })
  const run = async (useUrl: boolean) => {
    setMsg('刮削中…')
    setBusy('apply')
    try {
      const res = await api<{ status: string; fields?: string[] }>(`/api/works/${workId}/scrape`, {
        method: 'POST',
        body: JSON.stringify(useUrl && url ? { url } : {}),
      })
      setMsg(`完成：${res.status}`)
      setTimeout(() => window.location.reload(), 400)
    } catch (e) {
      setMsg('失败：' + (e as Error).message)
    } finally {
      setBusy('')
    }
  }
  const doPreview = async () => {
    setMsg('预览中…')
    setBusy('preview')
    try {
      const p = await api<ScrapePreview>(`/api/works/${workId}/scrape/preview`, {
        method: 'POST',
        body: JSON.stringify({ source: source || undefined, url: url.trim() || undefined }),
      })
      setPreview(p)
      const init: Record<string, boolean> = {}
      for (const f of p.fields) if (f.changed) init[f.key] = true
      setChecked(init)
      setMsg(p.status === 'ok' ? `预览完成：${p.fields.length} 个字段` : p.message || `预览状态：${p.status}`)
    } catch (e) {
      setMsg('预览失败：' + (e as Error).message)
    } finally {
      setBusy('')
    }
  }
  const applyPreview = async () => {
    if (!preview?.token) return
    const fields = preview.fields.filter((f) => checked[f.key]).map((f) => f.key)
    if (!fields.length) {
      setMsg('至少勾选一个字段')
      return
    }
    setBusy('apply')
    setMsg('应用中…')
    try {
      const res = await api<{ status: string; fields?: string[] }>(`/api/works/${workId}/scrape/apply`, {
        method: 'POST',
        body: JSON.stringify({ token: preview.token, fields }),
      })
      setMsg(`已应用 ${res.fields?.length ?? fields.length} 个字段`)
      setTimeout(() => window.location.reload(), 400)
    } catch (e) {
      setMsg('应用失败：' + (e as Error).message)
    } finally {
      setBusy('')
    }
  }
  const toggle = (key: string) => setChecked((c) => ({ ...c, [key]: !c[key] }))

  return (
    <div className="mt-6 rounded-lg border border-white/5 bg-surface p-3 text-xs">
      <div className="mb-2 flex flex-wrap items-center gap-2">
        <span className="text-muted">刮削记录</span>
        {records.map((r) => (
          <span key={r.source} className="rounded bg-surface2 px-2 py-0.5 text-muted">
            {r.source}: {r.status}
          </span>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {isFilm ? (
          <button
            onClick={() => setManualOpen(true)}
            disabled={busy !== ''}
            className="rounded-full bg-accent px-3 py-1.5 font-medium text-white disabled:opacity-40"
          >
            按名称手动刮削…
          </button>
        ) : null}
        <select
          value={source}
          onChange={(e) => setSource(e.target.value)}
          className="h-8 rounded border border-white/10 bg-bg px-2 text-sm"
          title="指定来源（留空按类型路由）"
        >
          <option value="">自动路由</option>
          {(sources.data?.items ?? []).map((s) => (
            <option key={s.name} value={s.name}>
              {s.name}
            </option>
          ))}
        </select>
        <input
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          placeholder="JavDB / JavBus 作品页 URL（可选）"
          className="h-8 min-w-0 flex-1 rounded border border-white/10 bg-bg px-2 text-sm"
        />
        <button onClick={doPreview} disabled={busy !== ''} className="rounded-full bg-accent px-3 py-1.5 font-medium text-white disabled:opacity-40">
          {busy === 'preview' ? '预览中…' : '预览字段'}
        </button>
        <button onClick={() => run(true)} disabled={!url || busy !== ''} className="rounded-full border border-white/15 px-3 py-1.5 disabled:opacity-40">
          链接刮削
        </button>
        <button onClick={() => run(false)} disabled={busy !== ''} className="rounded-full border border-white/15 px-3 py-1.5 disabled:opacity-40">
          重新刮削
        </button>
        {msg ? <span className="text-muted">{msg}</span> : null}
      </div>

      {preview ? (
        <div className="mt-3 rounded border border-white/10 bg-bg/60 p-3">
          <div className="mb-2 flex flex-wrap items-center gap-2">
            <span className="font-medium">手动刮削预览</span>
            {preview.sources.map((s) => (
              <span key={s.source} className="rounded bg-surface2 px-2 py-0.5 text-muted" title={s.error || ''}>
                {s.source}: {s.status}
              </span>
            ))}
            {preview.token ? (
              <>
                <button
                  onClick={() => setChecked(Object.fromEntries(preview.fields.map((f) => [f.key, f.changed])))}
                  className="rounded-full border border-white/15 px-2.5 py-1 text-[11px] text-muted hover:text-fg"
                >
                  只勾变更
                </button>
                <button
                  onClick={() => setChecked(Object.fromEntries(preview.fields.map((f) => [f.key, true])))}
                  className="rounded-full border border-white/15 px-2.5 py-1 text-[11px] text-muted hover:text-fg"
                >
                  全选
                </button>
                <button
                  onClick={applyPreview}
                  disabled={busy !== ''}
                  className="ml-auto rounded-full bg-accent px-3 py-1.5 font-medium text-white disabled:opacity-40"
                >
                  {busy === 'apply' ? '应用中…' : `应用勾选（${preview.fields.filter((f) => checked[f.key]).length}）`}
                </button>
              </>
            ) : null}
          </div>
          {preview.fields.length === 0 ? (
            <div className="text-muted">{preview.message || '没有可预览的字段'}</div>
          ) : (
            <div className="max-h-80 space-y-1 overflow-auto">
              {preview.fields.map((f) => (
                <label key={f.key} className="flex cursor-pointer items-start gap-2 rounded px-1.5 py-1 hover:bg-surface/60">
                  <input
                    type="checkbox"
                    checked={!!checked[f.key]}
                    onChange={() => toggle(f.key)}
                    className="mt-0.5 h-3.5 w-3.5 accent-[var(--color-accent)]"
                  />
                  <span className="w-16 shrink-0 text-muted">{FIELD_LABELS[f.key] || f.key}</span>
                  <span className="min-w-0 flex-1 truncate text-dim line-through decoration-white/20" title={fmtPreviewValue(f.current)}>
                    {fmtPreviewValue(f.current)}
                  </span>
                  <span className="shrink-0">→</span>
                  <span className={`min-w-0 flex-1 truncate ${f.changed ? 'text-fg' : 'text-muted'}`} title={fmtPreviewValue(f.proposed)}>
                    {fmtPreviewValue(f.proposed)}
                  </span>
                </label>
              ))}
            </div>
          )}
        </div>
      ) : null}
      {manualOpen ? (
        <ManualScrapeDialog
          workId={workId}
          kind={kind}
          initialQuery={title}
          onClose={() => setManualOpen(false)}
          onDone={() => window.location.reload()}
        />
      ) : null}
    </div>
  )
}

function ManualScrapeDialog({
  workId,
  kind,
  initialQuery,
  onClose,
  onDone,
}: {
  workId: number
  kind: string
  initialQuery: string
  onClose: () => void
  onDone: () => void
}) {
  const [query, setQuery] = useState(initialQuery.trim())
  const [items, setItems] = useState<ScrapeCandidate[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [picking, setPicking] = useState('')
  const [msg, setMsg] = useState('')
  const search = async () => {
    const q = query.trim()
    if (!q) {
      setMsg('请输入片名或剧名')
      return
    }
    setBusy(true)
    setMsg('搜索中…')
    setItems(null)
    try {
      const res = await api<{ items: ScrapeCandidate[]; sources: { source: string; status: string; error?: string }[] }>(
        `/api/works/${workId}/scrape/search`,
        { method: 'POST', body: JSON.stringify({ query: q }) },
      )
      const list = res.items ?? []
      setItems(list)
      if (list.length > 0) {
        setMsg(`找到 ${list.length} 个候选，点击选择`)
      } else {
        const failed = (res.sources ?? []).filter((s) => s.status !== 'ok')
        setMsg(
          failed.length > 0
            ? `没有结果（${failed.map((s) => `${s.source}: ${s.status}${s.error ? ` · ${s.error}` : ''}`).join('；')}）`
            : '没有找到匹配的结果',
        )
      }
    } catch (e) {
      setMsg('搜索失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const pick = async (c: ScrapeCandidate) => {
    const key = c.source + ':' + c.id
    setPicking(key)
    setMsg('刮削中…')
    try {
      await api(`/api/works/${workId}/scrape/candidate`, {
        method: 'POST',
        body: JSON.stringify({ source: c.source, id: c.id }),
      })
      onDone()
    } catch (e) {
      setMsg('刮削失败：' + (e as Error).message)
      setPicking('')
    }
  }
  return (
    <Modal
      open
      title={kind === 'series' ? '手动刮削剧集' : '手动刮削电影'}
      subtitle="输入剧名 / 片名搜索，选一个匹配的条目"
      onClose={onClose}
      widthClass="max-w-xl"
    >
      <form
        onSubmit={(e) => {
          e.preventDefault()
          search()
        }}
        className="flex items-center gap-2"
      >
        <input
          autoFocus
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="片名 / 剧名"
          className="h-10 min-w-0 flex-1 rounded-lg border border-white/10 bg-bg px-3 text-sm outline-none focus:border-white/30"
        />
        <button type="submit" disabled={busy} className="h-10 shrink-0 rounded-full bg-accent px-5 text-sm font-medium text-white disabled:opacity-40">
          {busy ? '搜索中…' : '搜索'}
        </button>
      </form>
      {msg ? <div className="mt-2 text-xs text-muted">{msg}</div> : null}
      {items && items.length > 0 ? (
        <div className="mt-3 space-y-1.5">
          {items.map((c) => {
            const key = c.source + ':' + c.id
            return (
              <button
                key={key}
                type="button"
                disabled={picking !== ''}
                onClick={() => pick(c)}
                className="flex w-full items-start gap-3 rounded-lg border border-white/[0.06] bg-bg/60 p-2 text-left transition-colors hover:border-white/20 hover:bg-surface2 disabled:opacity-50"
              >
                {c.poster_url ? (
                  <img src={c.poster_url} alt="" loading="lazy" className="h-[68px] w-12 shrink-0 rounded object-cover" />
                ) : (
                  <div className="h-[68px] w-12 shrink-0 rounded bg-surface2" />
                )}
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate text-sm font-medium">{c.title}</span>
                    {c.year ? <span className="shrink-0 text-xs text-muted">{c.year}</span> : null}
                    <span className="ml-auto shrink-0 rounded bg-surface2 px-1.5 py-0.5 text-[10px] text-muted">{c.source}</span>
                  </div>
                  {c.overview ? <div className="mt-0.5 line-clamp-2 text-xs leading-snug text-muted">{c.overview}</div> : null}
                </div>
                {picking === key ? <Loader2 className="mt-1 h-4 w-4 shrink-0 animate-spin" /> : null}
              </button>
            )
          })}
        </div>
      ) : null}
    </Modal>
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


function RenameFileDialog({
  file,
  onClose,
  onDone,
}: {
  file: WorkFile
  onClose: () => void
  onDone: () => void
}) {
  const [name, setName] = useState(file.file_name)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErr('')
    const next = name.trim()
    if (!next) {
      setErr('文件名不能为空')
      return
    }
    setBusy(true)
    try {
      await api(`/api/files/${file.id}/rename`, {
        method: 'POST',
        body: JSON.stringify({ name: next }),
      })
      onDone()
    } catch (e2) {
      setErr((e2 as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      open
      title="重命名媒体文件"
      subtitle={`${file.relative_path} · 扩展名不可修改`}
      onClose={onClose}
      widthClass="max-w-md"
    >
      <form onSubmit={submit} className="space-y-4">
        <label className="block text-xs text-muted">
          文件名
          <input
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="mt-1.5 h-10 w-full rounded-lg border border-white/10 bg-bg px-3 text-sm outline-none focus:border-white/30"
          />
        </label>
        {err ? <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] px-3 py-2 text-xs text-red-300">{err}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className="h-9 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg">
            取消
          </button>
          <button
            type="submit"
            disabled={busy || name.trim() === file.file_name}
            className="h-9 rounded-full bg-accent px-5 text-xs font-medium text-white disabled:opacity-40"
          >
            {busy ? '保存中…' : '确认改名'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

function DeleteFileDialog({
  file,
  onClose,
  onDone,
}: {
  file: WorkFile
  onClose: () => void
  onDone: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const submit = async () => {
    setBusy(true)
    setErr('')
    try {
      await api(`/api/files/${file.id}`, { method: 'DELETE' })
      onDone()
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open title="删除媒体文件" subtitle={file.relative_path} onClose={onClose} widthClass="max-w-md">
      <div className="space-y-4">
        <div className="flex items-start gap-3 rounded-lg border border-red-500/25 bg-red-500/[0.06] p-3 text-xs leading-relaxed text-red-200">
          <Trash2 className="mt-0.5 h-4 w-4 shrink-0" />
          <div>
            将删除「{file.file_name}」（{fmtBytes(file.size_bytes)}）。115 文件会进入回收站，本地文件直接删除且不可恢复；作品记录保留。
          </div>
        </div>
        {err ? <div className="text-xs text-red-300">{err}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className="h-9 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg">
            取消
          </button>
          <button
            type="button"
            onClick={submit}
            disabled={busy}
            className="h-9 rounded-full bg-red-600 px-5 text-xs font-medium text-white disabled:opacity-40"
          >
            {busy ? '删除中…' : '确认删除'}
          </button>
        </div>
      </div>
    </Modal>
  )
}

function MoveFileDialog({
  file,
  onClose,
  onDone,
}: {
  file: WorkFile
  onClose: () => void
  onDone: () => void
}) {
  const libs = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<{ items: Library[] }>('/api/libraries'),
  })
  const all = libs.data?.items ?? []
  const sourceLib = all.find((l) => l.id === file.library_id)
  const targets = sourceLib ? all.filter((l) => l.source === sourceLib.source) : all
  const [targetId, setTargetId] = useState<number>(file.library_id || 0)
  const target = all.find((l) => l.id === targetId)
  const is115 = target?.source === '115'
  const isLocal = target?.source === 'local'
  const [cidStack, setCidStack] = useState<{ cid: string; name: string }[]>([])
  const [path, setPath] = useState('')
  const [newName, setNewName] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    if (!target) return
    if (target.source === '115') {
      setCidStack(target.root_cid ? [{ cid: target.root_cid, name: target.name }] : [])
    } else {
      setCidStack([])
    }
    setPath('')
    setNewName('')
    setErr('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [targetId, target?.root_cid, target?.source])

  const currentCid = cidStack.length ? cidStack[cidStack.length - 1].cid : ''
  const browse115 = useQuery({
    queryKey: ['browse115', currentCid],
    enabled: is115 && currentCid !== '',
    retry: false,
    queryFn: () =>
      api<{ cid: string; dirs: { id: string; name: string }[] }>(
        `/api/115/browse?cid=${encodeURIComponent(currentCid)}`,
      ),
  })
  const browseFs = useQuery({
    queryKey: ['browseFs', targetId, path],
    enabled: isLocal,
    retry: false,
    queryFn: () =>
      api<{ path: string; dirs: string[] }>(
        `/api/fs/browse?library_id=${targetId}&path=${encodeURIComponent(path)}`,
      ),
  })
  const dirs: { key: string; name: string }[] = is115
    ? (browse115.data?.dirs ?? []).map((d) => ({ key: d.id, name: d.name }))
    : (browseFs.data?.dirs ?? []).map((name) => ({ key: name, name }))
  const browseLoading = is115 ? browse115.isLoading || browse115.isFetching : browseFs.isLoading || browseFs.isFetching
  const browseErr = (is115 ? browse115.error : browseFs.error) as Error | null
  const pathParts = path.split('/').filter(Boolean)
  const crumbs = is115 ? cidStack : target ? [{ cid: '', name: target.name }, ...pathParts.map((p, i) => ({ cid: pathParts.slice(0, i + 1).join('/'), name: p }))] : []

  const enterDir = (name: string, key: string) => {
    if (is115) setCidStack((st) => [...st, { cid: key, name }])
    else setPath((p) => (p ? `${p}/${name}` : name))
  }
  const goCrumb = (index: number) => {
    if (is115) setCidStack((st) => st.slice(0, index + 1))
    else if (index === 0) setPath('')
    else setPath((crumbs[index]?.cid ?? ''))
  }
  const createFolder = async () => {
    const name = newName.trim()
    if (!name || !target) return
    setErr('')
    try {
      await api<{ id?: string; path?: string; name: string }>('/api/folders', {
        method: 'POST',
        body: JSON.stringify(
          is115
            ? { library_id: targetId, parent_cid: currentCid, name }
            : { library_id: targetId, parent_path: path, name },
        ),
      })
      setNewName('')
      if (is115) void browse115.refetch()
      else void browseFs.refetch()
    } catch (e) {
      setErr('新建文件夹失败：' + (e as Error).message)
    }
  }
  const submit = async () => {
    if (!target) {
      setErr('请选择目标媒体库')
      return
    }
    setBusy(true)
    setErr('')
    try {
      const body: Record<string, unknown> = { target_library_id: targetId }
      if (is115) {
        if (!currentCid) throw new Error('115 媒体库缺少 root_cid')
        body.target_cid = currentCid
      } else if (isLocal) {
        body.target_path = path
      }
      await api(`/api/files/${file.id}/move`, { method: 'POST', body: JSON.stringify(body) })
      onDone()
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      open
      title="移动媒体文件"
      subtitle={`${file.file_name} · ${fmtBytes(file.size_bytes)}`}
      onClose={onClose}
      widthClass="max-w-xl"
    >
      <div className="space-y-4">
        <label className="block text-xs text-muted">
          目标媒体库
          <select
            value={targetId}
            onChange={(e) => setTargetId(Number(e.target.value))}
            className="mt-1.5 h-10 w-full rounded-lg border border-white/10 bg-bg px-3 text-sm outline-none focus:border-white/30"
          >
            <option value={0}>选择目标媒体库…</option>
            {targets.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}（{l.source}）
              </option>
            ))}
          </select>
        </label>

        {target ? (
          <div className="rounded-xl border border-white/[0.08] bg-bg/70 p-3">
            <div className="mb-2 flex flex-wrap items-center gap-1 text-xs">
              {crumbs.map((c, i) => (
                <span key={`${c.cid}-${i}`} className="flex items-center gap-1">
                  {i > 0 ? <ChevronLeft className="h-3 w-3 -rotate-180 text-dim" /> : null}
                  <button
                    type="button"
                    onClick={() => goCrumb(i)}
                    className={`rounded px-1.5 py-0.5 hover:bg-white/[0.06] ${
                      i === crumbs.length - 1 ? 'font-medium text-fg' : 'text-muted'
                    }`}
                  >
                    {c.name}
                  </button>
                </span>
              ))}
              {is115 && !target.root_cid ? <span className="text-red-300">该库没有 root_cid</span> : null}
            </div>
            <div className="max-h-56 space-y-0.5 overflow-y-auto rounded-lg border border-white/[0.06] bg-surface p-1">
              {browseLoading ? (
                <div className="flex items-center gap-2 px-2 py-4 text-xs text-muted">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" /> 读取文件夹…
                </div>
              ) : browseErr ? (
                <div className="px-2 py-3 text-xs text-red-300">{browseErr.message}</div>
              ) : dirs.length === 0 ? (
                <div className="px-2 py-4 text-center text-xs text-dim">当前文件夹内没有子文件夹</div>
              ) : (
                dirs.map((d) => (
                  <button
                    key={d.key}
                    type="button"
                    onClick={() => enterDir(d.name, d.key)}
                    className="flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left text-[13px] text-muted hover:bg-white/[0.06] hover:text-fg"
                  >
                    <Folder className="h-4 w-4 shrink-0 text-amber-300/75" />
                    <span className="min-w-0 flex-1 truncate">{d.name}</span>
                  </button>
                ))
              )}
            </div>
            <div className="mt-2 flex items-center gap-2">
              <input
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder="新建子文件夹…"
                className="h-8 min-w-0 flex-1 rounded-lg border border-white/10 bg-surface px-2.5 text-xs outline-none focus:border-white/25"
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    void createFolder()
                  }
                }}
              />
              <button
                type="button"
                onClick={() => void createFolder()}
                disabled={!newName.trim()}
                className="flex h-8 shrink-0 items-center gap-1 rounded-full border border-white/15 px-3 text-xs text-muted hover:text-fg disabled:opacity-40"
              >
                <FolderPlus className="h-3.5 w-3.5" /> 新建
              </button>
            </div>
            <div className="mt-2 text-[11px] text-dim">
              目标位置：{crumbs.map((c) => c.name).join(' / ') || target.name}
            </div>
          </div>
        ) : null}

        {err ? <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] px-3 py-2 text-xs text-red-300">{err}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className="h-9 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg">
            取消
          </button>
          <button
            type="button"
            onClick={() => void submit()}
            disabled={busy || !target}
            className="h-9 rounded-full bg-accent px-5 text-xs font-medium text-white disabled:opacity-40"
          >
            {busy ? '移动中…' : '移动到此处'}
          </button>
        </div>
      </div>
    </Modal>
  )
}


function UserDims({ work, onChanged }: { work: WorkDetail; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  const patch = async (body: Record<string, unknown>) => {
    setBusy(true)
    setMsg('')
    try {
      await api(`/api/works/${work.id}`, { method: 'PATCH', body: JSON.stringify(body) })
      onChanged()
    } catch (e) {
      setMsg('保存失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const fav = !!work.is_favorite
  const watched = !!work.is_watched
  return (
    <div className="mt-3 flex flex-wrap items-center gap-2 text-xs text-muted">
      <button type="button" disabled={busy} onClick={() => patch({ is_favorite: !fav })}
        className={`h-8 rounded-full border px-3 transition-colors ${fav ? 'border-amber-400/50 bg-amber-400/10 text-amber-300' : 'border-white/10 hover:text-fg'}`}>
        {fav ? '★ 已收藏' : '☆ 收藏'}
      </button>
      <button type="button" disabled={busy} onClick={() => patch({ is_watched: !watched })}
        className={`h-8 rounded-full border px-3 transition-colors ${watched ? 'border-emerald-400/50 bg-emerald-400/10 text-emerald-300' : 'border-white/10 hover:text-fg'}`}>
        {watched ? '✓ 已看' : '标记已看'}
      </button>
      <label className="flex items-center gap-1.5">我的评分
        <select value={String(work.user_rating ?? 0)} disabled={busy}
          onChange={(e) => patch({ user_rating: Number(e.target.value) })}
          className="h-8 rounded-full border border-white/10 bg-surface px-2 text-xs text-fg outline-none focus:border-white/25">
          {Array.from({ length: 11 }, (_, i) => i).map((v) => <option key={v} value={v}>{v === 0 ? '未评' : v}</option>)}
        </select>
      </label>
      {work.library_kind !== 'mixed' ? <ClimaxButton work={work} onChanged={onChanged} /> : null}
      {msg ? <span className="text-red-400">{msg}</span> : null}
    </div>
  )
}

// 无码破解：固定在最左边的特殊标签，点击在 enable/disable 之间切换。
const DECRACK_TAG = '无码破解'

function DecrackToggle({ work, onChanged }: { work: WorkDetail; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const active = (work.tags ?? []).some((t) => t.name === DECRACK_TAG)
  const toggle = async () => {
    if (busy) return
    setBusy(true)
    try {
      await api(`/api/works/${work.id}/tags`, {
        method: 'POST',
        body: JSON.stringify({ operation: active ? 'remove' : 'add', tag: DECRACK_TAG }),
      })
      onChanged()
    } finally {
      setBusy(false)
    }
  }
  return (
    <button
      type="button"
      disabled={busy}
      onClick={() => void toggle()}
      aria-pressed={active}
      title="无码破解（点击切换）"
      className={`rounded-full border px-2.5 py-1 text-xs transition-colors ${
        active
          ? 'border-accent/60 bg-accent/15 text-accent'
          : 'border-dashed border-white/20 text-dim hover:border-white/35 hover:text-muted'
      }`}
    >
      无码破解
    </button>
  )
}

// 高潮次数按键（对照 SakuraMedia/Peach）：左键 +1，右键 -1，范围 0-10。
function ClimaxButton({ work, onChanged }: { work: WorkDetail; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const value = work.climax_count ?? 0
  const bump = async (delta: number) => {
    if (busy) return
    const next = Math.max(0, Math.min(10, value + delta))
    if (next === value) return
    setBusy(true)
    try {
      await api(`/api/works/${work.id}`, { method: 'PATCH', body: JSON.stringify({ climax_count: next }) })
      onChanged()
    } finally {
      setBusy(false)
    }
  }
  return (
    <button
      type="button"
      disabled={busy}
      onClick={() => void bump(1)}
      onContextMenu={(e) => {
        e.preventDefault()
        void bump(-1)
      }}
      title="左键 +1 · 右键 -1"
      className="flex h-8 items-center gap-1.5 rounded-full border border-accent/30 bg-accent/10 px-3 text-xs text-fg transition-colors hover:border-accent/60"
    >
      高潮次数
      <span className="font-semibold tabular-nums text-accent">{value}</span>
    </button>
  )
}
