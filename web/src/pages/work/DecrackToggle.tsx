import { useState } from 'react'
import { api, type WorkDetail } from '../../api'

// 无码破解：固定在最左边的特殊标签，点击在 enable/disable 之间切换。
export const DECRACK_TAG = '无码破解'

export function DecrackToggle({ work, onChanged }: { work: WorkDetail; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const active = (work.tags ?? []).some((t) => t.name === DECRACK_TAG)
  const toggle = async () => {
    if (busy) return
    setBusy(true)
    try {
      await api(`/api/works/${work.id}/tags`, {
        method: 'POST',
        body: JSON.stringify({ operation: active ? 'remove' : 'add', tag: DECRACK_TAG }),
      })
      onChanged()
    } finally {
      setBusy(false)
    }
  }
  return (
    <button
      type="button"
      disabled={busy}
      onClick={() => void toggle()}
      aria-pressed={active}
      title="无码破解（点击切换）"
      className={`rounded-full border px-2.5 py-1 text-xs transition-colors ${
        active
          ? 'border-accent/60 bg-accent/15 text-accent'
          : 'border-dashed border-white/20 text-dim hover:border-white/35 hover:text-muted'
      }`}
    >
      无码破解
    </button>
  )
}
