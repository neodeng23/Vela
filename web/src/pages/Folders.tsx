import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Folder, FolderOpen, Play, RefreshCw } from 'lucide-react'
import { api, fmtDuration, type FolderBrowse } from '../api'
import { EmptyState, SectionTitle } from '../components'
import { useLibraryFilter } from '../libraryFilter'

function syncUrl(libraryId: number, path: string) {
  const qs = new URLSearchParams()
  if (libraryId > 0) qs.set('library', String(libraryId))
  if (path) qs.set('path', path)
  window.history.replaceState(null, '', `/folders${qs.toString() ? `?${qs.toString()}` : ''}`)
}

export default function FoldersPage() {
  const { libraries, selected, filtered, loading } = useLibraryFilter()
  const initial = new URLSearchParams(window.location.search)
  const [libId, setLibId] = useState<number>(() => Number(initial.get('library') || 0))
  const [path, setPath] = useState<string>(() => initial.get('path') || '')
  const activeLibs = filtered ? libraries.filter((l) => selected.includes(l.id)) : libraries
  const lib = activeLibs.find((l) => l.id === libId)

  useEffect(() => {
    if (loading) return
    if (!libId || !activeLibs.some((l) => l.id === libId)) {
      setLibId(activeLibs[0]?.id || 0)
      setPath('')
    }
  }, [activeLibs, libId, loading])

  const q = useQuery({
    queryKey: ['folders', libId, path],
    enabled: libId > 0,
    queryFn: () => api<FolderBrowse>(`/api/libraries/${libId}/folders?path=${encodeURIComponent(path)}`),
  })
  const data = q.data

  const goLib = (id: number) => {
    setLibId(id)
    setPath('')
    syncUrl(id, '')
  }
  const goPath = (next: string) => {
    setPath(next)
    syncUrl(libId, next)
  }

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-end gap-x-3 gap-y-2">
        <div className="mr-auto min-w-0">
          <div className="text-[11px] font-medium uppercase tracking-[0.16em] text-dim">媒体库</div>
          <h1 className="mt-1 flex items-center gap-2 text-2xl font-bold tracking-tight md:text-[28px]">
            <FolderOpen className="h-6 w-6 text-accent" /> 目录
          </h1>
          <p className="mt-1 text-xs text-muted">仓库内部实际目录结构（按扫描到的媒体文件生成）</p>
        </div>
        <button
          type="button"
          onClick={() => q.refetch()}
          className="flex h-9 items-center gap-1.5 rounded-full border border-white/10 px-4 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${q.isFetching ? 'animate-spin' : ''}`} /> 刷新
        </button>
      </div>

      {activeLibs.length > 1 ? (
        <div className="no-scrollbar -mx-1 mb-4 flex items-center gap-1.5 overflow-x-auto px-1">
          {activeLibs.map((l) => (
            <button
              key={l.id}
              type="button"
              onClick={() => goLib(l.id)}
              className={`h-8 shrink-0 rounded-full px-3.5 text-xs transition-colors ${
                l.id === libId ? 'bg-fg font-medium text-bg' : 'border border-white/10 text-muted hover:text-fg'
              }`}
            >
              {l.name}
            </button>
          ))}
        </div>
      ) : null}

      {loading ? (
        <div className="py-8 text-sm text-muted">加载中…</div>
      ) : activeLibs.length === 0 || libId === 0 ? (
        <EmptyState icon={<Folder className="h-7 w-7" />} title="没有可浏览的媒体库" hint="先在左侧打开至少一个媒体库" />
      ) : (
        <>
          <div className="mb-4 flex flex-wrap items-center gap-1.5 rounded-xl border border-white/[0.06] bg-surface px-3 py-2 text-xs text-muted">
            <button type="button" onClick={() => goPath('')} className="rounded px-1.5 py-0.5 hover:bg-white/[0.06] hover:text-fg">
              {lib?.name || data?.library_name || '根目录'}
            </button>
            {data?.segments?.map((seg) => (
              <span key={seg.path} className="flex items-center gap-1.5">
                <ChevronRight className="h-3 w-3 text-dim" />
                <button
                  type="button"
                  onClick={() => goPath(seg.path)}
                  className="max-w-[220px] truncate rounded px-1.5 py-0.5 hover:bg-white/[0.06] hover:text-fg"
                  title={seg.name}
                >
                  {seg.name}
                </button>
              </span>
            ))}
          </div>

          {q.isLoading ? (
            <div className="py-8 text-sm text-muted">加载文件夹…</div>
          ) : q.error ? (
            <div className="rounded-xl border border-red-500/20 bg-surface p-4 text-sm text-red-400">
              加载失败：{(q.error as Error).message}
            </div>
          ) : !data || (data.dirs.length === 0 && data.files.length === 0) ? (
            <EmptyState icon={<Folder className="h-7 w-7" />} title="这个文件夹是空的" />
          ) : (
            <>
              {data.dirs.length > 0 ? (
                <>
                  <SectionTitle hint={`${data.dirs.length} 个文件夹`}>子文件夹</SectionTitle>
                  <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
                    {data.dirs.map((d) => (
                      <button
                        key={d.path}
                        type="button"
                        onClick={() => goPath(d.path)}
                        className="flex items-center gap-3 rounded-xl border border-white/[0.06] bg-surface px-3 py-3 text-left transition-colors hover:border-white/20 hover:bg-surface2"
                      >
                        <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-white/[0.06] text-accent">
                          <Folder className="h-4.5 w-4.5" />
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className="block truncate text-sm font-medium text-fg" title={d.name}>{d.name}</span>
                          <span className="mt-0.5 block text-[11px] text-dim">
                            {d.work_count} 部作品 · {d.count} 个文件
                          </span>
                        </span>
                        <ChevronRight className="h-4 w-4 shrink-0 text-dim" />
                      </button>
                    ))}
                  </div>
                </>
              ) : null}

              {data.files.length > 0 ? (
                <>
                  <SectionTitle hint={`${data.files.length} 部影片`}>影片</SectionTitle>
                  <div className="poster-grid">
                    {data.files.map((f) => {
                      const shape = f.cover_shape === 'landscape' ? 'landscape' : 'portrait'
                      const displayTitle = f.series_title ? `${f.series_title} · ${f.title}` : f.title
                      return (
                        <a
                          key={f.file_id}
                          href={`/work/${f.work_id}?play=1&file=${f.file_id}`}
                          className="group block min-w-0 content-vis"
                        >
                          <div className="relative overflow-hidden rounded-[4px] bg-surface2">
                            {f.poster ? (
                              <img
                                src={f.poster + '?w=300'}
                                alt={displayTitle}
                                loading="lazy"
                                decoding="async"
                                data-shape={shape}
                                className="poster-cover transition-transform duration-200 group-hover:scale-[1.03]"
                              />
                            ) : (
                              <div data-shape={shape} className="poster-cover flex items-center justify-center bg-surface2 p-2 text-center text-xs text-dim">
                                {displayTitle.slice(0, 18)}
                              </div>
                            )}
                            <span className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 opacity-0 transition-all duration-200 group-hover:bg-black/20 group-hover:opacity-100">
                              <span className="flex h-10 w-10 items-center justify-center rounded-full bg-black/70 text-white">
                                <Play className="ml-0.5 h-4.5 w-4.5 fill-current" />
                              </span>
                            </span>
                            {f.duration_sec ? (
                              <span className="absolute bottom-1.5 right-1.5 rounded bg-black/75 px-1.5 py-0.5 text-[11px] text-fg">
                                {fmtDuration(f.duration_sec)}
                              </span>
                            ) : null}
                          </div>
                          <div className="mt-2 truncate text-[13px] font-medium leading-5 text-fg" title={displayTitle}>
                            {displayTitle}
                          </div>
                          <div className="truncate text-xs text-muted" title={f.file_name}>
                            {f.file_name}
                          </div>
                        </a>
                      )
                    })}
                  </div>
                </>
              ) : null}
            </>
          )}
        </>
      )}
    </div>
  )
}
