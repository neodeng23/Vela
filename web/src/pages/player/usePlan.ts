import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, type Plan, type Tracks } from '../../api'
import { probeBrowserDecode, useDeviceProfile } from '../../device'
import type { PlayerRefs } from './usePlayerRefs'

/** 设备解码能力探测、播放方案 plan 与音轨/字幕轨 tracks 查询、解码失败回退转码。 */
export function usePlan({
  fileId,
  audio,
  subKey,
  forceTranscode,
  setForceTranscode,
  setError,
  refs,
}: {
  fileId: number
  audio: number
  subKey: string
  forceTranscode: boolean
  setForceTranscode: (v: boolean) => void
  setError: (v: string) => void
  refs: PlayerRefs
}) {
  const { videoRef, pendingSeekRef, resumedRef } = refs
  const [decodeSupport, setDecodeSupport] = useState<string | null>(null)
  const [decodeFailedFiles, setDecodeFailedFiles] = useState<Set<number>>(() => new Set())
  const decodeFailedRef = useRef<Set<number>>(new Set())
  const profile = useDeviceProfile()
  const coarse = typeof window !== 'undefined' && !!window.matchMedia?.('(pointer: coarse)').matches
  const touch = profile.touch || coarse
  const tablet = profile.tablet || (touch && typeof window !== 'undefined' && window.innerWidth >= 768)
  const decodeFailed = decodeFailedFiles.has(fileId)
  const caps = useMemo(
    () => ({
      decode: decodeFailed ? '' : (decodeSupport ?? ''),
      headset: profile.headset,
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

  const plan = useQuery({
    // subKey 进 key：选中图形字幕（burnable）时 plan 带 sub=<stream index>，服务端
    // 改走 HLS 烧录转码；在文本字幕之间切换时 src 不变、不会重新加载视频。
    queryKey: ['plan', fileId, audio, forceTranscode, caps, subKey],
    enabled: fileId > 0 && decodeSupport !== null,
    queryFn: () => {
      const qs = new URLSearchParams()
      if (caps.decode) qs.set('decode', caps.decode)
      if (caps.headset) qs.set('device', 'headset')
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

  const fallbackToTranscode = useCallback(() => {
    if (!fileId || decodeFailedRef.current.has(fileId)) return
    decodeFailedRef.current.add(fileId)
    const v = videoRef.current
    pendingSeekRef.current = v?.currentTime ?? 0
    resumedRef.current = false
    setError('')
    setDecodeFailedFiles(new Set(decodeFailedRef.current))
  }, [fileId])

  const retryWithTranscode = useCallback(() => {
    const v = videoRef.current
    pendingSeekRef.current = v?.currentTime ?? 0
    resumedRef.current = false
    setError('')
    setForceTranscode(true)
  }, [])
  return { touch, tablet, plan, tracks, fallbackToTranscode, retryWithTranscode }
}
