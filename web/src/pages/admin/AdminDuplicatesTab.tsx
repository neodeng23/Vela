import { confirmAction } from '../../confirm'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { api } from '../../api'
import { fmtBytes } from '../../format'
import { canReplaceDuplicate, defaultKeepId } from '../../duplicates'
import { useSyncUrlQuery } from '../../urlSync'
import { panel, PageHead, Notice, LoadingBox, ErrorBox, EmptyHint } from './shared'

type DuplicateFile = {
  id: number
  library_id: number
  library_name: string
  library_source: string
  work_id?: number
  work_title?: string
  work_kind?: string
  jav_number?: string
  poster_id?: number
  file_name: string
  relative_path: string
  size_bytes: number
  duration_sec?: number
  width?: number
  height?: number
  created_at?: string
}

type DuplicateGroup = {
  sha1: string
  count: number
  size_bytes: number
  wasted_bytes: number
  files: DuplicateFile[]
}

type DuplicateList = {
  items: DuplicateGroup[]
  total_groups: number
  total_files: number
  wasted_bytes: number
  ignored_groups?: number
}

type DupMode = 'sha1' | 'works' | 'multidisc'
const DUP_MODES: DupMode[] = ['sha1', 'works', 'multidisc']
const KEEPS_KEY = 'vela:duplicates-keeps'

export function DuplicatesTab() {
  const qc = useQueryClient()
  const syncUrlQuery = useSyncUrlQuery()
  // mode 同步进地址栏（?tab=duplicates&mode=works）：点进影片详情再返回时
  // 还停在原来那个子页，而不是掉回默认的 SHA1。
  const [mode, setMode] = useState<DupMode>(() => {
    const raw = new URLSearchParams(window.location.search).get('mode')
    return raw && (DUP_MODES as string[]).includes(raw) ? (raw as DupMode) : 'sha1'
  })
  const switchMode = (m: DupMode) => {
    setMode(m)
    setMsg('')
    syncUrlQuery({ mode: m === 'sha1' ? null : m }, { expectedPath: '/admin' })
  }
  // 进详情页再返回会重挂载本组件：保留的「选中的保留项」放 sessionStorage，
  // 不然用户选的保留文件会被悄悄重置成默认项，接着点删除会删错文件。
  const [keeps, setKeeps] = useState<Record<string, number>>(() => {
    try {
      const raw = sessionStorage.getItem(KEEPS_KEY)
      return raw ? (JSON.parse(raw) as Record<string, number>) : {}
    } catch {
      return {}
    }
  })
  const pickKeep = (groupKey: string, fileId: number) => {
    setKeeps((prev) => {
      const next = { ...prev, [groupKey]: fileId }
      try {
        sessionStorage.setItem(KEEPS_KEY, JSON.stringify(next))
      } catch {
        // 隐私模式/存储被禁：仅丢失「返回后仍记得选择」，不影响其他逻辑
      }
      return next
    })
  }
  const [busy, setBusy] = useState('')
  const [busyAct, setBusyAct] = useState('')
  const [msg, setMsg] = useState('')
  const sha1Q = useQuery({
    queryKey: ['duplicates-media'],
    enabled: mode === 'sha1',
    queryFn: () => api<DuplicateList>('/api/duplicates/media'),
  })
  const worksQ = useQuery({
    queryKey: ['duplicates-works'],
    enabled: mode === 'works' || mode === 'multidisc',
    queryFn: () => api<WorkDuplicateList>('/api/duplicates/works'),
  })
  type GroupView = {
    key: string
    title: string
    meta: string
    count: number
    sizeBytes: number
    wastedBytes: number
    files: DuplicateFile[]
    multiDisc?: boolean
  }
  const q = mode === 'sha1' ? sha1Q : worksQ
  const data = q.data
  const groups: GroupView[] =
    mode === 'sha1'
      ? ((sha1Q.data?.items ?? []) as DuplicateGroup[]).map((g) => ({
          key: g.sha1,
          title: `${g.count} 个重复文件`,
          meta: `SHA1 ${g.sha1.slice(0, 12)} · 每个 ${fmtBytes(g.size_bytes)}`,
          count: g.count,
          sizeBytes: g.size_bytes,
          wastedBytes: g.wasted_bytes,
          files: g.files,
        }))
      : mode === 'works'
        ? ((worksQ.data?.items ?? []) as WorkDuplicateGroup[]).map((g) => ({
            key: g.key,
            title: g.title || `${g.count} 个文件`,
            meta: `${g.reason === 'same_work' ? '同一作品多个文件（疑似重复）' : '同一部影片（刮削一致）'}${g.jav_number ? ` · ${g.jav_number}` : ''} · 可释放约 ${fmtBytes(g.wasted_bytes)}`,
            count: g.count,
            sizeBytes: g.size_bytes,
            wastedBytes: g.wasted_bytes,
            files: g.files,
          }))
        : ((worksQ.data?.multi_disc_items ?? []) as WorkDuplicateGroup[]).map((g) => ({
            key: g.key,
            title: g.title || `${g.count} 个文件`,
            meta: `同一作品的多碟片/多文件（自动识别，不参与去重）${g.jav_number ? ` · ${g.jav_number}` : ''} · 共 ${fmtBytes(g.size_bytes)}`,
            count: g.count,
            sizeBytes: g.size_bytes,
            wastedBytes: 0,
            files: g.files,
            multiDisc: true,
          }))
  const ignoredCount = mode === 'sha1' ? (sha1Q.data?.ignored_groups ?? 0) : (worksQ.data?.ignored_groups ?? 0)
  const dismissKind: 'media' | 'works' = mode === 'sha1' ? 'media' : 'works'
  const keepOf = (g: GroupView): number =>
    keeps[g.key] && g.files.some((f) => f.id === keeps[g.key])
      ? keeps[g.key]
      : mode === 'works'
        ? defaultKeepId(g.files)
        : (g.files[0]?.id ?? 0)
  const resolve = async (g: GroupView) => {
    const keep = keepOf(g)
    const rest = g.files.filter((f) => f.id !== keep).map((f) => f.id)
    if (!keep || rest.length === 0) return
    const tip =
      mode === 'sha1'
        ? `保留文件 #${keep}，删除同组其余 ${rest.length} 个重复文件？\n115 文件进入回收站，本地文件直接删除且不可恢复。`
        : `保留文件 #${keep}（「${g.title}」），删除同一部片子的其余 ${rest.length} 个文件？\n115 文件进入回收站，本地文件直接删除且不可恢复。`
    if (!(await confirmAction(tip))) return
    setBusy(g.key)
    setBusyAct('resolve')
    setMsg('')
    try {
      const res = await api<{ ok: boolean; deleted: number; failed: number; results: { file_id: number; ok: boolean; error?: string }[] }>(
        mode === 'sha1' ? '/api/duplicates/media/resolve' : '/api/duplicates/works/resolve',
        { method: 'POST', body: JSON.stringify({ keep_file_id: keep, delete_file_ids: rest }) },
      )
      setMsg(
        res.failed === 0
          ? `已保留 #${keep}，删除 ${res.deleted} 个重复文件`
          : `完成：保留 #${keep}，删除 ${res.deleted} 个，失败 ${res.failed}（${res.results.filter((r) => !r.ok).slice(0, 2).map((r) => r.error).join('；')}）`,
      )
      await qc.invalidateQueries({ queryKey: ['duplicates-media'] })
      await qc.invalidateQueries({ queryKey: ['duplicates-works'] })
      await qc.invalidateQueries({ queryKey: ['works'] })
      await qc.invalidateQueries({ queryKey: ['libraries'] })
    } catch (e) {
      setMsg('删除失败：' + (e as Error).message)
    } finally {
      setBusy('')
      setBusyAct('')
    }
  }
  const replace = async (g: GroupView) => {
    const keep = keepOf(g)
    const keepFile = g.files.find((f) => f.id === keep)
    const delFile = g.files.find((f) => f.id !== keep)
    if (!keepFile || !delFile) return
    const tip =
      `删除文件 #${delFile.id}（${delFile.library_name} · ${delFile.relative_path}），\n` +
      `并把保留的文件 #${keepFile.id}（${keepFile.library_name} · ${keepFile.relative_path}）移到它的位置？\n` +
      '115 文件进入回收站，本地文件直接删除且不可恢复。'
    if (!(await confirmAction(tip))) return
    setBusy(g.key)
    setBusyAct('replace')
    setMsg('')
    try {
      const res = await api<{ ok: boolean; relative_path: string }>('/api/duplicates/works/replace', {
        method: 'POST',
        body: JSON.stringify({ keep_file_id: keep, delete_file_id: delFile.id }),
      })
      setMsg(`已用 #${keep} 替换 #${delFile.id}（现位于 ${delFile.library_name} · ${res.relative_path}）`)
      await qc.invalidateQueries({ queryKey: ['duplicates-media'] })
      await qc.invalidateQueries({ queryKey: ['duplicates-works'] })
      await qc.invalidateQueries({ queryKey: ['works'] })
      await qc.invalidateQueries({ queryKey: ['libraries'] })
    } catch (e) {
      setMsg('替换失败：' + (e as Error).message)
    } finally {
      setBusy('')
      setBusyAct('')
    }
  }
  const dismiss = async (g: GroupView) => {
    setBusy(g.key)
    setBusyAct('dismiss')
    setMsg('')
    try {
      await api('/api/duplicates/dismiss', { method: 'POST', body: JSON.stringify({ kind: dismissKind, key: g.key }) })
      setMsg(g.multiDisc ? '已确认多碟片并隐藏该组' : '已标记为不是重复（全部保留），不再提示')
      await qc.invalidateQueries({ queryKey: ['duplicates-media'] })
      await qc.invalidateQueries({ queryKey: ['duplicates-works'] })
    } catch (e) {
      setMsg('操作失败：' + (e as Error).message)
    } finally {
      setBusy('')
      setBusyAct('')
    }
  }
  const restore = async () => {
    try {
      await api('/api/duplicates/dismiss?kind=' + dismissKind, { method: 'DELETE' })
      setMsg('已恢复显示被忽略的分组')
      await qc.invalidateQueries({ queryKey: ['duplicates-media'] })
      await qc.invalidateQueries({ queryKey: ['duplicates-works'] })
    } catch (e) {
      setMsg('恢复失败：' + (e as Error).message)
    }
  }
  return (
    <div>
      <PageHead
        title="重复媒体"
        desc="① 内容相同（SHA1 一致，多为同一文件多份拷贝）；② 同一部片子（刮削到同一身份/同一作品的重复文件）；③ 多碟片（同一作品的多段文件，不参与去重）。不是重复的分组可点「全部保留」隐藏该组。"
      />
      <div className="mb-3 flex flex-wrap items-center gap-1.5">
        {([
          { key: 'sha1', label: '内容相同（SHA1）' },
          { key: 'works', label: '同一部片子（刮削）' },
          { key: 'multidisc', label: `多碟片${worksQ.data?.multi_disc_groups ? `（${worksQ.data.multi_disc_groups}）` : ''}` },
        ] as const).map((m) => (
          <button
            key={m.key}
            type="button"
            onClick={() => switchMode(m.key)}
            className={`h-8 rounded-full px-3.5 text-xs transition-colors ${
              mode === m.key ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
            }`}
          >
            {m.label}
          </button>
        ))}
        {ignoredCount > 0 ? (
          <button type="button" onClick={() => void restore()} className="ml-auto h-8 rounded-full border border-white/10 px-3 text-xs text-muted hover:text-fg">
            已忽略 {ignoredCount} 组 · 恢复显示
          </button>
        ) : null}
      </div>
      <Notice text={msg} />
      {data && mode !== 'multidisc' && data.total_groups > 0 ? (
        <div className="mb-4 grid grid-cols-3 gap-3">
          <div className={`${panel} p-3`}><div className="text-xs text-muted">重复分组</div><div className="mt-1 text-xl font-bold">{data.total_groups}</div></div>
          <div className={`${panel} p-3`}><div className="text-xs text-muted">重复文件</div><div className="mt-1 text-xl font-bold">{data.total_files}</div></div>
          <div className={`${panel} p-3`}><div className="text-xs text-muted">可释放空间（约）</div><div className="mt-1 text-xl font-bold">{fmtBytes(data.wasted_bytes)}</div></div>
        </div>
      ) : null}
      {mode === 'multidisc' && groups.length > 0 ? (
        <div className="mb-4 rounded-xl border border-white/10 bg-surface px-3 py-2 text-xs text-muted">
          共 {groups.length} 组多碟片/多文件作品；播放器在多碟片时支持上一碟/下一碟连播。点「确认保留全部」可从列表隐藏。
        </div>
      ) : null}
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : groups.length === 0 ? (
        <EmptyHint>
          {mode === 'sha1'
            ? '没有发现内容重复的媒体文件'
            : mode === 'works'
              ? '没有发现刮削到同一部片子的重复文件'
              : '没有发现多碟片/多文件作品'}
        </EmptyHint>
      ) : (
        <div className="space-y-4">
          {groups.map((g) => {
            const keep = keepOf(g)
            return (
              <div key={g.key} className={`${panel} p-4`}>
                <div className="mb-3 flex items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <span className="text-sm font-semibold">{g.title}</span>{' '}
                    <span className="text-xs text-muted">{g.meta}</span>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {g.multiDisc ? (
                      <button
                        type="button"
                        onClick={() => void dismiss(g)}
                        disabled={busy === g.key}
                        className="rounded-full border border-white/15 px-3.5 py-1.5 text-xs text-muted hover:border-white/30 hover:text-fg disabled:opacity-40"
                      >
                        {busy === g.key ? '处理中…' : '确认保留全部'}
                      </button>
                    ) : (
                      <>
                        <button
                          type="button"
                          onClick={() => void dismiss(g)}
                          disabled={busy === g.key}
                          className="rounded-full border border-white/15 px-3.5 py-1.5 text-xs text-muted hover:border-white/30 hover:text-fg disabled:opacity-40"
                        >
                          {busy === g.key && busyAct === 'dismiss' ? '处理中…' : '全部保留'}
                        </button>
                        {mode === 'works' && canReplaceDuplicate(g.files, true) ? (
                          <button
                            type="button"
                            onClick={() => void replace(g)}
                            disabled={busy === g.key}
                            className="rounded-full border border-white/15 px-3.5 py-1.5 text-xs text-muted hover:border-white/30 hover:text-fg disabled:opacity-40"
                          >
                            {busy === g.key && busyAct === 'replace' ? '替换中…' : '替换'}
                          </button>
                        ) : null}
                        <button
                          type="button"
                          onClick={() => void resolve(g)}
                          disabled={busy === g.key}
                          className="rounded-full border border-red-500/35 px-3.5 py-1.5 text-xs text-red-300 hover:border-red-400/60 disabled:opacity-40"
                        >
                          {busy === g.key && busyAct === 'resolve' ? '删除中…' : `删除其余 ${g.count - 1} 个`}
                        </button>
                      </>
                    )}
                  </div>
                </div>
                <div className="space-y-1.5">
                  {g.files.map((f) => {
                    const active = !g.multiDisc && keep === f.id
                    return (
                      <label
                        key={f.id}
                        className={`flex items-center gap-3 rounded-lg border px-3 py-2 transition-colors ${
                          g.multiDisc
                            ? 'cursor-default border-white/[0.06]'
                            : active
                              ? 'cursor-pointer border-accent/60 bg-accent/[0.06]'
                              : 'cursor-pointer border-white/[0.06] hover:border-white/15'
                        }`}
                      >
                        {g.multiDisc ? (
                          <span className="w-4 shrink-0 text-center text-[11px] text-dim">{f.id}</span>
                        ) : (
                          <input
                            type="radio"
                            name={`dup-${g.key}`}
                            checked={active}
                            onChange={() => pickKeep(g.key, f.id)}
                            className="h-4 w-4 accent-[var(--color-accent)]"
                          />
                        )}
                        {f.poster_id ? (
                          <img src={`/image/${f.poster_id}?w=200`} alt="" loading="lazy" className="h-12 w-9 shrink-0 rounded bg-surface2 object-cover" />
                        ) : (
                          <span className="flex h-12 w-9 shrink-0 items-center justify-center rounded bg-surface2 text-[10px] text-dim">无图</span>
                        )}
                        <span className="min-w-0 flex-1">
                          <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[13px]">
                            {f.work_id ? (
                              <Link
                                to="/work/$workId"
                                params={{ workId: String(f.work_id) }}
                                onClick={(e) => e.stopPropagation()}
                                className="truncate font-medium hover:text-accent hover:underline"
                              >
                                {f.work_title || f.file_name}
                              </Link>
                            ) : (
                              <span className="truncate font-medium">{f.work_title || f.file_name}</span>
                            )}
                            {f.work_id ? <span className="text-[11px] text-dim">作品 #{f.work_id}</span> : null}
                            {f.jav_number ? <span className="font-mono text-[11px] text-muted">{f.jav_number}</span> : null}
                          </span>
                          <span className="mt-0.5 block truncate text-[11px] text-dim">
                            {f.library_name}（{f.library_source}） · {f.relative_path}
                          </span>
                        </span>
                        <span className="shrink-0 text-right text-[11px] text-muted">
                          <span className="block">{fmtBytes(f.size_bytes)}</span>
                          {f.duration_sec ? <span className="block text-dim">{Math.round(f.duration_sec / 60)} 分钟</span> : f.width && f.height ? <span className="block text-dim">{f.width}×{f.height}</span> : null}
                        </span>
                        {g.multiDisc ? null : active ? (
                          <span className="shrink-0 rounded-full bg-accent px-2 py-0.5 text-[10px] font-medium text-white">保留</span>
                        ) : (
                          <span className="shrink-0 text-[10px] text-dim">将删除</span>
                        )}
                      </label>
                    )
                  })}
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

type WorkDuplicateGroup = {
  key: string
  reason: string
  title: string
  kind?: string
  jav_number?: string
  count: number
  size_bytes: number
  wasted_bytes: number
  files: DuplicateFile[]
}
type WorkDuplicateList = {
  items: WorkDuplicateGroup[]
  multi_disc_items?: WorkDuplicateGroup[]
  total_groups: number
  total_files: number
  wasted_bytes: number
  multi_disc_groups?: number
  ignored_groups?: number
}
