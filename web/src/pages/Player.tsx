import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Camera, Loader2, Maximize, Minimize, Pause, Play, Volume2, VolumeX } from 'lucide-react'
import { api, fmtClock, type Plan, type ThumbsMeta, type Tracks, type WorkDetail } from '../api'
import { loadPlayPrefs, patchPlayPrefs } from '../prefs'
import { detectBrowserDecode, useDeviceProfile } from '../device'

const RATES = [0.5, 0.75, 1, 1.25, 1.5, 2]

function subtitleLabel(t: { title?: string; language?: string; codec: string; file_name?: string }): string {
  return t.title || t.file_name || t.language || t.codec
}

export default function PlayerPanel({ workId, initialFileId = 0 }: { workId: string; initialFileId?: number }) {
  const [fileId, setFileId] = useState<number>(initialFileId)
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
  const coarse = typeof window !== 'undefined' && !!window.matchMedia?.('(pointer: coarse)').matches
  const touch = profile.touch || coarse
  const tablet = profile.tablet || (touch && typeof window !== 'undefined' && window.innerWidth >= 768)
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
      prefsRef.current = patchPlayPrefs({ volume: v.volume, muted: v.muted })
    }
    const onRate = () => {
      setRate(v.playbackRate)
      prefsRef.current = patchPlayPrefs({ rate: v.playbackRate })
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
    const onFs = () => {
      const doc = document as Document & { webkitFullscreenElement?: Element | null }
      setIsFullscreen((document.fullscreenElement ?? doc.webkitFullscreenElement) === containerRef.current)
    }
    document.addEventListener('fullscreenchange', onFs)
    document.addEventListener('webkitfullscreenchange', onFs)
    return () => {
      document.removeEventListener('fullscreenchange', onFs)
      document.removeEventListener('webkitfullscreenchange', onFs)
    }
  }, [])

  // Apply remembered volume/mute/rate as soon as the element exists, before metadata.
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const p = prefsRef.current
    v.volume = Math.max(0, Math.min(1, p.volume))
    v.muted = p.muted
    v.playbackRate = p.rate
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
      const pos = Math.floor(v?.currentTime || 0)
      if (pos > 0 && !v?.ended) {
        api(`/api/progress/${workId}`, {
          method: 'PUT',
          body: JSON.stringify({ media_file_id: fileId, position_sec: pos, duration_sec: Math.floor(v?.duration || 0), finished: false }),
        }).catch(() => {})
      }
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
    if (v.muted && v.volume === 0) {
      v.volume = 0.5
      v.muted = false
    } else {
      v.muted = !v.muted
    }
  }, [])

  const toggleFullscreen = useCallback(() => {
    const el = containerRef.current as (HTMLElement & { webkitRequestFullscreen?: () => Promise<void> | void }) | null
    const v = videoRef.current as (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null
    if (!el) return
    const doc = document as Document & {
      webkitFullscreenElement?: Element | null
      webkitExitFullscreen?: () => Promise<void> | void
    }
    const active = document.fullscreenElement ?? doc.webkitFullscreenElement
    if (active) {
      const exit = doc.exitFullscreen ?? doc.webkitExitFullscreen
      try {
        const r = exit?.call(doc)
        if (r && typeof (r as Promise<void>).catch === 'function') (r as Promise<void>).catch(() => {})
      } catch {
        /* ignore */
      }
      return
    }
    const req = el.requestFullscreen ?? el.webkitRequestFullscreen
    if (req) {
      try {
        const r = req.call(el)
        if (r && typeof (r as Promise<void>).catch === 'function') (r as Promise<void>).catch(() => {})
        return
      } catch {
        /* fall back to video native fullscreen */
      }
    }
    try {
      v?.webkitEnterFullscreen?.()
    } catch {
      /* unsupported */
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

  useEffect(() => {
    if (initialFileId > 0 && initialFileId !== fileId) onSelectFile(initialFileId)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialFileId])

  const onStageClick = () => {
    if (!touch) {
      togglePlay()
      return
    }
    if (!playing) {
      togglePlay()
      return
    }
    if (showControls) setShowControls(false)
    else poke()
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

  const audioTracks = tracks.data?.audio ?? []
  const posterUrl = detail.data?.images?.find((i) => i.kind === 'poster')
    ? `/image/${detail.data.images.find((i) => i.kind === 'poster')!.id}?w=1280`
    : undefined
  const ctlBtn = `flex items-center justify-center rounded-full text-white transition-colors hover:bg-white/15 ${
    touch || tablet ? 'h-10 w-10' : 'h-8 w-8'
  }`
  const loadingPlan = !plan.data && !plan.error
  const noFiles = !files.length && !detail.isLoading
  const controlsVisible = showControls || !playing

  return (
    <div>
      {files.length > 1 ? (
        <div className="mb-2 flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted">文件</span>
          <select
            value={fileId}
            onChange={(e) => onSelectFile(Number(e.target.value))}
            aria-label="选择媒体文件"
            className="h-9 max-w-full rounded-lg border border-white/10 bg-surface px-2 text-xs md:max-w-lg"
          >
            {files.map((f) => (
              <option key={f.id} value={f.id}>
                {f.file_name}
              </option>
            ))}
          </select>
        </div>
      ) : null}

      <div
        ref={containerRef}
        className="vela-player group relative mx-auto w-full overflow-hidden rounded-xl bg-black"
        style={{ maxWidth: 'min(100%, calc(78vh * 16 / 9))' }}
        onMouseMove={poke}
        onMouseLeave={() => {
          if (!touch) setShowControls(false)
        }}
      >
        <style>{`.vela-video::cue { font-size: ${prefsRef.current.subtitleSize}px; color: ${prefsRef.current.subtitleColor}; background-color: ${prefsRef.current.subtitleBackground}; }`}</style>
        <div className="vela-stage relative aspect-video w-full overflow-hidden bg-black">
          <video
            ref={videoRef}
            poster={posterUrl}
            playsInline
            className="vela-video absolute inset-0 h-full w-full bg-black object-contain"
            onClick={onStageClick}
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

          <button
            type="button"
            onClick={toggleFullscreen}
            title="全屏 (F)"
            aria-label="全屏"
            className="absolute right-3 top-3 z-20 flex h-9 items-center gap-1.5 rounded-full border border-white/20 bg-black/65 px-3 text-xs font-medium text-white transition-colors hover:bg-black/85"
          >
            {isFullscreen ? <Minimize className="h-4 w-4" /> : <Maximize className="h-4 w-4" />}
            <span>{isFullscreen ? '退出全屏' : '全屏'}</span>
          </button>

          {loadingPlan ? (
            <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/55 text-sm text-fg">
              <Loader2 className="h-6 w-6 animate-spin" />
              <span>正在获取播放方案…</span>
            </div>
          ) : null}

          {plan.data?.processing ? (
            <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/60 text-sm text-fg">
              <Loader2 className="h-6 w-6 animate-spin" />
              <span>正在准备播放（remux / 转码中）…</span>
            </div>
          ) : null}

          {noFiles ? (
            <div className="absolute inset-0 flex items-center justify-center px-6 text-center text-sm text-muted">
              这个作品还没有可播放的视频文件
            </div>
          ) : null}

          {stalled ? (
            <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 bg-black/75 px-4 text-center text-sm text-fg">
              <div>画面 4 秒未开始播放，可能无法解码当前视频</div>
              <div className="flex gap-2">
                <button onClick={retryWithTranscode} className="rounded-full bg-accent px-4 py-1.5 text-xs font-medium text-white">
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
            <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 bg-black/80 px-6 text-center text-sm text-fg">
              <div className="text-red-400">{error}</div>
              <button onClick={retryWithTranscode} className="rounded-full border border-white/20 px-4 py-1.5 text-xs text-muted hover:text-fg">
                强制转码重试
              </button>
            </div>
          ) : null}

          {plan.data && !error && !stalled && !plan.data.processing && !playing ? (
            <button
              type="button"
              onClick={togglePlay}
              aria-label="播放"
              className="absolute inset-0 z-[5] flex items-center justify-center bg-black/15"
            >
              <span className="flex h-16 w-16 items-center justify-center rounded-full bg-black/70 text-white transition-colors hover:bg-black/90">
                <Play className="ml-1 h-7 w-7 fill-current" />
              </span>
            </button>
          ) : null}

          {thumbHover != null && controlsVisible ? (
            <div className="pointer-events-none absolute inset-x-3 bottom-[74px] z-10" style={{ left: `${thumbHover * 100}%` }}>
              <div className="relative -translate-x-1/2">
                {thumbMeta?.ready && thumbMeta.src ? (
                  <div className="inline-block">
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
                  <div className="inline-block rounded bg-black/85 px-2 py-1 text-[11px] text-red-300">时间轴预览生成失败</div>
                ) : (
                  <div className="inline-block whitespace-nowrap rounded bg-black/85 px-2 py-1 text-[11px] text-muted">正在生成时间轴预览…</div>
                )}
              </div>
            </div>
          ) : null}

          {controlsVisible ? (
            <div className="absolute inset-x-0 bottom-0 z-10 bg-gradient-to-t from-black/95 via-black/60 to-transparent px-3 pb-2.5 pt-12 text-white">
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
              <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1.5 text-xs">
                <button type="button" onClick={togglePlay} title="播放/暂停 (空格)" aria-label={playing ? '暂停' : '播放'} className={ctlBtn}>
                  {playing ? <Pause className="h-5 w-5" /> : <Play className="h-5 w-5" />}
                </button>
                <span className="tabular-nums text-white/75">
                  {fmtClock(current)} / {fmtClock(duration)}
                </span>
                <div className="flex items-center gap-0.5">
                  <button type="button" onClick={toggleMute} title="静音 (M)" aria-label="静音" className={ctlBtn}>
                    {muted || volume === 0 ? <VolumeX className="h-5 w-5" /> : <Volume2 className="h-5 w-5" />}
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
                      const val = Number(e.target.value)
                      v.volume = val
                      v.muted = val === 0
                    }}
                    aria-label="音量"
                    className={`${touch || tablet ? 'w-24' : 'w-16 md:w-20'} accent-[var(--color-accent)]`}
                  />
                </div>
                <div className="ml-auto flex flex-wrap items-center justify-end gap-1.5">
                  <label className="flex items-center gap-1 text-[11px] text-white/70" title="字幕选择">
                    <span>字幕</span>
                    <select
                      aria-label="字幕"
                      value={subtitleTracks.length === 0 ? 'off' : subKey}
                      disabled={subtitleTracks.length === 0}
                      onChange={(e) => onSelectSubtitle(e.target.value)}
                      className="h-9 max-w-[140px] rounded-lg border border-white/15 bg-black/70 px-1.5 text-xs text-white disabled:opacity-65 md:max-w-[170px]"
                    >
                      {subtitleTracks.length === 0 ? (
                        <option value="off">无字幕</option>
                      ) : (
                        <>
                          <option value="off">关闭</option>
                          {subtitleTracks.map((t) => (
                            <option key={t.key} value={t.key}>
                              {subtitleLabel(t)}
                            </option>
                          ))}
                        </>
                      )}
                    </select>
                  </label>
                  {audioTracks.length > 1 ? (
                    <label className="flex items-center gap-1 text-[11px] text-white/70" title="音轨选择">
                      <span>音轨</span>
                      <select
                        aria-label="音轨"
                        value={audio}
                        onChange={(e) => onSelectAudio(Number(e.target.value))}
                        className="h-9 max-w-[140px] rounded-lg border border-white/15 bg-black/70 px-1.5 text-xs text-white md:max-w-[170px]"
                      >
                        {audioTracks.map((t) => (
                          <option key={t.ordinal} value={t.ordinal}>
                            {`${t.ordinal + 1} · ${t.language || t.codec}${t.channels ? ` · ${t.channels}ch` : ''}`}
                          </option>
                        ))}
                      </select>
                    </label>
                  ) : null}
                  <label className="flex items-center gap-1 text-[11px] text-white/70" title="倍速">
                    <span>倍速</span>
                    <select
                      aria-label="倍速"
                      value={rate}
                      onChange={(e) => {
                        const r = Number(e.target.value)
                        const v = videoRef.current
                        if (v) v.playbackRate = r
                        setRate(r)
                        prefsRef.current = patchPlayPrefs({ rate: r })
                      }}
                      className="h-9 rounded-lg border border-white/15 bg-black/70 px-1.5 text-xs text-white"
                    >
                      {RATES.map((r) => (
                        <option key={r} value={r}>
                          {r}x
                        </option>
                      ))}
                    </select>
                  </label>
                  <button type="button" onClick={screenshot} title="截帧 (C)" aria-label="截帧" className={ctlBtn}>
                    <Camera className="h-5 w-5" />
                  </button>
                  <button type="button" onClick={toggleFullscreen} title="全屏 (F)" aria-label="全屏" className={ctlBtn}>
                    {isFullscreen ? <Minimize className="h-5 w-5" /> : <Maximize className="h-5 w-5" />}
                  </button>
                </div>
              </div>
            </div>
          ) : null}
        </div>
      </div>

      {plan.data ? (
        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
          <span>
            level {plan.data.level} · {plan.data.protocol}
            {plan.data.reason ? ` · ${plan.data.reason}` : ''}
          </span>
          <span className="text-dim">
            {touch ? '点画面显示/隐藏控制栏 · 全屏按钮可切浏览器全屏' : '快捷键：空格 播放/暂停 · ←/→ 10s · F 全屏 · M 静音 · C 截帧'}
          </span>
        </div>
      ) : null}
    </div>
  )
}
