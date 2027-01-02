import { confirmAction } from '../confirm'
import { useEffect, useState } from 'react'
import type { ChangeEvent } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { ChevronLeft } from 'lucide-react'
import { api, type MergeCandidate, type Person, type Tag, type WorkList } from '../api'
import { useAutoLoadMore } from '../infinite'
import { AvatarPicker } from '../AvatarPicker'
import { PosterGrid } from '../components'
import { Modal } from '../Modal'
import { useLibraryFilter } from '../libraryFilter'
import { TagFilterBar } from '../TagFilter'
import { useAppBack } from '../useAppBack'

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
  const [dismissBusy, setDismissBusy] = useState<number | null>(null)
  const [catBusy, setCatBusy] = useState(false)
  const [editOpen, setEditOpen] = useState(false)
  const [profileBusy, setProfileBusy] = useState(false)
  const [tagIds, setTagIds] = useState<number[]>([])
  const { selectedParam, filtered, clear: clearLibraryFilter } = useLibraryFilter()
  const goBack = useAppBack('/')

  // 切换侧栏媒体库选择后清空已选标签
  useEffect(() => {
    setTagIds([])
  }, [selectedParam])

  const meta = useQuery({
    queryKey: [kind, id],
    enabled: !!id,
    queryFn: () => api<Person | Tag>(`/api/${kind === 'person' ? 'persons' : 'tags'}/${id}`),
  })
  const works = useInfiniteQuery({
    queryKey: ['works', kind, id, selectedParam, tagIds.join(',')],
    enabled: !!id,
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const qs = new URLSearchParams({
        [`${kind}_id`]: id,
        limit: '120',
        page: String(pageParam),
      })
      if (selectedParam) qs.set('library', selectedParam)
      if (kind === 'person' && tagIds.length) qs.set('tag_ids', tagIds.join(','))
      return api<WorkList>(`/api/works?${qs.toString()}`)
    },
    getNextPageParam: (last) => {
      const loaded = last.page * last.limit
      return loaded < last.total ? last.page + 1 : undefined
    },
  })
  // 演员页的标签数字 = 该演员（+当前媒体库选择）下的面料计数，不是全库数字
  const contentTags = useQuery({
    queryKey: ['entity-tags', kind, id, selectedParam],
    enabled: kind === 'person' && !!id,
    queryFn: () => {
      const qs = new URLSearchParams({ limit: '500', person_id: id })
      if (selectedParam) qs.set('library', selectedParam)
      return api<{ items: Tag[] }>(`/api/tags?${qs.toString()}`)
    },
  })
  const setSentinel = useAutoLoadMore({
    hasNextPage: works.hasNextPage,
    isFetchingNextPage: works.isFetchingNextPage,
    fetchNextPage: works.fetchNextPage,
  })
  const candidates = useQuery({
    queryKey: ['person-merge-candidates', id],
    enabled: kind === 'person' && numericId > 0,
    retry: false,
    queryFn: () => api<{ items: MergeCandidate[] }>(`/api/persons/${id}/merge-candidates`),
  })

  const doMerge = async (other: Person) => {
    if (!(await confirmAction(`把「${other.name}」合并到当前演员「${meta.data?.name ?? id}」？\n来源演员会保留墓碑，作品/别名迁到当前演员。`))) return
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

  const dismissCandidate = async (other: Person) => {
    setDismissBusy(other.id)
    setMsg('')
    try {
      await api(`/api/persons/${numericId}/merge-candidates/dismiss`, {
        method: 'POST',
        body: JSON.stringify({ other_id: other.id }),
      })
      setMsg(`已标记「${other.name}」不是同一演员，不再提示`)
      qc.invalidateQueries({ queryKey: ['person-merge-candidates', id] })
    } catch (e) {
      setMsg('标记失败：' + (e as Error).message)
    } finally {
      setDismissBusy(null)
    }
  }

  const scrapeProfile = async () => {
    setProfileBusy(true)
    setMsg('')
    try {
      const res = await api<{ status: string; source?: string; fields?: string[]; error?: string }>(
        `/api/persons/${id}/scrape-profile`,
        { method: 'POST' },
      )
      if (res.status === 'ok') setMsg(`已从 ${res.source ?? '资料源'} 更新 ${res.fields?.length ?? 0} 项资料`)
      else if (res.status === 'skipped') setMsg('该演员分类暂无可用的资料源')
      else if (res.status === 'not_found') setMsg('资料源没有找到这位演员')
      else setMsg(`抓取失败：${res.error ?? res.status}`)
      qc.invalidateQueries({ queryKey: [kind, id] })
    } catch (e) {
      setMsg('抓取失败：' + (e as Error).message)
    } finally {
      setProfileBusy(false)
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
  const ageOf = (birthday?: string): number | null => {
    if (!birthday) return null
    const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(birthday)
    if (!m) return null
    const b = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
    if (Number.isNaN(b.getTime())) return null
    const now = new Date()
    let age = now.getFullYear() - b.getFullYear()
    const md = now.getMonth() - b.getMonth()
    if (md < 0 || (md === 0 && now.getDate() < b.getDate())) age--
    return age >= 0 && age < 130 ? age : null
  }
  const facts: { label: string; value: string }[] = []
  if (person?.birthday) {
    const age = ageOf(person.birthday)
    facts.push({ label: '生日', value: age != null ? `${person.birthday}（${age} 岁）` : person.birthday })
  }
  if (person?.height_cm) facts.push({ label: '身高', value: `${person.height_cm} cm` })
  if (person?.bust_cm || person?.waist_cm || person?.hips_cm) {
    facts.push({
      label: '三围',
      value: [person.bust_cm, person.waist_cm, person.hips_cm].map((v) => (v ? String(v) : '—')).join(' / ') + ' cm',
    })
  }
  if (person?.cup) facts.push({ label: '罩杯', value: person.cup })
  if (person?.birthplace) facts.push({ label: '出生地', value: person.birthplace })
  if (person?.blood_type) facts.push({ label: '血型', value: `${person.blood_type} 型` })
  if (person?.debut_year) facts.push({ label: '出道年', value: `${person.debut_year} 年` })
  if (person?.kana) facts.push({ label: '假名', value: person.kana })
  if (person?.romaji) facts.push({ label: '罗马字', value: person.romaji })
  const aliases = (person?.aliases ?? []).filter((a) => a && a !== person?.name)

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
      </div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        {person?.image_id ? (
          <img src={`/image/${person.image_id}?w=200`} alt={title} className="h-16 w-16 rounded-full object-cover" loading="lazy" decoding="async" />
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
        {works.data ? <span className="text-xs text-muted">共 {works.data.pages[0]?.total ?? 0} 部</span> : null}
        {person ? (
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <button type="button" onClick={() => setEditOpen(true)} className="h-8 rounded-full border border-white/10 px-3 text-xs text-muted hover:text-fg">编辑资料</button>
            {person.scrape_profile ? (
              <button
                type="button"
                onClick={() => void scrapeProfile()}
                disabled={profileBusy}
                className="h-8 rounded-full border border-white/10 px-3 text-xs text-muted hover:text-fg disabled:opacity-40"
              >
                {profileBusy ? '抓取中…' : '抓取资料'}
              </button>
            ) : null}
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

      {person ? (
        <div className="mb-5 rounded-xl border border-white/[0.06] bg-surface p-4 text-xs">
          <div className="grid grid-cols-2 gap-x-6 gap-y-2 sm:grid-cols-3 lg:grid-cols-4">
            <div>
              <div className="text-dim">分类</div>
              <div className="mt-0.5 text-fg">{CATEGORY_LABELS[person.category ?? ''] ?? '未分类'}</div>
            </div>
            <div>
              <div className="text-dim">作品数</div>
              <div className="mt-0.5 text-fg">{works.data?.pages[0]?.total ?? 0} 部</div>
            </div>
            {facts.map((f) => (
              <div key={f.label}>
                <div className="text-dim">{f.label}</div>
                <div className="mt-0.5 text-fg">{f.value}</div>
              </div>
            ))}
          </div>
          {aliases.length > 0 ? (
            <div className="mt-3 border-t border-white/[0.06] pt-3">
              <div className="mb-1.5 text-dim">曾用名 / 别名</div>
              <div className="flex flex-wrap gap-1.5">
                {aliases.map((a) => (
                  <span key={a} className="rounded-full bg-white/[0.06] px-2.5 py-0.5 text-[11px] text-muted">
                    {a}
                  </span>
                ))}
              </div>
            </div>
          ) : null}
          {facts.length === 0 && aliases.length === 0 ? (
            <div className="mt-2 text-[11px] text-dim">暂无更多资料（可点「编辑资料」补充{person.scrape_profile ? '，或点「抓取资料」自动获取' : ''}）。</div>
          ) : null}
        </div>
      ) : null}

      {kind === 'person' && (candidates.data?.items.length ?? 0) > 0 ? (
        <div className="mb-5 rounded-lg border border-white/5 bg-surface p-3">
          <div className="mb-1 text-sm font-semibold">可能重复的演员</div>
          <div className="mb-2 text-[11px] text-dim">按名字相似或 Gfriends 头像匹配；点「不是同一人」后两边都不再提示。</div>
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
                  onClick={() => dismissCandidate(c.person)}
                  disabled={dismissBusy !== null || mergeBusy !== null}
                  className="ml-auto rounded-full border border-white/10 px-3 py-1 text-dim hover:text-fg disabled:opacity-40"
                >
                  {dismissBusy === c.person.id ? '处理中…' : '不是同一人'}
                </button>
                <button
                  onClick={() => doMerge(c.person)}
                  disabled={mergeBusy !== null || dismissBusy !== null}
                  className="rounded-full border border-white/15 px-3 py-1 text-muted hover:text-fg disabled:opacity-40"
                >
                  {mergeBusy === c.person.id ? '合并中…' : '合并到当前'}
                </button>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      {kind === 'person' ? (
        <TagFilterBar
          tags={contentTags.data?.items ?? []}
          selected={tagIds}
          onClear={() => setTagIds([])}
          onToggle={(tagId) =>
            setTagIds((prev) => (prev.includes(tagId) ? prev.filter((x) => x !== tagId) : [...prev, tagId]))
          }
        />
      ) : null}
      {works.isLoading ? <div className="py-8 text-sm text-muted">加载中…</div> : null}
      {works.data && (works.data.pages[0]?.total ?? 0) === 0 && filtered ? (
        <div className="py-8 text-sm text-muted">
          当前媒体库筛选下没有作品。
          <button
            type="button"
            onClick={clearLibraryFilter}
            className="ml-2 text-fg underline underline-offset-2 hover:text-accent"
          >
            显示全部媒体库
          </button>
        </div>
      ) : works.data ? (
        <PosterGrid works={works.data.pages.flatMap((p) => p.items)} />
      ) : null}
      <div ref={setSentinel} aria-hidden className="h-px" />
      {works.isFetchingNextPage ? <div className="mt-8 flex justify-center text-sm text-muted">加载中…</div> : null}
      {person && editOpen ? (
        <PersonEditModal
          person={person}
          onClose={() => setEditOpen(false)}
          onSaved={() => {
            setEditOpen(false)
            setMsg('已保存演员资料')
            qc.invalidateQueries({ queryKey: [kind, id] })
            qc.invalidateQueries({ queryKey: ['persons'] })
          }}
        />
      ) : null}
    </div>
  )
}

export function PersonPage() {
  return <EntityPage kind="person" />
}

export function TagPage() {
  return <EntityPage kind="tag" />
}


function PersonEditModal({ person, onClose, onSaved }: { person: Person; onClose: () => void; onSaved: () => void }) {
  const [form, setForm] = useState({
    kana: person.kana ?? '',
    romaji: person.romaji ?? '',
    birthday: person.birthday ?? '',
    height_cm: person.height_cm ? String(person.height_cm) : '',
    bust_cm: person.bust_cm ? String(person.bust_cm) : '',
    waist_cm: person.waist_cm ? String(person.waist_cm) : '',
    hips_cm: person.hips_cm ? String(person.hips_cm) : '',
    cup: person.cup ?? '',
    birthplace: person.birthplace ?? '',
    blood_type: person.blood_type ?? '',
    debut_year: person.debut_year ? String(person.debut_year) : '',
  })
  const [aliases, setAliases] = useState((person.aliases ?? []).join('\n'))
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const set = (k: keyof typeof form) => (e: ChangeEvent<HTMLInputElement>) => setForm((f) => ({ ...f, [k]: e.target.value }))
  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      const num = (s: string) => {
        const n = Number(s)
        return Number.isFinite(n) && n > 0 ? Math.round(n) : 0
      }
      await api(`/api/persons/${person.id}`, {
        method: 'PATCH',
        body: JSON.stringify({
          ...form,
          height_cm: num(form.height_cm), bust_cm: num(form.bust_cm), waist_cm: num(form.waist_cm),
          hips_cm: num(form.hips_cm), debut_year: num(form.debut_year),
          aliases: aliases.split('\n').map((s) => s.trim()).filter(Boolean),
        }),
      })
      onSaved()
    } catch (e) {
      setErr('保存失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const field = (label: string, key: keyof typeof form, placeholder = '') => (
    <label className="block text-xs text-muted">{label}
      <input value={form[key]} onChange={set(key)} placeholder={placeholder} className="mt-1 h-8 w-full rounded-lg border border-white/10 bg-bg px-2 text-sm text-fg outline-none focus:border-white/25" />
    </label>
  )
  return (
    <Modal open title={`编辑演员资料 · ${person.name}`} onClose={onClose} widthClass="max-w-2xl">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
        {field('假名', 'kana')}
        {field('罗马字', 'romaji')}
        {field('生日 (YYYY-MM-DD)', 'birthday', '1991-06-29')}
        {field('身高 cm', 'height_cm')}
        {field('胸围 cm', 'bust_cm')}
        {field('腰围 cm', 'waist_cm')}
        {field('臀围 cm', 'hips_cm')}
        {field('罩杯', 'cup')}
        {field('出生地', 'birthplace')}
        {field('血型', 'blood_type')}
        {field('出道年', 'debut_year')}
      </div>
      <label className="mt-3 block text-xs text-muted">别名（一行一个）
        <textarea value={aliases} onChange={(e) => setAliases(e.target.value)} rows={4} className="mt-1 w-full rounded-lg border border-white/10 bg-bg px-2 py-1.5 text-sm text-fg outline-none focus:border-white/25" />
      </label>
      {err ? <div className="mt-2 text-xs text-red-400">{err}</div> : null}
      <div className="mt-4 flex justify-end gap-2">
        <button type="button" onClick={onClose} className="h-9 rounded-lg border border-white/10 px-3 text-sm text-muted hover:text-fg">取消</button>
        <button type="button" onClick={save} disabled={busy} className="h-9 rounded-lg bg-accent px-4 text-sm font-medium text-bg disabled:opacity-50">{busy ? '保存中…' : '保存'}</button>
      </div>
    </Modal>
  )
}
