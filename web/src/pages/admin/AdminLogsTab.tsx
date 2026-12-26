import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Download, RefreshCw } from 'lucide-react'
import { api } from '../../api'
import { btn, input, PageHead, LoadingBox, ErrorBox, EmptyHint } from './shared'

export function LogsTab() {
  const [lines, setLines] = useState(300)
  const q = useQuery({ queryKey: ['logs', lines], queryFn: () => api<{ lines: string[]; path: string; exists: boolean }>(`/api/logs?lines=${lines}`), refetchInterval: 5000 })
  const rows = q.data?.lines ?? []
  return (
    <div>
      <PageHead
        title="日志"
        desc={`服务端 slog 输出（${q.data?.path ?? ''}）。最多取最后 2000 行，每 5 秒刷新。`}
        actions={
          <div className="flex items-center gap-2">
            <select value={String(lines)} onChange={(e) => setLines(Number(e.target.value))} className={input}>
              <option value="100">100 行</option>
              <option value="300">300 行</option>
              <option value="1000">1000 行</option>
              <option value="2000">2000 行</option>
            </select>
            <button type="button" onClick={() => q.refetch()} className={`${btn} h-8`}><RefreshCw className="h-3.5 w-3.5" /> 刷新</button>
            <a href="/api/logs/archive" className={`${btn} h-8`}><Download className="h-3.5 w-3.5" /> 下载归档</a>
          </div>
        }
      />
      {q.isLoading ? <LoadingBox /> : q.error ? <ErrorBox error={q.error} /> : rows.length === 0 ? <EmptyHint>暂无日志（{q.data?.exists === false ? '日志文件还没生成' : '空'}）</EmptyHint> : (
        <pre className="max-h-[70vh] overflow-auto rounded-xl border border-white/[0.06] bg-bg p-3 font-mono text-[11px] leading-relaxed text-muted">
          {rows.join('\n')}
        </pre>
      )}
    </div>
  )
}
