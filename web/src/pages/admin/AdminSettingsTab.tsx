import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FlaskConical, Loader2, Save } from 'lucide-react'
import { api } from '../../api'
import { panel, btn, input, PageHead, Notice, LoadingBox, ErrorBox } from './shared'

type SettingItem = { key: string; label: string; description: string; secret: boolean; is_set: boolean; value?: string; help_url?: string }

export function SettingsTab() {
  const qc = useQueryClient()
  const [msg, setMsg] = useState('')
  const q = useQuery({ queryKey: ['settings'], queryFn: () => api<{ items: SettingItem[] }>('/api/settings') })
  const items = q.data?.items ?? []
  return (
    <div>
      <PageHead title="服务端设置" desc="保存在数据库 setting 表；改动立即生效（TMDB key / JavBus / JavDB cookie 每次请求现读）。" />
      <Notice text={msg} />
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : (
        <div className="space-y-3">
          {items.map((it) => <SettingRow key={it.key} item={it} onMsg={(m) => { setMsg(m); qc.invalidateQueries({ queryKey: ['settings'] }) }} />)}
        </div>
      )}
    </div>
  )
}

function SettingRow({ item, onMsg }: { item: SettingItem; onMsg: (m: string) => void }) {
  const [value, setValue] = useState(item.secret ? '' : (item.value ?? ''))
  const [busy, setBusy] = useState(false)
  const [testing, setTesting] = useState(false)
  const save = async (v: string) => {
    setBusy(true)
    try {
      await api('/api/settings', { method: 'PUT', body: JSON.stringify({ key: item.key, value: v }) })
      onMsg(v === '' ? `已清空「${item.label}」` : `已保存「${item.label}」`)
      if (item.secret) setValue('')
    } catch (e) {
      onMsg('保存失败：' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  const test = async () => {
    setTesting(true)
    try {
      const r = await api<{ ok: boolean; detail: string }>('/api/settings/test', {
        method: 'POST',
        body: JSON.stringify({ key: item.key, value: value.trim() }),
      })
      onMsg((r.ok ? '测试通过：' : '测试失败：') + r.detail)
    } catch (e) {
      onMsg('测试失败：' + (e as Error).message)
    } finally {
      setTesting(false)
    }
  }
  return (
    <div className={`${panel} p-4`}>
      <div className="text-sm font-semibold">{item.label} <span className="ml-1 font-mono text-[11px] text-dim">{item.key}</span>
        <span className={`ml-2 rounded px-1.5 py-0.5 text-[10px] ${item.is_set ? 'bg-emerald-500/15 text-emerald-300' : 'bg-white/[0.06] text-muted'}`}>{item.is_set ? '已设置' : '未设置'}</span>
      </div>
      <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted">
        <span>{item.description}</span>
        {item.help_url ? (
          <a href={item.help_url} target="_blank" rel="noreferrer" className="text-accent hover:underline">去获取 ↗</a>
        ) : null}
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <input
          type={item.secret ? 'password' : 'text'}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          placeholder={
            item.secret
              ? item.is_set
                ? '已设置（留空保持不变）'
                : '未设置'
              : item.is_set
                ? ''
                : '未设置'
          }
          className={`${input} min-w-64 flex-1`}
        />
        <button
          type="button"
          onClick={() => save(value)}
          disabled={busy || !value.trim() || (!item.secret && value === (item.value ?? ''))}
          className={`${btn} h-8`}
        >
          {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Save className="h-3.5 w-3.5" />} 保存
        </button>
        <button type="button" onClick={test} disabled={testing} className={`${btn} h-8`}>
          {testing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <FlaskConical className="h-3.5 w-3.5" />} 测试
        </button>
        {item.is_set ? (
          <button type="button" onClick={() => save('')} disabled={busy} className={`${btn} h-8`}>清空</button>
        ) : null}
      </div>
    </div>
  )
}
