import { useState } from 'react'
import { api, type WorkFile } from '../../api'
import { Modal } from '../../Modal'

type RenameResult = { work_id?: number | null; work_changed?: boolean }

export function RenameFileDialog({
  file,
  onClose,
  onDone,
}: {
  file: WorkFile
  onClose: () => void
  onDone: (res: RenameResult | null) => void
}) {
  const [name, setName] = useState(file.file_name)
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErr('')
    const next = name.trim()
    if (!next) {
      setErr('文件名不能为空')
      return
    }
    setBusy(true)
    try {
      const res = await api<RenameResult>(`/api/files/${file.id}/rename`, {
        method: 'POST',
        body: JSON.stringify({ name: next }),
      })
      onDone(res)
    } catch (e2) {
      setErr((e2 as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      open
      title="重命名媒体文件"
      subtitle={`${file.relative_path} · 扩展名不可修改`}
      onClose={onClose}
      widthClass="max-w-md"
    >
      <form onSubmit={submit} className="space-y-4">
        <label className="block text-xs text-muted">
          文件名
          <input
            autoFocus
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="mt-1.5 h-10 w-full rounded-lg border border-white/10 bg-bg px-3 text-sm outline-none focus:border-white/30"
          />
        </label>
        {err ? <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] px-3 py-2 text-xs text-red-300">{err}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} className="h-9 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg">
            取消
          </button>
          <button
            type="submit"
            disabled={busy || name.trim() === file.file_name}
            className="h-9 rounded-full bg-accent px-5 text-xs font-medium text-white disabled:opacity-40"
          >
            {busy ? '保存中…' : '确认改名'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
