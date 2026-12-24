import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { api, fmtDuration, type Library, type WorkDetail, type WorkList } from '../api'
import { PosterGrid } from '../components'

export default function SearchPage() {
  const [q, setQ] = useState('')
  const [query, setQuery] = useState('')
  const list = useQuery({
    queryKey: ['works', 'search', query],
    enabled: query !== '',
    queryFn: () => api<WorkList>('/api/works?q=' + encodeURIComponent(query) + '&limit=120'),
  })
  return (
    <div>
      <h1 className="mb-4 text-xl font-bold">搜索</h1>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          setQuery(q.trim())
        }}
        className="mb-5"
      >
        <input
          autoFocus
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="标题或番号"
          className="h-11 w-full max-w-xl rounded-full border border-white/10 bg-surface px-5 text-base outline-none focus:border-white/30"
        />
      </form>
      {list.data ? (
        <>
          <div className="mb-3 text-xs text-muted">共 {list.data.total} 个结果</div>
          <PosterGrid works={list.data.items} />
        </>
      ) : (
        <div className="text-sm text-muted">输入片名或番号开始搜索</div>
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

  if (detail.isLoading) return <div className="py-8 text-sm text-muted">加载中…</div>
  if (detail.error) return <div className="py-8 text-sm text-red-400">加载失败：{String(detail.error)}</div>
  const w = detail.data!
  const poster = w.images?.find((i) => i.kind === 'poster')

  return (
    <div>
      <div className="rounded-lg bg-gradient-to-b from-surface2 to-bg p-4 md:p-6">
        <div className="flex gap-4 md:gap-6">
          <div className="w-32 shrink-0 md:w-48">
            {poster ? (
              <img src={`/image/${poster.id}`} alt={w.title} className="poster-v" />
            ) : (
              <div className="poster-v flex items-center justify-center bg-surface p-2 text-center text-xs text-muted">
                {w.title}
              </div>
            )}
          </div>
          <div className="min-w-0 flex-1">
            <h1 className="text-xl font-bold leading-snug md:text-3xl">{w.title}</h1>
            {w.original_title ? <div className="mt-1 text-sm text-muted">{w.original_title}</div> : null}
            <div className="mt-2 flex flex-wrap gap-x-3 gap-y-1 text-sm text-muted">
              {w.jav_number ? <span>{w.jav_number}</span> : null}
              {w.release_date ? <span>{w.release_date}</span> : <span>{w.year}</span>}
              {w.critic_rating ? <span className="text-amber-400">★ {w.critic_rating.toFixed(1)}</span> : null}
              {w.duration_sec ? <span>{fmtDuration(w.duration_sec)}</span> : null}
              {w.maker ? <span>{w.maker}</span> : null}
              {w.series_name ? <span>{w.series_name}</span> : null}
              {w.director ? <span>导演 {w.director}</span> : null}
            </div>
            {w.synopsis ? <p className="mt-3 line-clamp-4 text-sm leading-relaxed text-muted">{w.synopsis}</p> : null}
            {w.tags && w.tags.length > 0 ? (
              <div className="mt-3 flex flex-wrap gap-1.5">
                {w.tags.map((t) => (
                  <span key={t.id} className="rounded-full bg-surface2 px-2.5 py-1 text-xs text-muted">
                    {t.name}
                  </span>
                ))}
              </div>
            ) : null}
            {w.persons && w.persons.length > 0 ? (
              <div className="mt-3 flex flex-wrap gap-1.5 text-xs text-muted">
                {w.persons.map((p) => (
                  <span key={p.person_id + p.role} className="rounded bg-surface2 px-2 py-1">
                    {p.name}
                  </span>
                ))}
              </div>
            ) : null}
          </div>
        </div>
      </div>

      <h2 className="mb-2 mt-6 text-base font-semibold">媒体源（{files.length}）</h2>
      <div className="overflow-hidden rounded-lg border border-white/5">
        {files.map((f) => (
          <div key={f.id} className="border-b border-white/5 last:border-0">
            <div className="flex flex-wrap items-center gap-2 bg-surface px-3 py-2.5">
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm">{f.file_name}</div>
                <div className="truncate text-xs text-muted">
                  {f.relative_path} · {(f.size_bytes / (1 << 20)).toFixed(0)} MB
                </div>
              </div>
              <a
                href={`/watch/${w.id}?file=${f.id}`}
                className="rounded-full bg-accent px-4 py-1.5 text-xs font-medium text-white"
              >
                播放
              </a>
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

function ScrapeBox({ workId, records }: { workId: number; records: { source: string; status: string; scraped_at: string }[] }) {
  const [url, setUrl] = useState('')
  const [msg, setMsg] = useState('')
  const run = async (useUrl: boolean) => {
    setMsg('刮削中…')
    try {
      const res = await api<{ status: string; fields?: string[] }>(`/api/works/${workId}/scrape`, {
        method: 'POST',
        body: JSON.stringify(useUrl && url ? { url } : {}),
      })
      setMsg(`完成：${res.status}`)
      setTimeout(() => window.location.reload(), 400)
    } catch (e) {
      setMsg('失败：' + (e as Error).message)
    }
  }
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
        <input
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          placeholder="JavDB / JavBus 作品页 URL（可选）"
          className="h-8 min-w-0 flex-1 rounded border border-white/10 bg-bg px-2 text-sm"
        />
        <button onClick={() => run(true)} disabled={!url} className="rounded-full border border-white/15 px-3 py-1.5 disabled:opacity-40">
          链接刮削
        </button>
        <button onClick={() => run(false)} className="rounded-full border border-white/15 px-3 py-1.5">
          重新刮削
        </button>
        {msg ? <span className="text-muted">{msg}</span> : null}
      </div>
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
