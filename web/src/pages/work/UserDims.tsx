import { useState } from 'react'
import { Star } from 'lucide-react'
import { api, type WorkDetail } from '../../api'
import { PlayCheckButton } from './PlayCheckButton'

export function UserDims({ work, onChanged }: { work: WorkDetail; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  const patch = async (body: Record<string, unknown>) => {
    setBusy(true)
    setMsg('')
    try {
      await api(`/api/works/${work.id}`, { method: 'PATCH', body: JSON.stringify(body) })
      onChanged()
    } catch (e) {
      setMsg('保存失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const fav = !!work.is_favorite
  const watched = !!work.is_watched
  return (
    <div className="mt-3 flex flex-wrap items-center gap-2 text-xs text-muted">
      <button type="button" disabled={busy} onClick={() => patch({ is_favorite: !fav })}
        className={`h-8 rounded-full border px-3 transition-colors ${fav ? 'border-amber-400/50 bg-amber-400/10 text-amber-300' : 'border-white/10 hover:text-fg'}`}>
        {fav ? '★ 已收藏' : '☆ 收藏'}
      </button>
      <button type="button" disabled={busy} onClick={() => patch({ is_watched: !watched })}
        className={`h-8 rounded-full border px-3 transition-colors ${watched ? 'border-emerald-400/50 bg-emerald-400/10 text-emerald-300' : 'border-white/10 hover:text-fg'}`}>
        {watched ? '✓ 已看' : '标记已看'}
      </button>
      <span className="flex items-center gap-1.5">
        <span>我的评分</span>
        <span className="flex items-center gap-0.5" role="radiogroup" aria-label="我的评分">
          {[1, 2, 3, 4, 5].map((n) => {
            const rating = work.user_rating ?? 0
            const on = n <= rating
            return (
              <button
                key={n}
                type="button"
                disabled={busy}
                role="radio"
                aria-checked={rating === n}
                aria-label={`${n} 星`}
                title={rating === n ? '再点一次取消评分' : `${n} 星`}
                onClick={() => patch({ user_rating: rating === n ? 0 : n })}
                className="p-0.5 transition-transform hover:scale-110 disabled:opacity-50"
              >
                <Star className={`h-4 w-4 ${on ? 'fill-amber-400 text-amber-400' : 'text-muted hover:text-amber-300'}`} />
              </button>
            )
          })}
        </span>
        {work.user_rating ? <span className="text-[11px] text-dim">{work.user_rating} 星</span> : null}
      </span>
      {work.kind === 'jav' && work.library_kind !== 'mixed' ? <ClimaxButton work={work} onChanged={onChanged} /> : null}
      <PlayCheckButton work={work} onChanged={onChanged} />
      {msg ? <span className="text-red-400">{msg}</span> : null}
    </div>
  )
}

// 高潮次数按键（对照 SakuraMedia/Peach）：左键 +1，右键 -1，范围 0-10。
function ClimaxButton({ work, onChanged }: { work: WorkDetail; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const value = work.climax_count ?? 0
  const bump = async (delta: number) => {
    if (busy) return
    const next = Math.max(0, Math.min(10, value + delta))
    if (next === value) return
    setBusy(true)
    try {
      await api(`/api/works/${work.id}`, { method: 'PATCH', body: JSON.stringify({ climax_count: next }) })
      onChanged()
    } finally {
      setBusy(false)
    }
  }
  return (
    <button
      type="button"
      disabled={busy}
      onClick={() => void bump(1)}
      onContextMenu={(e) => {
        e.preventDefault()
        void bump(-1)
      }}
      className="flex h-8 items-center gap-1.5 rounded-full border border-accent/30 bg-accent/10 px-3 text-xs text-fg transition-colors hover:border-accent/60"
    >
      高潮次数
      <span className="font-semibold tabular-nums text-accent">{value}</span>
    </button>
  )
}
