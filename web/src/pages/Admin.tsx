import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api, fmtBytes, type Job, type Library, type Routing, type ScrapeSource } from '../api'

type Tab = 'libraries' | 'jobs' | 'unmatched' | 'scrape' | 'account'

export default function AdminPage() {
  const [tab, setTab] = useState<Tab>('libraries')
  const tabs: { key: Tab; label: string }[] = [
    { key: 'libraries', label: '媒体库' },
    { key: 'jobs', label: '任务' },
    { key: 'unmatched', label: '未匹配' },
    { key: 'scrape', label: '刮削源' },
    { key: 'account', label: '115 账号' },
  ]
  return (
    <div>
      <h1 className="mb-4 text-xl font-bold">管理</h1>
      <div className="mb-5 flex flex-wrap gap-2">
        {tabs.map((t) => (
          <button
            key={t.key}
            onClick={() => setTab(t.key)}
            className={
              'rounded-full px-4 py-1.5 text-sm ' +
              (tab === t.key ? 'bg-fg text-bg' : 'border border-white/10 text-muted hover:text-fg')
            }
          >
            {t.label}
          </button>
        ))}
      </div>
      {tab === 'libraries' ? <LibrariesTab /> : null}
      {tab === 'jobs' ? <JobsTab /> : null}
      {tab === 'unmatched' ? <UnmatchedTab /> : null}
      {tab === 'scrape' ? <ScrapeTab /> : null}
      {tab === 'account' ? <AccountTab /> : null}
    </div>
  )
}

function LibraryRow({
  l,
  onScan,
  onMsg,
}: {
  l: Library
  onScan: (id: number) => void
  onMsg: (m: string) => void
}) {
  const qc = useQueryClient()
  const cfg = (l.scan_settings ?? {}) as { scan_interval_minutes?: number; watch?: boolean }
  const [intervalMin, setIntervalMin] = useState(String(cfg.scan_interval_minutes ?? 0))
  const [watch, setWatch] = useState(!!cfg.watch)
  const [saving, setSaving] = useState(false)
  const save = async () => {
    const n = Number(intervalMin)
    if (!Number.isFinite(n) || n < 0) {
      onMsg('定时扫描间隔必须是非负数字（分钟）')
      return
    }
    setSaving(true)
    try {
      await api(`/api/libraries/${l.id}`, {
        method: 'PATCH',
        body: JSON.stringify({
          scan_settings: { ...(l.scan_settings ?? {}), scan_interval_minutes: Math.floor(n), watch },
        }),
      })
      await qc.invalidateQueries({ queryKey: ['libraries'] })
      onMsg(`已保存 ${l.name} 的扫描设置`)
    } catch (e) {
      onMsg('保存失败：' + (e as Error).message)
    } finally {
      setSaving(false)
    }
  }
  return (
    <div className="flex flex-wrap items-center gap-3 border-b border-white/5 bg-surface px-3 py-2.5 last:border-0">
      <div className="min-w-0 flex-1">
        <div className="text-sm font-medium">
          {l.name} <span className="text-xs text-dim">#{l.id}</span>
        </div>
        <div className="text-xs text-muted">
          {l.source} · {l.kind} · {l.video_count} 视频 / {l.matched_count} 匹配 / {l.unmatched_count} 未匹配
          {l.root_path ? ` · ${l.root_path}` : l.root_cid ? ` · cid ${l.root_cid}` : ''}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <label className="flex items-center gap-1 text-muted" title="每隔多少分钟自动扫描一次（0 = 关闭）">
          定时
          <input
            value={intervalMin}
            onChange={(e) => setIntervalMin(e.target.value)}
            inputMode="numeric"
            className="h-7 w-14 rounded border border-white/10 bg-bg px-1.5 text-right"
          />
          分
        </label>
        {l.source === 'local' ? (
          <label className="flex items-center gap-1 text-muted" title="本地库目录变化时自动触发一次扫描">
            <input type="checkbox" checked={watch} onChange={(e) => setWatch(e.target.checked)} className="accent-[var(--color-accent)]" />
            目录监听
          </label>
        ) : null}
        <button
          onClick={save}
          disabled={saving}
          className="rounded-full border border-white/15 px-3 py-1.5 text-xs text-muted hover:text-fg disabled:opacity-40"
        >
          {saving ? '保存中…' : '保存设置'}
        </button>
        <button onClick={() => onScan(l.id)} className="rounded-full border border-white/15 px-4 py-1.5 text-xs">
          扫描
        </button>
      </div>
    </div>
  )
}

function LibrariesTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const scan = async (id: number) => {
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${id}/scan`, { method: 'POST' })
      setMsg(`已启动扫描任务 #${res.job_id}`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('扫描失败：' + (e as Error).message)
    }
  }
  return (
    <div>
      <div className="mb-3 text-xs text-muted">
        定时扫描按分钟轮询；本地库可开目录监听（检测到文件变化后自动增量扫描，115 库仅支持定时）。
      </div>
      {msg ? <div className="mb-3 text-xs text-muted">{msg}</div> : null}
      <div className="overflow-hidden rounded-lg border border-white/5">
        {(libs.data?.items ?? []).map((l) => (
          <LibraryRow key={l.id} l={l} onScan={scan} onMsg={setMsg} />
        ))}
      </div>
    </div>
  )
}

function JobsTab() {
  const jobs = useQuery({
    queryKey: ['jobs'],
    queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'),
    refetchInterval: 3000,
  })
  return (
    <div className="overflow-hidden rounded-lg border border-white/5">
      {(jobs.data?.items ?? []).map((j) => (
        <div key={j.id} className="flex flex-wrap items-center gap-2 border-b border-white/5 bg-surface px-3 py-2 text-xs last:border-0">
          <span className="w-10 text-dim">#{j.id}</span>
          <span className="w-16">{j.type}</span>
          <span className="w-20">{j.status}</span>
          <span className="w-24 text-muted">{Math.round((j.progress || 0) * 100)}%</span>
          <span className="min-w-0 flex-1 truncate text-muted">
            {j.error ? j.error : j.detail ? JSON.stringify(j.detail) : ''}
          </span>
          <span className="text-dim">{j.created_at}</span>
        </div>
      ))}
    </div>
  )
}

type UnmatchedItem = { id: number; library_name: string; relative_path: string; parsed_number?: string; parse_error?: string }
function UnmatchedTab() {
  const q = useQuery({ queryKey: ['unmatched'], queryFn: () => api<{ items: UnmatchedItem[] }>('/api/unmatched?limit=200') })
  return (
    <div className="overflow-hidden rounded-lg border border-white/5">
      {(q.data?.items ?? []).map((it) => (
        <div key={it.id} className="flex items-center gap-3 border-b border-white/5 bg-surface px-3 py-2 text-xs last:border-0">
          <span className="w-20 shrink-0 text-muted">{it.library_name}</span>
          <span className="min-w-0 flex-1 truncate">{it.relative_path}</span>
          <span className="shrink-0 text-dim">{it.parse_error || it.parsed_number || ''}</span>
        </div>
      ))}
      {q.data && q.data.items.length === 0 ? <div className="p-4 text-xs text-muted">没有未匹配文件</div> : null}
    </div>
  )
}

function ScrapeTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('{}')
  const sources = useQuery({ queryKey: ['scrape-sources'], queryFn: () => api<{ items: ScrapeSource[] }>('/api/scrape/sources') })
  const routing = useQuery({ queryKey: ['scrape-routing'], queryFn: () => api<Routing>('/api/scrape/routing') })
  const clearCooldown = async (name: string) => {
    try {
      await api(`/api/scrape/sources/${name}/cooldown`, { method: 'DELETE' })
      qc.invalidateQueries({ queryKey: ['scrape-sources'] })
      setMsg(`已清除 ${name} 冷却`)
    } catch (e) {
      setMsg('失败：' + (e as Error).message)
    }
  }
  const saveRouting = async () => {
    try {
      await api('/api/scrape/routing', { method: 'PUT', body: draft })
      qc.invalidateQueries({ queryKey: ['scrape-routing'] })
      qc.invalidateQueries({ queryKey: ['scrape-sources'] })
      setEditing(false)
      setMsg('刮削路由已保存')
    } catch (e) {
      setMsg('保存失败：' + (e as Error).message)
    }
  }
  return (
    <div className="space-y-6">
      {msg ? <div className="text-xs text-muted">{msg}</div> : null}
      <div>
        <h2 className="mb-2 text-sm font-semibold">源状态 / 冷却</h2>
        <div className="overflow-hidden rounded-lg border border-white/5">
          {(sources.data?.items ?? []).map((s) => (
            <div key={s.name} className="flex flex-wrap items-center gap-2 border-b border-white/5 bg-surface px-3 py-2 text-xs last:border-0">
              <span className="w-24 font-medium">{s.name}</span>
              <span className="min-w-0 flex-1 text-muted">
                host {s.policy.host_interval_sec}s · budget {s.policy.max_requests}
                {s.cooldown?.active ? ` · 冷却中 until ${s.cooldown.until} (strikes ${s.cooldown.strikes})` : ' · 正常'}
              </span>
              {s.cooldown?.active ? (
                <button onClick={() => clearCooldown(s.name)} className="rounded-full border border-white/15 px-3 py-1">
                  清除冷却
                </button>
              ) : null}
            </div>
          ))}
        </div>
      </div>
      <div>
        <div className="mb-2 flex items-center gap-2">
          <h2 className="text-sm font-semibold">路由与字段优先级</h2>
          {!editing ? (
            <button
              onClick={() => {
                setDraft(JSON.stringify(routing.data?.overrides ?? {}, null, 2))
                setEditing(true)
              }}
              className="rounded-full border border-white/15 px-3 py-1 text-xs"
            >
              编辑覆盖 (JSON)
            </button>
          ) : (
            <>
              <button onClick={saveRouting} className="rounded-full bg-fg px-3 py-1 text-xs text-bg">
                保存
              </button>
              <button onClick={() => setEditing(false)} className="rounded-full border border-white/15 px-3 py-1 text-xs">
                取消
              </button>
            </>
          )}
        </div>
        {editing ? (
          <div>
            <textarea
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              spellCheck={false}
              className="h-40 w-full rounded border border-white/10 bg-surface p-2 font-mono text-xs"
            />
            <div className="mt-1 text-[11px] text-muted">
              形如 {'{"routes":{"jav_censored":["r18dev","dmm","javdb"]},"priorities":{"jav_censored":{"title":["javdb"]}}}'}；空 {'{}'}
              恢复默认
            </div>
          </div>
        ) : (
          <div className="overflow-hidden rounded-lg border border-white/5">
            {(routing.data?.items ?? []).map((k) => (
              <div key={k.kind} className="border-b border-white/5 bg-surface px-3 py-2 text-xs last:border-0">
                <div className="font-medium">{k.kind}</div>
                <div className="mt-1 text-muted">路由：{k.route.join(' → ') || '（空）'}</div>
                <div className="mt-0.5 text-muted">标题优先级：{(k.priority.title ?? []).join(' > ') || '—'}</div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

function AccountTab() {
  const [cleanMsg, setCleanMsg] = useState('')
  const [cleaning, setCleaning] = useState(false)
  const cleanupImages = async () => {
    if (!confirm('清理无引用图片行与磁盘孤儿文件？此操作删除孤立图片，不可恢复。')) return
    setCleaning(true)
    setCleanMsg('')
    try {
      const r = await api<{ removed_rows: number; removed_files: number; kept: number }>('/api/images/cleanup', { method: 'POST' })
      setCleanMsg(`清理完成：删除 ${r.removed_rows} 行 / ${r.removed_files} 个文件，保留 ${r.kept} 张`)
    } catch (e) {
      setCleanMsg('清理失败：' + (e as Error).message)
    } finally {
      setCleaning(false)
    }
  }
  const status = useQuery({
    queryKey: ['115-status'],
    queryFn: () => api<{ configured: boolean; alive?: boolean; space?: { total: number; used: number; free: number }; error?: string }>('/api/115/status'),
  })
  const st = status.data
  if (!st) return <div className="text-sm text-muted">加载中…</div>
  return (
    <div className="rounded-lg border border-white/5 bg-surface p-4 text-sm">
      <div>115：{st.configured ? (st.alive ? '已连接' : 'Cookie 失效') : '未配置'}</div>
      {st.space ? (
        <div className="mt-1 text-muted">
          已用 {fmtBytes(st.space.used)} / 总 {fmtBytes(st.space.total)} · 剩余 {fmtBytes(st.space.free)}
        </div>
      ) : null}
      {st.error ? <div className="mt-1 text-xs text-red-400">{st.error}</div> : null}
      <div className="mt-3 flex flex-wrap gap-3 text-xs">
        <a href="/api/tls/ca.crt" className="rounded-full border border-white/15 px-3 py-1.5 text-muted hover:text-fg">
          下载自签 CA 证书（HTTPS / WebXR）
        </a>
        <a href="/vr" className="rounded-full border border-white/15 px-3 py-1.5 text-muted hover:text-fg">
          打开 VR 轻量页
        </a>
        <a href="/api/backup" className="rounded-full border border-white/15 px-3 py-1.5 text-muted hover:text-fg">
          下载数据库备份
        </a>
        <a href="/settings/playback" className="rounded-full border border-white/15 px-3 py-1.5 text-muted hover:text-fg">
          播放设置
        </a>
        <button
          onClick={cleanupImages}
          disabled={cleaning}
          className="rounded-full border border-white/15 px-3 py-1.5 text-muted hover:text-fg disabled:opacity-40"
        >
          {cleaning ? '清理图片中…' : '清理无引用图片'}
        </button>
      </div>
    </div>
  )
}
