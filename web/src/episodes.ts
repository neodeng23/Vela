import type { SeriesDetail, SeriesEpisode } from './api'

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
