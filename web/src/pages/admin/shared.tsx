import type { ReactNode } from 'react'
import { Loader2 } from 'lucide-react'

export type Tab = 'overview' | 'libraries' | 'unmatched' | 'duplicates' | 'invalid' | 'organize' | 'people' | 'tags' | 'jobs' | 'scrape' | 'account' | 'settings' | 'logs'

export type Icon = React.ComponentType<{ className?: string }>

export const panel = 'rounded-xl border border-white/[0.06] bg-surface'
export const btn =
  'inline-flex h-9 items-center justify-center gap-1.5 rounded-full border border-white/10 px-3.5 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg disabled:opacity-40'
export const btnPrimary =
  'inline-flex h-9 items-center justify-center gap-1.5 rounded-full bg-accent px-4 text-xs font-medium text-white transition-colors hover:bg-accent/85 disabled:opacity-40'
export const input =
  'h-9 rounded-lg border border-white/10 bg-bg px-2.5 text-sm text-fg outline-none transition-colors placeholder:text-dim focus:border-white/30'

export function PageHead({ title, desc, actions }: { title: string; desc?: string; actions?: ReactNode }) {
  return (
    <div className="mb-5 flex flex-wrap items-start gap-3">
      <div className="min-w-0 flex-1">
        <h2 className="text-2xl font-bold tracking-tight">{title}</h2>
        {desc ? <p className="mt-1 text-xs leading-relaxed text-muted">{desc}</p> : null}
      </div>
      {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
    </div>
  )
}

export function Notice({ text }: { text: string }) {
  if (!text) return null
  return <div className="mb-4 rounded-lg border border-white/10 bg-surface px-3 py-2 text-xs text-muted">{text}</div>
}

export function LoadingBox({ label = '加载中…' }: { label?: string }) {
  return (
    <div className={`${panel} flex items-center justify-center gap-2 px-4 py-10 text-sm text-muted`}>
      <Loader2 className="h-4 w-4 animate-spin" /> {label}
    </div>
  )
}

export function ErrorBox({ error }: { error: unknown }) {
  return (
    <div className="rounded-xl border border-red-500/25 bg-red-500/[0.06] px-4 py-3 text-xs text-red-300">
      加载失败：{(error as Error)?.message ?? String(error)}
    </div>
  )
}

export function EmptyHint({ children }: { children: ReactNode }) {
  return <div className={`${panel} px-4 py-10 text-center text-sm text-muted`}>{children}</div>
}

export function progressPct(part: number, total: number): number {
  if (!total || total <= 0) return 0
  return Math.max(0, Math.min(100, Math.round((part / total) * 100)))
}

export function fmtSec(sec?: number): string {
  if (!sec) return '0s'
  if (sec >= 3600) return `${+(sec / 3600).toFixed(1)}h`
  if (sec >= 60) return `${+(sec / 60).toFixed(1)}m`
  return `${sec}s`
}
