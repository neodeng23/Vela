import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, isUpstreamUnavailable, type Plan, type Tracks } from '../../api'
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

  const tracks = useQuery({
    queryKey: ['tracks', fileId],
    enabled: fileId > 0,
    queryFn: () => api<Tracks>(`/api/files/${fileId}/tracks`),
  })

  // 只有图形字幕（burnable）会改变播放方案（plan?sub=<stream index> 烧录）。
  // 文本字幕的切换不影响 src：不能进 plan 的 queryKey——换 key 会让 plan.data
  // 瞬间 undefined → useHls 销毁重建 hls.js → 从 0 重播（实测过）。
  const burnSub = useMemo(() => {
    const picked = (tracks.data?.subtitles ?? []).find((t) => t.key === subKey)
    return picked?.burnable ? (picked.index ?? 0) : 0
  }, [tracks.data, subKey])

  const plan = useQuery({
    queryKey: ['plan', fileId, audio, forceTranscode, caps, burnSub],
    enabled: fileId > 0 && decodeSupport !== null,
    queryFn: () => {
      const qs = new URLSearchParams()
      if (caps.decode) qs.set('decode', caps.decode)
      if (caps.headset) qs.set('device', 'headset')
      if (caps.maxBitrate) qs.set('maxBitrate', String(caps.maxBitrate))
      if (caps.maxWidth) qs.set('maxWidth', String(caps.maxWidth))
      if (audio > 0) qs.set('audio', String(audio))
      if (burnSub > 0) qs.set('sub', String(burnSub))
      if (forceTranscode) qs.set('force', 'transcode')
      return api<Plan>(`/api/files/${fileId}/plan?` + qs.toString())
    },
    // 115 服务暂时异常（503 + code=115_unavailable）不是真正的失败：不重试
    // （立即进入 error 态弹窗提示），由 refetchInterval 每 5 秒重问 /plan，
    // 115 恢复后自动拿到方案开播。
    retry: (failureCount, err) => !isUpstreamUnavailable(err) && failureCount < 3,
    refetchInterval: (query) =>
      isUpstreamUnavailable(query.state.error)
        ? 5000
        : query.state.data?.processing
          ? 1000
          : false,
  })
  const upstreamDown = isUpstreamUnavailable(plan.error)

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
  return { touch, tablet, plan, tracks, fallbackToTranscode, retryWithTranscode, upstreamDown }
}
