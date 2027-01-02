import { useEffect, useRef, useState } from 'react'
import { AlertTriangle, Check, Loader2, RefreshCw } from 'lucide-react'
import { api, type WorkDetail } from '../../api'
import { Modal } from '../../Modal'

export type PlayCheckIssue = { code: string; text: string }

type PlayCheckResp = {
  play_check: string
  play_check_detail?: PlayCheckIssue[]
  play_checked_at?: string
  // 检查中才有：已结束的目标数 / 目标总数 / 正在处理的文件的阶段
  play_check_stage?: string
  play_check_done?: number
  play_check_total?: number
}

const MP4_RE = /\.(mp4|m4v)$/i

/** v1 播放体检只查 MP4：作品里至少有一个有效的 MP4 视频文件才给按钮。 */
export function hasPlayCheckableMp4(work: WorkDetail): boolean {
  return (work.files ?? []).some(
    (f) => f.valid !== 0 && f.file_kind === 'video' && MP4_RE.test(f.file_name),
  )
}

// 播放体检按钮（详情页「可刮削」右边）：点一下开始 / 重查；结果存服务端。
export function PlayCheckButton({ work, onChanged }: { work: WorkDetail; onChanged: () => void }) {
  const [status, setStatus] = useState(work.play_check || '')
  const [detail, setDetail] = useState<PlayCheckIssue[]>(work.play_check_detail ?? [])
  const [prog, setProg] = useState<{ stage: string; done: number; total: number }>({ stage: '', done: 0, total: 0 })
  const [open, setOpen] = useState(false)
  const onChangedRef = useRef(onChanged)
  onChangedRef.current = onChanged
  const pending = useRef(false)

  // 服务端最新状态回来后同步。
  useEffect(() => {
    setStatus(work.play_check || '')
    setDetail(work.play_check_detail ?? [])
  }, [work.id, work.play_check, work.play_checked_at])

  // 检查中：每 800ms 拉一次轻量状态。服务端体检上限 90 秒（api_play_check.go
  // playCheckTimeout），客户端轮询必须比它长，否则慢检查会被提前判成「超时」；
  // 超过 2 分钟服务端会把残留的 checking 当未检查，这里兜底停轮询。
  useEffect(() => {
    if (status !== 'checking') return
    const deadline = Date.now() + 125_000
    let cancelled = false
    let timer = 0
    const tick = async () => {
      try {
        const r = await api<PlayCheckResp>(`/api/works/${work.id}/play-check`)
        if (cancelled) return
        if (r.play_check !== 'checking') {
          setStatus(r.play_check || '')
          setDetail(r.play_check_detail ?? [])
          onChangedRef.current()
          if (r.play_check === 'bad') setOpen(true)
          return
        }
        setProg({ stage: r.play_check_stage ?? '', done: r.play_check_done ?? 0, total: r.play_check_total ?? 0 })
      } catch {
        /* 单次失败继续轮询 */
      }
      if (Date.now() >= deadline) {
        setStatus('timeout')
        return
      }
      timer = window.setTimeout(tick, 800)
    }
    timer = window.setTimeout(tick, 800)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [status, work.id])

  const start = async () => {
    if (pending.current) return
    pending.current = true
    setStatus('checking')
    setDetail([])
    try {
      const r = await api<PlayCheckResp>(`/api/works/${work.id}/play-check`, { method: 'POST' })
      setStatus(r.play_check || '')
      setDetail(r.play_check_detail ?? [])
      setProg({ stage: r.play_check_stage ?? '', done: r.play_check_done ?? 0, total: r.play_check_total ?? 0 })
      if (r.play_check === 'bad') setOpen(true)
    } catch (e) {
      setStatus('error')
      setDetail([{ code: 'error', text: (e as Error).message }])
    } finally {
      pending.current = false
    }
  }

  if (!hasPlayCheckableMp4(work)) {
    return (
      <button
        type="button"
        disabled
        title="仅支持 MP4 体检"
        className="h-8 cursor-default rounded-full border border-white/10 px-3 text-muted opacity-60"
      >
        不支持
      </button>
    )
  }

  const chip = 'flex h-8 items-center gap-1.5 rounded-full border px-3 transition-colors'
  let button
  switch (status) {
    case 'checking': {
      const bits: string[] = []
      if (prog.total > 0) bits.push(`${prog.done}/${prog.total}`)
      if (prog.stage) bits.push(prog.stage)
      button = (
        <button type="button" disabled className={`${chip} border-white/10 text-muted`}>
          <Loader2 className="h-3.5 w-3.5 animate-spin" /> 检查中{bits.length > 0 ? ` · ${bits.join(' · ')}` : '…'}
        </button>
      )
      break
    }
    case 'ok':
      button = (
        <button
          type="button"
          onClick={() => void start()}
          title="重新检查"
          className={`${chip} border-emerald-400/50 bg-emerald-400/10 text-emerald-300 hover:border-emerald-400/70`}
        >
          <Check className="h-3.5 w-3.5" /> 播放正常
        </button>
      )
      break
    case 'bad':
      button = (
        <button
          type="button"
          onClick={() => setOpen(true)}
          className={`${chip} border-amber-400/50 bg-amber-400/10 text-amber-300 hover:border-amber-400/70`}
        >
          <AlertTriangle className="h-3.5 w-3.5" /> 播放有问题
        </button>
      )
      break
    case 'error':
    case 'timeout':
      button = (
        <button
          type="button"
          onClick={() => void start()}
          className={`${chip} border-red-400/40 text-red-300 hover:border-red-400/70`}
        >
          <RefreshCw className="h-3.5 w-3.5" /> {status === 'timeout' ? '检查超时 · 重试' : '检查失败 · 重试'}
        </button>
      )
      break
    default:
      button = (
        <button
          type="button"
          onClick={() => void start()}
          className={`${chip} border-white/10 hover:text-fg`}
        >
          检查播放
        </button>
      )
  }

  const issues = detail.length > 0 ? detail : [{ code: 'bad', text: '文件索引有问题（没有更多细节）' }]
  return (
    <>
      {button}
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title="播放有问题"
        subtitle={work.title}
        widthClass="max-w-xl"
      >
        <ul className="space-y-2 text-sm text-fg">
          {issues.map((it, i) => (
            <li key={`${it.code}-${i}`} className="flex gap-2">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-300" />
              <span>{it.text}</span>
            </li>
          ))}
        </ul>
        <div className="mt-5 flex justify-end gap-2">
          <button
            type="button"
            onClick={() => {
              setOpen(false)
              void start()
            }}
            className="h-8 rounded-full border border-white/10 px-4 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
          >
            重新检查
          </button>
          <button
            type="button"
            onClick={() => setOpen(false)}
            className="h-8 rounded-full bg-fg px-4 text-xs font-medium text-bg"
          >
            关闭
          </button>
        </div>
      </Modal>
    </>
  )
}
