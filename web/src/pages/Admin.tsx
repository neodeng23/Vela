import { useEffect, useState } from 'react'
import { ArrowLeft, CircleAlert, Copy, Database, ExternalLink, FileX2, FolderOpen, LayoutDashboard, Library as LibraryIcon, ListTodo, Settings, Tags as TagsIcon, UserCircle, Users } from 'lucide-react'
import { Link, useRouterState } from '@tanstack/react-router'
import { useSyncUrlQuery } from '../urlSync'
import type { Icon, Tab } from './admin/shared'
import { OverviewTab } from './admin/AdminOverviewTab'
import { LibrariesTab } from './admin/AdminLibrariesTab'
import { UnmatchedTab } from './admin/AdminUnmatchedTab'
import { DuplicatesTab } from './admin/AdminDuplicatesTab'
import { OrganizeTab } from './admin/AdminOrganizeTab'
import { InvalidMediaTab } from './admin/AdminInvalidTab'
import { PeopleTab } from './admin/AdminPeopleTab'
import { TagsTab } from './admin/AdminTagsTab'
import { JobsTab } from './admin/AdminJobsTab'
import { ScrapeTab } from './admin/AdminScrapeTab'
import { AccountTab } from './admin/AdminAccountTab'
import { SettingsTab } from './admin/AdminSettingsTab'
import { LogsTab } from './admin/AdminLogsTab'

const NAV: { label: string; items: { key: Tab; label: string; icon: Icon }[] }[] = [
  { label: '总览', items: [{ key: 'overview', label: '仪表盘', icon: LayoutDashboard }] },
  {
    label: '内容',
    items: [
      { key: 'libraries', label: '媒体库', icon: LibraryIcon },
      { key: 'unmatched', label: '未匹配', icon: CircleAlert },
      { key: 'duplicates', label: '重复媒体', icon: Copy },
      { key: 'organize', label: '整理', icon: FolderOpen },
      { key: 'invalid', label: '无效媒体', icon: FileX2 },
      { key: 'people', label: '演员', icon: Users },
      { key: 'tags', label: '标签', icon: TagsIcon },
    ],
  },
  {
    label: '任务与刮削',
    items: [
      { key: 'jobs', label: '任务中心', icon: ListTodo },
      { key: 'scrape', label: '刮削源', icon: Database },
    ],
  },
  { label: '系统', items: [{ key: 'account', label: '115 账号', icon: UserCircle }, { key: 'settings', label: '服务端设置', icon: Settings }, { key: 'logs', label: '日志', icon: FileX2 }] },
]

// 侧栏分组 NAV 是 tab 的唯一来源：移动端胶囊行和 ?tab= 校验都由它派生，
// 新增 tab 只改 NAV 一处，不会再出现「侧栏有、手机胶囊没有」的漂移。
const TABS: { key: Tab; label: string }[] = NAV.flatMap((g) => g.items.map(({ key, label }) => ({ key, label })))

function isTab(v: string | null): v is Tab {
  return TABS.some((t) => t.key === v)
}

export default function AdminPage() {
  const syncUrlQuery = useSyncUrlQuery()
  const initialSearch = new URLSearchParams(window.location.search)
  const [tab, setTabState] = useState<Tab>(() => {
    const raw = initialSearch.get('tab')
    return isTab(raw) ? raw : 'overview'
  })
  // 从媒体库页/媒体库卡片点「未匹配」带 ?tab=unmatched&library=<id> 进来
  const [unmatchedLib, setUnmatchedLib] = useState(() => initialSearch.get('library') || '')
  // The task dock (or an external link) can navigate to /admin?tab=jobs while
  // this page is already mounted; follow the router location instead of
  // freezing the initial tab.
  const searchStr = useRouterState({ select: (s) => (s.resolvedLocation ?? s.location).searchStr })
  useEffect(() => {
    const sp = new URLSearchParams(searchStr)
    const raw = sp.get('tab')
    if (isTab(raw)) {
      setTabState((cur) => (cur === raw ? cur : raw))
      if (raw === 'unmatched') setUnmatchedLib(sp.get('library') || '')
    }
  }, [searchStr])
  const setTab = (key: Tab) => {
    setTabState(key)
    syncUrlQuery({ tab: key }, { expectedPath: '/admin', resetScroll: true })
  }
  const openUnmatched = (libId?: number) => {
    setTabState('unmatched')
    const lib = libId ? String(libId) : ''
    setUnmatchedLib(lib)
    syncUrlQuery({ tab: 'unmatched', library: lib || null }, { expectedPath: '/admin', resetScroll: true })
  }
  return (
    <div className="flex flex-col gap-5 md:flex-row md:gap-7">
      <aside className="shrink-0 md:w-52">
        <div className="md:sticky md:top-24">
          <div className="mb-4 flex items-center justify-between gap-2">
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-[0.2em] text-dim">Vela Admin</div>
              <h1 className="mt-0.5 text-xl font-bold">管理控制台</h1>
            </div>
            <Link to="/" className="flex h-8 w-8 items-center justify-center rounded-full border border-white/10 text-muted hover:text-fg md:hidden" aria-label="返回首页">
              <ArrowLeft className="h-4 w-4" />
            </Link>
          </div>
          <nav className="hidden flex-col gap-5 md:flex">
            {NAV.map((group) => (
              <div key={group.label}>
                <div className="mb-1.5 px-3 text-[10px] font-semibold uppercase tracking-[0.16em] text-dim">{group.label}</div>
                <div className="space-y-0.5">
                  {group.items.map((it) => {
                    const Svg = it.icon
                    const active = tab === it.key
                    return (
                      <button
                        key={it.key}
                        type="button"
                        onClick={() => setTab(it.key)}
                        className={`flex h-9 w-full items-center gap-2.5 rounded-lg px-3 text-[13px] transition-colors ${
                          active ? 'bg-white/[0.08] font-medium text-fg' : 'text-muted hover:bg-white/[0.04] hover:text-fg'
                        }`}
                      >
                        <Svg className={`h-4 w-4 ${active ? 'text-accent' : ''}`} />
                        {it.label}
                      </button>
                    )
                  })}
                </div>
              </div>
            ))}
            <div className="border-t border-white/[0.06] pt-4">
              <a href="/settings/playback" className="flex h-9 items-center gap-2.5 rounded-lg px-3 text-[13px] text-muted hover:bg-white/[0.04] hover:text-fg">
                <Settings className="h-4 w-4" /> 播放设置 <ExternalLink className="ml-auto h-3 w-3 opacity-50" />
              </a>
              <Link to="/" className="flex h-9 items-center gap-2.5 rounded-lg px-3 text-[13px] text-muted hover:bg-white/[0.04] hover:text-fg">
                <ArrowLeft className="h-4 w-4" /> 返回浏览站
              </Link>
            </div>
          </nav>
          <div className="no-scrollbar flex gap-1.5 overflow-x-auto pb-1 md:hidden">
            {TABS.map((t) => (
              <button
                key={t.key}
                type="button"
                onClick={() => setTab(t.key)}
                className={`shrink-0 rounded-full px-3.5 py-1.5 text-xs transition-colors ${
                  tab === t.key ? 'bg-fg text-bg' : 'border border-white/10 text-muted'
                }`}
              >
                {t.label}
              </button>
            ))}
            <a href="/settings/playback" className="shrink-0 rounded-full border border-white/10 px-3.5 py-1.5 text-xs text-muted">
              播放设置
            </a>
          </div>
        </div>
      </aside>

      <section className="min-w-0 flex-1">
        {tab === 'overview' ? <OverviewTab onNavigate={setTab} /> : null}
        {tab === 'libraries' ? <LibrariesTab onOpenUnmatched={openUnmatched} /> : null}
        {tab === 'unmatched' ? <UnmatchedTab key={unmatchedLib || 'all'} initialLibFilter={unmatchedLib || 'all'} /> : null}
        {tab === 'duplicates' ? <DuplicatesTab /> : null}
        {tab === 'organize' ? <OrganizeTab /> : null}
        {tab === 'settings' ? <SettingsTab /> : null}
        {tab === 'logs' ? <LogsTab /> : null}
        {tab === 'invalid' ? <InvalidMediaTab /> : null}
        {tab === 'people' ? <PeopleTab /> : null}
        {tab === 'tags' ? <TagsTab /> : null}
        {tab === 'jobs' ? <JobsTab /> : null}
        {tab === 'scrape' ? <ScrapeTab /> : null}
        {tab === 'account' ? <AccountTab /> : null}
      </section>
    </div>
  )
}
