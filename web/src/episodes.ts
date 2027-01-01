import type { SeriesDetail, SeriesEpisode, SeriesSeason } from './api'

export type EpisodePosition = {
  episode: SeriesEpisode
  seasonIndex: number
}

/** Flattens all valid episodes in season order for next-episode navigation. */
export function flattenSeriesEpisodes(series: SeriesDetail | undefined): EpisodePosition[] {
  if (!series) return []
  const out: EpisodePosition[] = []
  series.seasons.forEach((season, seasonIndex) => {
    for (const ep of season.episodes) {
      if (ep.id > 0) out.push({ episode: ep, seasonIndex })
    }
  })
  return out
}

export function nextEpisodeAfter(series: SeriesDetail | undefined, currentId: number): EpisodePosition | null {
  const all = flattenSeriesEpisodes(series)
  const idx = all.findIndex((p) => p.episode.id === currentId)
  if (idx < 0 || idx + 1 >= all.length) return null
  return all[idx + 1]
}

export type EpisodeNeighbors = {
  prev: EpisodePosition | null
  next: EpisodePosition | null
  count: number
}

/** Previous/next episode in season order, plus total playable episode count. */
export function episodeNeighbors(
  series: SeriesDetail | undefined,
  currentId: number,
): EpisodeNeighbors {
  const all = flattenSeriesEpisodes(series)
  const idx = all.findIndex((p) => p.episode.id === currentId)
  if (idx < 0) return { prev: null, next: null, count: all.length }
  return {
    prev: idx > 0 ? all[idx - 1] : null,
    next: idx + 1 < all.length ? all[idx + 1] : null,
    count: all.length,
  }
}

export function previousEpisodeBefore(
  series: SeriesDetail | undefined,
  currentId: number,
): EpisodePosition | null {
  return episodeNeighbors(series, currentId).prev
}

/** Index of the season holding the episode (0 when unknown). */
export function seasonIndexOfEpisode(seasons: SeriesSeason[], episodeId: number): number {
  const idx = seasons.findIndex((season) => season.episodes.some((ep) => ep.id > 0 && ep.id === episodeId))
  return idx < 0 ? 0 : idx
}
