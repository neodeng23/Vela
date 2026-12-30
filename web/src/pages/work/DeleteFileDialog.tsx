import { useState } from 'react'
import { Trash2 } from 'lucide-react'
import { api, type WorkFile } from '../../api'
import { fmtBytes } from '../../format'
import { Modal } from '../../Modal'

export function DeleteFileDialog({
  file,
  image = false,
  onClose,
  onDone,
}: {
  file: WorkFile
  image?: boolean
  onClose: () => void
  onDone: (res: { work_deleted?: boolean } | null) => void
}) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const submit = async () => {
    setBusy(true)
    setErr('')
    try {
      const res = await api<{ work_deleted?: boolean }>(`/api/files/${file.id}`, { method: 'DELETE' })
      onDone(res)
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open title={image ? '删除图片' : '删除媒体文件'} subtitle={file.relative_path} onClose={onClose} widthClass="max-w-md">
      <div className="space-y-4">
        <div className="flex items-start gap-3 rounded-lg border border-red-500/25 bg-red-500/[0.06] p-3 text-xs leading-relaxed text-red-200">
          <Trash2 className="mt-0.5 h-4 w-4 shrink-0" />
          <div>
            {image
              ? `将删除「${file.file_name}」（${fmtBytes(file.size_bytes)}）。115 文件会进入回收站，本地文件直接删除且不可恢复。`
              : `将删除「${file.file_name}」（${fmtBytes(file.size_bytes)}）。115 文件会进入回收站，本地文件直接删除且不可恢复；这是该作品最后一个文件时，作品记录（含刮削资料、标签、封面）一并删除。`}
          </div>
        </div>
        {err ? <div className="text-xs text-red-300">{err}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className="h-9 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg">
            取消
          </button>
          <button
            type="button"
            onClick={submit}
            disabled={busy}
            className="h-9 rounded-full bg-red-600 px-5 text-xs font-medium text-white disabled:opacity-40"
          >
            {busy ? '删除中…' : '确认删除'}
          </button>
        </div>
      </div>
    </Modal>
  )
}
