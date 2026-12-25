import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { Play, Search as SearchIcon, Star, X } from 'lucide-react'
import { api, fmtDuration, type Library, type ScrapePreview, type ScrapeSource, type WorkDetail, type WorkList } from '../api'
import { EmptyState, PosterGrid, PosterGridSkeleton, SectionTitle } from '../components'
import PlayerPanel from './Player'
import { useLibraryFilter } from '../libraryFilter'

export default function SearchPage() {
  const initial = new URLSearchParams(window.location.search).get('q') ?? ''
  const [q, setQ] = useState(initial)
  const [query, setQuery] = useState(initial.trim())
  const { selected, selectedParam, libraries } = useLibraryFilter()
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
        ) : selected.length ? (
          <div className="mt-3 text-xs text-muted">
            媒体库筛选：{libraries.filter((l) => selected.includes(l.id)).map((l) => l.name).join('、')}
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
  const [activeFile, setActiveFile] = useState<number | null>(null)
  const [editing, setEditing] = useState(false)
  const [playerFileId, setPlayerFileId] = useState<number>(() => Number(new URLSearchParams(window.location.search).get('file') || 0))
  const [playing, setPlaying] = useState<boolean>(() => new URLSearchParams(window.location.search).get('play') === '1')
  const qc = useQueryClient()
  const hasVideoForScroll = (detail.data?.files ?? []).some((f) => f.file_kind === 'video' && f.valid)

  useEffect(() => {
    if (!playing || !hasVideoForScroll) return
    const t = window.setTimeout(() => {
      document.getElementById('work-player')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    }, 100)
    return () => window.clearTimeout(t)
  }, [playing, playerFileId, hasVideoForScroll])

  if (detail.isLoading) return <div className="py-8 text-sm text-muted">加载中…</div>
  if (detail.error) return <div className="py-8 text-sm text-red-400">加载失败：{String(detail.error)}</div>
  const w = detail.data!
  const poster = w.images?.find((i) => i.kind === 'poster')
  const persons = (w.persons ?? []).filter((p, i, arr) => arr.findIndex((x) => x.person_id === p.person_id) === i)
  const videos = files.filter((f) => f.file_kind === 'video')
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

  return (
    <div>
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
          <div className="w-32 shrink-0 md:w-48">
            {poster ? (
              <img src={`/image/${poster.id}?w=800`} alt={w.title} className="poster-v rounded-md" />
            ) : (
              <div className="poster-v flex items-center justify-center rounded-md bg-surface p-2 text-center text-xs text-muted">
                {w.title}
              </div>
            )}
          </div>
          <div className="min-w-0 flex-1">
            <div className="mb-2 flex flex-wrap items-center gap-2 text-[11px] font-medium uppercase tracking-[0.14em] text-fg/60">
              {w.kind ? <span className="rounded bg-white/10 px-2 py-0.5 text-fg">{w.kind}</span> : null}
              {w.jav_number ? <span className="font-mono tracking-normal">{w.jav_number}</span> : null}
              {w.release_family ? <span>{w.release_family}</span> : null}
            </div>
            <h1 className="text-2xl font-bold leading-tight tracking-tight md:text-[34px]">{w.title}</h1>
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
            <div className="mt-4 flex flex-wrap items-center gap-2.5">
              {videos.length > 0 ? (
                <button
                  type="button"
                  onClick={() => openPlayer(videos[0].id)}
                  className="flex h-10 items-center gap-2 rounded-full bg-white px-5 text-sm font-semibold text-bg transition-colors hover:bg-white/90"
                >
                  <Play className="h-4 w-4 fill-current" /> 播放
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
            {w.tags && w.tags.length > 0 ? (
              <div className="mt-4 flex flex-wrap items-center gap-1.5">
                <span className="mr-1 text-[11px] text-dim">标签</span>
                {w.tags.map((t) => (
                  <Link key={t.id} to="/tag/$id" params={{ id: String(t.id) }} className="rounded-full bg-white/[0.06] px-2.5 py-1 text-xs text-muted hover:text-fg">
                    {t.name}
                  </Link>
                ))}
              </div>
            ) : null}
            {persons.length > 0 ? (
              <div className="mt-2 flex flex-wrap items-center gap-1.5">
                <span className="mr-1 text-[11px] text-dim">演员</span>
                {persons.map((p) => (
                  <Link key={p.person_id + p.role} to="/person/$id" params={{ id: String(p.person_id) }} className="rounded-full bg-white/[0.06] px-2.5 py-1 text-xs text-muted hover:text-fg">
                    {p.name}
                  </Link>
                ))}
              </div>
            ) : null}
          </div>
        </div>
      </div>
      {playing && videos.length > 0 ? (
        <section id="work-player" className="mt-4 scroll-mt-20">
          <div className="mb-2 flex flex-wrap items-center gap-2">
            <div className="min-w-0 flex-1">
              <div className="truncate text-sm font-semibold">正在播放 · {w.title}</div>
              <div className="mt-0.5 text-[11px] text-dim">播放器在介绍下方 · 播放进度每 5 秒自动保存</div>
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
                <div className="truncate text-xs text-muted">
                  {f.relative_path} · {(f.size_bytes / (1 << 20)).toFixed(0)} MB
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
                onClick={() => setActiveFile(activeFile === f.id ? null : f.id)}
                className="rounded-full border border-white/15 px-3 py-1.5 text-xs text-muted hover:text-fg"
              >
                {activeFile === f.id ? '收起' : '文件操作'}
              </button>
            </div>
            {activeFile === f.id ? <FileOps fileId={f.id} fileName={f.file_name} workId={w.id} /> : null}
          </div>
        ))}
      </div>

      <ScrapeBox workId={w.id} records={w.scrape_records ?? []} />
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

function FileOps({ fileId, fileName, workId }: { fileId: number; fileName: string; workId: number }) {
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const [name, setName] = useState(fileName)
  const [msg, setMsg] = useState('')
  const [targetLib, setTargetLib] = useState<number>(0)
  const [browsePath, setBrowsePath] = useState('')
  const [browseCID, setBrowseCID] = useState('')
  const targetLibrary = libs.data?.items.find((l) => l.id === targetLib)

  const reload = () => window.location.reload()

  const doRename = async () => {
    try {
      await api(`/api/files/${fileId}/rename`, { method: 'POST', body: JSON.stringify({ name }) })
      reload()
    } catch (e) {
      setMsg((e as Error).message)
    }
  }
  const doDelete = async () => {
    if (!confirm(`删除 ${fileName}？（115 会进回收站）`)) return
    try {
      await api(`/api/files/${fileId}`, { method: 'DELETE' })
      reload()
    } catch (e) {
      setMsg((e as Error).message)
    }
  }
  const doMove = async () => {
    try {
      const body: Record<string, unknown> = { target_library_id: targetLib || undefined }
      if (targetLibrary?.source === '115') body.target_cid = browseCID || undefined
      if (targetLibrary?.source === 'local') body.target_path = browsePath || undefined
      await api(`/api/files/${fileId}/move`, { method: 'POST', body: JSON.stringify(body) })
      reload()
    } catch (e) {
      setMsg((e as Error).message)
    }
  }

  return (
    <div className="space-y-3 bg-bg px-3 py-3 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-muted">改名</span>
        <input
          value={name}
          onChange={(e) => setName(e.target.value)}
          className="h-8 min-w-0 flex-1 rounded border border-white/10 bg-surface px-2 text-sm"
        />
        <button onClick={doRename} className="rounded-full border border-white/15 px-3 py-1.5">
          保存
        </button>
        <button onClick={doDelete} className="rounded-full border border-red-500/40 px-3 py-1.5 text-red-400">
          删除
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-muted">移动到</span>
        <select
          value={targetLib}
          onChange={(e) => {
            setTargetLib(Number(e.target.value))
            setBrowseCID('')
            setBrowsePath('')
          }}
          className="h-8 rounded border border-white/10 bg-surface px-2 text-sm"
        >
          <option value={0}>停留在当前库</option>
          {(libs.data?.items ?? []).map((l) => (
            <option key={l.id} value={l.id}>
              {l.name}（{l.source}）
            </option>
          ))}
        </select>
        {targetLibrary?.source === '115' ? (
          <input
            value={browseCID}
            onChange={(e) => setBrowseCID(e.target.value)}
            placeholder="目标目录 cid（留空 = 库根）"
            className="h-8 w-48 rounded border border-white/10 bg-surface px-2 text-sm"
          />
        ) : null}
        {targetLibrary?.source === 'local' ? (
          <input
            value={browsePath}
            onChange={(e) => setBrowsePath(e.target.value)}
            placeholder="目标子目录（相对库根，留空 = 根）"
            className="h-8 w-48 rounded border border-white/10 bg-surface px-2 text-sm"
          />
        ) : null}
        <button onClick={doMove} className="rounded-full border border-white/15 px-3 py-1.5">
          移动
        </button>
      </div>
      {msg ? <div className="text-red-400">{msg}</div> : null}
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

function ScrapeBox({ workId, records }: { workId: number; records: { source: string; status: string; scraped_at: string }[] }) {
  const [url, setUrl] = useState('')
  const [source, setSource] = useState('')
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState('')
  const [preview, setPreview] = useState<ScrapePreview | null>(null)
  const [checked, setChecked] = useState<Record<string, boolean>>({})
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
