import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Folder, FolderPlus, Loader2, Search as SearchIcon } from 'lucide-react'
import { api, type Library, type WorkFile } from '../../api'
import { fmtBytes } from '../../format'
import { Modal } from '../../Modal'

export function MoveFileDialog({
  file,
  onClose,
  onDone,
}: {
  file: WorkFile
  onClose: () => void
  onDone: () => void
}) {
  const libs = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<{ items: Library[] }>('/api/libraries'),
  })
  const all = libs.data?.items ?? []
  const sourceLib = all.find((l) => l.id === file.library_id)
  const targets = sourceLib ? all.filter((l) => l.source === sourceLib.source) : all
  const [targetId, setTargetId] = useState<number>(file.library_id || 0)
  const target = all.find((l) => l.id === targetId)
  const is115 = target?.source === '115'
  const isLocal = target?.source === 'local'
  const [cidStack, setCidStack] = useState<{ cid: string; name: string }[]>([])
  const [path, setPath] = useState('')
  const [filter, setFilter] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    if (!target) return
    if (target.source === '115') {
      setCidStack(target.root_cid ? [{ cid: target.root_cid, name: target.name }] : [])
    } else {
      setCidStack([])
    }
    setPath('')
    setFilter('')
    setErr('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [targetId, target?.root_cid, target?.source])

  const currentCid = cidStack.length ? cidStack[cidStack.length - 1].cid : ''
  const browse115 = useQuery({
    queryKey: ['browse115', currentCid],
    enabled: is115 && currentCid !== '',
    retry: false,
    queryFn: () =>
      api<{ cid: string; dirs: { id: string; name: string }[] }>(
        `/api/115/browse?cid=${encodeURIComponent(currentCid)}`,
      ),
  })
  const browseFs = useQuery({
    queryKey: ['browseFs', targetId, path],
    enabled: isLocal,
    retry: false,
    queryFn: () =>
      api<{ path: string; dirs: string[] }>(
        `/api/fs/browse?library_id=${targetId}&path=${encodeURIComponent(path)}`,
      ),
  })
  const allDirs: { key: string; name: string }[] = is115
    ? (browse115.data?.dirs ?? []).map((d) => ({ key: d.id, name: d.name }))
    : (browseFs.data?.dirs ?? []).map((name) => ({ key: name, name }))
  const filterText = filter.trim().toLowerCase()
  const dirs = filterText ? allDirs.filter((d) => d.name.toLowerCase().includes(filterText)) : allDirs
  const browseLoading = is115 ? browse115.isLoading || browse115.isFetching : browseFs.isLoading || browseFs.isFetching
  const browseErr = (is115 ? browse115.error : browseFs.error) as Error | null
  const pathParts = path.split('/').filter(Boolean)
  const crumbs = is115 ? cidStack : target ? [{ cid: '', name: target.name }, ...pathParts.map((p, i) => ({ cid: pathParts.slice(0, i + 1).join('/'), name: p }))] : []

  const enterDir = (name: string, key: string) => {
    setFilter('')
    if (is115) setCidStack((st) => [...st, { cid: key, name }])
    else setPath((p) => (p ? `${p}/${name}` : name))
  }
  const goCrumb = (index: number) => {
    if (is115) setCidStack((st) => st.slice(0, index + 1))
    else if (index === 0) setPath('')
    else setPath((crumbs[index]?.cid ?? ''))
  }
  const createFolder = async () => {
    const name = filter.trim()
    if (!name || !target) return
    setErr('')
    try {
      await api<{ id?: string; path?: string; name: string }>('/api/folders', {
        method: 'POST',
        body: JSON.stringify(
          is115
            ? { library_id: targetId, parent_cid: currentCid, name }
            : { library_id: targetId, parent_path: path, name },
        ),
      })
      setFilter('')
      if (is115) void browse115.refetch()
      else void browseFs.refetch()
    } catch (e) {
      setErr('新建文件夹失败：' + (e as Error).message)
    }
  }
  const submit = async () => {
    if (!target) {
      setErr('请选择目标媒体库')
      return
    }
    setBusy(true)
    setErr('')
    try {
      const body: Record<string, unknown> = { target_library_id: targetId }
      if (is115) {
        if (!currentCid) throw new Error('115 媒体库缺少 root_cid')
        body.target_cid = currentCid
      } else if (isLocal) {
        body.target_path = path
      }
      await api(`/api/files/${file.id}/move`, { method: 'POST', body: JSON.stringify(body) })
      onDone()
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal
      open
      title="移动媒体文件"
      subtitle={`${file.file_name} · ${fmtBytes(file.size_bytes)}`}
      onClose={onClose}
      widthClass="max-w-xl"
    >
      <div className="space-y-4">
        <label className="block text-xs text-muted">
          目标媒体库
          <select
            value={targetId}
            onChange={(e) => setTargetId(Number(e.target.value))}
            className="mt-1.5 h-10 w-full rounded-lg border border-white/10 bg-bg px-3 text-sm outline-none focus:border-white/30"
          >
            <option value={0}>选择目标媒体库…</option>
            {targets.map((l) => (
              <option key={l.id} value={l.id}>
                {l.name}（{l.source}）
              </option>
            ))}
          </select>
        </label>

        {target ? (
          <div className="rounded-xl border border-white/[0.08] bg-bg/70 p-3">
            <div className="mb-2 flex flex-wrap items-center gap-1 text-xs">
              {crumbs.map((c, i) => (
                <span key={`${c.cid}-${i}`} className="flex items-center gap-1">
                  {i > 0 ? <ChevronLeft className="h-3 w-3 -rotate-180 text-dim" /> : null}
                  <button
                    type="button"
                    onClick={() => goCrumb(i)}
                    className={`rounded px-1.5 py-0.5 hover:bg-white/[0.06] ${
                      i === crumbs.length - 1 ? 'font-medium text-fg' : 'text-muted'
                    }`}
                  >
                    {c.name}
                  </button>
                </span>
              ))}
              {is115 && !target.root_cid ? <span className="text-red-300">该库没有 root_cid</span> : null}
            </div>
            <div className="max-h-56 space-y-0.5 overflow-y-auto rounded-lg border border-white/[0.06] bg-surface p-1">
              {browseLoading ? (
                <div className="flex items-center gap-2 px-2 py-4 text-xs text-muted">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" /> 读取文件夹…
                </div>
              ) : browseErr ? (
                <div className="px-2 py-3 text-xs text-red-300">{browseErr.message}</div>
              ) : dirs.length === 0 ? (
                <div className="px-2 py-4 text-center text-xs text-dim">
                  {filterText ? `没有匹配「${filter.trim()}」的文件夹，可点右侧新建` : '当前文件夹内没有子文件夹'}
                </div>
              ) : (
                dirs.map((d) => (
                  <button
                    key={d.key}
                    type="button"
                    onClick={() => enterDir(d.name, d.key)}
                    className="flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left text-[13px] text-muted hover:bg-white/[0.06] hover:text-fg"
                  >
                    <Folder className="h-4 w-4 shrink-0 text-amber-300/75" />
                    <span className="min-w-0 flex-1 truncate">{d.name}</span>
                  </button>
                ))
              )}
            </div>
            <div className="mt-2 flex items-center gap-2">
              <div className="relative min-w-0 flex-1">
                <SearchIcon className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
                <input
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                  placeholder="搜索文件夹，或输入名称新建…"
                  className="h-8 w-full rounded-lg border border-white/10 bg-surface pl-8 pr-2.5 text-xs outline-none focus:border-white/25"
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      const exact = allDirs.find((d) => d.name.toLowerCase() === filter.trim().toLowerCase())
                      if (exact) enterDir(exact.name, exact.key)
                      else void createFolder()
                    }
                  }}
                />
              </div>
              <button
                type="button"
                onClick={() => void createFolder()}
                disabled={!filter.trim()}
                title={filter.trim() ? `新建文件夹「${filter.trim()}」` : '先输入文件夹名'}
                className="flex h-8 shrink-0 items-center gap-1 rounded-full border border-white/15 px-3 text-xs text-muted hover:text-fg disabled:opacity-40"
              >
                <FolderPlus className="h-3.5 w-3.5" /> 新建
              </button>
            </div>
            <div className="mt-2 text-[11px] text-dim">
              目标位置：{crumbs.map((c) => c.name).join(' / ') || target.name}
            </div>
          </div>
        ) : null}

        {err ? <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] px-3 py-2 text-xs text-red-300">{err}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className="h-9 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg">
            取消
          </button>
          <button
            type="button"
            onClick={() => void submit()}
            disabled={busy || !target}
            className="h-9 rounded-full bg-accent px-5 text-xs font-medium text-white disabled:opacity-40"
          >
            {busy ? '移动中…' : '移动到此处'}
          </button>
        </div>
      </div>
    </Modal>
  )
}
