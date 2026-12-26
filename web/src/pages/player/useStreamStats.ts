import { useQuery } from '@tanstack/react-query'
import { api } from '../../api'

/** 115 实时读取速度（服务端 relay 计量；本地文件不显示）。 */
export function useStreamStats({ fileId, playing }: { fileId: number; playing: boolean }) {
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
  return { speedText }
}
