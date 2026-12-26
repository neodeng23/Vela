import { useCallback, useEffect, useMemo, useRef } from 'react'
import { api, type Plan, type Tracks, type WorkDetail } from '../../api'
import type { PlayerRefs } from './usePlayerRefs'

export function subtitleLabel(t: { title?: string; language?: string; codec: string; file_name?: string }): string {
  return t.title || t.file_name || t.language || t.codec
}

export function unsupportedSubtitleLabel(t: { title?: string; language?: string; codec: string; file_name?: string }): string {
  const c = (t.codec || '').toLowerCase()
  const bitmap = c.includes('pgs') || c.includes('dvd_sub') || c.includes('dvb_sub') || c.includes('xsub')
  return `${subtitleLabel(t)}（${bitmap ? '图形字幕' : '字幕格式'}不支持）`
}

/** 字幕/音轨选择：可选字幕列表、默认字幕与记忆轨道恢复、分块内嵌字幕、烧录字幕切换。 */
export function useSubtitles({
  fileId,
  workId,
  audio,
  subKey,
  setAudio,
  setSubKey,
  setResumePrompt,
  detail,
  plan,
  tracks,
  refs,
}: {
  fileId: number
  workId: string
  audio: number
  subKey: string
  setAudio: (v: number) => void
  setSubKey: (v: string) => void
  setResumePrompt: (v: number | null) => void
  detail: { data?: WorkDetail }
  plan: { data?: Plan }
  tracks: { data?: Tracks }
  refs: PlayerRefs
}) {
  const { videoRef, prefsRef, prefAppliedRef, pendingSeekRef, resumedRef, resumeResolvedRef } = refs
  const customSubTrackRef = useRef<TextTrack | null>(null)
  // 115 原片直放（设备自己解 HEVC）时，播放流占用同一条 c=2 上游链接；
  // 此时不要再让字幕分块 ffmpeg 去读同一个 115 pickcode，避免再次互等。
  // HLS 转码（所有 ffmpeg 已在 hlsSourceGate 串行）和本地 remux 缓存可以安全分块。
  const directUpstreamPlay =
    plan.data?.protocol === 'range' && !(plan.data?.src || '').includes('remux=1')
  const subtitleTracks = useMemo(
    () =>
      (tracks.data?.subtitles ?? []).filter(
        (t) => t.convertible && t.url && (!t.chunked || !directUpstreamPlay),
      ),
    [tracks.data, directUpstreamPlay],
  )
  // 内嵌图形字幕（PGS/DVD 等位图字幕）不能转 WebVTT：选中后由服务端转码把字幕
  // 烧进画面（plan?sub=<stream index> → HLS）。
  const burnableSubtitles = useMemo(
    () => (tracks.data?.subtitles ?? []).filter((t) => t.burnable),
    [tracks.data],
  )
  const selectableSubtitles = useMemo(
    () => [...subtitleTracks, ...burnableSubtitles],
    [subtitleTracks, burnableSubtitles],
  )
  const unsupportedSubtitles = useMemo(
    () => (tracks.data?.subtitles ?? []).filter((t) => !t.convertible && !t.burnable),
    [tracks.data],
  )
  const nativeSubtitleTracks = useMemo(
    () => subtitleTracks.filter((t) => !t.chunked),
    [subtitleTracks],
  )
  const activeSubTrack = useMemo(
    () => selectableSubtitles.find((t) => t.key === subKey),
    [selectableSubtitles, subKey],
  )
  const chunkedSub = activeSubTrack?.chunked ? activeSubTrack : null
  const burnSub = activeSubTrack?.burnable ? (activeSubTrack.index ?? 0) : 0

  const subOrdinalOf = useCallback(
    (key: string): number | null => {
      if (key === 'off') return null
      const found = selectableSubtitles.find((t) => t.key === key)
      return found ? found.ordinal : null
    },
    [selectableSubtitles],
  )

  const saveTrackPrefs = useCallback(
    (audioOrdinal: number, subKeyVal: string) => {
      if (!prefsRef.current.rememberTracks || !workId) return
      api(`/api/progress/${workId}/tracks`, {
        method: 'PUT',
        body: JSON.stringify({
          audio_stream_index: audioOrdinal,
          subtitle_stream_index: subOrdinalOf(subKeyVal),
        }),
      }).catch(() => {})
    },
    [workId, subOrdinalOf],
  )

  // Restore remembered audio/subtitle tracks, else pick the default subtitle
  // language from playback prefs (default Chinese).
  useEffect(() => {
    if (prefAppliedRef.current || !tracks.data || !detail.data || !plan.data) return
    prefAppliedRef.current = true
    const auds = tracks.data.audio ?? []
    const pr = detail.data.progress
    const prefs = prefsRef.current
    if (prefs.rememberTracks && pr && typeof pr.audio_stream_index === 'number') {
      if (auds.some((a) => a.ordinal === pr.audio_stream_index)) setAudio(pr.audio_stream_index)
    }
    let nextSub = 'off'
    let restored = false
    if (prefs.rememberTracks && pr && typeof pr.subtitle_stream_index === 'number') {
      const found = selectableSubtitles.find((t) => t.ordinal === pr.subtitle_stream_index)
      if (found) {
        nextSub = found.key
        restored = true
      }
    }
    if (!restored && prefs.defaultSubtitleLanguage !== 'off') {
      const lang = prefs.defaultSubtitleLanguage
      // 默认字幕语言只自动选文本字幕（可转 WebVTT 的原生 <track> / 分块）。
      // 位图字幕（PGS/DVD）选中 = 整片烧录重编码（4K 源每 6s 段 ~20s+），
      // 不能默认替用户选，只能在字幕菜单里手动挑。
      const found = subtitleTracks.find((t) => {
        const l = (t.language || '').toLowerCase()
        const title = (t.title || t.file_name || '').toLowerCase()
        if (lang === 'zh') return l.startsWith('chi') || l.startsWith('zh') || l.startsWith('zho') || title.includes('中文') || title.includes('中字') || title.includes('简') || title.includes('繁')
        if (lang === 'ja') return l.startsWith('ja') || l.startsWith('jpn')
        if (lang === 'en') return l.startsWith('en') || l.startsWith('eng')
        return false
      })
      if (found) nextSub = found.key
    }
    if (nextSub !== 'off') setSubKey(nextSub)
  }, [tracks.data, detail.data, selectableSubtitles, subtitleTracks, plan.data])

  const applySubtitles = useCallback(() => {
    const v = videoRef.current
    if (!v) return
    const idx = nativeSubtitleTracks.findIndex((t) => t.key === subKey)
    const custom = customSubTrackRef.current
    for (let i = 0; i < v.textTracks.length; i++) {
      const tr = v.textTracks[i]
      if (tr === custom) {
        tr.mode = chunkedSub ? 'showing' : 'disabled'
        continue
      }
      tr.mode = i === idx ? 'showing' : 'disabled'
    }
  }, [subKey, nativeSubtitleTracks, chunkedSub])

  // 115 内嵌文本字幕：按 60s 窗口按需取 cue，写进 video 的 TextTrack。
  // 这样不需要整片读取云端文件，也避开浏览器 <track> 只能一次性加载整份 VTT。
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const prev = customSubTrackRef.current
    if (prev) {
      try {
        prev.mode = 'disabled'
      } catch {
        // ignore
      }
    }
    customSubTrackRef.current = null
    const sub = chunkedSub
    if (!sub || !fileId) return
    const tt = v.addTextTrack('subtitles', subtitleLabel(sub), sub.language || 'und')
    tt.mode = 'showing'
    customSubTrackRef.current = tt
    const chunkSecs = 60
    const cache = new Map<number, { start: number; end: number; text: string }[]>()
    const loading = new Set<number>()
    const controllers = new Set<AbortController>()
    let disposed = false
    const addCues = (cues: { start: number; end: number; text: string }[]) => {
      for (const c of cues) {
        try {
          tt.addCue(new VTTCue(c.start, c.end, c.text))
        } catch {
          // ignore invalid cue
        }
      }
    }
    const ensureChunk = (idx: number) => {
      if (idx < 0 || disposed) return
      if (cache.has(idx) || loading.has(idx)) return
      loading.add(idx)
      const ctrl = new AbortController()
      controllers.add(ctrl)
      const sep = sub.url?.includes('?') ? '&' : '?'
      fetch(`${sub.url}${sep}start=${idx * chunkSecs}`, { signal: ctrl.signal })
        .then(async (res) => {
          if (!res.ok) throw new Error(`HTTP ${res.status}`)
          const data = (await res.json()) as {
            cues?: { start: number; end: number; text: string }[]
          }
          if (disposed) return
          const cues = data.cues ?? []
          cache.set(idx, cues)
          addCues(cues)
        })
        .catch((e: unknown) => {
          if (disposed || (e as Error)?.name === 'AbortError') return
        })
        .finally(() => {
          loading.delete(idx)
          controllers.delete(ctrl)
        })
    }
    const update = () => {
      const t = v.currentTime || 0
      const idx = Math.floor(t / chunkSecs)
      ensureChunk(idx)
      if (t - idx * chunkSecs >= 35) ensureChunk(idx + 1)
    }
    update()
    v.addEventListener('timeupdate', update)
    v.addEventListener('seeked', update)
    v.addEventListener('loadedmetadata', update)
    return () => {
      disposed = true
      v.removeEventListener('timeupdate', update)
      v.removeEventListener('seeked', update)
      v.removeEventListener('loadedmetadata', update)
      for (const c of controllers) c.abort()
      controllers.clear()
      try {
        tt.mode = 'disabled'
      } catch {
        // ignore
      }
      if (customSubTrackRef.current === tt) customSubTrackRef.current = null
    }
  }, [chunkedSub, fileId])

  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    applySubtitles()
    v.addEventListener('loadedmetadata', applySubtitles)
    const t = window.setTimeout(applySubtitles, 300)
    return () => {
      v.removeEventListener('loadedmetadata', applySubtitles)
      window.clearTimeout(t)
    }
  }, [applySubtitles, plan.data?.src])

  const onSelectAudio = (ordinal: number) => {
    pendingSeekRef.current = videoRef.current?.currentTime ?? 0
    resumedRef.current = false
    resumeResolvedRef.current = true
    setResumePrompt(null)
    setAudio(ordinal)
    saveTrackPrefs(ordinal, subKey)
  }

  const onSelectSubtitle = (key: string) => {
    const next = selectableSubtitles.find((t) => t.key === key)
    const cur = selectableSubtitles.find((t) => t.key === subKey)
    if (next?.burnable || cur?.burnable) {
      // 切换烧录字幕要重发播放方案（HLS 重新转码），保留当前进度。
      pendingSeekRef.current = videoRef.current?.currentTime ?? 0
      resumedRef.current = false
      resumeResolvedRef.current = true
      setResumePrompt(null)
    }
    setSubKey(key)
    saveTrackPrefs(audio, key)
  }
  const audioTracks = tracks.data?.audio ?? []
  return { selectableSubtitles, unsupportedSubtitles, nativeSubtitleTracks, burnSub, audioTracks, onSelectAudio, onSelectSubtitle }
}
