import { describe, expect, it } from 'vitest'
import type { SeriesDetail } from './api'
import { flattenSeriesEpisodes, nextEpisodeAfter } from './episodes'

const series = {
  id: 1,
  kind: 'series',
  title: 'T',
  episode_count: 3,
  seasons: [
    {
      id: 1,
      season_number: 1,
      episodes: [
        { id: 11, title: 'E1', episode_number: 1 },
        { id: 12, title: 'E2', episode_number: 2 },
      ],
    },
    {
      id: 2,
      season_number: 2,
      episodes: [{ id: 21, title: 'S2E1', episode_number: 1 }],
    },
  ],
} as SeriesDetail

describe('episodes', () => {
  it('flattens across seasons and finds the next episode', () => {
    expect(flattenSeriesEpisodes(series).map((p) => p.episode.id)).toEqual([11, 12, 21])
    expect(nextEpisodeAfter(series, 11)?.episode.id).toBe(12)
    expect(nextEpisodeAfter(series, 12)).toMatchObject({ seasonIndex: 1, episode: { id: 21 } })
    expect(nextEpisodeAfter(series, 21)).toBeNull()
    expect(nextEpisodeAfter(series, 999)).toBeNull()
    expect(nextEpisodeAfter(undefined, 11)).toBeNull()
  })
})
