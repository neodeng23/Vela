import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { api, type Person, type Tag, type WorkList } from '../api'
import { PosterGrid } from '../components'

function EntityPage({ kind }: { kind: 'person' | 'tag' }) {
  const params = useParams({ strict: false }) as { id?: string }
  const id = params.id ?? ''
  const meta = useQuery({
    queryKey: [kind, id],
    enabled: !!id,
    queryFn: () => api<Person | Tag>(`/api/${kind === 'person' ? 'persons' : 'tags'}/${id}`),
  })
  const works = useQuery({
    queryKey: ['works', kind, id],
    enabled: !!id,
    queryFn: () => api<WorkList>(`/api/works?${kind}_id=${encodeURIComponent(id)}&limit=120`),
  })

  const title = meta.data?.name ?? (kind === 'person' ? '演员' : '标签')
  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Link to="/" className="text-sm text-muted hover:text-fg">
          ← 首页
        </Link>
        <h1 className="text-xl font-bold">{title}</h1>
        {kind === 'person' && meta.data && 'kind' in meta.data && meta.data.kind ? (
          <span className="rounded-full bg-surface2 px-2 py-0.5 text-xs text-muted">{meta.data.kind}</span>
        ) : null}
        {works.data ? <span className="text-xs text-muted">共 {works.data.total} 部</span> : null}
      </div>
      {meta.error ? <div className="text-sm text-red-400">加载失败：{String(meta.error)}</div> : null}
      {works.isLoading ? <div className="py-8 text-sm text-muted">加载中…</div> : null}
      {works.data ? <PosterGrid works={works.data.items} /> : null}
    </div>
  )
}

export function PersonPage() {
  return <EntityPage kind="person" />
}

export function TagPage() {
  return <EntityPage kind="tag" />
}
