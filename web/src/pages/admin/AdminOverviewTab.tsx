import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Activity, ChevronRight, CircleAlert, Database, Film, Library as LibraryIcon, Settings, ShieldCheck, Tag as TagIcon, UserCircle, Users } from 'lucide-react'
import { api, type Job, type Library } from '../../api'
import { JobMini } from './jobDisplay'
import type { Tab, Icon } from './shared'
import { panel, btn, PageHead, LoadingBox, ErrorBox, progressPct } from './shared'

export function OverviewTab({ onNavigate }: { onNavigate: (t: Tab) => void }) {
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<{ items: Library[] }>('/api/libraries') })
  const jobs = useQuery({
    queryKey: ['jobs'],
    queryFn: () => api<{ items: Job[] }>('/api/jobs?limit=50'),
    refetchInterval: 5000,
  })
  const works = useQuery({ queryKey: ['works', 'overview-count'], queryFn: () => api<{ total: number }>('/api/works?limit=1') })
  const libraries = libs.data?.items ?? []
  const jobList = jobs.data?.items ?? []
  const totalVideos = libraries.reduce((n, l) => n + l.video_count, 0)
  const matched = libraries.reduce((n, l) => n + l.matched_count, 0)
  const unmatched = libraries.reduce((n, l) => n + l.unmatched_count, 0)
  const running = jobList.filter((j) => j.status === 'running')
  const failed = jobList.filter((j) => j.status === 'failed')

  return (
    <div>
      <PageHead title="仪表盘" desc="媒体库、任务与 115 账号的运行概况。所有写操作都在对应页面手动触发。" />
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard icon={Film} label="作品总数" value={works.data ? works.data.total.toLocaleString('zh-CN') : '—'} sub={`${totalVideos.toLocaleString('zh-CN')} 个视频文件`} />
        <StatCard icon={LibraryIcon} label="媒体库" value={String(libraries.length)} sub={`${libraries.filter((l) => l.source === '115').length} 个 115 · ${libraries.filter((l) => l.source === 'local').length} 个本地`} />
        <StatCard icon={ShieldCheck} label="匹配率" value={totalVideos > 0 ? `${progressPct(matched, totalVideos)}%` : '—'} sub={`${matched.toLocaleString('zh-CN')} 已匹配 · ${unmatched.toLocaleString('zh-CN')} 待处理`} bar={progressPct(matched, totalVideos)} />
        <StatCard icon={Activity} label="任务" value={`${running.length} 运行中`} sub={`最近 ${jobList.length} 条 · ${failed.length} 条失败`} tone={running.length > 0 ? 'accent' : 'normal'} />
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-[1.45fr_1fr]">
        <div className={`${panel} p-4`}>
          <div className="mb-3 flex items-center gap-2">
            <h3 className="text-sm font-semibold">媒体库</h3>
            <span className="text-xs text-dim">{libraries.length} 个</span>
            <button type="button" onClick={() => onNavigate('libraries')} className={`${btn} ml-auto h-8`}>
              管理媒体库 <ChevronRight className="h-3.5 w-3.5" />
            </button>
          </div>
          {libs.isLoading ? <LoadingBox /> : libs.error ? <ErrorBox error={libs.error} /> : (
            <div className="space-y-1">
              {libraries.map((l) => {
                const p = progressPct(l.matched_count, l.video_count)
                return (
                  <div key={l.id} className="flex items-center gap-3 rounded-lg px-2 py-2 hover:bg-white/[0.03]">
                    <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-white/[0.05] text-muted">
                      <LibraryIcon className="h-4 w-4" />
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        <Link to="/library/$libraryId" params={{ libraryId: String(l.id) }} className="truncate text-sm font-medium hover:text-white">
                          {l.name}
                        </Link>
                        <span className="rounded bg-white/[0.06] px-1.5 text-[10px] uppercase text-muted">{l.source}</span>
                        <span className="text-[11px] text-dim">{l.kind}</span>
                      </div>
                      <div className="mt-1 flex items-center gap-2">
                        <div className="h-1 max-w-40 flex-1 overflow-hidden rounded-full bg-white/10">
                          <div className="h-full rounded-full bg-accent" style={{ width: `${p}%` }} />
                        </div>
                        <span className="text-[11px] text-dim">{p}%</span>
                      </div>
                    </div>
                    <div className="hidden shrink-0 text-right text-[11px] text-muted sm:block">
                      <div>{l.video_count.toLocaleString('zh-CN')} 视频</div>
                      <div className="text-dim">{l.unmatched_count} 未匹配</div>
                    </div>
                  </div>
                )
              })}
              {libraries.length === 0 ? <div className="py-6 text-center text-xs text-muted">还没有媒体库，去「媒体库」新增一个。</div> : null}
            </div>
          )}
        </div>

        <div className="space-y-4">
          <div className={`${panel} p-4`}>
            <div className="mb-2 flex items-center gap-2">
              <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-white/[0.05] text-muted"><UserCircle className="h-4 w-4" /></span>
              <div className="min-w-0">
                <div className="text-sm font-semibold">115 账号</div>
                <div className="mt-0.5 text-xs text-muted">连接状态、容量、扫码登录与系统工具</div>
              </div>
            </div>
            <div className="mt-3 flex flex-wrap items-center gap-2 text-[11px] text-dim">
              <span className="rounded-md bg-bg/60 px-2 py-1">查看连接状态</span>
              <span className="rounded-md bg-bg/60 px-2 py-1">扫码更新 Cookie</span>
              <span className="rounded-md bg-bg/60 px-2 py-1">备份 / 证书 / 清理</span>
            </div>
            <div className="mt-3 flex items-center gap-2">
              <button type="button" onClick={() => onNavigate('account')} className={`${btn} h-8`}>
                打开 115 账号 <ChevronRight className="h-3.5 w-3.5" />
              </button>
              <a href="/settings/playback" className={`${btn} h-8`}>
                <Settings className="h-3.5 w-3.5" /> 播放设置
              </a>
            </div>
          </div>

          <div className={`${panel} p-4`}>
            <div className="mb-3 flex items-center gap-2">
              <h3 className="text-sm font-semibold">最近任务</h3>
              <button type="button" onClick={() => onNavigate('jobs')} className={`${btn} ml-auto h-8`}>
                全部任务 <ChevronRight className="h-3.5 w-3.5" />
              </button>
            </div>
            {jobs.isLoading ? <div className="text-xs text-muted">加载中…</div> : jobList.length ? (
              <div className="space-y-1">
                {jobList.slice(0, 6).map((j) => (
                  <JobMini key={j.id} job={j} libraries={libraries} />
                ))}
              </div>
            ) : (
              <div className="text-xs text-muted">还没有任务。</div>
            )}
          </div>
        </div>
      </div>

      <div className="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <QuickTile icon={CircleAlert} label="未匹配文件" value={unmatched.toLocaleString('zh-CN')} onClick={() => onNavigate('unmatched')} />
        <QuickTile icon={Database} label="刮削源" value={`${libraries.length ? '路由/冷却' : '配置'}`} onClick={() => onNavigate('scrape')} />
        <QuickTile icon={Users} label="演员库" value="合并 / Gfriends" onClick={() => onNavigate('people')} />
        <QuickTile icon={TagIcon} label="标签" value="浏览 / 跳转" onClick={() => onNavigate('tags')} />
      </div>
    </div>
  )
}

function StatCard({ icon: Icon, label, value, sub, bar, tone }: { icon: Icon; label: string; value: string; sub?: string; bar?: number; tone?: 'accent' | 'normal' }) {
  return (
    <div className={`${panel} p-4`}>
      <div className="flex items-center gap-1.5 text-xs text-muted">
        <Icon className={`h-3.5 w-3.5 ${tone === 'accent' ? 'text-accent' : ''}`} />
        {label}
      </div>
      <div className="mt-1.5 truncate text-xl font-bold md:text-2xl">{value}</div>
      {typeof bar === 'number' ? (
        <div className="mt-2 h-1 overflow-hidden rounded-full bg-white/10">
          <div className="h-full rounded-full bg-accent" style={{ width: `${bar}%` }} />
        </div>
      ) : null}
      {sub ? <div className="mt-1 truncate text-[11px] text-dim">{sub}</div> : null}
    </div>
  )
}

function QuickTile({ icon: Icon, label, value, onClick }: { icon: Icon; label: string; value: string; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className={`${panel} flex items-center gap-3 p-3.5 text-left transition-colors hover:border-white/20`}>
      <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-white/[0.05] text-muted"><Icon className="h-4 w-4" /></span>
      <span className="min-w-0">
        <span className="block truncate text-[13px] font-medium">{label}</span>
        <span className="block truncate text-[11px] text-dim">{value}</span>
      </span>
    </button>
  )
}
