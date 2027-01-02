import { confirmAction } from '../../confirm'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, ScanLine, Search } from 'lucide-react'
import { api, type Library, type WorkCard } from '../../api'
import { Modal } from '../../Modal'
import { fmtBytes } from '../../format'
import { panel, btn, btnPrimary, input, PageHead, Notice, LoadingBox, ErrorBox, EmptyHint } from './shared'

type UnmatchedItem = { id: number; library_id: number; library_name: string; relative_path: string; file_name: string; size_bytes: number; parsed_number?: string; parse_error?: string }

export function UnmatchedTab({ initialLibFilter = 'all' }: { initialLibFilter?: string }) {
  const qc = useQueryClient()
  const [libFilter, setLibFilter] = useState(initialLibFilter)
  const [text, setText] = useState('')
  const [msg, setMsg] = useState('')
  const [rescanning, setRescanning] = useState<number | null>(null)
  const [createFor, setCreateFor] = useState<UnmatchedItem | null>(null)
  const [attachFor, setAttachFor] = useState<UnmatchedItem | null>(null)
  const [busyId, setBusyId] = useState<number | null>(null)
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [batching, setBatching] = useState(false)
  const q = useQuery({
    queryKey: ['unmatched', libFilter],
    queryFn: () =>
      api<{ items: UnmatchedItem[] }>(
        libFilter === 'all'
          ? '/api/unmatched?limit=500'
          : `/api/unmatched?library_id=${encodeURIComponent(libFilter)}&limit=500`,
      ),
  })
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const libraries = libs.data?.items ?? []
  const items = (q.data?.items ?? []).filter((it) => {
    if (libFilter !== 'all' && String(it.library_id) !== libFilter) return false
    const needle = text.trim().toLowerCase()
    if (!needle) return true
    return it.relative_path.toLowerCase().includes(needle) || it.file_name.toLowerCase().includes(needle) || (it.parse_error ?? '').toLowerCase().includes(needle)
  })
  const selectedIds = items.filter((it) => selected.has(it.id)).map((it) => it.id)
  const allSelected = items.length > 0 && selectedIds.length === items.length
  const toggleAll = () =>
    setSelected(allSelected ? new Set() : new Set(items.map((it) => it.id)))
  const toggleOne = (id: number) =>
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  // 批量忽略：放过去不再管（离开未匹配池，文件本身不动）
  const ignoreSelected = async () => {
    if (selectedIds.length === 0) return
    if (!(await confirmAction(`忽略所选 ${selectedIds.length} 个未匹配文件？它们会离开未匹配列表，文件本身不动。`))) return
    setBatching(true)
    setMsg('')
    try {
      const res = await api<{ ignored: number }>('/api/unmatched/ignore', {
        method: 'POST',
        body: JSON.stringify({ ids: selectedIds }),
      })
      setMsg(`已忽略 ${res.ignored} 个文件（文件本身未动）`)
      setSelected(new Set())
      refreshAfterAction()
    } catch (e) {
      setMsg('批量忽略失败：' + (e as Error).message)
    } finally {
      setBatching(false)
    }
  }
  const refreshAfterAction = () => {
    qc.invalidateQueries({ queryKey: ['unmatched'] })
    qc.invalidateQueries({ queryKey: ['libraries'] })
    qc.invalidateQueries({ queryKey: ['works'] })
  }
  const ignore = async (it: UnmatchedItem) => {
    if (!(await confirmAction(`忽略「${it.file_name}」？之后不再出现在未匹配列表（文件本身不动）。`))) return
    setBusyId(it.id)
    setMsg('')
    try {
      await api(`/api/unmatched/${it.id}/ignore`, { method: 'POST' })
      setMsg(`已忽略「${it.file_name}」`)
      setSelected((prev) => {
        if (!prev.has(it.id)) return prev
        const next = new Set(prev)
        next.delete(it.id)
        return next
      })
      refreshAfterAction()
    } catch (e) {
      setMsg('忽略失败：' + (e as Error).message)
    } finally {
      setBusyId(null)
    }
  }
  const rescan = async (it: UnmatchedItem) => {
    if (!(await confirmAction(`重新扫描「${it.library_name}」？只触发扫描，不会删除文件。`))) return
    setRescanning(it.library_id)
    setMsg('')
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${it.library_id}/scan`, { method: 'POST' })
      setMsg(`已启动「${it.library_name}」扫描任务 #${res.job_id}`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('重新扫描失败：' + (e as Error).message)
    } finally {
      setRescanning(null)
    }
  }
  return (
    <div>
      <PageHead title="未匹配" desc="扫描后未能识别番号或匹配到作品的视频文件。最多加载 500 条；可批量勾选忽略（离开列表、文件不动），或重扫所在媒体库、挂到作品/新建作品。" />
      <Notice text={msg} />
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <label className="flex shrink-0 items-center gap-1.5 text-xs text-muted">
          <input type="checkbox" checked={allSelected} onChange={toggleAll} aria-label="全选当前列表" className="h-3.5 w-3.5 accent-current" />
          全选当前
        </label>
        <button
          type="button"
          onClick={ignoreSelected}
          disabled={selectedIds.length === 0 || batching}
          className={`${btn} h-8 border-amber-500/30 px-3 text-amber-200`}
        >
          {batching ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : null}
          批量忽略（{selectedIds.length}）
        </button>
        <div className="relative min-w-48 flex-1 sm:max-w-72">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
          <input value={text} onChange={(e) => setText(e.target.value)} placeholder="筛选文件名 / 错误…" className={`${input} w-full pl-9`} />
        </div>
        <select
          value={libFilter}
          onChange={(e) => {
            setLibFilter(e.target.value)
            setSelected(new Set())
          }}
          className={input}
          aria-label="按媒体库筛选"
        >
          <option value="all">全部媒体库</option>
          {libraries.map((l) => <option key={l.id} value={String(l.id)}>{l.name}（{l.unmatched_count}）</option>)}
        </select>
        <span className="ml-auto text-xs text-muted">显示 {items.length} / 已加载 {(q.data?.items ?? []).length}</span>
      </div>
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : items.length === 0 ? <EmptyHint>没有未匹配文件</EmptyHint> : (
        <div className={`${panel} overflow-hidden`}>
          {items.map((it) => (
            <div
              key={it.id}
              className={`flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-white/[0.05] px-4 py-3 last:border-0 ${
                selected.has(it.id) ? 'bg-white/[0.035]' : ''
              }`}
            >
              <input
                type="checkbox"
                checked={selected.has(it.id)}
                onChange={() => toggleOne(it.id)}
                aria-label={`选择 ${it.file_name}`}
                className="h-3.5 w-3.5 shrink-0 accent-current"
              />
              <div className="min-w-0 flex-1 basis-64">
                <div className="truncate text-sm">{it.file_name}</div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-dim" title={it.relative_path}>{it.relative_path}</div>
              </div>
              <span className="rounded bg-white/[0.06] px-2 py-0.5 text-[11px] text-muted">{it.library_name}</span>
              {it.size_bytes ? <span className="text-[11px] text-dim">{fmtBytes(it.size_bytes)}</span> : null}
              {it.parsed_number ? <span className="font-mono text-[11px] text-sky-300">{it.parsed_number}</span> : null}
              {it.parse_error ? <span className="max-w-48 truncate text-[11px] text-amber-300" title={it.parse_error}>{it.parse_error}</span> : <span className="text-[11px] text-dim">未识别</span>}
              <button type="button" onClick={() => rescan(it)} disabled={rescanning === it.library_id} className={`${btn} h-7 px-2.5`}>
                {rescanning === it.library_id ? <Loader2 className="h-3 w-3 animate-spin" /> : <ScanLine className="h-3 w-3" />} 重扫该库
              </button>
              <button type="button" onClick={() => setAttachFor(it)} disabled={busyId === it.id} className={`${btn} h-7 px-2.5`}>挂到已有</button>
              <button type="button" onClick={() => setCreateFor(it)} disabled={busyId === it.id} className={`${btn} h-7 px-2.5`}>新建作品</button>
              <button type="button" onClick={() => ignore(it)} disabled={busyId === it.id} className={`${btn} h-7 px-2.5`}>忽略</button>
            </div>
          ))}
        </div>
      )}
      {createFor ? (
        <UnmatchedCreateModal
          item={createFor}
          onClose={() => setCreateFor(null)}
          onDone={(msg) => {
            setCreateFor(null)
            setMsg(msg)
            refreshAfterAction()
          }}
        />
      ) : null}
      {attachFor ? (
        <UnmatchedAttachModal
          item={attachFor}
          onClose={() => setAttachFor(null)}
          onDone={(msg) => {
            setAttachFor(null)
            setMsg(msg)
            refreshAfterAction()
          }}
        />
      ) : null}
    </div>
  )
}

function UnmatchedCreateModal({ item, onClose, onDone }: { item: UnmatchedItem; onClose: () => void; onDone: (msg: string) => void }) {
  const [kind, setKind] = useState('movie')
  const [title, setTitle] = useState(item.file_name.replace(/\.[^.]+$/, ''))
  const [year, setYear] = useState('')
  const [javNumber, setJavNumber] = useState(item.parsed_number ?? '')
  const [family, setFamily] = useState('censored')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      const res = await api<{ work_id: number }>(`/api/unmatched/${item.id}/create`, {
        method: 'POST',
        body: JSON.stringify({
          kind, title: title.trim(), year: Number(year) || 0,
          jav_number: kind === 'jav' ? javNumber.trim() : '',
          release_family: kind === 'jav' ? family : '',
        }),
      })
      onDone(`已新建作品 #${res.work_id} 并挂上「${item.file_name}」`)
    } catch (e) {
      setErr('新建失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open title="新建作品并挂上文件" subtitle={item.file_name} onClose={onClose}>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="block text-xs text-muted">类型
          <select value={kind} onChange={(e) => setKind(e.target.value)} className={`${input} mt-1 w-full`}>
            <option value="movie">电影</option>
            <option value="series">剧集</option>
            <option value="jav">JAV</option>
          </select>
        </label>
        <label className="block text-xs text-muted">年份
          <input value={year} onChange={(e) => setYear(e.target.value)} inputMode="numeric" className={`${input} mt-1 w-full`} />
        </label>
        <label className="block text-xs text-muted sm:col-span-2">标题
          <input value={title} onChange={(e) => setTitle(e.target.value)} className={`${input} mt-1 w-full`} />
        </label>
        {kind === 'jav' ? (
          <>
            <label className="block text-xs text-muted">番号
              <input value={javNumber} onChange={(e) => setJavNumber(e.target.value)} className={`${input} mt-1 w-full font-mono`} />
            </label>
            <label className="block text-xs text-muted">片源家族
              <select value={family} onChange={(e) => setFamily(e.target.value)} className={`${input} mt-1 w-full`}>
                <option value="censored">有码</option>
                <option value="amateur">素人</option>
                <option value="uncensored">无码</option>
                <option value="fc2">FC2</option>
                <option value="western">欧美</option>
              </select>
            </label>
          </>
        ) : null}
      </div>
      {err ? <div className="mt-2 text-xs text-red-400">{err}</div> : null}
      <div className="mt-4 flex justify-end gap-2">
        <button type="button" onClick={onClose} className={`${btn} h-9`}>取消</button>
        <button type="button" onClick={save} disabled={busy || !title.trim()} className={`${btnPrimary} h-9`}>{busy ? '保存中…' : '创建并挂上'}</button>
      </div>
    </Modal>
  )
}

// 挂到已有作品：搜索选中，不再让人手输作品 ID。
function UnmatchedAttachModal({ item, onClose, onDone }: { item: UnmatchedItem; onClose: () => void; onDone: (msg: string) => void }) {
  const [text, setText] = useState(item.parsed_number ?? item.file_name.replace(/\.[^.]+$/, ''))
  const [busyId, setBusyId] = useState<number | null>(null)
  const [err, setErr] = useState('')
  const query = text.trim()
  const q = useQuery({
    queryKey: ['unmatched-attach-search', query],
    enabled: query.length > 0,
    queryFn: () => api<{ items: WorkCard[] }>(`/api/works?q=${encodeURIComponent(query)}&limit=20`),
  })
  const results = q.data?.items ?? []
  const pick = async (w: WorkCard) => {
    setBusyId(w.id)
    setErr('')
    try {
      const res = await api<{ work_id: number }>(`/api/unmatched/${item.id}/attach`, {
        method: 'POST',
        body: JSON.stringify({ work_id: w.id }),
      })
      onDone(`已把「${item.file_name}」挂到作品 #${res.work_id}`)
    } catch (e) {
      setErr('挂载失败：' + (e as Error).message)
    } finally {
      setBusyId(null)
    }
  }
  return (
    <Modal open title="挂到已有作品" subtitle={item.file_name} onClose={onClose} widthClass="max-w-xl">
      <div className="relative">
        <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
        <input
          autoFocus
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder="搜索番号 / 标题…"
          className={`${input} w-full pl-9`}
        />
      </div>
      {err ? <div className="mt-2 text-xs text-red-400">{err}</div> : null}
      <div className="mt-3 max-h-[50vh] overflow-y-auto">
        {query.length === 0 ? (
          <EmptyHint>输入关键词搜索作品</EmptyHint>
        ) : q.isLoading ? (
          <LoadingBox />
        ) : q.error ? (
          <ErrorBox error={q.error} />
        ) : results.length === 0 ? (
          <EmptyHint>没有匹配的作品</EmptyHint>
        ) : (
          <div className="space-y-1">
            {results.map((w) => (
              <button
                key={w.id}
                type="button"
                onClick={() => void pick(w)}
                disabled={busyId !== null}
                className="flex w-full items-center gap-3 rounded-lg px-2 py-1.5 text-left transition-colors hover:bg-white/[0.05] disabled:opacity-50"
              >
                {w.poster_id ? (
                  <img src={`/image/${w.poster_id}?w=96`} alt="" className="h-12 w-9 shrink-0 rounded object-cover" loading="lazy" decoding="async" />
                ) : (
                  <span className="flex h-12 w-9 shrink-0 items-center justify-center rounded bg-white/[0.06] text-[10px] text-dim">无图</span>
                )}
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm text-fg">{w.title}</span>
                  <span className="block truncate text-[11px] text-dim">
                    #{w.id}
                    {w.jav_number ? ` · ${w.jav_number}` : ''}
                    {w.year ? ` · ${w.year}` : ''}
                    {w.kind ? ` · ${w.kind}` : ''}
                  </span>
                </span>
                {busyId === w.id ? <Loader2 className="h-3.5 w-3.5 animate-spin text-muted" /> : null}
              </button>
            ))}
          </div>
        )}
      </div>
    </Modal>
  )
}

