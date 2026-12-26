import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRightLeft, GitMerge, Search } from 'lucide-react'
import { api, type Person } from '../../api'
import { Modal } from '../../Modal'
import { panel, btn, btnPrimary, input, PageHead, LoadingBox, ErrorBox, EmptyHint } from './shared'

const PERSON_CATEGORY_TABS: { key: string; label: string }[] = [
  { key: '', label: '全部' },
  { key: 'domestic', label: '国内演员' },
  { key: 'western', label: '欧美演员' },
  { key: 'western_adult', label: '欧美成人演员' },
  { key: 'japanese_adult', label: '日本成人演员' },
  { key: 'other', label: '其他演员' },
]

const PERSON_CATEGORY_LABELS: Record<string, string> = {
  domestic: '国内演员',
  western: '欧美演员',
  western_adult: '欧美成人演员',
  japanese_adult: '日本成人演员',
  other: '其他演员',
}

function syncPeopleUrl(category: string, text: string) {
  const url = new URL(window.location.href)
  url.searchParams.set('tab', 'people')
  if (category) url.searchParams.set('category', category)
  else url.searchParams.delete('category')
  if (text.trim()) url.searchParams.set('q', text.trim())
  else url.searchParams.delete('q')
  window.history.replaceState(null, '', url)
}

export function PeopleTab() {
  const initial = new URLSearchParams(window.location.search)
  const [text, setText] = useState(() => initial.get('q') ?? '')
  const [category, setCategory] = useState(() => initial.get('category') ?? '')
  const [mergeOpen, setMergeOpen] = useState(false)
  const q = useQuery({
    queryKey: ['persons', 'admin', category],
    queryFn: () =>
      api<{ items: Person[]; categories?: Record<string, number> }>(
        `/api/persons?limit=2000${category ? `&category=${encodeURIComponent(category)}` : ''}`,
      ),
  })
  const counts = q.data?.categories ?? {}
  const total = Object.values(counts).reduce((n, v) => n + v, 0)
  const items = (q.data?.items ?? []).filter(
    (p) => !text.trim() || p.name.toLowerCase().includes(text.trim().toLowerCase()),
  )
  return (
    <div>
      <PageHead
        title="演员"
        desc="按演员类型分组查看；点进演员页可改分类、更换头像（Gfriends / 本地上传 / 图片地址，支持裁剪）。合并演员：选一个主名，把同名不同人的演员并进去（旧名会记为曾用名，之后自动归类）。"
        actions={
          <button type="button" onClick={() => setMergeOpen(true)} className={`${btn} h-8`}>
            <GitMerge className="h-3.5 w-3.5" /> 合并演员
          </button>
        }
      />
      <div className="mb-3 flex flex-wrap gap-1.5">
        {PERSON_CATEGORY_TABS.map((t) => {
          const n = t.key ? (counts[t.key] ?? 0) : total
          const active = category === t.key
          return (
            <button
              key={t.key || 'all'}
              type="button"
              onClick={() => {
                setCategory(t.key)
                syncPeopleUrl(t.key, text)
              }}
              className={`h-8 rounded-full px-3.5 text-xs transition-colors ${
                active ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
              }`}
            >
              {t.label} <span className={active ? 'opacity-70' : 'text-dim'}>{n}</span>
            </button>
          )
        })}
      </div>
      <div className="relative mb-3 max-w-72">
        <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
        <input
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            syncPeopleUrl(category, e.target.value)
          }}
          placeholder="筛选演员名…"
          className={`${input} w-full pl-9`}
        />
      </div>
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : items.length === 0 ? <EmptyHint>没有演员</EmptyHint> : (
        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-5">
          {items.map((p) => (
            <Link key={p.id} to="/person/$id" params={{ id: String(p.id) }} className={`${panel} flex items-center gap-3 p-2.5 transition-colors hover:border-white/20`}>
              {p.image_id ? (
                <img src={`/image/${p.image_id}?w=200`} alt={p.name} loading="lazy" decoding="async" className="h-11 w-11 shrink-0 rounded-full object-cover" />
              ) : (
                <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-surface2 text-sm font-semibold text-muted">{p.name.slice(0, 1)}</span>
              )}
              <span className="min-w-0">
                <span className="block truncate text-[13px] font-medium">{p.name}</span>
                <span className="block text-[11px] text-muted">{p.work_count ?? 0} 部作品</span>
                <span className="block truncate text-[10px] text-dim">{PERSON_CATEGORY_LABELS[p.category ?? ''] ?? '未分类'}</span>
              </span>
            </Link>
          ))}
        </div>
      )}
      {mergeOpen ? <PersonMergeDialog onClose={() => setMergeOpen(false)} /> : null}
    </div>
  )
}

function PersonMergeDialog({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient()
  const [target, setTarget] = useState<Person | null>(null)
  const [source, setSource] = useState<Person | null>(null)
  const [text, setText] = useState('')
  const [active, setActive] = useState<'target' | 'source'>('target')
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  const q = useQuery({
    queryKey: ['persons', 'merge-all'],
    queryFn: () => api<{ items: Person[] }>('/api/persons?limit=2000'),
  })
  const items = (q.data?.items ?? []).filter((p) => {
    if (target && p.id === target.id) return false
    if (source && p.id === source.id) return false
    const t = text.trim().toLowerCase()
    if (!t) return true
    return (
      p.name.toLowerCase().includes(t) ||
      (p.aliases ?? []).some((a) => a.toLowerCase().includes(t))
    )
  })
  const pick = (p: Person) => {
    if (active === 'target') setTarget(p)
    else setSource(p)
    setActive(active === 'target' ? 'source' : 'target')
    setText('')
  }
  const doMerge = async () => {
    if (!target || !source) return
    if (!confirm(`把「${source.name}」合并到「${target.name}」？\n「${source.name}」的作品与别名会并入「${target.name}」，旧名会记成曾用名；之后刮削/导入遇到旧名会自动归到「${target.name}」。`)) return
    setBusy(true)
    setMsg('')
    try {
      await api('/api/persons/merge', { method: 'POST', body: JSON.stringify({ source_id: source.id, target_id: target.id }) })
      setMsg(`已把「${source.name}」合并到「${target.name}」`)
      setSource(null)
      await qc.invalidateQueries({ queryKey: ['persons'] })
      await qc.invalidateQueries({ queryKey: ['person-merge-candidates'] })
    } catch (e) {
      setMsg('合并失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const slot = (label: string, p: Person | null, which: 'target' | 'source') => (
    <button
      type="button"
      onClick={() => setActive(which)}
      className={`flex min-h-[64px] w-full items-center gap-3 rounded-xl border p-3 text-left transition-colors ${
        active === which ? 'border-accent/60 bg-accent/[0.06]' : 'border-white/10 bg-bg/60 hover:border-white/25'
      }`}
    >
      <span className="shrink-0 text-[11px] text-dim">{label}</span>
      {p ? (
        <span className="flex min-w-0 items-center gap-2">
          {p.image_id ? (
            <img src={`/image/${p.image_id}?w=200`} alt="" className="h-9 w-9 shrink-0 rounded-full object-cover" />
          ) : (
            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-surface2 text-xs text-muted">{p.name.slice(0, 1)}</span>
          )}
          <span className="min-w-0">
            <span className="block truncate text-sm font-medium">{p.name}</span>
            <span className="block text-[11px] text-muted">
              {p.work_count ?? 0} 部 · {PERSON_CATEGORY_LABELS[p.category ?? ''] ?? '未分类'}
            </span>
          </span>
        </span>
      ) : (
        <span className="text-xs text-dim">{active === which ? '在下面列表里点选一位演员' : '点击后从列表选择'}</span>
      )}
    </button>
  )
  return (
    <Modal open title="合并演员" subtitle="选择保留的主名（主演员）和要被并入的演员；合并后旧名作为曾用名保留" onClose={onClose} widthClass="max-w-2xl">
      <div className="space-y-3 text-xs">
        <div className="grid gap-2 sm:grid-cols-[1fr_auto_1fr] sm:items-center">
          {slot('主演员（保留）', target, 'target')}
          <ArrowRightLeft className="mx-auto hidden h-4 w-4 text-dim sm:block" />
          {slot('并入（合并后消失）', source, 'source')}
        </div>
        <div className="relative">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
          <input
            autoFocus
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={`搜索演员名或别名，为「${active === 'target' ? '主演员' : '并入演员'}」选人…`}
            className={`${input} w-full pl-9`}
          />
        </div>
        <div className={`${panel} max-h-72 overflow-y-auto p-1`}>
          {q.isLoading ? (
            <div className="p-3 text-muted">加载演员…</div>
          ) : items.length === 0 ? (
            <div className="p-3 text-dim">没有匹配的演员</div>
          ) : (
            items.slice(0, 300).map((p) => (
              <button
                key={p.id}
                type="button"
                onClick={() => pick(p)}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left hover:bg-white/[0.06]"
              >
                {p.image_id ? (
                  <img src={`/image/${p.image_id}?w=200`} alt="" loading="lazy" className="h-8 w-8 shrink-0 rounded-full object-cover" />
                ) : (
                  <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-surface2 text-[11px] text-muted">{p.name.slice(0, 1)}</span>
                )}
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] text-fg">{p.name}</span>
                  <span className="block truncate text-[11px] text-dim">
                    {(p.aliases ?? []).slice(0, 3).join(' / ') || PERSON_CATEGORY_LABELS[p.category ?? ''] || '未分类'}
                  </span>
                </span>
                <span className="shrink-0 text-[11px] text-muted">{p.work_count ?? 0} 部</span>
              </button>
            ))
          )}
        </div>
        {msg ? <div className="text-muted">{msg}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className={`${btn} h-9`}>
            关闭
          </button>
          <button type="button" onClick={() => void doMerge()} disabled={busy || !target || !source} className={`${btnPrimary} h-9`}>
            {busy ? '合并中…' : '确认合并'}
          </button>
        </div>
      </div>
    </Modal>
  )
}
