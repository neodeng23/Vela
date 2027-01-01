import type { WorkDetail } from './api'

export type WorkPersonRef = NonNullable<WorkDetail['persons']>[number]

export type WorkPersonGroups = {
  /** 演员：除导演 / 编剧外的全部角色（actor、actress、guest_star…） */
  cast: WorkPersonRef[]
  directors: WorkPersonRef[]
  writers: WorkPersonRef[]
}

/**
 * 把作品详情页的人员词条按角色分组（同一人有多条 role 行时按 person_id 去重，
 * 保留第一条）。「导演」词条和演员一样可点进人物页看全部作品。
 */
export function groupWorkPersons(persons: WorkPersonRef[] | undefined): WorkPersonGroups {
  const all = (persons ?? []).filter((p, i, arr) => arr.findIndex((x) => x.person_id === p.person_id) === i)
  return {
    cast: all.filter((p) => p.role !== 'director' && p.role !== 'writer'),
    directors: all.filter((p) => p.role === 'director'),
    writers: all.filter((p) => p.role === 'writer'),
  }
}
