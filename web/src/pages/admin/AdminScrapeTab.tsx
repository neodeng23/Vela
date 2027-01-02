import { confirmAction } from '../../confirm'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, ChevronRight, Database, Loader2, Save } from 'lucide-react'
import { api, type Library, type Routing, type ScrapeSource } from '../../api'
import { panel, btn, btnPrimary, input, PageHead, Notice, LoadingBox, ErrorBox, fmtSec } from './shared'

export function ScrapeTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('{}')
  const [batchLib, setBatchLib] = useState(0)
  const [batchLimit, setBatchLimit] = useState('')
  const [batchAll, setBatchAll] = useState(false)
  const [batchBusy, setBatchBusy] = useState(false)
  const sources = useQuery({ queryKey: ['scrape-sources'], queryFn: () => api<{ items: ScrapeSource[] }>('/api/scrape/sources') })
  const routing = useQuery({ queryKey: ['scrape-routing'], queryFn: () => api<Routing>('/api/scrape/routing') })
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const libraries = libs.data?.items ?? []
  const sourceList = sources.data?.items ?? []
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
  const startBatch = async () => {
    const lib = libraries.find((l) => l.id === batchLib)
    if (!lib) {
      setMsg('先选择要刮削的媒体库')
      return
    }
    const limit = batchLimit.trim() ? Number(batchLimit) : 0
    if (!Number.isFinite(limit) || limit < 0) {
      setMsg('数量上限必须是非负数字（留空 = 不限）')
      return
    }
    const scope = batchAll ? '全部作品重刮（包含已刮过的）' : '只处理还没有成功刮削记录的作品'
    if (!(await confirmAction(`给「${lib.name}」启动批量刮削？${scope}${limit ? `，最多 ${Math.floor(limit)} 部` : ''}。\n这会按各源节流/冷却与预算后台运行，不会删除源文件。`))) return
    setBatchBusy(true)
    setMsg('')
    try {
      const res = await api<{ job_id: number }>(`/api/libraries/${lib.id}/scrape`, {
        method: 'POST',
        body: JSON.stringify({ limit: Math.floor(limit), all: batchAll }),
      })
      setMsg(`已启动「${lib.name}」刮削任务 #${res.job_id}（进度看任务中心）`)
      qc.invalidateQueries({ queryKey: ['jobs'] })
    } catch (e) {
      setMsg('启动失败：' + (e as Error).message)
    } finally {
      setBatchBusy(false)
    }
  }
  return (
    <div className="space-y-6">
      <PageHead title="刮削源" desc="各源节流参数、冷却状态与路由优先级。冷却由后台预算/源站限流自动触发，也可手动清除。" />
      <Notice text={msg} />

      <div>
        <h3 className="mb-2 text-sm font-semibold">源状态 / 冷却</h3>
        {sources.isLoading ? <LoadingBox /> : sources.error ? <ErrorBox error={sources.error} /> : (
          <div className="grid gap-3 lg:grid-cols-2">
            {sourceList.map((s) => {
              const active = !!s.cooldown?.active
              return (
                <div key={s.name} className={`${panel} p-4`}>
                  <div className="flex items-center gap-2">
                    <span className={`h-2 w-2 rounded-full ${active ? 'bg-amber-400' : 'bg-emerald-400'}`} />
                    <span className="text-sm font-semibold">{s.name}</span>
                    <span className={`ml-auto rounded-full px-2 py-0.5 text-[10px] ${active ? 'bg-amber-500/10 text-amber-300' : 'bg-emerald-500/10 text-emerald-300'}`}>
                      {active ? '冷却中' : '正常'}
                    </span>
                  </div>
                  <div className="mt-3 grid grid-cols-3 gap-x-3 gap-y-2 text-xs">
                    <div><div className="text-dim">主机间隔</div><div className="mt-0.5 font-mono">{s.policy.host_interval_sec}s</div></div>
                    <div><div className="text-dim">搜索间隔</div><div className="mt-0.5 font-mono">{s.policy.search_interval_sec ? `${s.policy.search_interval_sec}s` : '同主机'}</div></div>
                    <div><div className="text-dim">每问预算</div><div className="mt-0.5 font-mono">{s.policy.max_requests} 次</div></div>
                    <div><div className="text-dim">403/拒绝停</div><div className="mt-0.5 font-mono">{fmtSec(s.policy.refuse_pause_sec)}</div></div>
                    <div><div className="text-dim">封顶</div><div className="mt-0.5 font-mono">{fmtSec(s.policy.refuse_cap_sec)}</div></div>
                    <div><div className="text-dim">429 限流停</div><div className="mt-0.5 font-mono">{fmtSec(s.policy.rate_limit_pause_sec)}</div></div>
                  </div>
                  {active ? (
                    <div className="mt-3 flex flex-wrap items-center gap-2 rounded-lg border border-amber-500/20 bg-amber-500/[0.06] px-3 py-2 text-xs">
                      <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-300" />
                      <span className="min-w-0 flex-1 text-amber-200">
                        冷却至 {s.cooldown!.until.replace('T', ' ').slice(0, 16)} · strikes {s.cooldown!.strikes}
                        {s.cooldown!.reason ? ` · ${s.cooldown!.reason}` : ''}
                      </span>
                      <button type="button" onClick={() => clearCooldown(s.name)} className={btn + ' h-7 px-2.5'}>清除冷却</button>
                    </div>
                  ) : null}
                </div>
              )
            })}
          </div>
        )}
      </div>

      <div>
        <h3 className="mb-2 text-sm font-semibold">批量刮削</h3>
        <div className={`${panel} p-4`}>
          <div className="flex flex-wrap items-end gap-3">
            <label className="min-w-44 flex-1 text-xs text-muted">媒体库
              <select value={batchLib} onChange={(e) => setBatchLib(Number(e.target.value))} className={`${input} mt-1 w-full`}>
                <option value={0}>选择媒体库…</option>
                {libraries.map((l) => <option key={l.id} value={l.id}>{l.name}（{l.source} · {l.video_count}）</option>)}
              </select>
            </label>
            <label className="w-32 text-xs text-muted">数量上限（留空不限）
              <input value={batchLimit} onChange={(e) => setBatchLimit(e.target.value)} inputMode="numeric" placeholder="0" className={`${input} mt-1 w-full`} />
            </label>
            <label className="flex h-9 items-center gap-2 text-xs text-muted">
              <input type="checkbox" checked={batchAll} onChange={(e) => setBatchAll(e.target.checked)} className="h-4 w-4 accent-[var(--color-accent)]" />
              全部重刮（默认只刮没成功过的）
            </label>
            <button type="button" onClick={startBatch} disabled={batchBusy} className={btnPrimary}>
              {batchBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Database className="h-3.5 w-3.5" />} 启动批量刮削
            </button>
          </div>
          <div className="mt-2 text-[11px] text-dim">后台任务，按各源 Policy、冷却与请求预算节流；17k 全库是小时级长跑，只刮少量验证可填上限。</div>
        </div>
      </div>

      <div>
        <div className="mb-2 flex items-center gap-2">
          <h3 className="text-sm font-semibold">路由与字段优先级</h3>
          {!editing ? (
            <button type="button" onClick={() => { setDraft(JSON.stringify(routing.data?.overrides ?? {}, null, 2)); setEditing(true) }} className={`${btn} ml-auto h-8`}>
              高级覆盖（JSON）
            </button>
          ) : (
            <>
              <button type="button" onClick={saveRouting} className={`${btnPrimary} ml-auto h-8`}><Save className="h-3.5 w-3.5" /> 保存</button>
              <button type="button" onClick={() => setEditing(false)} className={`${btn} h-8`}>取消</button>
            </>
          )}
        </div>
        {editing ? (
          <div className={`${panel} p-3`}>
            <textarea value={draft} onChange={(e) => setDraft(e.target.value)} spellCheck={false} className="h-52 w-full rounded-lg border border-white/10 bg-bg p-3 font-mono text-xs outline-none focus:border-white/30" />
            <div className="mt-2 text-[11px] text-dim">
              形如 {'{"routes":{"jav_censored":["r18dev","dmm","javdb"]},"priorities":{"jav_censored":{"title":["javdb"]}}}'}；留 {'{}'} 恢复默认。
            </div>
          </div>
        ) : routing.isLoading ? <LoadingBox /> : routing.error ? <ErrorBox error={routing.error} /> : (
          <div className="grid gap-3 lg:grid-cols-2">
            {(routing.data?.items ?? []).map((k) => {
              const priorityEntries = Object.entries(k.priority ?? {})
              return (
                <div key={k.kind} className={`${panel} p-4 text-xs`}>
                  <div className="mb-2 flex items-center gap-2 text-sm font-semibold">{k.kind}</div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-dim">路由</span>
                    {k.route.length ? k.route.map((s, i) => (
                      <span key={s + i} className="flex items-center gap-1.5">
                        {i > 0 ? <ChevronRight className="h-3 w-3 text-dim" /> : null}
                        <span className="rounded-md bg-white/[0.06] px-2 py-0.5 text-fg">{s}</span>
                      </span>
                    )) : <span className="text-dim">（空）</span>}
                  </div>
                  <div className="mt-3 space-y-1.5">
                    {priorityEntries.length ? priorityEntries.map(([field, list]) => (
                      <div key={field} className="flex items-start gap-2">
                        <span className="w-24 shrink-0 truncate text-dim" title={field}>{field}</span>
                        <span className="flex flex-wrap items-center gap-1">
                          {Array.isArray(list) && list.length ? list.map((s, i) => (
                            <span key={s + i} className="flex items-center gap-1">
                              {i > 0 ? <span className="text-dim">›</span> : null}
                              <span className="text-muted">{s}</span>
                            </span>
                          )) : <span className="text-dim">—</span>}
                        </span>
                      </div>
                    )) : <div className="text-dim">没有字段覆盖，使用默认优先级</div>}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
