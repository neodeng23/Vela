import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { DEFAULT_PREFS, loadPlayPrefs, resetPlayPrefs, savePlayPrefs, type PlayPrefs } from '../prefs'

export default function SettingsPlaybackPage() {
  const [prefs, setPrefs] = useState<PlayPrefs>(() => loadPlayPrefs())
  const [msg, setMsg] = useState('')
  const set = <K extends keyof PlayPrefs>(k: K, v: PlayPrefs[K]) => setPrefs((p) => ({ ...p, [k]: v }))

  const save = () => {
    savePlayPrefs(prefs)
    setMsg('已保存到本浏览器（下次进入播放页生效）')
    window.setTimeout(() => setMsg(''), 2500)
  }
  const reset = () => {
    setPrefs(resetPlayPrefs())
    setMsg('已恢复默认值')
    window.setTimeout(() => setMsg(''), 2500)
  }

  return (
    <div className="max-w-2xl">
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Link to="/admin" className="text-sm text-muted hover:text-fg">
          ← 管理区
        </Link>
        <h1 className="text-xl font-bold">播放设置</h1>
      </div>
      <div className="space-y-4 rounded-lg border border-white/5 bg-surface p-4 text-sm">
        <label className="flex items-center justify-between gap-4">
          <span>
            <div>记住音轨 / 字幕选择</div>
            <div className="mt-0.5 text-xs text-muted">按作品记住上次选择的音轨和字幕轨（存服务端 play_progress）</div>
          </span>
          <input
            type="checkbox"
            checked={prefs.rememberTracks}
            onChange={(e) => set('rememberTracks', e.target.checked)}
            className="h-4 w-4 accent-[var(--color-accent)]"
          />
        </label>

        <label className="flex items-center justify-between gap-4">
          <span>
            <div>默认字幕语言</div>
            <div className="mt-0.5 text-xs text-muted">没有记住的字幕选择时自动选这一轨</div>
          </span>
          <select
            value={prefs.defaultSubtitleLanguage}
            onChange={(e) => set('defaultSubtitleLanguage', e.target.value)}
            className="h-9 w-36 rounded border border-white/10 bg-bg px-2"
          >
            <option value="zh">中文</option>
            <option value="ja">日文</option>
            <option value="en">英文</option>
            <option value="off">不自动选</option>
          </select>
        </label>

        <label className="flex items-center justify-between gap-4">
          <span>字幕字号</span>
          <select
            value={prefs.subtitleSize}
            onChange={(e) => set('subtitleSize', Number(e.target.value))}
            className="h-9 w-36 rounded border border-white/10 bg-bg px-2"
          >
            <option value={16}>小（16px）</option>
            <option value={22}>中（22px）</option>
            <option value={28}>大（28px）</option>
          </select>
        </label>

        <label className="flex items-center justify-between gap-4">
          <span>字幕颜色</span>
          <select
            value={prefs.subtitleColor}
            onChange={(e) => set('subtitleColor', e.target.value)}
            className="h-9 w-36 rounded border border-white/10 bg-bg px-2"
          >
            <option value="#ffffff">白色</option>
            <option value="#ffe27a">黄色</option>
            <option value="#7df9ff">青色</option>
          </select>
        </label>

        <label className="flex items-center justify-between gap-4">
          <span>字幕背景</span>
          <select
            value={prefs.subtitleBackground}
            onChange={(e) => set('subtitleBackground', e.target.value)}
            className="h-9 w-44 rounded border border-white/10 bg-bg px-2"
          >
            <option value="transparent">透明</option>
            <option value="rgba(0,0,0,0.65)">半透明黑</option>
            <option value="#000000">纯黑</option>
          </select>
        </label>

        <div className="rounded border border-white/5 bg-bg/60 p-3 text-xs text-muted">
          音量、静音、倍速会自动记忆（本浏览器 localStorage）。播放默认值：音量 {Math.round(prefs.volume * 100)}% ·{' '}
          {prefs.muted ? '静音' : '有声'} · {prefs.rate}x
        </div>

        <div className="flex flex-wrap items-center gap-3 pt-1">
          <button onClick={save} className="rounded-full bg-accent px-4 py-1.5 text-xs font-medium text-white">
            保存
          </button>
          <button onClick={() => setPrefs({ ...DEFAULT_PREFS })} className="rounded-full border border-white/15 px-4 py-1.5 text-xs text-muted hover:text-fg">
            填入默认
          </button>
          <button onClick={reset} className="rounded-full border border-white/15 px-4 py-1.5 text-xs text-muted hover:text-fg">
            恢复默认并保存
          </button>
          {msg ? <span className="text-xs text-muted">{msg}</span> : null}
        </div>
      </div>
    </div>
  )
}
