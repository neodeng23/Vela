import { describe, expect, it } from 'vitest'
import type { SeriesDetail } from './api'
import { episodeNeighbors, flattenSeriesEpisodes, nextEpisodeAfter, previousEpisodeBefore, seasonIndexOfEpisode } from './episodes'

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

  it('finds previous/next episode and count across seasons', () => {
    expect(previousEpisodeBefore(series, 11)).toBeNull()
    expect(previousEpisodeBefore(series, 12)?.episode.id).toBe(11)
    expect(previousEpisodeBefore(series, 21)).toMatchObject({ seasonIndex: 0, episode: { id: 12 } })
    expect(previousEpisodeBefore(series, 999)).toBeNull()
    expect(episodeNeighbors(series, 12)).toMatchObject({
      prev: { episode: { id: 11 } },
      next: { seasonIndex: 1, episode: { id: 21 } },
      count: 3,
    })
  })

  it('finds the season holding an episode', () => {
    expect(seasonIndexOfEpisode(series.seasons, 11)).toBe(0)
    expect(seasonIndexOfEpisode(series.seasons, 21)).toBe(1)
    expect(seasonIndexOfEpisode(series.seasons, 999)).toBe(0)
    expect(seasonIndexOfEpisode([], 11)).toBe(0)
  })
})
