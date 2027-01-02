import { confirmAction } from '../../confirm'
import { useEffect, useState } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, ChevronRight, Folder, FolderX, Loader2, Plus, ScanLine, Search } from 'lucide-react'
import { api, type Job, type Library, type WorkList } from '../../api'
import { panel, btn, btnPrimary, input, PageHead, Notice, LoadingBox, EmptyHint } from './shared'

type EmptyFolder = { path: string; cid?: string; parent_cid?: string; depth: number }
type EmptyFolderDetail = { phase?: string; library_name?: string; dirs_scanned?: number; empty_folders?: EmptyFolder[]; done?: boolean }

export function OrganizeTab() {
  const qc = useQueryClient()
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const libraries = libs.data?.items ?? []
  const [msg, setMsg] = useState('')

  // ── 空文件夹检测
  const [emptyLib, setEmptyLib] = useState(0)
  const [jobId, setJobId] = useState(0)
  const [removed, setRemoved] = useState<Set<string>>(new Set())
  const [deleting, setDeleting] = useState(false)
  const job = useQuery({
    queryKey: ['job', jobId],
    enabled: jobId > 0,
    refetchInterval: (query) => {
      const j = query.state.data as Job | undefined
      return j && ['done', 'failed', 'canceled', 'interrupted'].includes(j.status) ? false : 1500
    },
    queryFn: () => api<Job>(`/api/jobs/${jobId}`),
  })
  const detail = (job.data?.detail ?? undefined) as EmptyFolderDetail | undefined
  const empties = (detail?.empty_folders ?? []).filter((f) => !removed.has(f.path))
  const running = job.data ? ['queued', 'running'].includes(job.data.status) : false
  const startCheck = async () => {
    if (!emptyLib) {
      setMsg('先选择要检测的媒体库')
      return
    }
    setMsg('')
    setRemoved(new Set())
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${emptyLib}/empty-folders/check`, { method: 'POST' })
      setJobId(res.job_id)
      void qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('启动检测失败：' + (e as Error).message)
    }
  }
  const deleteFolders = async (items: EmptyFolder[]) => {
    if (!items.length) return
    if (!(await confirmAction(`删除 ${items.length} 个空文件夹？\n${emptyLibSource === '115' ? '115 上会进入回收站。' : '本地磁盘上直接删除文件夹（不可恢复）。'}`))) return
    setDeleting(true)
    setMsg('')
    try {
      const res = await api<{ ok: boolean; deleted: number; failed: number; results: { path: string; ok: boolean; error?: string }[] }>(
        `/api/libraries/${emptyLib}/empty-folders/delete`,
        { method: 'POST', body: JSON.stringify({ items: items.map((f) => ({ path: f.path, cid: f.cid, parent_cid: f.parent_cid })) }) },
      )
      const okPaths = res.results.filter((r) => r.ok).map((r) => r.path)
      setRemoved((prev) => new Set([...prev, ...okPaths]))
      setMsg(
        res.failed === 0
          ? `已删除 ${res.deleted} 个空文件夹`
          : `已删除 ${res.deleted} 个，失败 ${res.failed}（${res.results.filter((r) => !r.ok).slice(0, 2).map((r) => `${r.path}: ${r.error}`).join('；')}）`,
      )
      void qc.invalidateQueries({ queryKey: ['folders'] })
    } catch (e) {
      setMsg('删除失败：' + (e as Error).message)
    } finally {
      setDeleting(false)
    }
  }
  const emptyLibSource = libraries.find((l) => l.id === emptyLib)?.source ?? ''

  // ── 批量移动
  const [srcLib, setSrcLib] = useState(0)
  const [dstLib, setDstLib] = useState(0)
  const [q, setQ] = useState('')
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const [moveBusy, setMoveBusy] = useState(false)
  const [moveMsg, setMoveMsg] = useState('')
  const src = libraries.find((l) => l.id === srcLib)
  const dst = libraries.find((l) => l.id === dstLib)
  const dstTargets = src ? libraries.filter((l) => l.source === src.source) : libraries
  const works = useInfiniteQuery({
    queryKey: ['organize-works', srcLib, q],
    enabled: srcLib > 0,
    initialPageParam: 1,
    queryFn: ({ pageParam }) => {
      const qs = new URLSearchParams({ library: String(srcLib), limit: '120', page: String(pageParam), sort: 'recent' })
      if (q.trim()) qs.set('q', q.trim())
      return api<WorkList>('/api/works?' + qs.toString())
    },
    getNextPageParam: (last) => (last.page * last.limit < last.total ? last.page + 1 : undefined),
  })
  const workItems = works.data?.pages.flatMap((pg) => pg.items) ?? []
  const [dstPath, setDstPath] = useState('')
  const [dstCidStack, setDstCidStack] = useState<{ cid: string; name: string }[]>([])
  const [dstFilter, setDstFilter] = useState('')
  useEffect(() => {
    if (!dst) return
    setDstPath('')
    setDstFilter('')
    setDstCidStack(dst.source === '115' && dst.root_cid ? [{ cid: dst.root_cid, name: dst.name }] : [])
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dstLib, dst?.root_cid, dst?.source])
  const currentCid = dstCidStack.length ? dstCidStack[dstCidStack.length - 1].cid : ''
  const is115 = dst?.source === '115'
  const browse115 = useQuery({
    queryKey: ['organize-browse115', currentCid],
    enabled: is115 && currentCid !== '',
    retry: false,
    queryFn: () => api<{ cid: string; dirs: { id: string; name: string }[] }>(`/api/115/browse?cid=${encodeURIComponent(currentCid)}`),
  })
  const browseFs = useQuery({
    queryKey: ['organize-browseFs', dstLib, dstPath],
    enabled: dst?.source === 'local',
    retry: false,
    queryFn: () => api<{ path: string; dirs: string[] }>(`/api/fs/browse?library_id=${dstLib}&path=${encodeURIComponent(dstPath)}`),
  })
  const allDirs: { key: string; name: string }[] = is115
    ? (browse115.data?.dirs ?? []).map((d) => ({ key: d.id, name: d.name }))
    : (browseFs.data?.dirs ?? []).map((name) => ({ key: name, name }))
  const dirs = dstFilter.trim() ? allDirs.filter((d) => d.name.toLowerCase().includes(dstFilter.trim().toLowerCase())) : allDirs
  const enterDstDir = (name: string, key: string) => {
    setDstFilter('')
    if (is115) setDstCidStack((st) => [...st, { cid: key, name }])
    else setDstPath((p) => (p ? `${p}/${name}` : name))
  }
  const dstCrumbs = is115
    ? dstCidStack
    : dst
      ? [{ cid: '', name: dst.name }, ...dstPath.split('/').filter(Boolean).map((p, i, arr) => ({ cid: arr.slice(0, i + 1).join('/'), name: p }))]
      : []
  const createDstFolder = async () => {
    const name = dstFilter.trim()
    if (!name || !dst) return
    try {
      await api('/api/folders', {
        method: 'POST',
        body: JSON.stringify(is115 ? { library_id: dstLib, parent_cid: currentCid, name } : { library_id: dstLib, parent_path: dstPath, name }),
      })
      setDstFilter('')
      if (is115) void browse115.refetch()
      else void browseFs.refetch()
    } catch (e) {
      setMoveMsg('新建文件夹失败：' + (e as Error).message)
    }
  }
  const toggleWork = (id: number) =>
    setPicked((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  const doBatchMove = async () => {
    if (!dst) {
      setMoveMsg('先选择目标媒体库')
      return
    }
    if (picked.size === 0) {
      setMoveMsg('先勾选要移动的作品')
      return
    }
    if (is115 && !currentCid) {
      setMoveMsg('目标 115 媒体库缺少 root_cid')
      return
    }
    if (!(await confirmAction(`把选中的 ${picked.size} 部作品的全部文件移动到「${dst.name} / ${dstCrumbs.map((c) => c.name).join(' / ')}」？`))) return
    setMoveBusy(true)
    setMoveMsg('移动中…')
    try {
      const body: Record<string, unknown> = {
        action: 'move',
        work_ids: [...picked],
        target_library_id: dstLib,
      }
      if (is115) body.target_cid = currentCid
      else body.target_path = dstPath
      const res = await api<{ ok: boolean; total: number; failed: number; results: { ok: boolean; error?: string }[] }>(
        '/api/works/batch',
        { method: 'POST', body: JSON.stringify(body) },
      )
      setMoveMsg(
        res.failed === 0
          ? `完成：${res.total} 个文件全部移动成功`
          : `完成：成功 ${res.total - res.failed} / ${res.total}，失败 ${res.failed}（${res.results.filter((r) => !r.ok).slice(0, 3).map((r) => r.error).join('；')}）`,
      )
      if (res.failed === 0) setPicked(new Set())
      await qc.invalidateQueries({ queryKey: ['organize-works'] })
      await qc.invalidateQueries({ queryKey: ['works'] })
      await qc.invalidateQueries({ queryKey: ['libraries'] })
    } catch (e) {
      setMoveMsg('移动失败：' + (e as Error).message)
    } finally {
      setMoveBusy(false)
    }
  }

  return (
    <div className="space-y-6">
      <PageHead title="整理" desc="库内整理工具：检测并删除空文件夹、批量移动作品到指定媒体库/文件夹。" />
      <Notice text={msg} />

      <section>
        <h3 className="mb-2 text-sm font-semibold">空文件夹</h3>
        <div className={`${panel} p-4`}>
          <div className="flex flex-wrap items-center gap-2">
            <select value={emptyLib} onChange={(e) => { setEmptyLib(Number(e.target.value)); setJobId(0); setRemoved(new Set()) }} className={`${input} min-w-44`}>
              <option value={0}>选择媒体库…</option>
              {libraries.map((l) => (
                <option key={l.id} value={l.id}>{l.name}（{l.source} · {l.video_count}）</option>
              ))}
            </select>
            <button type="button" onClick={() => void startCheck()} disabled={running || !emptyLib} className={btnPrimary}>
              {running ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ScanLine className="h-3.5 w-3.5" />}
              {running ? '检测中…' : '检测空文件夹'}
            </button>
            {running ? (
              <span className="text-xs text-muted">
                已扫描 {detail?.dirs_scanned ?? 0} 个文件夹…（115 库按接口节流逐个列目录，可能较慢；可在任务中心取消）
              </span>
            ) : job.data ? (
              <span className="text-xs text-muted">
                {job.data.status === 'failed' || job.data.status === 'canceled'
                  ? `检测${job.data.status === 'canceled' ? '已取消' : '失败'}${job.data.error ? '：' + job.data.error : ''}`
                  : `扫描 ${detail?.dirs_scanned ?? 0} 个文件夹，发现 ${(detail?.empty_folders ?? []).length} 个空文件夹`}
              </span>
            ) : null}
          </div>
          {!running && empties.length > 0 ? (
            <>
              <div className="mt-3 flex flex-wrap items-center gap-2 text-xs text-muted">
                <span>共 {empties.length} 个空文件夹（已按从深到浅排序）</span>
                <button
                  type="button"
                  onClick={() => void deleteFolders(empties)}
                  disabled={deleting}
                  className="ml-auto rounded-full border border-red-500/35 px-3 py-1 text-xs text-red-300 hover:border-red-400/60 disabled:opacity-40"
                >
                  {deleting ? '删除中…' : `删除全部 ${empties.length} 个`}
                </button>
              </div>
              <div className={`mt-2 max-h-72 overflow-y-auto rounded-lg border border-white/[0.06] bg-bg/60 p-1`}>
                {empties.map((f) => (
                  <div key={f.path} className="flex items-center gap-2 rounded-lg px-2 py-1.5 text-xs hover:bg-white/[0.04]">
                    <FolderX className="h-3.5 w-3.5 shrink-0 text-amber-300/80" />
                    <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-muted" title={f.path}>{f.path}</span>
                    <button
                      type="button"
                      onClick={() => void deleteFolders([f])}
                      disabled={deleting}
                      className="shrink-0 rounded-full border border-red-500/30 px-2.5 py-0.5 text-[11px] text-red-300 hover:border-red-400/60 disabled:opacity-40"
                    >
                      删除
                    </button>
                  </div>
                ))}
              </div>
            </>
          ) : null}
        </div>
      </section>

      <section>
        <h3 className="mb-2 text-sm font-semibold">批量移动</h3>
        <div className={`${panel} p-4`}>
          <div className="flex flex-wrap items-center gap-2">
            <select value={srcLib} onChange={(e) => { setSrcLib(Number(e.target.value)); setPicked(new Set()); setMoveMsg('') }} className={`${input} min-w-44`}>
              <option value={0}>来源媒体库…</option>
              {libraries.map((l) => (
                <option key={l.id} value={l.id}>{l.name}（{l.source} · {l.video_count}）</option>
              ))}
            </select>
            <div className="relative min-w-48 flex-1">
              <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
              <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="搜索片名 / 番号…" className={`${input} w-full pl-9`} />
            </div>
            <select value={dstLib} onChange={(e) => setDstLib(Number(e.target.value))} className={`${input} min-w-44`}>
              <option value={0}>目标媒体库…</option>
              {dstTargets.map((l) => (
                <option key={l.id} value={l.id}>{l.name}（{l.source}）</option>
              ))}
            </select>
          </div>
          {dst ? (
            <div className="mt-3 rounded-xl border border-white/[0.08] bg-bg/70 p-3">
              <div className="mb-2 flex flex-wrap items-center gap-1 text-xs">
                {dstCrumbs.map((c, i) => (
                  <span key={`${c.cid}-${i}`} className="flex items-center gap-1">
                    {i > 0 ? <ChevronRight className="h-3 w-3 text-dim" /> : null}
                    <button
                      type="button"
                      onClick={() => {
                        if (is115) setDstCidStack((st) => st.slice(0, i + 1))
                        else setDstPath(c.cid)
                        setDstFilter('')
                      }}
                      className={`rounded px-1.5 py-0.5 hover:bg-white/[0.06] ${i === dstCrumbs.length - 1 ? 'font-medium text-fg' : 'text-muted'}`}
                    >
                      {c.name}
                    </button>
                  </span>
                ))}
                <span className="ml-auto text-[11px] text-dim">目标位置：{dstCrumbs.map((c) => c.name).join(' / ')}</span>
              </div>
              <div className="max-h-40 space-y-0.5 overflow-y-auto rounded-lg border border-white/[0.06] bg-surface p-1">
                {dirs.length === 0 ? (
                  <div className="px-2 py-3 text-center text-[11px] text-dim">{dstFilter.trim() ? '没有匹配的文件夹' : '当前文件夹内没有子文件夹'}</div>
                ) : (
                  dirs.map((d) => (
                    <button key={d.key} type="button" onClick={() => enterDstDir(d.name, d.key)} className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs text-muted hover:bg-white/[0.06] hover:text-fg">
                      <Folder className="h-3.5 w-3.5 shrink-0 text-amber-300/75" />
                      <span className="min-w-0 flex-1 truncate">{d.name}</span>
                    </button>
                  ))
                )}
              </div>
              <div className="mt-2 flex items-center gap-2">
                <input
                  value={dstFilter}
                  onChange={(e) => setDstFilter(e.target.value)}
                  placeholder="筛选文件夹，或输入名称新建…"
                  className="h-8 min-w-0 flex-1 rounded-lg border border-white/10 bg-surface px-2.5 text-xs outline-none focus:border-white/25"
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      const exact = allDirs.find((d) => d.name.toLowerCase() === dstFilter.trim().toLowerCase())
                      if (exact) enterDstDir(exact.name, exact.key)
                      else void createDstFolder()
                    }
                  }}
                />
                <button type="button" onClick={() => void createDstFolder()} disabled={!dstFilter.trim()} className={`${btn} h-8`}>
                  <Plus className="h-3.5 w-3.5" /> 新建
                </button>
              </div>
            </div>
          ) : null}
          {srcLib > 0 ? (
            <div className="mt-3">
              <div className="mb-2 flex flex-wrap items-center gap-2 text-xs text-muted">
                <span>已选 {picked.size} 部 / 共 {works.data?.pages[0]?.total ?? 0} 部</span>
                <button
                  type="button"
                  onClick={() => setPicked(picked.size === workItems.length ? new Set() : new Set(workItems.map((w) => w.id)))}
                  className="rounded-full border border-white/10 px-2.5 py-0.5 hover:text-fg"
                >
                  {picked.size === workItems.length && workItems.length > 0 ? '取消全选' : '全选本页'}
                </button>
                <button
                  type="button"
                  onClick={() => void doBatchMove()}
                  disabled={moveBusy || picked.size === 0 || !dst}
                  className={`${btnPrimary} ml-auto h-8`}
                >
                  {moveBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <ArrowRightLeft className="h-3.5 w-3.5" />}
                  {moveBusy ? '移动中…' : `移动选中（${picked.size}）`}
                </button>
                {moveMsg ? <span className="w-full text-muted">{moveMsg}</span> : null}
              </div>
              {works.isLoading ? <LoadingBox /> : workItems.length === 0 ? <EmptyHint>没有作品</EmptyHint> : (
                <div className={`${panel} max-h-96 overflow-y-auto p-1`}>
                  {workItems.map((w) => (
                    <label key={w.id} className="flex cursor-pointer items-center gap-3 rounded-lg px-2.5 py-2 text-xs hover:bg-white/[0.04]">
                      <input type="checkbox" checked={picked.has(w.id)} onChange={() => toggleWork(w.id)} className="h-4 w-4 accent-[var(--color-accent)]" />
                      {w.poster ? <img src={w.poster + '?w=200'} alt="" loading="lazy" className="h-10 w-7 shrink-0 rounded bg-surface2 object-cover" /> : <span className="h-10 w-7 shrink-0 rounded bg-surface2" />}
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-[13px] text-fg">{w.title}</span>
                        <span className="block truncate text-[11px] text-dim">
                          {[w.jav_number, w.year ? String(w.year) : '', w.kind === 'series' ? '剧集' : ''].filter(Boolean).join(' · ')}
                        </span>
                      </span>
                    </label>
                  ))}
                  {works.hasNextPage ? (
                    <div className="p-2 text-center">
                      <button type="button" onClick={() => void works.fetchNextPage()} disabled={works.isFetchingNextPage} className={`${btn} h-8`}>
                        {works.isFetchingNextPage ? '加载中…' : '加载更多'}
                      </button>
                    </div>
                  ) : null}
                </div>
              )}
            </div>
          ) : null}
        </div>
      </section>
    </div>
  )
}
