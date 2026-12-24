import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { api, type Library, type WorkList } from '../api'
import { ContinueCard, PosterGrid, SectionTitle } from '../components'

type ContinueResponse = {
  items: { work_id: number; title: string; poster?: string; position_sec: number; duration_sec?: number }[]
}

export default function HomePage() {
  const cont = useQuery({
    queryKey: ['continue'],
    queryFn: () => api<ContinueResponse>('/api/continue'),
  })
  const libs = useQuery({
    queryKey: ['libraries'],
    queryFn: () => api<{ items: Library[] }>('/api/libraries'),
  })
  const recent = useQuery({
    queryKey: ['works', 'recent'],
    queryFn: () => api<WorkList>('/api/works?sort=recent&limit=24'),
  })

  return (
    <div>
      <section className="mb-6 overflow-hidden rounded-lg border border-white/5 bg-gradient-to-b from-surface2 to-bg p-6 md:p-10">
        <h1 className="text-3xl font-bold tracking-tight md:text-[40px]">Vela</h1>
        <p className="mt-2 text-sm text-muted">你的媒体库 · 115 + 本地</p>
      </section>

      {cont.data && cont.data.items.length > 0 ? (
        <section>
          <SectionTitle>继续观看</SectionTitle>
          <div className="no-scrollbar flex gap-3 overflow-x-auto pb-1">
            {cont.data.items.map((it) => (
              <ContinueCard key={it.work_id} item={it} />
            ))}
          </div>
        </section>
      ) : null}

      <section>
        <SectionTitle>媒体库</SectionTitle>
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
          {(libs.data?.items ?? []).map((lib) => (
            <Link
              key={lib.id}
              to="/library/$libraryId"
              params={{ libraryId: String(lib.id) }}
              className="rounded-lg border border-white/5 bg-surface p-4 transition-colors hover:border-white/20"
            >
              <div className="truncate text-sm font-semibold">{lib.name}</div>
              <div className="mt-2 text-xs text-muted">
                {lib.video_count} 个文件 · {lib.matched_count} 匹配
              </div>
              <div className="mt-1 text-[11px] uppercase tracking-wide text-dim">{lib.source}</div>
            </Link>
          ))}
        </div>
      </section>

      <section>
        <SectionTitle>最近添加</SectionTitle>
        <PosterGrid works={recent.data?.items ?? []} />
      </section>
    </div>
  )
}
