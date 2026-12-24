import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { api, type Plan, type WorkDetail } from '../api'

function detectDecode(): string {
  const v = document.createElement('video')
  const out: string[] = []
  if (v.canPlayType('video/mp4; codecs="hvc1.1.6.L153.B0"')) out.push('hevc')
  if (v.canPlayType('video/mp4; codecs="hvc1.2.4.L153.B0"')) out.push('hevc10')
  return out.join(',')
}

function deviceLimits() {
  const mobile = /Android|iPhone|iPad|Mobile/i.test(navigator.userAgent)
  return mobile ? { maxBitrate: 10_000_000, maxWidth: 1920 } : { maxBitrate: 0, maxWidth: 0 }
}

export default function WatchPage() {
  const params = useParams({ strict: false }) as { workId?: string }
  const workId = params.workId ?? ''
  const initialFile = Number(new URLSearchParams(window.location.search).get('file') || 0)
  const [fileId, setFileId] = useState<number>(initialFile)
  const videoRef = useRef<HTMLVideoElement>(null)
  const hlsRef = useRef<{ destroy: () => void } | null>(null)
  const resumedRef = useRef(false)
  const [error, setError] = useState('')

  const detail = useQuery({
    queryKey: ['work', workId],
    queryFn: () => api<WorkDetail>(`/api/works/${workId}`),
  })
  const files = (detail.data?.files ?? []).filter((f) => f.valid)
  useEffect(() => {
    if (!fileId && files.length > 0) setFileId(files[0].id)
  }, [fileId, files])

  const caps = useRef({ decode: detectDecode(), ...deviceLimits() })
  const plan = useQuery({
    queryKey: ['plan', fileId],
    enabled: fileId > 0,
    queryFn: () => {
      const qs = new URLSearchParams()
      if (caps.current.decode) qs.set('decode', caps.current.decode)
      if (caps.current.maxBitrate) qs.set('maxBitrate', String(caps.current.maxBitrate))
      if (caps.current.maxWidth) qs.set('maxWidth', String(caps.current.maxWidth))
      return api<Plan>(`/api/files/${fileId}/plan?` + qs.toString())
    },
    refetchInterval: (query) => (query.state.data?.processing ? 1000 : false),
  })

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
        const hls = new Hls({ maxBufferLength: 30 })
        hlsRef.current = hls
        hls.loadSource(p.src!)
        hls.attachMedia(v)
        hls.on(Hls.Events.ERROR, (_evt, data) => {
          if (data.fatal) setError('HLS 播放失败：' + data.type)
        })
      })
    } else {
      v.src = p.src
      v.load()
    }
    return () => {
      cancelled = true
      cleanup()
    }
  }, [plan.data?.src, plan.data?.protocol, plan.data?.processing])

  // resume from saved position once metadata is known
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const onMeta = () => {
      if (resumedRef.current) return
      resumedRef.current = true
      const pr = detail.data?.progress
      if (pr && !pr.finished && pr.position_sec > 5 && pr.position_sec < (v.duration || 1e9) - 10) {
        v.currentTime = pr.position_sec
      }
    }
    v.addEventListener('loadedmetadata', onMeta)
    return () => v.removeEventListener('loadedmetadata', onMeta)
  }, [detail.data?.progress])

  // save play progress every 5s, on pause and at end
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

  const title = detail.data?.title ?? ''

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
            onChange={(e) => {
              resumedRef.current = false
              setFileId(Number(e.target.value))
            }}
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
      <div className="relative overflow-hidden rounded-lg bg-black">
        <video ref={videoRef} controls playsInline className="max-h-[80vh] w-full" />
        {plan.data?.processing ? (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/60 text-sm text-fg">
            正在准备播放（remux 中）…
          </div>
        ) : null}
      </div>
      {error ? <div className="mt-2 text-sm text-red-400">{error}</div> : null}
      {plan.data ? (
        <div className="mt-2 text-xs text-muted">
          level {plan.data.level} · {plan.data.protocol}
          {plan.data.reason ? ` · ${plan.data.reason}` : ''}
        </div>
      ) : null}
    </div>
  )
}
