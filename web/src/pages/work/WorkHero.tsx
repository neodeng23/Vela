import { useEffect, useRef, useState } from 'react'
import { groupWorkPersons } from '../../workPeople'
import { Link } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Film, History, Loader2, Play, Star } from 'lucide-react'
import { api, fmtDuration, type Job, type ThumbsMeta, type WorkDetail, type WorkFile } from '../../api'
import { isActiveJob, jobProgressInfo } from '../../jobProgress'
import { useLibraryFilter } from '../../libraryFilter'
import { ratingScale, ratingSourceLabel } from '../../format'
import { resolvePlaybackResumePosition } from '../../resume'
import { DecrackToggle, DECRACK_TAG } from './DecrackToggle'
import { UserDims } from './UserDims'

const KIND_LABELS: Record<string, string> = { movie: '电影', series: '剧集', episode: '单集' }

/** 作品详情页头部：封面/背景、标题与元信息、播放与编辑入口、收藏评分、标签与演员。 */
export function WorkHero({
  work,
  videos,
  editing,
  onToggleEdit,
  onPlay,
}: {
  work: WorkDetail
  videos: WorkFile[]
  editing: boolean
  onToggleEdit: () => void
  onPlay: (fileId?: number) => void
}) {
  const qc = useQueryClient()
  const coverShape = work.cover_shape === 'landscape' ? 'landscape' : 'portrait'
  const coverFrame = coverShape === 'landscape' ? 'w-full max-w-[28rem] shrink-0 md:w-[26rem]' : 'w-32 shrink-0 md:w-48'
  const poster = work.images?.find((i) => i.kind === 'poster')
  const genres = work.genres ?? []
  const [descExpanded, setDescExpanded] = useState(false)
  const [descClamped, setDescClamped] = useState(false)
  const descRef = useRef<HTMLParagraphElement>(null)
  const coverInputRef = useRef<HTMLInputElement>(null)
  const [coverBusy, setCoverBusy] = useState(false)
  const [coverErr, setCoverErr] = useState('')
  const uploadCover = async (file: File) => {
    setCoverBusy(true)
    setCoverErr('')
    try {
      const fd = new FormData()
      fd.append('file', file, file.name)
      const res = await fetch(`/api/works/${work.id}/cover`, { method: 'POST', body: fd })
      if (!res.ok) throw new Error((await res.text()).slice(0, 160))
      await qc.invalidateQueries({ queryKey: ['work', String(work.id)] })
    } catch (e) {
      setCoverErr('上传封面失败：' + (e as Error).message)
    } finally {
      setCoverBusy(false)
    }
  }
  // 时间轴预览：只由用户点按钮触发（POST），这里只读状态/进度。
  const thumbFile = videos[0]
  const { libraries } = useLibraryFilter()
  const thumbLib = thumbFile ? libraries.find((l) => l.id === thumbFile.library_id) : undefined
  const canThumbs = !!thumbFile && thumbLib?.source !== '115'
  const thumbsQ = useQuery({
    queryKey: ['thumbs', thumbFile?.id],
    queryFn: () => api<ThumbsMeta>(`/api/files/${thumbFile!.id}/thumbs`),
    enabled: !!thumbFile && canThumbs,
  })
  const jobsQ = useQuery({
    queryKey: ['jobs'],
    queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'),
  })
  const activeThumbJob = thumbFile
    ? (jobsQ.data?.items ?? []).find(
        (j) => j.type === 'thumbs' && isActiveJob(j) && (j.detail as { file_id?: number } | undefined)?.file_id === thumbFile.id,
      )
    : undefined
  const [thumbBusy, setThumbBusy] = useState(false)
  const [thumbErr, setThumbErr] = useState('')
  const startThumbs = async () => {
    if (!thumbFile) return
    setThumbBusy(true)
    setThumbErr('')
    try {
      await api(`/api/files/${thumbFile.id}/thumbs`, { method: 'POST' })
      await qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setThumbErr('生成时间轴预览失败：' + ((e as Error)?.message ?? String(e)))
    } finally {
      setThumbBusy(false)
    }
  }
  useEffect(() => {
    // 折叠态才能测出是否超过 4 行；展开后保持之前的结果（否则 scrollHeight == clientHeight 会把「收起」吞掉）。
    if (descExpanded) return
    const el = descRef.current
    if (!el) return
    const check = () => setDescClamped(el.scrollHeight > el.clientHeight + 1)
    check()
    window.addEventListener('resize', check)
    return () => window.removeEventListener('resize', check)
  }, [work.synopsis, descExpanded])
  const people = groupWorkPersons(work.persons)
  const directors = people.directors
  const personGroups = [
    { label: '导演', list: people.directors },
    { label: '演员', list: people.cast },
    { label: '编剧', list: people.writers },
  ].filter((g) => g.list.length > 0)
  const resumePosition = work.progress && !work.progress.finished
    ? resolvePlaybackResumePosition(
        work.progress.position_sec,
        work.progress.duration_sec || work.duration_sec || 0,
      )
    : null
  return (
    <div className="relative overflow-hidden rounded-2xl border border-white/[0.06] bg-surface">
      {(work.images?.find((i) => i.kind === 'backdrop') ?? poster) ? (
        <div className="absolute inset-0" aria-hidden>
          <img
            src={`/image/${(work.images?.find((i) => i.kind === 'backdrop') ?? poster)!.id}?w=1280`}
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
              alt={work.title}
              data-shape={coverShape}
              className="poster-cover rounded-md"
            />
          ) : (
            <div
              data-shape={coverShape}
              className="poster-cover flex items-center justify-center rounded-md bg-surface p-2 text-center text-xs text-muted"
            >
              {work.title}
            </div>
          )}
        </div>
        <div className="min-w-0 flex-1">
          <div className="mb-2 flex flex-wrap items-center gap-2 text-[11px] font-medium uppercase tracking-[0.14em] text-fg/60">
            {work.kind && work.kind !== 'jav' ? <span className="rounded bg-white/10 px-2 py-0.5 text-fg">{KIND_LABELS[work.kind] ?? work.kind}</span> : null}
            {work.jav_number ? <span className="font-mono tracking-normal">{work.jav_number}</span> : null}
            {work.region_label ? <span>{work.region_label}</span> : null}
            {(work.scrape_records ?? []).every((r) => r.status !== 'ok') ? (
              <span
                title="没有成功的刮削记录，库页「刮削」会重新刮这部"
                className="rounded bg-white/[0.06] px-2 py-0.5 text-dim"
              >
                未刮削
              </span>
            ) : null}
          </div>
          <h1 className="text-2xl font-bold leading-tight tracking-tight md:text-[34px]">
            {work.kind === 'episode' && work.series_title ? `${work.series_title} · ${work.title}` : work.title}
          </h1>
          {work.original_title ? <div className="mt-1 text-sm text-muted">{work.original_title}</div> : null}
          <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted">
            {work.release_date ? <span>{work.release_date}</span> : work.year ? <span>{work.year}</span> : null}
            {work.critic_rating ? (
              <span
                className="flex cursor-help items-center gap-1 text-amber-400"
                title={`${ratingSourceLabel(work.critic_rating_source)} · 当前 ${work.critic_rating.toFixed(1)} / ${ratingScale(work.critic_rating_source)}`}
              >
                <Star className="h-3.5 w-3.5 fill-current" /> {work.critic_rating.toFixed(1)}
                {ratingScale(work.critic_rating_source) === 5 ? <span className="text-[11px] text-muted">/5 · JavDB</span> : null}
              </span>
            ) : null}
            {work.duration_sec ? <span>{fmtDuration(work.duration_sec)}</span> : null}
            {work.director && directors.length === 0 ? <span>导演 {work.director}</span> : null}
          </div>
          {genres.length > 0 ? (
            <div className="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-muted">
              <span className="mr-1 text-dim">类型</span>
              {genres.map((g) => (
                <span key={g} className="rounded-full bg-white/[0.06] px-2.5 py-0.5">{g}</span>
              ))}
            </div>
          ) : null}
          {work.synopsis ? (
            <div className="mt-3 max-w-3xl">
              <p
                ref={descRef}
                className={`text-sm leading-relaxed text-muted ${descExpanded ? '' : 'line-clamp-4'}`}
              >
                {work.synopsis}
              </p>
              {descClamped ? (
                <button
                  type="button"
                  onClick={() => setDescExpanded((v) => !v)}
                  className="mt-1 text-xs text-muted transition-colors hover:text-fg"
                >
                  {descExpanded ? '收起' : '展开全部'}
                </button>
              ) : null}
            </div>
          ) : null}
          {videos.length > 0 ? (
            <div className="mt-3 space-y-0.5 text-xs leading-relaxed text-dim">
              {videos.map((f) => {
                const libName = f.library_name || work.library_name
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
                onClick={() => onPlay(videos[0].id)}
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
              onClick={onToggleEdit}
              className="flex h-10 items-center gap-1.5 rounded-full border border-white/15 bg-white/[0.06] px-4 text-sm text-fg transition-colors hover:bg-white/10"
            >
              {editing ? '取消编辑' : '编辑字段'}
            </button>
            <button
              type="button"
              onClick={() => coverInputRef.current?.click()}
              disabled={coverBusy}
              className="flex h-10 items-center gap-1.5 rounded-full border border-white/15 bg-white/[0.06] px-4 text-sm text-fg transition-colors hover:bg-white/10 disabled:opacity-50"
            >
              {coverBusy ? '上传中…' : '上传封面'}
            </button>
            <input
              ref={coverInputRef}
              type="file"
              accept="image/*"
              className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0]
                e.target.value = ''
                if (f) void uploadCover(f)
              }}
            />
            {canThumbs && thumbFile ? (
              activeThumbJob ? (
                <span className="flex h-10 items-center gap-1.5 rounded-full border border-white/15 bg-white/[0.06] px-4 text-sm text-muted">
                  <Loader2 className="h-4 w-4 animate-spin" />
                  {activeThumbJob.status === 'queued' ? '排队中…' : jobProgressInfo(activeThumbJob).label || '正在生成时间轴预览…'}
                </span>
              ) : thumbsQ.data?.ready ? (
                <>
                  <span className="flex h-10 items-center gap-1.5 rounded-full border border-emerald-400/25 bg-emerald-400/10 px-4 text-sm text-emerald-300">
                    <Check className="h-4 w-4" /> 已有时间轴预览
                  </span>
                  <button
                    type="button"
                    onClick={() => void startThumbs()}
                    disabled={thumbBusy}
                    className="text-xs text-muted transition-colors hover:text-fg disabled:opacity-50"
                  >
                    重新生成
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  onClick={() => void startThumbs()}
                  disabled={thumbBusy}
                  className="flex h-10 items-center gap-1.5 rounded-full border border-white/15 bg-white/[0.06] px-4 text-sm text-fg transition-colors hover:bg-white/10 disabled:opacity-50"
                >
                  <Film className="h-4 w-4" /> {thumbBusy ? '提交中…' : '生成时间轴预览'}
                </button>
              )
            ) : null}
            {thumbErr ? <span className="text-xs text-red-300">{thumbErr}</span> : null}
            {coverErr ? <span className="text-xs text-red-300">{coverErr}</span> : null}
          </div>
          <UserDims work={work} onChanged={() => qc.invalidateQueries({ queryKey: ['work', String(work.id)] })} />
          {work.kind === 'jav' || (work.tags && work.tags.length > 0) ? (
            <div className="mt-4 flex flex-wrap items-center gap-1.5">
              <span className="mr-1 text-[11px] text-dim">标签</span>
              {work.kind === 'jav' ? (
                <DecrackToggle work={work} onChanged={() => qc.invalidateQueries({ queryKey: ['work', String(work.id)] })} />
              ) : null}
              {(work.tags ?? [])
                .filter((t) => t.name !== DECRACK_TAG)
                .map((t) => (
                  <Link key={t.id} to="/tag/$id" params={{ id: String(t.id) }} className="rounded-full bg-white/[0.06] px-2.5 py-1 text-xs text-muted hover:text-fg">
                    {t.name}
                  </Link>
                ))}
            </div>
          ) : null}
          {work.maker || work.series_name ? (
            <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1.5">
              {work.maker ? (
                <span className="flex items-center gap-1.5">
                  <span className="mr-1 text-[11px] text-dim">片商</span>
                  <Link
                    to="/maker"
                    search={{ name: work.maker }}
                    title="查看该片商的全部作品"
                    className="rounded-full bg-white/[0.06] px-2.5 py-1 text-xs text-muted transition-colors hover:bg-white/[0.1] hover:text-fg"
                  >
                    {work.maker}
                  </Link>
                </span>
              ) : null}
              {work.series_name ? (
                <span className="flex items-center gap-1.5">
                  <span className="mr-1 text-[11px] text-dim">系列</span>
                  <span className="rounded-full bg-white/[0.06] px-2.5 py-1 text-xs text-muted">{work.series_name}</span>
                </span>
              ) : null}
            </div>
          ) : null}
          {personGroups.map((g) => (
            <div key={g.label} className="mt-3 flex flex-wrap items-center gap-2">
              <span className="mr-1 text-xs text-dim">{g.label}</span>
              {g.list.map((p) => (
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
          ))}
        </div>
      </div>
    </div>
  )
}
