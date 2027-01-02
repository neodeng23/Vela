import { useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { ArrowLeft, RotateCcw, Save } from 'lucide-react'
import { useEscapeHandler } from '../escape'
import { DEFAULT_PREFS, loadPlayPrefs, resetPlayPrefs, savePlayPrefs, type PlayPrefs } from '../prefs'

const label = 'text-sm font-medium'
const hint = 'mt-0.5 text-xs leading-relaxed text-muted'
const selectCls = 'h-9 rounded-lg border border-white/10 bg-bg px-3 text-sm outline-none focus:border-white/30'

export default function SettingsPlaybackPage() {
  const [prefs, setPrefs] = useState<PlayPrefs>(() => loadPlayPrefs())
  const navigate = useNavigate()
  // Esc = 回管理台（等同左上角「管理台」链接）。
  useEscapeHandler(({ fromField }) => {
    if (fromField) return false
    void navigate({ to: '/admin' })
    return true
  })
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
    <div className="mx-auto max-w-3xl">
      <div className="mb-5 flex flex-wrap items-center gap-3">
        <Link to="/admin" className="flex h-8 items-center gap-1 text-xs text-muted hover:text-fg">
          <ArrowLeft className="h-3.5 w-3.5" /> 管理台
        </Link>
        <div>
          <div className="text-[10px] font-semibold uppercase tracking-[0.18em] text-dim">Settings</div>
          <h1 className="text-xl font-bold">播放设置</h1>
        </div>
      </div>

      <div className="space-y-4">
        <section className="rounded-xl border border-white/[0.06] bg-surface p-4">
          <h2 className="mb-3 text-sm font-semibold">字幕与轨道</h2>
          <label className="flex items-center justify-between gap-4 rounded-lg bg-bg/50 px-3 py-3">
            <span>
              <span className={label}>记住音轨 / 字幕选择</span>
              <span className={`block ${hint}`}>按作品记住上次选择的音轨和字幕轨（存服务端 play_progress）</span>
            </span>
            <input
              type="checkbox"
              checked={prefs.rememberTracks}
              onChange={(e) => set('rememberTracks', e.target.checked)}
              className="h-4 w-4 accent-[var(--color-accent)]"
            />
          </label>
          <div className="mt-2 flex items-center justify-between gap-4 rounded-lg px-3 py-3">
            <span>
              <span className={label}>默认字幕语言</span>
              <span className={`block ${hint}`}>没有记住的字幕选择时自动选这一轨</span>
            </span>
            <select value={prefs.defaultSubtitleLanguage} onChange={(e) => set('defaultSubtitleLanguage', e.target.value)} className={selectCls}>
              <option value="zh">中文</option>
              <option value="ja">日文</option>
              <option value="en">英文</option>
              <option value="off">不自动选</option>
            </select>
          </div>
        </section>

        <section className="rounded-xl border border-white/[0.06] bg-surface p-4">
          <h2 className="mb-3 text-sm font-semibold">字幕外观</h2>
          <div className="grid gap-3 sm:grid-cols-3">
            <label className="block">
              <span className="text-xs text-muted">字幕字号</span>
              <select value={prefs.subtitleSize} onChange={(e) => set('subtitleSize', Number(e.target.value))} className={`${selectCls} mt-1 w-full`}>
                <option value={16}>小（16px）</option>
                <option value={22}>中（22px）</option>
                <option value={28}>大（28px）</option>
              </select>
            </label>
            <label className="block">
              <span className="text-xs text-muted">字幕颜色</span>
              <select value={prefs.subtitleColor} onChange={(e) => set('subtitleColor', e.target.value)} className={`${selectCls} mt-1 w-full`}>
                <option value="#ffffff">白色</option>
                <option value="#ffe27a">黄色</option>
                <option value="#7df9ff">青色</option>
              </select>
            </label>
            <label className="block">
              <span className="text-xs text-muted">字幕背景</span>
              <select value={prefs.subtitleBackground} onChange={(e) => set('subtitleBackground', e.target.value)} className={`${selectCls} mt-1 w-full`}>
                <option value="transparent">透明</option>
                <option value="rgba(0,0,0,0.65)">半透明黑</option>
                <option value="#000000">纯黑</option>
              </select>
            </label>
          </div>
          <div className="mt-4 flex h-28 items-end justify-center overflow-hidden rounded-lg bg-black">
            <span
              className="mb-2 rounded px-2 py-0.5 leading-snug"
              style={{ color: prefs.subtitleColor, backgroundColor: prefs.subtitleBackground, fontSize: `${Math.min(prefs.subtitleSize, 24)}px` }}
            >
              这是一条字幕预览 · Vela
            </span>
          </div>
        </section>

        <section className="rounded-xl border border-white/[0.06] bg-surface p-4">
          <h2 className="mb-2 text-sm font-semibold">播放器记忆</h2>
          <p className="text-xs leading-relaxed text-muted">
            音量、静音、倍速会自动记忆（本浏览器 localStorage）。当前默认：音量 {Math.round(prefs.volume * 100)}% · {prefs.muted ? '静音' : '有声'} · {prefs.rate}x。
          </p>
        </section>

        <div className="flex flex-wrap items-center gap-3 rounded-xl border border-white/[0.06] bg-surface p-4">
          <button type="button" onClick={save} className="flex h-9 items-center gap-1.5 rounded-full bg-accent px-4 text-xs font-medium text-white hover:bg-accent/85">
            <Save className="h-3.5 w-3.5" /> 保存
          </button>
          <button type="button" onClick={() => setPrefs({ ...DEFAULT_PREFS })} className="flex h-9 items-center gap-1.5 rounded-full border border-white/10 px-4 text-xs text-muted hover:text-fg">
            填入默认
          </button>
          <button type="button" onClick={reset} className="flex h-9 items-center gap-1.5 rounded-full border border-white/10 px-4 text-xs text-muted hover:text-fg">
            <RotateCcw className="h-3.5 w-3.5" /> 恢复默认并保存
          </button>
          {msg ? <span className="text-xs text-muted">{msg}</span> : null}
        </div>
      </div>
    </div>
  )
}
