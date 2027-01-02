import { confirmAction } from '../../confirm'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FlaskConical, Loader2, Save, Trash2 } from 'lucide-react'
import { api } from '../../api'
import { fmtBytes } from '../../format'
import { panel, btn, input, PageHead, Notice, LoadingBox, ErrorBox } from './shared'

type SettingItem = { key: string; label: string; description: string; secret: boolean; is_set: boolean; value?: string; help_url?: string }

type CacheStats = { playback_bytes: number; playback_files: number; image_thumbs_bytes: number; image_thumb_files: number; max_bytes: number; image_thumbs_max_bytes: number }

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
      <StorageCard onMsg={setMsg} />
    </div>
  )
}

// Derived caches under <dataDir>: playback (HLS/remux/subtitle/thumbs) and
// image thumbs. Sizes and cleaning go through the server; nothing here is
// user data. Same two routes the Windows/Android settings use.
function StorageCard({ onMsg }: { onMsg: (m: string) => void }) {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['cache-stats'], queryFn: () => api<CacheStats>('/api/cache/stats') })
  const [busy, setBusy] = useState<'' | 'playback' | 'image_thumbs'>('')
  const clean = async (target: 'playback' | 'image_thumbs', label: string) => {
    if (!(await confirmAction(`清理${label}？下一次播放要重新生成，跳播会慢一阵。`))) return
    setBusy(target)
    try {
      const r = await api<{ freed_bytes: number; skipped_files: number }>('/api/cache/clean', {
        method: 'POST', body: JSON.stringify({ target }),
      })
      onMsg(`已释放 ${fmtBytes(r.freed_bytes)}${r.skipped_files > 0 ? `，${r.skipped_files} 个正在使用跳过` : ''}`)
      qc.invalidateQueries({ queryKey: ['cache-stats'] })
    } catch (e) {
      onMsg('清理失败：' + (e as Error).message)
    } finally {
      setBusy('')
    }
  }
  const s = q.data
  const rows: { key: 'playback' | 'image_thumbs'; label: string; bytes: number; files: number; max: number; desc: string }[] = s ? [
    { key: 'playback', label: '播放缓存', bytes: s.playback_bytes, files: s.playback_files, max: s.max_bytes, desc: 'HLS 分片 / remux 中间件 / 字幕块 / 视频缩略图' },
    { key: 'image_thumbs', label: '图片缩略图', bytes: s.image_thumbs_bytes, files: s.image_thumb_files, max: s.image_thumbs_max_bytes, desc: '海报 / 演员图缩略图，下次请求时重新生成' },
  ] : []
  return (
    <div className={`${panel} mt-6 p-4`}>
      <div className="text-sm font-semibold">存储</div>
      <div className="mt-1 text-xs text-muted">派生缓存，不含数据库与原图；上限由服务端自动淘汰。</div>
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : (
        <div className="mt-3 divide-y divide-white/[0.06]">
          {rows.map((r) => (
            <div key={r.key} className="flex flex-wrap items-center gap-3 py-2.5">
              <div className="min-w-40">
                <div className="text-sm">{r.label}</div>
                <div className="text-[11px] text-muted">{r.desc}</div>
              </div>
              <div className="font-mono text-sm">{fmtBytes(r.bytes)}</div>
              <div className="text-xs text-muted">{r.files} 个文件 · 上限 {fmtBytes(r.max)}</div>
              <div className="ml-auto">
                <button type="button" disabled={busy !== '' || r.bytes === 0} onClick={() => clean(r.key, r.label)} className={`${btn} h-8`}>
                  {busy === r.key ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Trash2 className="h-3.5 w-3.5" />} 清理
                </button>
              </div>
            </div>
          ))}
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
