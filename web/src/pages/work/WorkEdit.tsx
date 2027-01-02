import { useEffect, useRef, useState } from 'react'
import { Plus, X } from 'lucide-react'
import { api, type Person, type WorkDetail } from '../../api'
import { Modal } from '../../Modal'

function castOf(work: WorkDetail): { id: number; name: string }[] {
  const out: { id: number; name: string }[] = []
  for (const p of work.persons ?? []) {
    if (p.role !== 'actor' && p.role !== 'actress') continue
    if (!out.some((x) => x.id === p.person_id)) out.push({ id: p.person_id, name: p.name })
  }
  return out
}

export function WorkEditForm({ work, onDone }: { work: WorkDetail; onDone: () => void }) {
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
  const initialCast = useRef(castOf(work)).current
  const [cast, setCast] = useState<{ id: number; name: string }[]>(initialCast)
  const [actorQuery, setActorQuery] = useState('')
  const [actorResults, setActorResults] = useState<Person[]>([])
  const [actorBusy, setActorBusy] = useState(false)
  const [actorMsg, setActorMsg] = useState('')
  const [msg, setMsg] = useState('')
  const [saving, setSaving] = useState(false)
  const [actionBusy, setActionBusy] = useState('')
  // 删除刮削 / 删除封面走弹窗二次确认（不再用浏览器原生 confirm）。
  const [confirmKind, setConfirmKind] = useState<'clear' | 'cover' | null>(null)
  // series 没有自己的海报（挂在分集上）——没有图可删时置灰「删除封面」。
  const hasCoverImages = (work.images ?? []).some(
    (im) => im.kind === 'poster' || im.kind === 'backdrop' || im.kind === 'still',
  )

  const clearScrape = async () => {
    if (actionBusy) return
    setConfirmKind(null)
    setActionBusy('clear')
    setMsg('')
    try {
      await api(`/api/works/${work.id}/scrape/clear`, { method: 'POST' })
      onDone()
    } catch (e) {
      setMsg((e as Error).message)
    } finally {
      setActionBusy('')
    }
  }

  const deleteCover = async () => {
    if (actionBusy) return
    setConfirmKind(null)
    setActionBusy('cover')
    setMsg('')
    try {
      await api(`/api/works/${work.id}/cover`, { method: 'DELETE' })
      onDone()
    } catch (e) {
      setMsg((e as Error).message)
    } finally {
      setActionBusy('')
    }
  }

  useEffect(() => {
    const q = actorQuery.trim()
    if (!q) {
      setActorResults([])
      return
    }
    let cancelled = false
    const timer = window.setTimeout(() => {
      api<{ items: Person[] }>(`/api/persons?q=${encodeURIComponent(q)}&limit=20`)
        .then((res) => {
          if (!cancelled) setActorResults((res.items ?? []).filter((p) => !cast.some((c) => c.id === p.id)))
        })
        .catch(() => {
          if (!cancelled) setActorResults([])
        })
    }, 200)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [actorQuery, cast])

  const addActor = (p: { id: number; name: string }) => {
    setCast((prev) => (prev.some((c) => c.id === p.id) ? prev : [...prev, p]))
    setActorQuery('')
    setActorResults([])
    setActorMsg('')
  }
  const createActor = async () => {
    const name = actorQuery.trim()
    if (!name || actorBusy) return
    setActorBusy(true)
    setActorMsg('')
    try {
      const res = await api<{ person: Person; existing?: boolean }>('/api/persons', {
        method: 'POST',
        body: JSON.stringify({ name, category: work.kind === 'jav' ? 'japanese_adult' : '' }),
      })
      addActor({ id: res.person.id, name: res.person.name })
    } catch (e) {
      setActorMsg('新建演员失败：' + (e as Error).message)
    } finally {
      setActorBusy(false)
    }
  }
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
    const castIds = cast.map((c) => c.id)
    if (castIds.length !== initialCast.length || castIds.some((id, i) => id !== initialCast[i].id)) {
      body.person_ids = castIds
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
      <div className="mt-3 rounded-lg border border-white/10 bg-bg/40 p-3">
        <div className={labelCls}>演员</div>
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
          {cast.map((c) => (
            <span key={c.id} className="flex items-center gap-1 rounded-full border border-white/15 bg-surface px-2.5 py-1 text-xs">
              {c.name}
              <button
                type="button"
                aria-label={`移除 ${c.name}`}
                onClick={() => setCast((prev) => prev.filter((x) => x.id !== c.id))}
                className="text-dim hover:text-fg"
              >
                <X className="h-3 w-3" />
              </button>
            </span>
          ))}
          {cast.length === 0 ? <span className="text-[11px] text-dim">还没有演员</span> : null}
        </div>
        <div className="relative mt-2 max-w-sm">
          <input
            value={actorQuery}
            onChange={(e) => setActorQuery(e.target.value)}
            placeholder="搜索现有演员，或输入名字新建…"
            className={inputCls}
            onKeyDown={(e) => {
              if (e.key !== 'Enter') return
              e.preventDefault()
              if (actorResults.length > 0) addActor({ id: actorResults[0].id, name: actorResults[0].name })
              else void createActor()
            }}
          />
          {actorQuery.trim() ? (
            <div className="absolute left-0 right-0 top-full z-20 mt-1 max-h-56 overflow-y-auto rounded-lg border border-white/10 bg-surface p-1 shadow-xl">
              {actorResults.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => addActor({ id: p.id, name: p.name })}
                  className="flex w-full items-center justify-between gap-2 rounded px-2 py-1.5 text-left text-xs hover:bg-white/[0.06]"
                >
                  <span className="truncate">{p.name}</span>
                  <span className="shrink-0 text-[10px] text-dim">{p.work_count ?? 0} 部</span>
                </button>
              ))}
              {!actorResults.some((p) => p.name.toLowerCase() === actorQuery.trim().toLowerCase()) ? (
                <button
                  type="button"
                  disabled={actorBusy}
                  onClick={() => void createActor()}
                  className="flex w-full items-center gap-1 rounded px-2 py-1.5 text-left text-xs text-accent hover:bg-white/[0.06] disabled:opacity-40"
                >
                  <Plus className="h-3 w-3" /> 新建演员「{actorQuery.trim()}」
                </button>
              ) : null}
            </div>
          ) : null}
        </div>
        {actorMsg ? <div className="mt-1 text-xs text-red-400">{actorMsg}</div> : null}
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-3">
        <button onClick={save} disabled={saving || !!actionBusy} className="rounded-full bg-accent px-4 py-1.5 text-xs font-medium text-white disabled:opacity-40">
          {saving ? '保存中…' : '保存字段'}
        </button>
        <button
          onClick={() => setConfirmKind('clear')}
          disabled={saving || !!actionBusy}
          className="rounded-full border border-red-400/40 px-4 py-1.5 text-xs text-red-300 transition-colors hover:border-red-400/70 disabled:opacity-40"
        >
          {actionBusy === 'clear' ? '删除中…' : '删除刮削'}
        </button>
        <button
          onClick={() => setConfirmKind('cover')}
          disabled={saving || !!actionBusy || !hasCoverImages}
          title={hasCoverImages ? undefined : '没有可删除的封面'}
          className="rounded-full border border-red-400/40 px-4 py-1.5 text-xs text-red-300 transition-colors hover:border-red-400/70 disabled:opacity-40"
        >
          {actionBusy === 'cover' ? '删除中…' : '删除封面'}
        </button>
        <span className="text-xs text-muted">修改过的字段会标记为用户所有，刮削不会覆盖</span>
        {msg ? <span className="text-xs text-red-400">{msg}</span> : null}
      </div>
      <Modal
        open={confirmKind !== null}
        onClose={() => setConfirmKind(null)}
        title={confirmKind === 'clear' ? '删除刮削' : '删除封面'}
        subtitle={work.title}
        widthClass="max-w-md"
      >
        <div className="space-y-4">
          <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] p-3 text-xs leading-relaxed text-red-200">
            {confirmKind === 'clear'
              ? '清空所有刮削文字信息？标题恢复为番号/文件名，演员、标签、刮削记录一并删除，不可恢复。'
              : '删除这部作品的封面和剧照图片？不可恢复。'}
          </div>
          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setConfirmKind(null)}
              className="h-9 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg"
            >
              取消
            </button>
            <button
              type="button"
              disabled={!!actionBusy}
              onClick={() => {
                if (confirmKind === 'clear') void clearScrape()
                else if (confirmKind === 'cover') void deleteCover()
              }}
              className="h-9 rounded-full bg-red-600 px-5 text-xs font-medium text-white disabled:opacity-40"
            >
              {actionBusy === 'clear' || actionBusy === 'cover' ? '删除中…' : '确认删除'}
            </button>
          </div>
        </div>
      </Modal>
    </div>
  )
}
