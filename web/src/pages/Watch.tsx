import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { Camera, Maximize, Minimize, Pause, Play, Volume2, VolumeX } from 'lucide-react'
import { api, fmtClock, type Plan, type ThumbsMeta, type Tracks, type WorkDetail } from '../api'
import { loadPlayPrefs, patchPlayPrefs } from '../prefs'
import { detectBrowserDecode, useDeviceProfile } from '../device'

const RATES = [0.5, 0.75, 1, 1.25, 1.5, 2]

function subtitleLabel(t: { title?: string; language?: string; codec: string; file_name?: string }): string {
  return t.title || t.file_name || t.language || t.codec
}

export default function WatchPage() {
  const params = useParams({ strict: false }) as { workId?: string }
  const workId = params.workId ?? ''
  const initialFile = Number(new URLSearchParams(window.location.search).get('file') || 0)
  const [fileId, setFileId] = useState<number>(initialFile)
  const [audio, setAudio] = useState(0)
  const [subKey, setSubKey] = useState('off')
  const [forceTranscode, setForceTranscode] = useState(false)
  const videoRef = useRef<HTMLVideoElement>(null)
  const containerRef = useRef<HTMLDivElement>(null)
  const hlsRef = useRef<{ destroy: () => void } | null>(null)
  const resumedRef = useRef(false)
  const pendingSeekRef = useRef(0)
  const hideTimer = useRef<number | null>(null)
  const prefAppliedRef = useRef(false)
  const thumbReqRef = useRef(false)
  const [error, setError] = useState('')
  const [stalled, setStalled] = useState(false)
  const [thumbMeta, setThumbMeta] = useState<ThumbsMeta | null>(null)
  const [thumbHover, setThumbHover] = useState<number | null>(null)

  const [playing, setPlaying] = useState(false)
  const [current, setCurrent] = useState(0)
  const [duration, setDuration] = useState(0)
  const prefsRef = useRef(loadPlayPrefs())
  const [volume, setVolume] = useState(prefsRef.current.volume)
  const [muted, setMuted] = useState(prefsRef.current.muted)
  const [rate, setRate] = useState(prefsRef.current.rate)
  const [showControls, setShowControls] = useState(true)
  const [isFullscreen, setIsFullscreen] = useState(false)

  const profile = useDeviceProfile()
  const caps = useMemo(
    () => ({
      decode: detectBrowserDecode(),
      maxBitrate: profile.maxBitrate,
      maxWidth: profile.maxWidth,
    }),
    [profile],
  )

  const detail = useQuery({
    queryKey: ['work', workId],
    queryFn: () => api<WorkDetail>(`/api/works/${workId}`),
  })
  const files = (detail.data?.files ?? []).filter((f) => f.valid)
  useEffect(() => {
    if (!fileId && files.length > 0) setFileId(files[0].id)
  }, [fileId, files])

  const tracks = useQuery({
    queryKey: ['tracks', fileId],
    enabled: fileId > 0,
    queryFn: () => api<Tracks>(`/api/files/${fileId}/tracks`),
  })
  const subtitleTracks = useMemo(
    () => (tracks.data?.subtitles ?? []).filter((t) => t.convertible && t.url),
    [tracks.data],
  )

  const subOrdinalOf = useCallback(
    (key: string): number | null => {
      if (key === 'off') return null
      const found = subtitleTracks.find((t) => t.key === key)
      return found ? found.ordinal : null
    },
    [subtitleTracks],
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
    if (prefAppliedRef.current || !tracks.data || !detail.data) return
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
      const found = subtitleTracks.find((t) => t.ordinal === pr.subtitle_stream_index)
      if (found) {
        nextSub = found.key
        restored = true
      }
    }
    if (!restored && prefs.defaultSubtitleLanguage !== 'off') {
      const lang = prefs.defaultSubtitleLanguage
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
  }, [tracks.data, detail.data, subtitleTracks])

  const fetchThumbs = useCallback(
    async (generate: boolean) => {
      if (!fileId) return
      try {
        const m = await api<ThumbsMeta>(`/api/files/${fileId}/thumbs${generate ? '?generate=1' : ''}`)
        setThumbMeta(m)
      } catch {
        setThumbMeta(null)
      }
    },
    [fileId],
  )

  useEffect(() => {
    setThumbMeta(null)
    setThumbHover(null)
    thumbReqRef.current = false
  }, [fileId])

  useEffect(() => {
    if (thumbHover == null || !thumbMeta || thumbMeta.ready || !thumbMeta.generating) return
    const t = window.setTimeout(() => {
      void fetchThumbs(false)
    }, 2000)
    return () => window.clearTimeout(t)
  }, [thumbHover, thumbMeta, fetchThumbs])

  const onSeekHover = useCallback(
    (e: React.MouseEvent<HTMLInputElement>) => {
      const rect = e.currentTarget.getBoundingClientRect()
      const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width))
      setThumbHover(ratio)
      if (!thumbReqRef.current) {
        thumbReqRef.current = true
        void fetchThumbs(true)
      } else if (thumbMeta && !thumbMeta.ready && !thumbMeta.generating) {
        void fetchThumbs(false)
      }
    },
    [fetchThumbs, thumbMeta],
  )

  const plan = useQuery({
    queryKey: ['plan', fileId, audio, forceTranscode, caps],
    enabled: fileId > 0,
    queryFn: () => {
      const qs = new URLSearchParams()
      if (caps.decode) qs.set('decode', caps.decode)
      if (caps.maxBitrate) qs.set('maxBitrate', String(caps.maxBitrate))
      if (caps.maxWidth) qs.set('maxWidth', String(caps.maxWidth))
      if (audio > 0) qs.set('audio', String(audio))
      if (forceTranscode) qs.set('force', 'transcode')
      return api<Plan>(`/api/files/${fileId}/plan?` + qs.toString())
    },
    refetchInterval: (query) => (query.state.data?.processing ? 1000 : false),
  })

  // Attach the planned source (direct/remux range or HLS) to the video element.
  useEffect(() => {
    const v = videoRef.current
    const p = plan.data
    if (!v || !p || !p.src || p.processing) return
    let cancelled = false
    const cleanup = () => {
      if (hlsRef.current) {
        hlsRef.current.destroy()
        hlsRef.current = null
      }
    }
    cleanup()
    setError('')
    setStalled(false)
    if (p.protocol === 'hls') {
      import('hls.js').then(({ default: Hls }) => {
        if (cancelled) return
        if (!Hls.isSupported()) {
          setError('浏览器不支持 HLS 播放')
          return
        }
        const hls = new Hls({ maxBufferLength: 30 })
        hlsRef.current = hls
        hls.loadSource(p.src!)
        hls.attachMedia(v)
        hls.on(Hls.Events.ERROR, (_evt, data) => {
          if (data.fatal) setError('HLS 播放失败：' + data.type)
        })
        v.play().catch(() => {})
      })
    } else {
      v.src = p.src
      v.load()
      v.play().catch(() => {})
    }
    return () => {
      cancelled = true
      cleanup()
    }
  }, [plan.data?.src, plan.data?.protocol, plan.data?.processing])

  // Black-screen watch: after a source starts, if playback time doesn't advance
  // for 4.5s, surface a "强制转码重试" path.
  useEffect(() => {
    const p = plan.data
    if (!p?.src || p.processing) return
    let cancelled = false
    const start = videoRef.current?.currentTime ?? 0
    const timer = window.setTimeout(() => {
      if (cancelled) return
      const v = videoRef.current
      if (!v || document.hidden) return
      if (v.ended) return
      if (v.currentTime - start < 0.05 && !v.paused) setStalled(true)
    }, 4500)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [plan.data?.src, plan.data?.processing])

  // Media element state → React state.
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const onTime = () => setCurrent(v.currentTime || 0)
    const onDur = () => setDuration(isFinite(v.duration) ? v.duration : 0)
    const onPlay = () => setPlaying(true)
    const onPause = () => {
      setPlaying(false)
      setShowControls(true)
    }
    const onEnded = () => {
      setPlaying(false)
      setShowControls(true)
    }
    const onVol = () => {
      setVolume(v.volume)
      setMuted(v.muted)
      patchPlayPrefs({ volume: v.volume, muted: v.muted })
    }
    const onRate = () => {
      setRate(v.playbackRate)
      patchPlayPrefs({ rate: v.playbackRate })
    }
    const onErr = () => {
      const code = v.error?.code
      setError(code ? `视频播放出错（MediaError ${code}）` : '视频播放出错')
    }
    v.addEventListener('timeupdate', onTime)
    v.addEventListener('durationchange', onDur)
    v.addEventListener('loadedmetadata', onDur)
    v.addEventListener('play', onPlay)
    v.addEventListener('playing', onPlay)
    v.addEventListener('pause', onPause)
    v.addEventListener('ended', onEnded)
    v.addEventListener('volumechange', onVol)
    v.addEventListener('ratechange', onRate)
    v.addEventListener('error', onErr)
    return () => {
      v.removeEventListener('timeupdate', onTime)
      v.removeEventListener('durationchange', onDur)
      v.removeEventListener('loadedmetadata', onDur)
      v.removeEventListener('play', onPlay)
      v.removeEventListener('playing', onPlay)
      v.removeEventListener('pause', onPause)
      v.removeEventListener('ended', onEnded)
      v.removeEventListener('volumechange', onVol)
      v.removeEventListener('ratechange', onRate)
      v.removeEventListener('error', onErr)
    }
  }, [])

  useEffect(() => {
    const onFs = () => setIsFullscreen(document.fullscreenElement === containerRef.current)
    document.addEventListener('fullscreenchange', onFs)
    return () => document.removeEventListener('fullscreenchange', onFs)
  }, [])

  const applySubtitles = useCallback(() => {
    const v = videoRef.current
    if (!v) return
    const idx = subtitleTracks.findIndex((t) => t.key === subKey)
    for (let i = 0; i < v.textTracks.length; i++) {
      v.textTracks[i].mode = i === idx ? 'showing' : 'disabled'
    }
  }, [subKey, subtitleTracks])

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

  // Resume from saved progress / preserved time after source switches.
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const onMeta = () => {
      const prefs = prefsRef.current
      v.volume = prefs.volume
      v.muted = prefs.muted
      v.playbackRate = prefs.rate
      if (resumedRef.current) return
      resumedRef.current = true
      const pr = detail.data?.progress
      const pending = pendingSeekRef.current
      pendingSeekRef.current = 0
      const target = pending > 5 ? pending : pr && !pr.finished ? pr.position_sec : 0
      if (target > 5 && target < (v.duration || 1e9) - 10) {
        v.currentTime = target
      }
    }
    v.addEventListener('loadedmetadata', onMeta)
    return () => v.removeEventListener('loadedmetadata', onMeta)
  }, [detail.data?.progress, fileId])

  // Save play progress every 5s, on pause and at end.
  useEffect(() => {
    if (!fileId || !workId) return
    const save = (finished: boolean) => {
      const v = videoRef.current
      if (!v) return
      const pos = Math.floor(v.currentTime || 0)
      if (pos <= 0 && !finished) return
      const dur = Math.floor(v.duration || 0)
      api(`/api/progress/${workId}`, {
        method: 'PUT',
        body: JSON.stringify({ media_file_id: fileId, position_sec: pos, duration_sec: dur, finished }),
      }).catch(() => {})
    }
    const timer = window.setInterval(() => {
      const v = videoRef.current
      if (v && !v.paused && !v.ended) save(false)
    }, 5000)
    const v = videoRef.current
    const onPause = () => save(v?.ended ?? false)
    const onEnded = () => save(true)
    v?.addEventListener('pause', onPause)
    v?.addEventListener('ended', onEnded)
    return () => {
      window.clearInterval(timer)
      v?.removeEventListener('pause', onPause)
      v?.removeEventListener('ended', onEnded)
    }
  }, [fileId, workId])

  const poke = useCallback(() => {
    setShowControls(true)
    if (hideTimer.current) window.clearTimeout(hideTimer.current)
    hideTimer.current = window.setTimeout(() => {
      const v = videoRef.current
      if (v && !v.paused && !v.ended) setShowControls(false)
    }, 3000)
  }, [])

  useEffect(() => {
    poke()
    return () => {
      if (hideTimer.current) window.clearTimeout(hideTimer.current)
    }
  }, [poke, playing])

  const togglePlay = useCallback(() => {
    const v = videoRef.current
    if (!v) return
    if (v.paused || v.ended) {
      v.play().catch(() => {})
    } else {
      v.pause()
    }
    poke()
  }, [poke])

  const seekTo = useCallback((t: number) => {
    const v = videoRef.current
    if (!v) return
    const max = isFinite(v.duration) ? v.duration : t
    const next = Math.max(0, Math.min(max, t))
    v.currentTime = next
    setCurrent(next)
  }, [])

  const seekBy = useCallback(
    (delta: number) => {
      const v = videoRef.current
      if (!v) return
      seekTo((v.currentTime || 0) + delta)
    },
    [seekTo],
  )

  const toggleMute = useCallback(() => {
    const v = videoRef.current
    if (!v) return
    v.muted = !v.muted
  }, [])

  const toggleFullscreen = useCallback(() => {
    const el = containerRef.current
    if (!el) return
    if (document.fullscreenElement) {
      document.exitFullscreen?.().catch(() => {})
    } else {
      el.requestFullscreen?.().catch(() => {})
    }
  }, [])

  const screenshot = useCallback(() => {
    const v = videoRef.current
    if (!v || !v.videoWidth) return
    const canvas = document.createElement('canvas')
    canvas.width = v.videoWidth
    canvas.height = v.videoHeight
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    try {
      ctx.drawImage(v, 0, 0, canvas.width, canvas.height)
    } catch {
      setError('当前视频源不允许截帧')
      return
    }
    canvas.toBlob((blob) => {
      if (!blob) return
      const a = document.createElement('a')
      a.href = URL.createObjectURL(blob)
      a.download = `vela-${workId}-${Math.floor(v.currentTime || 0)}.png`
      a.click()
      window.setTimeout(() => URL.revokeObjectURL(a.href), 1000)
    }, 'image/png')
  }, [workId])

  const retryWithTranscode = useCallback(() => {
    const v = videoRef.current
    pendingSeekRef.current = v?.currentTime ?? 0
    resumedRef.current = false
    setStalled(false)
    setError('')
    setForceTranscode(true)
  }, [])

  // Keyboard shortcuts (ignore while typing in inputs/selects).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null
      if (el && (/^(INPUT|SELECT|TEXTAREA)$/.test(el.tagName) || el.isContentEditable)) return
      const k = e.key
      if (k === ' ' || k === 'k' || k === 'K') {
        e.preventDefault()
        togglePlay()
      } else if (k === 'ArrowLeft') {
        e.preventDefault()
        seekBy(-10)
      } else if (k === 'ArrowRight') {
        e.preventDefault()
        seekBy(10)
      } else if (k === 'f' || k === 'F') {
        e.preventDefault()
        toggleFullscreen()
      } else if (k === 'm' || k === 'M') {
        e.preventDefault()
        toggleMute()
      } else if (k === 'c' || k === 'C') {
        if (!e.metaKey && !e.ctrlKey) {
          e.preventDefault()
          screenshot()
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [togglePlay, seekBy, toggleFullscreen, toggleMute, screenshot])

  const onSelectFile = (id: number) => {
    resumedRef.current = false
    prefAppliedRef.current = false
    pendingSeekRef.current = 0
    setAudio(0)
    setSubKey('off')
    setForceTranscode(false)
    setStalled(false)
    setError('')
    setFileId(id)
  }

  const onSelectAudio = (ordinal: number) => {
    pendingSeekRef.current = videoRef.current?.currentTime ?? 0
    resumedRef.current = false
    setAudio(ordinal)
    saveTrackPrefs(ordinal, subKey)
  }

  const onSelectSubtitle = (key: string) => {
    setSubKey(key)
    saveTrackPrefs(audio, key)
  }

  const title = detail.data?.title ?? ''
  const audioTracks = tracks.data?.audio ?? []

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-3">
        <a href={`/work/${workId}`} className="text-sm text-muted hover:text-fg">
          ← 返回详情
        </a>
        <h1 className="min-w-0 flex-1 truncate text-base font-semibold md:text-lg">{title}</h1>
        {files.length > 1 ? (
          <select
            value={fileId}
            onChange={(e) => onSelectFile(Number(e.target.value))}
            className="h-8 max-w-[240px] rounded border border-white/10 bg-surface px-2 text-xs"
          >
            {files.map((f) => (
              <option key={f.id} value={f.id}>
                {f.file_name}
              </option>
            ))}
          </select>
        ) : null}
      </div>

      <div
        ref={containerRef}
        className="group relative overflow-hidden rounded-lg bg-black"
        onMouseMove={poke}
        onMouseLeave={() => setShowControls(false)}
      >
        <style>{`.vela-video::cue { font-size: ${prefsRef.current.subtitleSize}px; color: ${prefsRef.current.subtitleColor}; background-color: ${prefsRef.current.subtitleBackground}; }`}</style>
        <video
          ref={videoRef}
          playsInline
          className="vela-video max-h-[80vh] w-full bg-black"
          onClick={togglePlay}
          onDoubleClick={toggleFullscreen}
        >
          {subtitleTracks.map((t) => (
            <track
              key={t.key}
              kind="subtitles"
              src={t.url}
              label={subtitleLabel(t)}
              srcLang={t.language || 'und'}
            />
          ))}
        </video>

        {plan.data?.processing ? (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/60 text-sm text-fg">
            正在准备播放（remux 中）…
          </div>
        ) : null}

        {stalled ? (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black/75 text-sm text-fg">
            <div>画面 4 秒未开始播放，可能无法解码当前视频</div>
            <div className="flex gap-2">
              <button
                onClick={retryWithTranscode}
                className="rounded-full bg-accent px-4 py-1.5 text-xs font-medium text-white"
              >
                强制转码重试
              </button>
              <button
                onClick={() => {
                  setStalled(false)
                  videoRef.current?.play().catch(() => {})
                }}
                className="rounded-full border border-white/20 px-4 py-1.5 text-xs text-muted hover:text-fg"
              >
                继续等待
              </button>
            </div>
          </div>
        ) : null}

        {error ? (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black/80 px-6 text-center text-sm text-fg">
            <div className="text-red-400">{error}</div>
            <button
              onClick={retryWithTranscode}
              className="rounded-full border border-white/20 px-4 py-1.5 text-xs text-muted hover:text-fg"
            >
              强制转码重试
            </button>
          </div>
        ) : null}

        {thumbHover != null ? (
          <div
            className="pointer-events-none absolute bottom-[88px] z-10 -translate-x-1/2"
            style={{ left: `${thumbHover * 100}%` }}
          >
            {thumbMeta?.ready && thumbMeta.src ? (
              <div>
                <div
                  className="overflow-hidden rounded border border-white/25 bg-black shadow-lg"
                  style={{
                    width: thumbMeta.tile_width,
                    height: thumbMeta.tile_height,
                    backgroundImage: `url(${thumbMeta.src})`,
                    backgroundRepeat: 'no-repeat',
                    backgroundPosition: `-${(Math.min(thumbMeta.count - 1, Math.floor(thumbHover * thumbMeta.count)) % thumbMeta.cols) * thumbMeta.tile_width}px -${Math.floor(Math.min(thumbMeta.count - 1, Math.floor(thumbHover * thumbMeta.count)) / thumbMeta.cols) * thumbMeta.tile_height}px`,
                  }}
                />
                <div className="mt-0.5 text-center text-[11px] text-white drop-shadow">
                  {fmtClock(Math.min(thumbMeta.count - 1, Math.floor(thumbHover * thumbMeta.count)) * thumbMeta.interval_sec)}
                </div>
              </div>
            ) : thumbMeta?.error ? (
              <div className="rounded bg-black/85 px-2 py-1 text-[11px] text-red-300">时间轴预览生成失败</div>
            ) : (
              <div className="rounded bg-black/85 px-2 py-1 text-[11px] text-muted">正在生成时间轴预览…</div>
            )}
          </div>
        ) : null}

        {showControls || !playing ? (
          <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/90 via-black/50 to-transparent px-3 pb-2 pt-10 text-white">
            <input
              type="range"
              min={0}
              max={duration > 0 ? duration : 0}
              step={0.1}
              value={Math.min(current, duration || current)}
              onChange={(e) => seekTo(Number(e.target.value))}
              onMouseMove={onSeekHover}
              onMouseLeave={() => setThumbHover(null)}
              aria-label="进度"
              className="h-2 w-full cursor-pointer accent-[var(--color-accent)]"
            />
            <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
              <button onClick={togglePlay} title="播放/暂停 (空格)" className="rounded p-1 hover:bg-white/10">
                {playing ? <Pause className="h-5 w-5" /> : <Play className="h-5 w-5" />}
              </button>
              <span className="tabular-nums text-muted">
                {fmtClock(current)} / {fmtClock(duration)}
              </span>
              <div className="ml-auto flex flex-wrap items-center gap-2">
                {subtitleTracks.length > 0 ? (
                  <select
                    value={subKey}
                    onChange={(e) => onSelectSubtitle(e.target.value)}
                    title="字幕"
                    className="h-7 max-w-[160px] rounded border border-white/15 bg-black/60 px-1.5 text-xs"
                  >
                    <option value="off">字幕关</option>
                    {subtitleTracks.map((t) => (
                      <option key={t.key} value={t.key}>
                        {subtitleLabel(t)}
                      </option>
                    ))}
                  </select>
                ) : null}
                {audioTracks.length > 1 ? (
                  <select
                    value={audio}
                    onChange={(e) => onSelectAudio(Number(e.target.value))}
                    title="音轨"
                    className="h-7 max-w-[160px] rounded border border-white/15 bg-black/60 px-1.5 text-xs"
                  >
                    {audioTracks.map((t) => (
                      <option key={t.ordinal} value={t.ordinal}>
                        {`音轨 ${t.ordinal + 1} · ${t.language || t.codec}${t.channels ? ` · ${t.channels}ch` : ''}`}
                      </option>
                    ))}
                  </select>
                ) : null}
                <select
                  value={rate}
                  onChange={(e) => {
                    const r = Number(e.target.value)
                    const v = videoRef.current
                    if (v) v.playbackRate = r
                    setRate(r)
                  }}
                  title="倍速"
                  className="h-7 rounded border border-white/15 bg-black/60 px-1.5 text-xs"
                >
                  {RATES.map((r) => (
                    <option key={r} value={r}>
                      {r}x
                    </option>
                  ))}
                </select>
                <button onClick={toggleMute} title="静音 (M)" className="rounded p-1 hover:bg-white/10">
                  {muted || volume === 0 ? <VolumeX className="h-4 w-4" /> : <Volume2 className="h-4 w-4" />}
                </button>
                <input
                  type="range"
                  min={0}
                  max={1}
                  step={0.05}
                  value={muted ? 0 : volume}
                  onChange={(e) => {
                    const v = videoRef.current
                    if (!v) return
                    v.volume = Number(e.target.value)
                    v.muted = Number(e.target.value) === 0
                  }}
                  aria-label="音量"
                  className="h-1 w-16 accent-[var(--color-accent)]"
                />
                <button onClick={screenshot} title="截帧 (C)" className="rounded p-1 hover:bg-white/10">
                  <Camera className="h-4 w-4" />
                </button>
                <button onClick={toggleFullscreen} title="全屏 (F)" className="rounded p-1 hover:bg-white/10">
                  {isFullscreen ? <Minimize className="h-4 w-4" /> : <Maximize className="h-4 w-4" />}
                </button>
              </div>
            </div>
          </div>
        ) : null}
      </div>

      {plan.data ? (
        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
          <span>
            level {plan.data.level} · {plan.data.protocol}
            {plan.data.reason ? ` · ${plan.data.reason}` : ''}
          </span>
          <span className="text-dim">快捷键：空格 播放/暂停 · ←/→ 10s · F 全屏 · M 静音 · C 截帧</span>
        </div>
      ) : null}
    </div>
  )
}
