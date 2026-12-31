import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Loader2, Search as SearchIcon } from 'lucide-react'
import { api, type ScrapeCandidate, type ScrapePreview, type ScrapeSource } from './api'
import { Modal } from './Modal'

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

export function fmtPreviewValue(v: unknown): string {
  if (v === null || v === undefined || v === '') return '（空）'
  if (Array.isArray(v)) return v.length ? v.map((x) => (typeof x === 'object' ? JSON.stringify(x) : String(x))).join('、') : '（空）'
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

type ScrapeSourceResult = { source: string; status: string; error?: string; id?: string; url?: string }

/** Compact per-source status summary for a scrape response. */
export function sourceSummary(sources?: ScrapeSourceResult[]): string {
  if (!sources?.length) return ''
  return sources
    .map((s) => `${s.source}: ${s.status}${s.error ? `（${s.error}）` : ''}`)
    .join('；')
}

/** Search-by-name panel shared by the work scrape dialog and the series page. */
export function ManualScrapePanel({
  workId,
  kind,
  initialQuery,
  autoSearch = false,
  onDone,
}: {
  workId: number
  kind: string
  initialQuery: string
  autoSearch?: boolean
  onDone: () => void
}) {
  const [query, setQuery] = useState(initialQuery.trim())
  const [items, setItems] = useState<ScrapeCandidate[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [picking, setPicking] = useState('')
  const [msg, setMsg] = useState('')

  const search = async (q0?: string) => {
    const q = (q0 ?? query).trim()
    if (!q) {
      setMsg('请输入片名或剧名')
      return
    }
    setBusy(true)
    setMsg('搜索中…')
    setItems(null)
    try {
      const res = await api<{ items: ScrapeCandidate[]; sources: ScrapeSourceResult[] }>(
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
            : '没有找到匹配的结果，换个关键词试试',
        )
      }
    } catch (e) {
      setMsg('搜索失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    if (autoSearch && initialQuery.trim()) void search(initialQuery)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const pick = async (c: ScrapeCandidate) => {
    const key = c.source + ':' + c.id
    setPicking(key)
    setMsg('刮削中…')
    try {
      const res = await api<{ status: string; fields?: string[]; sources?: ScrapeSourceResult[] }>(
        `/api/works/${workId}/scrape/candidate`,
        { method: 'POST', body: JSON.stringify({ source: c.source, id: c.id }) },
      )
      if (res.status === 'ok') {
        setMsg(`已应用 ${res.fields?.length ?? 0} 个字段`)
        onDone()
      } else {
        setMsg(`未生效：${res.status}${res.sources?.length ? ' · ' + sourceSummary(res.sources) : ''}`)
      }
    } catch (e) {
      setMsg('刮削失败：' + (e as Error).message)
    } finally {
      setPicking('')
    }
  }

  return (
    <div>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void search()
        }}
        className="flex items-center gap-2"
      >
        <div className="relative min-w-0 flex-1">
          <SearchIcon className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="输入片名 / 剧名重新搜索"
            className="h-9 w-full rounded-lg border border-white/10 bg-bg pl-8 pr-3 text-sm outline-none focus:border-white/30"
          />
        </div>
        <button
          type="submit"
          disabled={busy}
          className="h-9 shrink-0 rounded-full bg-accent px-4 text-xs font-medium text-white disabled:opacity-40"
        >
          {busy ? '搜索中…' : '搜索'}
        </button>
      </form>
      {msg ? <div className="mt-2 text-xs text-muted">{msg}</div> : null}
      {items && items.length > 0 ? (
        <div className="mt-2 max-h-64 space-y-1.5 overflow-y-auto pr-1">
          {items.map((c) => {
            const key = c.source + ':' + c.id
            return (
              <button
                key={key}
                type="button"
                disabled={picking !== ''}
                onClick={() => void pick(c)}
                className="flex w-full items-start gap-3 rounded-lg border border-white/[0.06] bg-bg/60 p-2 text-left transition-colors hover:border-white/20 hover:bg-surface2 disabled:opacity-50"
              >
                {c.poster_url ? (
                  <img src={c.poster_url} alt="" loading="lazy" className="h-[60px] w-10 shrink-0 rounded object-cover" />
                ) : (
                  <div className="h-[60px] w-10 shrink-0 rounded bg-surface2" />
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
    </div>
  )
}

/** Manual scrape dialog: search by name, pick a candidate (movie / series). */
export function ManualScrapeDialog({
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
  return (
    <Modal
      open
      title={kind === 'series' ? '手动刮削剧集' : '手动刮削电影'}
      subtitle="输入剧名 / 片名搜索，选一个匹配的条目；结果不理想可以改关键词重新搜索"
      onClose={onClose}
      widthClass="max-w-xl"
    >
      <ManualScrapePanel
        workId={workId}
        kind={kind}
        initialQuery={initialQuery}
        autoSearch
        onDone={() => {
          onDone()
          onClose()
        }}
      />
    </Modal>
  )
}

type ScrapeDialogProps = {
  workId: number
  kind: string
  title: string
  records: { source: string; status: string; scraped_at?: string; message?: string }[]
  /** Prefill for the name search tab (JAV number or title). */
  initialQuery?: string
  onClose: () => void
  onDone: () => void
}

type ScrapeLink = { source: string; url: string }

/**
 * Scrape dialog opened from the "刮削" button in the media-source row: link
 * scrape, source override, field preview/apply and name search in one modal.
 * Unlike the old inline box it never reloads the page, so the result of every
 * action (including source errors / cooldowns) stays visible.
 */
export function ScrapeDialog({ workId, kind, title, records, initialQuery, onClose, onDone }: ScrapeDialogProps) {
  const [url, setUrl] = useState('')
  const [source, setSource] = useState('')
  const [msg, setMsg] = useState('')
  const [msgKind, setMsgKind] = useState<'ok' | 'warn' | 'err'>('ok')
  const [busy, setBusy] = useState('')
  const [preview, setPreview] = useState<ScrapePreview | null>(null)
  const [checked, setChecked] = useState<Record<string, boolean>>({})
  const isFilm = kind === 'movie' || kind === 'series'
  const sources = useQuerySources()
  const [tab, setTab] = useState<'name' | 'link'>('name')
  const links = useQuery({
    queryKey: ['scrape-links', workId],
    enabled: !isFilm,
    queryFn: () => api<{ items: ScrapeLink[] }>(`/api/works/${workId}/scrape/links`),
  })
  const linkItems = links.data?.items ?? []
  const activeLink = linkItems.find((i) => i.source === source) ?? linkItems[0] ?? null

  const setMessage = (text: string, k: 'ok' | 'warn' | 'err' = 'ok') => {
    setMsg(text)
    setMsgKind(k)
  }

  const runScrape = async (useUrl: boolean) => {
    setBusy('apply')
    setMessage(useUrl ? '链接刮削中…' : '刮削中…')
    try {
      const res = await api<{ status: string; fields?: string[]; message?: string; sources?: ScrapeSourceResult[] }>(
        `/api/works/${workId}/scrape`,
        { method: 'POST', body: JSON.stringify(useUrl && url.trim() ? { url: url.trim() } : {}) },
      )
      if (res.status === 'ok') {
        setMessage(`完成：已应用 ${res.fields?.length ?? 0} 个字段${res.sources?.length ? ' · ' + sourceSummary(res.sources) : ''}`, 'ok')
        onDone()
        onClose()
      } else {
        const detail = sourceSummary(res.sources) || res.message || ''
        setMessage(`未生效：${res.status}${detail ? ' · ' + detail : ''}`, 'warn')
      }
    } catch (e) {
      setMessage('失败：' + (e as Error).message, 'err')
    } finally {
      setBusy('')
    }
  }

  const doPreview = async () => {
    setBusy('preview')
    setMessage('预览中…')
    try {
      const p = await api<ScrapePreview>(`/api/works/${workId}/scrape/preview`, {
        method: 'POST',
        body: JSON.stringify({ source: source || undefined, url: url.trim() || undefined }),
      })
      setPreview(p)
      const init: Record<string, boolean> = {}
      for (const f of p.fields) if (f.changed) init[f.key] = true
      setChecked(init)
      if (p.status === 'ok') {
        setMessage(`预览完成：${p.fields.length} 个字段（${p.fields.filter((f) => f.changed).length} 个有变化）`, 'ok')
      } else {
        setMessage(`预览状态：${p.status}${p.message ? ' · ' + p.message : ''}`, 'warn')
      }
    } catch (e) {
      setMessage('预览失败：' + (e as Error).message, 'err')
    } finally {
      setBusy('')
    }
  }

  const applyPreview = async () => {
    if (!preview?.token) return
    const fields = preview.fields.filter((f) => checked[f.key]).map((f) => f.key)
    if (!fields.length) {
      setMessage('至少勾选一个字段', 'warn')
      return
    }
    setBusy('apply')
    setMessage('应用中…')
    try {
      const res = await api<{ status: string; fields?: string[] }>(`/api/works/${workId}/scrape/apply`, {
        method: 'POST',
        body: JSON.stringify({ token: preview.token, fields }),
      })
      setMessage(`已应用 ${res.fields?.length ?? fields.length} 个字段`, 'ok')
      setPreview(null)
      onDone()
      onClose()
    } catch (e) {
      setMessage('应用失败：' + (e as Error).message, 'err')
    } finally {
      setBusy('')
    }
  }

  const msgCls = msgKind === 'err' ? 'text-red-300' : msgKind === 'warn' ? 'text-amber-300' : 'text-muted'

  const previewSection = preview ? (
      <section className="rounded-xl border border-white/10 bg-bg/60 p-3">
        <div className="mb-2 flex flex-wrap items-center gap-2">
          <span className="text-[13px] font-semibold text-fg">手动刮削预览</span>
          {preview.sources.map((s) => (
            <span key={s.source} className="rounded bg-surface2 px-2 py-0.5 text-muted" title={s.error || ''}>
              {s.source}: {s.status}
            </span>
          ))}
          {preview.token ? (
            <>
              <button
                type="button"
                onClick={() => setChecked(Object.fromEntries(preview.fields.map((f) => [f.key, f.changed])))}
                className="rounded-full border border-white/15 px-2.5 py-1 text-[11px] text-muted hover:text-fg"
              >
                只勾变更
              </button>
              <button
                type="button"
                onClick={() => setChecked(Object.fromEntries(preview.fields.map((f) => [f.key, true])))}
                className="rounded-full border border-white/15 px-2.5 py-1 text-[11px] text-muted hover:text-fg"
              >
                全选
              </button>
              <button
                type="button"
                onClick={() => void applyPreview()}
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
          <div className="max-h-72 space-y-0.5 overflow-auto">
            {preview.fields.map((f) => (
              <label
                key={f.key}
                className="flex cursor-pointer items-start gap-2 rounded px-1.5 py-1 hover:bg-surface/60"
              >
                <input
                  type="checkbox"
                  checked={!!checked[f.key]}
                  onChange={() => setChecked((c) => ({ ...c, [f.key]: !c[f.key] }))}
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
      </section>
  ) : null

  const tabCls = (active: boolean) =>
    `h-8 rounded-full px-3.5 text-xs transition-colors ${active ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'}`

  if (!isFilm) {
    return (
      <Modal
        open
        title="刮削"
        subtitle={
          <span className="flex flex-wrap items-center gap-1.5">
            <span className="max-w-[26rem] truncate">{title}</span>
            {records.length === 0 ? <span>· 暂无刮削记录</span> : null}
            {records.map((r) => (
              <span key={r.source} className="rounded bg-surface2 px-1.5 py-0.5 text-[10px]" title={r.message || ''}>
                {r.source}: {r.status}
              </span>
            ))}
          </span>
        }
        onClose={onClose}
        widthClass="max-w-2xl"
      >
        <div className="space-y-4 text-xs">
          <div role="tablist" aria-label="刮削方式" className="flex items-center gap-1.5 border-b border-white/[0.06] pb-2">
            <button type="button" role="tab" aria-selected={tab === 'name'} onClick={() => setTab('name')} className={tabCls(tab === 'name')}>
              名称搜索
            </button>
            <button type="button" role="tab" aria-selected={tab === 'link'} onClick={() => setTab('link')} className={tabCls(tab === 'link')}>
              链接搜索
            </button>
          </div>
          {tab === 'name' ? (
            <ManualScrapePanel
              workId={workId}
              kind={kind}
              initialQuery={(initialQuery || '').trim() || title}
              onDone={() => {
                onDone()
                onClose()
              }}
            />
          ) : (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-muted">刮削源</span>
                <select
                  value={activeLink?.source ?? ''}
                  onChange={(e) => setSource(e.target.value)}
                  aria-label="刮削源"
                  className="h-9 rounded-lg border border-white/10 bg-bg px-2 text-xs text-fg outline-none focus:border-white/30"
                >
                  {linkItems.map((i) => (
                    <option key={i.source} value={i.source}>
                      {i.source}
                    </option>
                  ))}
                </select>
                {activeLink ? (
                  <a
                    href={activeLink.url}
                    target="_blank"
                    rel="noreferrer"
                    className="flex h-9 items-center gap-1 rounded-full border border-white/15 px-3 text-xs text-accent transition-colors hover:text-fg"
                  >
                    打开 {activeLink.source} 搜作品 ↗
                  </a>
                ) : null}
              </div>
              <div className="text-muted">到站点里搜到对应作品后，把作品页地址填到下面，再点「通过此地址获取」。</div>
              <div className="flex items-center gap-2">
                <input
                  value={url}
                  onChange={(e) => setUrl(e.target.value)}
                  placeholder="粘贴作品页 URL"
                  className="h-9 min-w-0 flex-1 rounded-lg border border-white/10 bg-bg px-2.5 text-xs text-fg outline-none focus:border-white/30"
                />
                <button
                  type="button"
                  onClick={() => void runScrape(true)}
                  disabled={!url.trim() || busy !== ''}
                  className="h-9 shrink-0 rounded-full bg-accent px-4 text-xs font-medium text-white disabled:opacity-40"
                >
                  {busy === 'apply' && url.trim() ? '获取中…' : '通过此地址获取'}
                </button>
              </div>
            </div>
          )}
          <div className="flex flex-wrap items-center gap-2 border-t border-white/[0.06] pt-3">
            <button
              type="button"
              onClick={() => void doPreview()}
              disabled={busy !== ''}
              className="h-8 rounded-full border border-white/15 px-3.5 text-xs text-muted hover:text-fg disabled:opacity-40"
            >
              {busy === 'preview' ? '预览中…' : '预览字段'}
            </button>
            <button
              type="button"
              onClick={() => void runScrape(false)}
              disabled={busy !== ''}
              className="h-8 rounded-full border border-white/15 px-3.5 text-xs text-muted hover:text-fg disabled:opacity-40"
            >
              按路由重新刮削
            </button>
            {msg ? <span className={msgCls}>{msg}</span> : null}
          </div>
          {previewSection}
        </div>
      </Modal>
    )
  }

  return (
    <Modal
      open
      title="刮削"
      subtitle={
        <span className="flex flex-wrap items-center gap-1.5">
          <span className="max-w-[26rem] truncate">{title}</span>
          {records.length === 0 ? <span>· 暂无刮削记录</span> : null}
          {records.map((r) => (
            <span key={r.source} className="rounded bg-surface2 px-1.5 py-0.5 text-[10px]" title={r.message || ''}>
              {r.source}: {r.status}
            </span>
          ))}
        </span>
      }
      onClose={onClose}
      widthClass="max-w-2xl"
    >
      <div className="space-y-5 text-xs">
        {isFilm ? (
          <section>
            <div className="mb-2 text-[13px] font-semibold text-fg">按名称搜索</div>
            <ManualScrapePanel
              workId={workId}
              kind={kind}
              initialQuery={title}
              onDone={() => {
                onDone()
                onClose()
              }}
            />
          </section>
        ) : null}

        <section className={isFilm ? 'border-t border-white/[0.06] pt-4' : ''}>
          <div className="mb-2 text-[13px] font-semibold text-fg">链接刮削 / 指定来源</div>
          <div className="grid gap-2 sm:grid-cols-[9rem_minmax(0,1fr)]">
            <select
              value={source}
              onChange={(e) => setSource(e.target.value)}
              className="h-9 rounded-lg border border-white/10 bg-bg px-2 text-xs text-fg outline-none focus:border-white/30"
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
              placeholder="JavDB / JavBus 作品页 URL（可选，粘贴后点「链接刮削」）"
              className="h-9 min-w-0 rounded-lg border border-white/10 bg-bg px-2.5 text-xs text-fg outline-none focus:border-white/30"
            />
          </div>
          <div className="mt-2.5 flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={() => void runScrape(true)}
              disabled={!url.trim() || busy !== ''}
              className="h-8 rounded-full bg-accent px-3.5 text-xs font-medium text-white disabled:opacity-40"
            >
              {busy === 'apply' && url.trim() ? '刮削中…' : '链接刮削'}
            </button>
            <button
              type="button"
              onClick={() => void doPreview()}
              disabled={busy !== ''}
              className="h-8 rounded-full border border-white/15 px-3.5 text-xs text-muted hover:text-fg disabled:opacity-40"
            >
              {busy === 'preview' ? '预览中…' : '预览字段'}
            </button>
            <button
              type="button"
              onClick={() => void runScrape(false)}
              disabled={busy !== ''}
              className="h-8 rounded-full border border-white/15 px-3.5 text-xs text-muted hover:text-fg disabled:opacity-40"
            >
              重新刮削
            </button>
          </div>
          <div className={`mt-2 min-h-4 leading-relaxed ${msgCls}`}>{msg}</div>
        </section>

        {previewSection}
      </div>
    </Modal>
  )
}

function useQuerySources() {
  return useQuery({
    queryKey: ['scrape-sources'],
    queryFn: () => api<{ items: ScrapeSource[] }>('/api/scrape/sources'),
  })
}
