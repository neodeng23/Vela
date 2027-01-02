import { confirmAction } from '../../confirm'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Trash2 } from 'lucide-react'
import { api } from '../../api'
import { fmtBytes } from '../../format'
import { panel, btn, PageHead, Notice, LoadingBox, ErrorBox, EmptyHint } from './shared'

export function InvalidMediaTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const q = useQuery({ queryKey: ['media-invalid'], queryFn: () => api<{ items: { id: number; library_id: number; library_name: string; work_id?: number; work_title?: string; relative_path: string; file_name: string; size_bytes: number; created_at: string }[]; total: number }>('/api/media/invalid?limit=300') })
  const items = q.data?.items ?? []
  const cleanup = async () => {
    if (!(await confirmAction(`清理全部 ${q.data?.total ?? 0} 条失效媒体记录？只删文件记录（valid=0），不删作品，也不动 115/本地文件。`))) return
    setBusy(true)
    setMsg('')
    try {
      const res = await api<{ deleted: number }>('/api/media/invalid/cleanup', { method: 'POST' })
      setMsg(`已清理 ${res.deleted} 条失效媒体记录`)
      qc.invalidateQueries({ queryKey: ['media-invalid'] })
      qc.invalidateQueries({ queryKey: ['libraries'] })
    } catch (e) {
      setMsg('清理失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div>
      <PageHead title="无效媒体" desc="扫描时发现 115 / 本地已不存在的文件（valid=0）。这些记录只是墓碑，清理会删掉它们（不删作品）。" actions={<button type="button" onClick={cleanup} disabled={busy || !(q.data?.total ?? 0)} className={`${btn} h-8`}>{busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Trash2 className="h-3.5 w-3.5" />} 清理全部</button>} />
      <Notice text={msg} />
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : items.length === 0 ? <EmptyHint>没有失效媒体文件</EmptyHint> : (
        <div className={`${panel} overflow-hidden`}>
          {items.map((it) => (
            <div key={it.id} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-white/[0.05] px-4 py-3 last:border-0">
              <div className="min-w-0 flex-1 basis-64">
                <div className="truncate text-sm">{it.file_name}</div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-dim" title={it.relative_path}>{it.library_name} / {it.relative_path}</div>
              </div>
              <div className="text-right text-xs text-muted">
                <div>{fmtBytes(it.size_bytes)}</div>
                <div className="text-dim">{it.work_title ? it.work_title.slice(0, 24) : '无作品'}</div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
