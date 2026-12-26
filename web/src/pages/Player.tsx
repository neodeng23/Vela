import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Camera, Expand, History, Loader2, Maximize, Minimize, Pause, Play, Shrink, SkipBack, SkipForward, Volume2, VolumeX } from 'lucide-react'
import { api, fmtClock, type Plan, type ThumbsMeta, type Tracks, type WorkDetail } from '../api'
import { loadPlayPrefs, patchPlayPrefs } from '../prefs'
import { probeBrowserDecode, useDeviceProfile } from '../device'
import { RESUME_PROMPT_TIMEOUT_MS, resolvePlaybackResumePosition } from '../resume'
import { useMonitorFullscreen } from '../fullscreen'
import {
  DOUBLE_TAP_MS,
  DOUBLE_TAP_SEEK_SECONDS,
  HOLD_DELAY_MS,
  HOLD_PLAYBACK_RATE,
  clampSeekTime,
  doubleTapZone,
  swipeSeekTarget,
} from '../gestures'

const RATES = [0.5, 0.75, 1, 1.25, 1.5, 2]

function subtitleLabel(t: { title?: string; language?: string; codec: string; file_name?: string }): string {
  return t.title || t.file_name || t.language || t.codec
}

function unsupportedSubtitleLabel(t: { title?: string; language?: string; codec: string; file_name?: string }): string {
  const c = (t.codec || '').toLowerCase()
  const bitmap = c.includes('pgs') || c.includes('dvd_sub') || c.includes('dvb_sub') || c.includes('xsub')
  return `${subtitleLabel(t)}（${bitmap ? '图形字幕' : '字幕格式'}不支持）`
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
  const customSubTrackRef = useRef<TextTrack | null>(null)
  const { isFullscreen, toggleFullscreen } = useMonitorFullscreen(containerRef, videoRef)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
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
  const [webFullscreen, setWebFullscreen] = useState(false)
  const [decodeSupport, setDecodeSupport] = useState<string | null>(null)
  const [decodeFailedFiles, setDecodeFailedFiles] = useState<Set<number>>(() => new Set())
  const [gestureHint, setGestureHint] = useState('')
  const [resumePrompt, setResumePrompt] = useState<number | null>(null)
  const resumeResolvedRef = useRef(true)
  const resumePromptShownRef = useRef(false)
  const decodeFailedRef = useRef<Set<number>>(new Set())
  const hintTimerRef = useRef<number | null>(null)
  const showControlsRef = useRef(true)
  showControlsRef.current = showControls

  const profile = useDeviceProfile()
  const coarse = typeof window !== 'undefined' && !!window.matchMedia?.('(pointer: coarse)').matches
  const touch = profile.touch || coarse
  const tablet = profile.tablet || (touch && typeof window !== 'undefined' && window.innerWidth >= 768)
  const decodeFailed = decodeFailedFiles.has(fileId)
  const caps = useMemo(
    () => ({
      decode: decodeFailed ? '' : (decodeSupport ?? ''),
      maxBitrate: profile.maxBitrate,
      maxWidth: profile.maxWidth,
    }),
    [decodeSupport, decodeFailed, profile],
  )

  // Probe HEVC decode asynchronously (canPlayType + mediaCapabilities); the
  // plan request waits until the probe is done so we never send a wrong codec
  // claim before the first plan.
  useEffect(() => {
    let alive = true
    probeBrowserDecode()
      .then((d) => {
        if (alive) setDecodeSupport(d)
      })
      .catch(() => {
        if (alive) setDecodeSupport('')
      })
    return () => {
      alive = false
    }
  }, [])

  const detail = useQuery({
    queryKey: ['work', workId],
    queryFn: () => api<WorkDetail>(`/api/works/${workId}`),
  })
  const files = (detail.data?.files ?? []).filter((f) => f.valid && f.file_kind === 'video')
  const fileIndex = files.findIndex((f) => f.id === fileId)
  const hasDiscs = files.length > 1
  useEffect(() => {
    if (!fileId && files.length > 0) setFileId(files[0].id)
  }, [fileId, files])
  // 多碟片切换：上一碟 / 下一碟（切过去从头播，不弹续播提示）
  const switchDisc = useCallback(
    (dir: -1 | 1) => {
      if (fileIndex < 0) return
      const next = files[fileIndex + dir]
      if (!next) return
      resumedRef.current = true
      resumePromptShownRef.current = true
      resumeResolvedRef.current = true
      pendingSeekRef.current = 0
      setResumePrompt(null)
      setError('')
      setCurrent(0)
      setDuration(0)
      setNotice(`第 ${fileIndex + dir + 1}/${files.length} 碟 · ${next.file_name}`)
      window.setTimeout(() => setNotice(''), 2500)
      setFileId(next.id)
    },
    [fileIndex, files],
  )
  // 115 实时读取速度（服务端 relay 计量；本地文件不显示）
  const streamStats = useQuery({
    queryKey: ['stream-stats', fileId],
    enabled: fileId > 0,
    refetchInterval: playing ? 1000 : false,
    queryFn: () => api<{ file_id: number; is_115: boolean; bytes_per_sec: number }>(`/api/files/${fileId}/stream-stats`),
  })
  const speedText = (() => {
    if (!streamStats.data?.is_115) return ''
    const bps = playing ? streamStats.data.bytes_per_sec || 0 : 0
    if (bps >= 1024 * 1024) return `${(bps / (1024 * 1024)).toFixed(2)} MB/s`
    return `${Math.round(bps / 1024)} KB/s`
  })()

  const plan = useQuery({
    // subKey 进 key：选中图形字幕（burnable）时 plan 带 sub=<stream index>，服务端
    // 改走 HLS 烧录转码；在文本字幕之间切换时 src 不变、不会重新加载视频。
    queryKey: ['plan', fileId, audio, forceTranscode, caps, subKey],
    enabled: fileId > 0 && decodeSupport !== null,
    queryFn: () => {
      const qs = new URLSearchParams()
      if (caps.decode) qs.set('decode', caps.decode)
      if (caps.maxBitrate) qs.set('maxBitrate', String(caps.maxBitrate))
      if (caps.maxWidth) qs.set('maxWidth', String(caps.maxWidth))
      if (audio > 0) qs.set('audio', String(audio))
      const picked = (tracks.data?.subtitles ?? []).find((t) => t.key === subKey)
      if (picked?.burnable && picked.index) qs.set('sub', String(picked.index))
      if (forceTranscode) qs.set('force', 'transcode')
      return api<Plan>(`/api/files/${fileId}/plan?` + qs.toString())
    },
    refetchInterval: (query) => (query.state.data?.processing ? 1000 : false),
  })

  const tracks = useQuery({
    queryKey: ['tracks', fileId],
    enabled: fileId > 0,
    queryFn: () => api<Tracks>(`/api/files/${fileId}/tracks`),
  })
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
    if (p.protocol === 'hls') {
      import('hls.js').then(({ default: Hls }) => {
        if (cancelled) return
        if (!Hls.isSupported()) {
          setError('浏览器不支持 HLS 播放')
          return
        }
        const hls = new Hls({
          maxBufferLength: 30,
          maxBufferSize: 60_000_000,
          // On-demand segment transcoding can sit behind a short per-source
          // queue; hls.js 1.7's default 10s TTFB aborts a segment that the
          // server is still encoding (fragLoadTimeOut). Keep a generous
          // first-byte window while retries still recover transient errors.
          fragLoadPolicy: {
            default: {
              maxTimeToFirstByteMs: 30_000,
              maxLoadTimeMs: 120_000,
              timeoutRetry: { maxNumRetry: 4, retryDelayMs: 0, maxRetryDelayMs: 0 },
              errorRetry: { maxNumRetry: 6, retryDelayMs: 1_000, maxRetryDelayMs: 8_000 },
            },
          },
        })
        hlsRef.current = hls
        hls.loadSource(p.src!)
        hls.attachMedia(v)
        hls.on(Hls.Events.MANIFEST_PARSED, () => {
          if (!cancelled) v.play().catch(() => {})
        })
        hls.on(Hls.Events.ERROR, (_evt, data) => {
          if (data.fatal) setError('HLS 播放失败：' + (data.details || data.type))
        })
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

  const fallbackToTranscode = useCallback(() => {
    if (!fileId || decodeFailedRef.current.has(fileId)) return
    decodeFailedRef.current.add(fileId)
    const v = videoRef.current
    pendingSeekRef.current = v?.currentTime ?? 0
    resumedRef.current = false
    setError('')
    setDecodeFailedFiles(new Set(decodeFailedRef.current))
  }, [fileId])

  // Direct-play failure watch (mirrors Peach decode-support.ts watchDecoding):
  // error codes 3/4 (decode / src unsupported), or a silent black screen after
  // 4s of visible playback (time advances while decoded frames = 0 / width 0),
  // marks this file as undecodable on this page and re-plans with decode=''
  // so the server serves HLS transcode. Scope: current page, per file.
  useEffect(() => {
    const v = videoRef.current
    const p = plan.data
    if (!v || !p?.src || p.processing) return
    let cancelled = false
    let done = false
    let timer: number | undefined
    let startedAt = 0
    const isHls = p.protocol === 'hls'
    const fail = (reason: string) => {
      if (done || cancelled) return
      done = true
      if (timer) window.clearTimeout(timer)
      if (isHls) setError('视频解码失败：' + reason)
      else fallbackToTranscode()
    }
    const onErr = () => {
      const code = v.error?.code
      if (code === 3 || code === 4) fail('MediaError ' + code)
    }
    const onPlaying = () => {
      if (done || timer) return
      startedAt = v.currentTime
      timer = window.setTimeout(() => {
        timer = undefined
        if (done || cancelled || v.paused || v.ended) return
        if (document.visibilityState !== 'visible') return
        if (v.currentTime - startedAt < 1) return
        const q = typeof v.getVideoPlaybackQuality === 'function' ? v.getVideoPlaybackQuality() : null
        const frames = q ? q.totalVideoFrames : null
        if ((frames !== null && frames === 0) || !v.videoWidth) fail('静默黑屏（0 帧）')
        else done = true
      }, 4000)
    }
    v.addEventListener('error', onErr)
    v.addEventListener('playing', onPlaying)
    return () => {
      cancelled = true
      if (timer) window.clearTimeout(timer)
      v.removeEventListener('error', onErr)
      v.removeEventListener('playing', onPlaying)
    }
  }, [plan.data?.src, plan.data?.protocol, plan.data?.processing, fallbackToTranscode])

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

  // Resume from saved progress: start at 0 and offer a bottom-left prompt like
  // SakuraMedia (resume / start over, auto-dismiss after 8s -> start over).
  // Explicit preserved time after audio/file/source switches seeks without a prompt.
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
      const pending = pendingSeekRef.current
      pendingSeekRef.current = 0
      if (pending > 5) {
        if (!Number.isFinite(v.duration) || pending < v.duration - 1) {
          v.currentTime = pending
        }
        return
      }
      if (resumePromptShownRef.current) return
      const pr = detail.data?.progress
      if (!pr || pr.finished) return
      const dur =
        pr.duration_sec ||
        (Number.isFinite(v.duration) ? Math.floor(v.duration) : 0) ||
        detail.data?.duration_sec ||
        0
      const pos = resolvePlaybackResumePosition(pr.position_sec, dur)
      if (pos != null && (!Number.isFinite(v.duration) || pos < v.duration - 2)) {
        resumePromptShownRef.current = true
        resumeResolvedRef.current = false
        setResumePrompt(pos)
      }
    }
    v.addEventListener('loadedmetadata', onMeta)
    return () => v.removeEventListener('loadedmetadata', onMeta)
  }, [detail.data?.progress, detail.data?.duration_sec, fileId])

  // Resume prompt auto-dismisses to "start over" after 8s (SakuraMedia default).
  useEffect(() => {
    if (resumePrompt == null) return
    const t = window.setTimeout(() => {
      resumeResolvedRef.current = true
      setResumePrompt(null)
    }, RESUME_PROMPT_TIMEOUT_MS)
    return () => window.clearTimeout(t)
  }, [resumePrompt])

  const resolveResumePrompt = useCallback((seekToSaved: boolean) => {
    const pos = resumePrompt
    if (pos == null) return
    resumeResolvedRef.current = true
    setResumePrompt(null)
    if (seekToSaved) {
      const v = videoRef.current
      if (!v) return
      v.currentTime = pos
      v.play().catch(() => {})
    }
  }, [resumePrompt])

  // Save play progress every 5s, on pause and at end.
  useEffect(() => {
    if (!fileId || !workId) return
    const save = (finished: boolean) => {
      const v = videoRef.current
      if (!v) return
      if (!resumeResolvedRef.current) return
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
      if (resumeResolvedRef.current && pos > 0 && !v?.ended) {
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
    if (!resumeResolvedRef.current) {
      resumeResolvedRef.current = true
      setResumePrompt(null)
    }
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

  const showGestureHint = useCallback((text: string, hideMs: number) => {
    if (hintTimerRef.current) window.clearTimeout(hintTimerRef.current)
    hintTimerRef.current = null
    setGestureHint(text)
    if (hideMs > 0) {
      hintTimerRef.current = window.setTimeout(() => {
        setGestureHint('')
        hintTimerRef.current = null
      }, hideMs)
    }
  }, [])

  const hideGestureHintSoon = useCallback((delay = 600) => {
    if (hintTimerRef.current) window.clearTimeout(hintTimerRef.current)
    hintTimerRef.current = window.setTimeout(() => {
      setGestureHint('')
      hintTimerRef.current = null
    }, delay)
  }, [])

  // Tablet / touch gestures (mirrors Peach touch-controls.ts):
  // - single tap: show/hide controls
  // - double tap left/right 35%: seek -/+10s; center: play/pause
  // - horizontal drag: preview seek, seek only on release (avoids re-buffering)
  // - long press 500ms: temporary 2x speed, restore on release
  // - vertical drag in fullscreen on right half: volume
  useEffect(() => {
    if (!touch) return
    const root = containerRef.current
    const v = videoRef.current
    if (!root || !v) return
    type Gesture = {
      id: number
      x: number
      y: number
      w: number
      h: number
      from: number
      volume: number
      muted: boolean
      axis: '' | 'seek' | 'volume' | 'hold' | 'scroll'
      moved: boolean
      rate?: number
      to?: number
      visible: boolean
    }
    let g: Gesture | null = null
    let holdTimer: number | undefined
    let tapTimer: number | undefined
    let lastTap: { at: number; zone: number } | null = null
    const pointers = new Set<number>()
    const onSurface = (target: EventTarget | null) =>
      !(target instanceof Element && target.closest('button, a, input, select, textarea, label, [role="button"], [role="slider"], [data-player-controls]'))
    const clearHint = () => {
      if (hintTimerRef.current) window.clearTimeout(hintTimerRef.current)
      hintTimerRef.current = null
      setGestureHint('')
    }
    const cancel = () => {
      clearTimeout(holdTimer)
      clearTimeout(tapTimer)
      lastTap = null
      if (g?.rate !== undefined) v.playbackRate = g.rate
      if (g?.axis === 'volume') {
        v.volume = g.volume
        v.muted = g.muted
      }
      g = null
      pointers.clear()
      clearHint()
    }
    const onDown = (e: PointerEvent) => {
      if (e.pointerType === 'mouse') return
      if (!onSurface(e.target)) return
      pointers.add(e.pointerId)
      if (pointers.size > 1) {
        cancel()
        return
      }
      const rect = root.getBoundingClientRect()
      g = {
        id: e.pointerId,
        x: e.clientX,
        y: e.clientY,
        w: Math.max(rect.width, 1),
        h: Math.max(rect.height, 1),
        from: v.currentTime,
        volume: v.volume,
        muted: v.muted,
        axis: '',
        moved: false,
        visible: showControlsRef.current,
      }
      try {
        root.setPointerCapture?.(e.pointerId)
      } catch {
        /* capture unsupported */
      }
      poke()
      holdTimer = window.setTimeout(() => {
        if (!g || g.axis) return
        if (v.paused || v.ended) return
        clearTimeout(tapTimer)
        lastTap = null
        g.axis = 'hold'
        g.rate = v.playbackRate
        v.playbackRate = Math.max(HOLD_PLAYBACK_RATE, g.rate)
        showGestureHint(`${v.playbackRate}× 倍速播放中`, 0)
      }, HOLD_DELAY_MS)
    }
    const onMove = (e: PointerEvent) => {
      const cur = g
      if (!cur || cur.id !== e.pointerId) return
      const dx = e.clientX - cur.x
      const dy = e.clientY - cur.y
      if (Math.max(Math.abs(dx), Math.abs(dy)) < 12) return
      cur.moved = true
      if (!cur.axis) {
        clearTimeout(holdTimer)
        clearTimeout(tapTimer)
        lastTap = null
        const full = isFullscreen || webFullscreen
        const rect = root.getBoundingClientRect()
        if (Math.abs(dx) > Math.abs(dy) * 1.2) cur.axis = 'seek'
        else if (full && cur.x - rect.left > rect.width / 2) cur.axis = 'volume'
        else cur.axis = 'scroll'
      }
      if (cur.axis === 'seek') {
        if (e.cancelable) e.preventDefault()
        const total = isFinite(v.duration) ? v.duration : 0
        const target = swipeSeekTarget(cur.from, dx, cur.w, total)
        if (target === null) {
          cur.to = undefined
          showGestureHint('时长未知', 0)
          return
        }
        cur.to = target
        const delta = target - cur.from
        showGestureHint(`${delta >= 0 ? '快进' : '快退'} ${fmtClock(Math.abs(delta))} → ${fmtClock(target)}`, 0)
      } else if (cur.axis === 'volume') {
        if (e.cancelable) e.preventDefault()
        const vol = Math.max(0, Math.min(1, cur.volume - dy / cur.h))
        v.volume = vol
        v.muted = vol === 0
        const supported = Math.abs(v.volume - vol) < 0.01
        showGestureHint(supported ? `音量 ${Math.round(v.volume * 100)}%` : '请使用设备音量键', 0)
      }
    }
    const onUp = (e: PointerEvent) => {
      const cur = g
      if (!cur || cur.id !== e.pointerId) return
      pointers.delete(e.pointerId)
      clearTimeout(holdTimer)
      g = null
      try {
        root.releasePointerCapture?.(e.pointerId)
      } catch {
        /* already released */
      }
      if (cur.rate !== undefined) v.playbackRate = cur.rate
      if (cur.axis === 'seek') {
        if (cur.to != null) {
          seekTo(cur.to)
          showGestureHint(`已定位到 ${fmtClock(cur.to)}`, 800)
        } else {
          setGestureHint('')
        }
        return
      }
      if (cur.axis === 'hold' || cur.axis === 'volume') {
        hideGestureHintSoon(700)
        return
      }
      if (cur.axis === 'scroll') {
        setGestureHint('')
        return
      }
      if (cur.moved) return
      const rect = root.getBoundingClientRect()
      const zone = doubleTapZone(cur.x, rect.left, rect.width)
      if (lastTap && Date.now() - lastTap.at < DOUBLE_TAP_MS && lastTap.zone === zone) {
        clearTimeout(tapTimer)
        lastTap = null
        if (zone !== 0) {
          const total = isFinite(v.duration) ? v.duration : 0
          const target = clampSeekTime((v.currentTime || 0) + zone * DOUBLE_TAP_SEEK_SECONDS, total)
          seekTo(target)
          showGestureHint(`${zone > 0 ? '快进' : '快退'} ${DOUBLE_TAP_SEEK_SECONDS} 秒 · ${fmtClock(target)}`, 900)
        } else {
          togglePlay()
        }
      } else {
        clearTimeout(tapTimer)
        lastTap = { at: Date.now(), zone }
        tapTimer = window.setTimeout(() => {
          lastTap = null
          if (!v.paused && !v.ended && cur.visible) setShowControls(false)
          else poke()
        }, DOUBLE_TAP_MS)
      }
    }
    const onCancel = () => cancel()
    const onVisibility = () => {
      if (document.hidden) cancel()
    }
    root.addEventListener('pointerdown', onDown)
    root.addEventListener('pointermove', onMove, { passive: false })
    window.addEventListener('pointerup', onUp)
    window.addEventListener('pointercancel', onCancel)
    document.addEventListener('visibilitychange', onVisibility)
    v.addEventListener('emptied', onCancel)
    return () => {
      root.removeEventListener('pointerdown', onDown)
      root.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      window.removeEventListener('pointercancel', onCancel)
      document.removeEventListener('visibilitychange', onVisibility)
      v.removeEventListener('emptied', onCancel)
      clearTimeout(holdTimer)
      clearTimeout(tapTimer)
    }
  }, [touch, isFullscreen, webFullscreen, poke, seekTo, togglePlay, showGestureHint, hideGestureHintSoon])

  // Webpage fullscreen (Peach fill mode): player fills the browser viewport
  // without the Fullscreen API or hiding browser chrome. ESC / button exits.
  const toggleWebFullscreen = useCallback(() => {
    setWebFullscreen((v) => !v)
    poke()
  }, [poke])

  useEffect(() => {
    if (!webFullscreen) return
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.body.style.overflow = prev
    }
  }, [webFullscreen])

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
    canvas.toBlob(async (blob) => {
      if (!blob) return
      try {
        const fd = new FormData()
        fd.append('file', blob, `vela-${workId}-${Math.floor(v.currentTime || 0)}.png`)
        const res = await fetch(`/api/works/${workId}/cover`, { method: 'POST', body: fd })
        if (!res.ok) throw new Error((await res.text()).slice(0, 120))
        setNotice('已设为封面')
        window.setTimeout(() => setNotice(''), 2500)
      } catch (e) {
        setError('设为封面失败：' + (e as Error).message)
      }
    }, 'image/png')
  }, [workId])

  const retryWithTranscode = useCallback(() => {
    const v = videoRef.current
    pendingSeekRef.current = v?.currentTime ?? 0
    resumedRef.current = false
    setError('')
    setForceTranscode(true)
  }, [])

  // Keyboard shortcuts (ignore while typing in inputs/selects).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null
      if (el && (/^(INPUT|SELECT|TEXTAREA)$/.test(el.tagName) || el.isContentEditable)) return
      const k = e.key
      if (k === 'Escape' && webFullscreen) {
        setWebFullscreen(false)
        return
      }
      if (k === 'w' || k === 'W') {
        e.preventDefault()
        toggleWebFullscreen()
      } else if (k === ' ' || k === 'k' || k === 'K') {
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
  }, [togglePlay, seekBy, toggleFullscreen, toggleMute, screenshot, webFullscreen, toggleWebFullscreen])

  const onSelectFile = (id: number) => {
    resumedRef.current = false
    prefAppliedRef.current = false
    pendingSeekRef.current = 0
    resumeResolvedRef.current = true
    resumePromptShownRef.current = false
    setResumePrompt(null)
    setAudio(0)
    setSubKey('off')
    setForceTranscode(false)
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
  const posterUrl = detail.data?.images?.find((i) => i.kind === 'poster')
    ? `/image/${detail.data.images.find((i) => i.kind === 'poster')!.id}?w=1280`
    : undefined
  const ctlBtn = `flex items-center justify-center rounded-full text-white transition-colors hover:bg-white/15 ${
    touch || tablet ? 'h-10 w-10' : 'h-8 w-8'
  }`
  const ctlBtnWide = `flex items-center justify-center gap-1 rounded-full px-2.5 text-white transition-colors hover:bg-white/15 ${
    touch || tablet ? 'h-10' : 'h-8'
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
        data-web-fullscreen={webFullscreen ? 'true' : undefined}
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
            onClick={() => {
              if (!touch) onStageClick()
            }}
            onDoubleClick={() => {
              if (!touch) toggleFullscreen()
            }}
          >
            {nativeSubtitleTracks.map((t) => (
              <track
                key={t.key}
                kind="subtitles"
                src={t.url}
                label={subtitleLabel(t)}
                srcLang={t.language || 'und'}
              />
            ))}
          </video>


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

          {gestureHint ? (
            <div className="pointer-events-none absolute left-1/2 top-6 z-20 -translate-x-1/2 whitespace-nowrap rounded-full bg-black/75 px-4 py-2 text-sm font-medium text-white shadow-lg">
              {gestureHint}
            </div>
          ) : null}

          {resumePrompt != null ? (
            <div
              className="absolute bottom-[68px] left-3 z-30 flex max-w-[calc(100%-1.5rem)] flex-wrap items-center gap-2 rounded-xl border border-white/10 bg-black/85 px-3 py-2 text-xs text-white shadow-xl"
              onPointerDown={(e) => e.stopPropagation()}
              onClick={(e) => e.stopPropagation()}
            >
              <History className="h-3.5 w-3.5 shrink-0 text-white/70" />
              <span className="whitespace-nowrap">
                上次看到 <span className="font-semibold text-accent">{fmtClock(resumePrompt)}</span>
              </span>
              <button
                type="button"
                onClick={() => resolveResumePrompt(true)}
                className="h-8 rounded-full bg-accent px-3 text-xs font-medium text-white transition-colors hover:bg-accent/85"
              >
                继续播放
              </button>
              <button
                type="button"
                onClick={() => resolveResumePrompt(false)}
                className="h-8 rounded-full border border-white/20 px-3 text-xs text-white/80 transition-colors hover:text-white"
              >
                从头播放
              </button>
            </div>
          ) : null}

          {notice ? (
            <div className="pointer-events-none absolute bottom-20 left-1/2 z-20 -translate-x-1/2 rounded-full bg-black/80 px-4 py-1.5 text-xs text-fg">{notice}</div>
          ) : null}
          {error ? (
            <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 bg-black/80 px-6 text-center text-sm text-fg">
              <div className="text-red-400">{error}</div>
              <button onClick={retryWithTranscode} className="rounded-full border border-white/20 px-4 py-1.5 text-xs text-muted hover:text-fg">
                强制转码重试
              </button>
            </div>
          ) : null}

          {plan.data && !error && !plan.data.processing && !playing ? (
            <div
              onClick={togglePlay}
              className="absolute inset-0 z-[5] flex cursor-pointer items-center justify-center gap-5 bg-black/15"
            >
              {hasDiscs ? (
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation()
                    switchDisc(-1)
                  }}
                  disabled={fileIndex <= 0}
                  aria-label="上一碟"
                  title="上一碟"
                  className="flex h-11 w-11 items-center justify-center rounded-full bg-black/65 text-white transition-colors hover:bg-black/90 disabled:opacity-30"
                >
                  <SkipBack className="h-5 w-5" />
                </button>
              ) : null}
              <span
                role="button"
                aria-label="播放"
                className="flex h-16 w-16 items-center justify-center rounded-full bg-black/70 text-white transition-colors hover:bg-black/90"
              >
                <Play className="ml-1 h-7 w-7 fill-current" />
              </span>
              {hasDiscs ? (
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation()
                    switchDisc(1)
                  }}
                  disabled={fileIndex >= files.length - 1}
                  aria-label="下一碟"
                  title="下一碟"
                  className="flex h-11 w-11 items-center justify-center rounded-full bg-black/65 text-white transition-colors hover:bg-black/90 disabled:opacity-30"
                >
                  <SkipForward className="h-5 w-5" />
                </button>
              ) : null}
            </div>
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
            <div data-player-controls className="absolute inset-x-0 bottom-0 z-10 bg-gradient-to-t from-black/95 via-black/60 to-transparent px-3 pb-2.5 pt-12 text-white">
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
                {hasDiscs ? (
                  <button
                    type="button"
                    onClick={() => switchDisc(-1)}
                    disabled={fileIndex <= 0}
                    title="上一碟"
                    aria-label="上一碟"
                    className={`${ctlBtn} disabled:opacity-30`}
                  >
                    <SkipBack className="h-4.5 w-4.5" />
                  </button>
                ) : null}
                <button type="button" onClick={togglePlay} title="播放/暂停 (空格)" aria-label={playing ? '暂停' : '播放'} className={ctlBtn}>
                  {playing ? <Pause className="h-5 w-5" /> : <Play className="h-5 w-5" />}
                </button>
                {hasDiscs ? (
                  <button
                    type="button"
                    onClick={() => switchDisc(1)}
                    disabled={fileIndex >= files.length - 1}
                    title="下一碟"
                    aria-label="下一碟"
                    className={`${ctlBtn} disabled:opacity-30`}
                  >
                    <SkipForward className="h-4.5 w-4.5" />
                  </button>
                ) : null}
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
                  {speedText ? (
                    <span
                      className="ml-1 min-w-[74px] whitespace-nowrap text-[11px] tabular-nums text-white/65"
                      title="115 实时读取速度"
                    >
                      <span className="text-white/40">115</span> {speedText}
                    </span>
                  ) : null}
                </div>
                <div className="ml-auto flex flex-wrap items-center justify-end gap-1.5">
                  <label className="flex items-center gap-1 text-[11px] text-white/70" title="字幕选择">
                    <span>字幕</span>
                    <select
                      aria-label="字幕"
                      value={subKey}
                      disabled={selectableSubtitles.length === 0 && unsupportedSubtitles.length === 0}
                      onChange={(e) => onSelectSubtitle(e.target.value)}
                      className="h-9 max-w-[140px] rounded-lg border border-white/15 bg-black/70 px-1.5 text-xs text-white disabled:opacity-65 md:max-w-[170px]"
                    >
                      <option value="off">{selectableSubtitles.length === 0 ? '无字幕' : '关闭'}</option>
                      {selectableSubtitles.map((t) => (
                        <option key={t.key} value={t.key}>
                          {subtitleLabel(t)}
                          {t.burnable ? '（烧录）' : ''}
                        </option>
                      ))}
                      {unsupportedSubtitles.map((t) => (
                        <option key={t.key} value={t.key} disabled>
                          {unsupportedSubtitleLabel(t)}
                        </option>
                      ))}
                    </select>
                    {burnSub > 0 ? (
                      <span className="text-[10px] text-amber-300" title="图形字幕转码烧录进画面">
                        烧录
                      </span>
                    ) : null}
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
                  <button type="button" onClick={screenshot} title="截帧设封面 (C)" aria-label="截帧设封面" className={ctlBtn}>
                    <Camera className="h-5 w-5" />
                  </button>
                  <button
                    type="button"
                    onClick={toggleWebFullscreen}
                    title="网页全屏 (W) · 铺满浏览器窗口"
                    aria-label={webFullscreen ? '退出网页全屏' : '网页全屏'}
                    aria-pressed={webFullscreen}
                    className={ctlBtnWide}
                  >
                    {webFullscreen ? <Shrink className="h-5 w-5" /> : <Expand className="h-5 w-5" />}
                    <span className="text-[11px]">{webFullscreen ? '退出网页全屏' : '网页全屏'}</span>
                  </button>
                  <button type="button" onClick={toggleFullscreen} title="全屏 (F) · 显示器全屏" aria-label="全屏" className={ctlBtnWide}>
                    {isFullscreen ? <Minimize className="h-5 w-5" /> : <Maximize className="h-5 w-5" />}
                    <span className="text-[11px]">{isFullscreen ? '退出全屏' : '全屏'}</span>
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
            {touch ? '点画面显隐控件 · 双击两侧快进/快退10秒 · 横滑拖动定位 · 长按2倍速 · 全屏时右半屏上下滑调音量' : '快捷键：空格 播放/暂停 · ←/→ 10s · F 显示器全屏 · W 网页全屏 · M 静音 · C 截帧'}
          </span>
        </div>
      ) : null}
    </div>
  )
}
