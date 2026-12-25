import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { api, type GfriendsItem, type MergeCandidate, type Person, type Tag, type WorkList } from '../api'
import { PosterGrid } from '../components'

const REASON_LABELS: Record<string, string> = {
  gfriends_alias: 'Gfriends 别名库命中',
  similar_name: '名字相似',
  same_birthday: '同生日',
}

function EntityPage({ kind }: { kind: 'person' | 'tag' }) {
  const qc = useQueryClient()
  const params = useParams({ strict: false }) as { id?: string }
  const id = params.id ?? ''
  const numericId = Number(id)
  const [msg, setMsg] = useState('')
  const [gfriendBusy, setGfriendBusy] = useState('')
  const [mergeBusy, setMergeBusy] = useState<number | null>(null)

  const meta = useQuery({
    queryKey: [kind, id],
    enabled: !!id,
    queryFn: () => api<Person | Tag>(`/api/${kind === 'person' ? 'persons' : 'tags'}/${id}`),
  })
  const works = useQuery({
    queryKey: ['works', kind, id],
    enabled: !!id,
    queryFn: () => api<WorkList>(`/api/works?${kind}_id=${encodeURIComponent(id)}&limit=120`),
  })
  const candidates = useQuery({
    queryKey: ['person-merge-candidates', id],
    enabled: kind === 'person' && numericId > 0,
    retry: false,
    queryFn: () => api<{ items: MergeCandidate[] }>(`/api/persons/${id}/merge-candidates`),
  })
  const gfriends = useQuery({
    queryKey: ['person-gfriends', id],
    enabled: kind === 'person' && numericId > 0,
    retry: false,
    queryFn: () => api<{ items: GfriendsItem[] }>(`/api/persons/${id}/gfriends`),
  })

  const doMerge = async (other: Person) => {
    if (!confirm(`把「${other.name}」合并到当前演员「${meta.data?.name ?? id}」？\n来源演员会保留墓碑，作品/别名迁到当前演员。`)) return
    setMergeBusy(other.id)
    setMsg('')
    try {
      await api('/api/persons/merge', {
        method: 'POST',
        body: JSON.stringify({ source_id: other.id, target_id: numericId }),
      })
      setMsg(`已合并「${other.name}」`)
      qc.invalidateQueries({ queryKey: ['person-merge-candidates', id] })
      qc.invalidateQueries({ queryKey: [kind, id] })
      qc.invalidateQueries({ queryKey: ['works', kind, id] })
      qc.invalidateQueries({ queryKey: ['works', 'search'] })
    } catch (e) {
      setMsg('合并失败：' + (e as Error).message)
    } finally {
      setMergeBusy(null)
    }
  }

  const setAvatar = async (g: GfriendsItem) => {
    setGfriendBusy(g.category + '/' + g.file)
    setMsg('')
    try {
      await api(`/api/persons/${id}/gfriends`, {
        method: 'POST',
        body: JSON.stringify({ category: g.category, file: g.file }),
      })
      setMsg('已设置头像')
      qc.invalidateQueries({ queryKey: [kind, id] })
    } catch (e) {
      setMsg('设置头像失败：' + (e as Error).message)
    } finally {
      setGfriendBusy('')
    }
  }

  const title = meta.data?.name ?? (kind === 'person' ? '演员' : '标签')
  const person = kind === 'person' ? (meta.data as Person | undefined) : undefined

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Link to="/" className="text-sm text-muted hover:text-fg">
          ← 首页
        </Link>
        {person?.image_id ? (
          <img src={`/image/${person.image_id}?w=200`} alt={title} className="h-16 w-16 rounded-full object-cover" />
        ) : null}
        <h1 className="text-xl font-bold">{title}</h1>
        {kind === 'person' && meta.data && 'kind' in meta.data && meta.data.kind ? (
          <span className="rounded-full bg-surface2 px-2 py-0.5 text-xs text-muted">{meta.data.kind}</span>
        ) : null}
        {works.data ? <span className="text-xs text-muted">共 {works.data.total} 部</span> : null}
      </div>
      {msg ? <div className="mb-3 text-xs text-muted">{msg}</div> : null}
      {meta.error ? <div className="text-sm text-red-400">加载失败：{String(meta.error)}</div> : null}

      {kind === 'person' && (candidates.data?.items.length ?? 0) > 0 ? (
        <div className="mb-5 rounded-lg border border-white/5 bg-surface p-3">
          <div className="mb-2 text-sm font-semibold">可能重复的演员</div>
          <div className="space-y-2">
            {candidates.data!.items.map((c) => (
              <div key={c.person.id} className="flex flex-wrap items-center gap-2 rounded border border-white/5 bg-bg/50 px-2.5 py-2 text-xs">
                <Link to="/person/$id" params={{ id: String(c.person.id) }} className="font-medium hover:text-accent">
                  {c.person.name}
                </Link>
                <span className="text-muted">
                  {c.person.work_count ?? 0} 部
                  {c.reasons.map((r) => ` · ${REASON_LABELS[r] ?? r}`).join('')} · 分数 {c.score}
                </span>
                <button
                  onClick={() => doMerge(c.person)}
                  disabled={mergeBusy !== null}
                  className="ml-auto rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg disabled:opacity-40"
                >
                  {mergeBusy === c.person.id ? '合并中…' : '合并到当前'}
                </button>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      {kind === 'person' ? (
        <div className="mb-5 rounded-lg border border-white/5 bg-surface p-3">
          <div className="mb-2 flex flex-wrap items-center gap-2">
            <span className="text-sm font-semibold">Gfriends 头像候选</span>
            {gfriends.error ? <span className="text-xs text-muted">（{String(gfriends.error).replace(/^Error:\s*/, '')}）</span> : null}
            {gfriends.data?.items.length === 0 ? <span className="text-xs text-muted">没有匹配的头像</span> : null}
          </div>
          {gfriends.data && gfriends.data.items.length > 0 ? (
            <div className="flex flex-wrap gap-2">
              {gfriends.data.items.slice(0, 12).map((g) => {
                const busy = gfriendBusy === g.category + '/' + g.file
                return (
                  <div key={g.category + '/' + g.file} className="w-24 text-center text-[11px]">
                    <img src={g.url} alt={g.display} loading="lazy" className="mx-auto h-28 w-20 rounded bg-bg object-cover" />
                    <button
                      onClick={() => setAvatar(g)}
                      disabled={gfriendBusy !== ''}
                      className="mt-1 w-full rounded-full border border-white/15 px-2 py-0.5 text-muted hover:text-fg disabled:opacity-40"
                    >
                      {busy ? '设置中…' : '设为头像'}
                    </button>
                  </div>
                )
              })}
            </div>
          ) : null}
        </div>
      ) : null}

      {works.isLoading ? <div className="py-8 text-sm text-muted">加载中…</div> : null}
      {works.data ? <PosterGrid works={works.data.items} /> : null}
    </div>
  )
}

export function PersonPage() {
  return <EntityPage kind="person" />
}

export function TagPage() {
  return <EntityPage kind="tag" />
}
