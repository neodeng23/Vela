import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { api, type MergeCandidate, type Person, type Tag, type WorkList } from '../api'
import { AvatarPicker } from '../AvatarPicker'
import { PosterGrid } from '../components'

const REASON_LABELS: Record<string, string> = {
  gfriends_alias: 'Gfriends 别名库命中',
  similar_name: '名字相似',
  same_birthday: '同生日',
}

const CATEGORY_LABELS: Record<string, string> = {
  domestic: '国内演员',
  western: '欧美演员',
  western_adult: '欧美成人演员',
  japanese_adult: '日本成人演员',
  other: '其他演员',
}

function EntityPage({ kind }: { kind: 'person' | 'tag' }) {
  const qc = useQueryClient()
  const params = useParams({ strict: false }) as { id?: string }
  const id = params.id ?? ''
  const numericId = Number(id)
  const [msg, setMsg] = useState('')
  const [mergeBusy, setMergeBusy] = useState<number | null>(null)
  const [catBusy, setCatBusy] = useState(false)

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

  const setCategory = async (category: string) => {
    setCatBusy(true)
    setMsg('')
    try {
      await api(`/api/persons/${id}`, { method: 'PATCH', body: JSON.stringify({ category }) })
      setMsg('已更新演员分类')
      qc.invalidateQueries({ queryKey: [kind, id] })
      qc.invalidateQueries({ queryKey: ['persons'] })
    } catch (e) {
      setMsg('更新分类失败：' + (e as Error).message)
    } finally {
      setCatBusy(false)
    }
  }

  const title = meta.data?.name ?? (kind === 'person' ? '演员' : '标签')
  const person = kind === 'person' ? (meta.data as Person | undefined) : undefined
  const facts: string[] = []
  if (person?.birthday) facts.push(`生日 ${person.birthday}`)
  if (person?.height_cm) facts.push(`${person.height_cm} cm`)
  if (person?.bust_cm && person?.waist_cm && person?.hips_cm) facts.push(`三围 ${person.bust_cm}-${person.waist_cm}-${person.hips_cm}`)
  if (person?.cup) facts.push(`${person.cup} 罩杯`)
  if (person?.birthplace) facts.push(person.birthplace)
  if (person?.debut_year) facts.push(`${person.debut_year} 年出道`)
  if (person?.kana) facts.push(person.kana)
  if (person?.romaji) facts.push(person.romaji)
  if (person?.blood_type) facts.push(`${person.blood_type} 型血`)

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Link to="/" className="text-sm text-muted hover:text-fg">
          ← 首页
        </Link>
        {person?.image_id ? (
          <img src={`/image/${person.image_id}?w=200`} alt={title} className="h-16 w-16 rounded-full object-cover" />
        ) : (
          <span className="flex h-16 w-16 items-center justify-center rounded-full bg-surface2 text-lg font-semibold text-muted">
            {title.slice(0, 1)}
          </span>
        )}
        <h1 className="text-xl font-bold">{title}</h1>
        {person ? (
          <span className="rounded-full bg-white/[0.06] px-2.5 py-0.5 text-xs text-muted">
            {CATEGORY_LABELS[person.category ?? ''] ?? '未分类'}
          </span>
        ) : null}
        {kind === 'person' && meta.data && 'kind' in meta.data && meta.data.kind ? (
          <span className="rounded-full bg-surface2 px-2 py-0.5 text-xs text-muted">{meta.data.kind}</span>
        ) : null}
        {works.data ? <span className="text-xs text-muted">共 {works.data.total} 部</span> : null}
        {facts.length ? <div className="w-full text-xs text-muted">{facts.join(' · ')}</div> : null}
        {person ? (
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <AvatarPicker
              person={person}
              onPicked={() => {
                setMsg('已更新头像')
                qc.invalidateQueries({ queryKey: [kind, id] })
                qc.invalidateQueries({ queryKey: ['persons'] })
              }}
            />
            <label className="flex items-center gap-1.5 text-xs text-muted">
              分类
              <select
                value={person.category ?? 'other'}
                disabled={catBusy}
                onChange={(e) => void setCategory(e.target.value)}
                className="h-8 rounded-full border border-white/10 bg-surface px-2.5 text-xs text-fg outline-none focus:border-white/25"
              >
                {Object.entries(CATEGORY_LABELS).map(([key, label]) => (
                  <option key={key} value={key}>
                    {label}
                  </option>
                ))}
              </select>
            </label>
          </div>
        ) : null}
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
