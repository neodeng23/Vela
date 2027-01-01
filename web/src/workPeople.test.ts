import { describe, expect, it } from 'vitest'
import { groupWorkPersons } from './workPeople'

describe('groupWorkPersons', () => {
  it('splits cast / director / writer and dedupes by person_id', () => {
    const g = groupWorkPersons([
      { person_id: 1, name: '演员甲', role: 'actor' },
      { person_id: 2, name: '演员乙', role: 'actress' },
      { person_id: 3, name: '导演甲', role: 'director' },
      { person_id: 4, name: '编剧甲', role: 'writer' },
      { person_id: 1, name: '演员甲', role: 'actor' },
    ])
    expect(g.cast.map((p) => p.person_id)).toEqual([1, 2])
    expect(g.directors.map((p) => p.person_id)).toEqual([3])
    expect(g.writers.map((p) => p.person_id)).toEqual([4])
  })

  it('handles missing persons and empty lists', () => {
    expect(groupWorkPersons(undefined)).toEqual({ cast: [], directors: [], writers: [] })
    expect(groupWorkPersons([])).toEqual({ cast: [], directors: [], writers: [] })
  })
})
