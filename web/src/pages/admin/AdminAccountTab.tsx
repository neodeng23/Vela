import { confirmAction } from '../../confirm'
import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, ExternalLink, HardDrive, KeyRound, Loader2, QrCode, Settings, ShieldCheck, Trash2 } from 'lucide-react'
import { api } from '../../api'
import { fmtBytes } from '../../format'
import { panel, btn, btnPrimary, PageHead, progressPct } from './shared'

type AccountStatus = { configured: boolean; alive?: boolean; space?: { total: number; used: number; free: number }; error?: string; login_app?: string }
const LOGIN_APP_LABELS: Record<string, string> = {
  alipaymini: '支付宝小程序（alipaymini）',
  wechatmini: '微信小程序（wechatmini）',
  tv: 'TV 端（tv）',
  web: '网页端（web）',
}
const loginAppLabel = (app?: string) => app ? (LOGIN_APP_LABELS[app] ?? app) : '默认（alipaymini）'

export function AccountTab() {
  const qc = useQueryClient()
  const [qr, setQr] = useState<{ uid: string; image: string } | null>(null)
  const [qrMsg, setQrMsg] = useState('')
  const [qrBusy, setQrBusy] = useState(false)
  const [cleanMsg, setCleanMsg] = useState('')
  const [cleaning, setCleaning] = useState(false)
  const status = useQuery({ queryKey: ['115-status'], queryFn: () => api<AccountStatus>('/api/115/status') })
  const st = status.data

  const startQr = async () => {
    setQrBusy(true)
    setQrMsg('')
    try {
      const r = await api<{ uid: string; image: string }>('/api/115/qr')
      setQr(r)
      setQrMsg('请用 115 App 扫码并确认登录')
    } catch (e) {
      setQrMsg('生成二维码失败：' + (e as Error).message)
    } finally {
      setQrBusy(false)
    }
  }

  useEffect(() => {
    if (!qr) return
    let stopped = false
    const timer = window.setInterval(async () => {
      try {
        const r = await api<{ status: string; message?: string }>('/api/115/qr/poll', {
          method: 'POST',
          body: JSON.stringify({ uid: qr.uid }),
        })
        if (stopped) return
        if (r.status === 'allowed') {
          stopped = true
          window.clearInterval(timer)
          setQr(null)
          setQrMsg('登录成功，已保存新的 115 Cookie')
          qc.invalidateQueries({ queryKey: ['115-status'] })
        } else if (r.status === 'scanned') {
          setQrMsg('已扫码，请在手机上确认登录…')
        } else if (r.status === 'expired' || r.status === 'canceled') {
          stopped = true
          window.clearInterval(timer)
          setQr(null)
          setQrMsg(r.status === 'expired' ? '二维码已过期，请重新生成' : '登录已取消')
        }
      } catch (e) {
        if (stopped) return
        stopped = true
        window.clearInterval(timer)
        setQr(null)
        setQrMsg('查询扫码状态失败：' + (e as Error).message)
      }
    }, 2000)
    return () => {
      stopped = true
      window.clearInterval(timer)
    }
  }, [qr, qc])

  const cleanupImages = async () => {
    if (!(await confirmAction('清理无引用图片行与磁盘孤儿文件？此操作删除孤立图片，不可恢复。'))) return
    setCleaning(true)
    setCleanMsg('')
    try {
      const r = await api<{ removed_rows: number; removed_files: number; kept: number }>('/api/images/cleanup', { method: 'POST' })
      setCleanMsg(`清理完成：删除 ${r.removed_rows} 行 / ${r.removed_files} 个文件，保留 ${r.kept} 张`)
    } catch (e) {
      setCleanMsg('清理失败：' + (e as Error).message)
    } finally {
      setCleaning(false)
    }
  }

  const usedPct = st?.space ? progressPct(st.space.used, st.space.total) : 0
  const statusDot = !st ? 'bg-white/20' : st.configured ? (st.alive ? 'bg-emerald-400' : 'bg-red-400') : 'bg-white/20'
  const statusLabel = status.isLoading ? '检查中…' : !st ? '未知' : st.configured ? (st.alive ? '在线' : 'Cookie 失效') : '未配置'

  return (
    <div>
      <PageHead title="115 账号" desc="查看 115 连接状态与容量、扫码更新 Cookie，以及备份/证书/清理等系统工具。" />
      <div className="grid gap-4 xl:grid-cols-[1.2fr_1fr]">
        <div className={`${panel} p-4`}>
          <div className="flex items-center gap-2">
            <span className={`h-2 w-2 rounded-full ${statusDot}`} />
            <span className="text-sm font-semibold">115 网盘连接</span>
            <span className={`ml-auto rounded-full px-2 py-0.5 text-[10px] ${st?.configured && st.alive ? 'bg-emerald-500/10 text-emerald-300' : 'bg-white/[0.06] text-muted'}`}>
              {statusLabel}
            </span>
          </div>
          {status.isLoading ? (
            <div className="mt-4 flex items-center gap-2 rounded-lg bg-bg/60 p-3 text-xs text-muted">
              <Loader2 className="h-3.5 w-3.5 animate-spin" /> 正在检查 115 连接状态（可能需要几秒）…
            </div>
          ) : status.error ? (
            <div className="mt-4 rounded-lg border border-red-500/25 bg-red-500/[0.06] p-3 text-xs text-red-300">
              状态获取失败：{(status.error as Error).message}
            </div>
          ) : st?.space ? (
            <>
              <div className="mt-4 flex items-end justify-between text-sm">
                <span className="text-muted">已用 {fmtBytes(st.space.used)}</span>
                <span className="text-dim">总 {fmtBytes(st.space.total)} · 剩余 {fmtBytes(st.space.free)}</span>
              </div>
              <div className="mt-2 h-2 overflow-hidden rounded-full bg-white/10">
                <div className="h-full rounded-full bg-accent" style={{ width: `${usedPct}%` }} />
              </div>
              <div className="mt-1 text-right text-[11px] text-dim">{usedPct}%</div>
              {st.error ? <div className="mt-2 text-xs text-red-400">{st.error}</div> : null}
            </>
          ) : (
            <div className="mt-4 rounded-lg bg-bg/60 p-3 text-xs text-muted">
              {st?.configured ? (st.error || 'Cookie 可用但未取到容量信息') : '还没有配置 115 Cookie，可用右侧扫码登录。'}
              {st?.error ? <div className="mt-1 text-red-400">{st.error}</div> : null}
            </div>
          )}
          <div className="mt-4 grid grid-cols-2 gap-2 text-[11px] text-dim">
            <div className="rounded-lg bg-bg/60 p-2.5"><KeyRound className="mb-1 h-3.5 w-3.5" /> Cookie 存在服务端 setting 表（115.cookie）</div>
            <div className="rounded-lg bg-bg/60 p-2.5"><HardDrive className="mb-1 h-3.5 w-3.5" /> 播放/扫描均通过 Vela 自己的 115 client 限流</div>
          </div>
        </div>

        <div className={`${panel} p-4`}>
          <div className="flex items-center gap-2">
            <QrCode className="h-4 w-4 text-muted" />
            <span className="text-sm font-semibold">扫码登录 / 更新 Cookie</span>
            {qr ? <button type="button" onClick={() => { setQr(null); setQrMsg('') }} className={`${btn} ml-auto h-7 px-2.5`}>取消</button> : null}
          </div>
          {qr ? (
            <div className="mt-3 flex flex-col items-center gap-2">
              <img src={qr.image} alt="115 登录二维码" className="h-52 w-52 rounded-lg bg-white p-2" />
              <div className="text-xs text-muted">{qrMsg || '请用 115 App 扫码'}</div>
            </div>
          ) : (
            <div className="mt-2">
              <p className="text-xs leading-relaxed text-muted">生成二维码后用 115 App 扫码确认，成功后新 Cookie 写入服务端并立即生效。</p>
              <p className="mt-1 text-[11px] text-dim">登录渠道：{loginAppLabel(st?.login_app)}</p>
              <button type="button" onClick={startQr} disabled={qrBusy} className={`${btnPrimary} mt-3`}>
                {qrBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <QrCode className="h-3.5 w-3.5" />} 生成登录二维码
              </button>
              {qrMsg ? <div className="mt-2 text-xs text-muted">{qrMsg}</div> : null}
            </div>
          )}
        </div>

        <div className={`${panel} p-4 xl:col-span-2`}>
          <div className="mb-3 text-sm font-semibold">系统工具</div>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <a href="/api/backup" className={`${btn} h-10 justify-start`}><Download className="h-3.5 w-3.5" /> 下载数据库备份</a>
            <a href="/api/tls/ca.crt" className={`${btn} h-10 justify-start`}><ShieldCheck className="h-3.5 w-3.5" /> 下载自签 CA 证书</a>
            <a href="/vr" className={`${btn} h-10 justify-start`}><ExternalLink className="h-3.5 w-3.5" /> 打开 VR 轻量页</a>
            <a href="/settings/playback" className={`${btn} h-10 justify-start`}><Settings className="h-3.5 w-3.5" /> 播放设置</a>
          </div>
          <div className="mt-4 flex flex-wrap items-center gap-3 border-t border-white/[0.06] pt-4">
            <button type="button" onClick={cleanupImages} disabled={cleaning} className={btn}>
              {cleaning ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Trash2 className="h-3.5 w-3.5" />} 清理无引用图片
            </button>
            <span className="text-[11px] text-dim">删除无引用的 image 行和 images/ 下孤儿文件（含 thumb/mid 临时文件）；不可恢复。</span>
            {cleanMsg ? <span className="w-full text-xs text-muted">{cleanMsg}</span> : null}
          </div>
        </div>
      </div>
    </div>
  )
}
