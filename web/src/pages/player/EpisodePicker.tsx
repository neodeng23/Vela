import { useEffect, useState } from 'react'
import type { SeriesSeason } from '../../api'
import type { EpisodePosition } from '../../episodes'
import { seasonIndexOfEpisode } from '../../episodes'

/** The series data a player needs to show the episode picker. */
export type EpisodePickerSource = {
  seasons: SeriesSeason[]
  currentEpisodeId: number
  onSelect: (pos: EpisodePosition) => void
}

export type EpisodePickerProps = {
  seasons: SeriesSeason[]
  currentEpisodeId: number
  onSelectEpisode: (pos: EpisodePosition) => void
  /** Multi-disc works (not a series): file count, current index, pick callback. */
  discCount: number
  currentDisc: number
  onSelectDisc: (index: number) => void
}

function seasonTabLabel(season: SeriesSeason): string {
  return season.season_number > 0 ? `第${season.season_number}季` : '特别篇'
}

const cellClass = (active: boolean) =>
  `flex aspect-square items-center justify-center rounded text-[11px] tabular-nums transition-colors ${
    active ? 'bg-accent font-semibold text-white' : 'bg-white/10 text-white/80 hover:bg-white/20'
  }`

/**
 * 播放器右侧的选集面板：剧集（季 tab + 集号）或多碟片（碟号）。
 * 宽度约播放画面的 1/5；季 tab 固定顶部，号码网格独立滚动。
 */
export function EpisodePicker({
  seasons,
  currentEpisodeId,
  onSelectEpisode,
  discCount,
  currentDisc,
  onSelectDisc,
}: EpisodePickerProps) {
  const [seasonIdx, setSeasonIdx] = useState(() => seasonIndexOfEpisode(seasons, currentEpisodeId))
  useEffect(() => {
    setSeasonIdx(seasonIndexOfEpisode(seasons, currentEpisodeId))
  }, [seasons, currentEpisodeId])

  const hasEpisodes = seasons.some((season) => season.episodes.some((ep) => ep.id > 0))
  const si = Math.min(seasonIdx, Math.max(0, seasons.length - 1))
  const episodes = hasEpisodes ? seasons[si].episodes.filter((ep) => ep.id > 0) : []

  return (
    <div
      className="absolute inset-y-0 right-0 z-10 flex w-1/5 min-w-[84px] flex-col border-l border-white/10 bg-black/65 text-white"
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
    >
      {hasEpisodes && seasons.length > 1 ? (
        <div className="no-scrollbar flex shrink-0 gap-1 overflow-x-auto border-b border-white/10 p-1.5">
          {seasons.map((season, i) => (
            <button
              key={season.id || season.season_number}
              type="button"
              aria-pressed={i === si}
              onClick={() => setSeasonIdx(i)}
              className={`shrink-0 rounded px-1.5 py-1 text-[11px] leading-none transition-colors ${
                i === si ? 'bg-accent font-semibold text-white' : 'bg-white/10 text-white/75 hover:bg-white/20'
              }`}
            >
              {seasonTabLabel(season)}
            </button>
          ))}
        </div>
      ) : null}
      <div key={`season-${si}`} className="min-h-0 flex-1 overflow-y-auto p-1.5 pb-24">
        <div className="grid gap-1.5" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(30px, 1fr))' }}>
          {hasEpisodes
            ? episodes.map((ep, i) => (
                <button
                  key={ep.id}
                  type="button"
                  aria-current={ep.id === currentEpisodeId ? 'true' : undefined}
                  onClick={() => onSelectEpisode({ episode: ep, seasonIndex: si })}
                  className={cellClass(ep.id === currentEpisodeId)}
                >
                  {ep.episode_number > 0 ? ep.episode_number : i + 1}
                </button>
              ))
            : Array.from({ length: discCount }, (_, i) => (
                <button
                  key={i}
                  type="button"
                  aria-current={i === currentDisc ? 'true' : undefined}
                  onClick={() => onSelectDisc(i)}
                  className={cellClass(i === currentDisc)}
                >
                  {i + 1}
                </button>
              ))}
        </div>
      </div>
    </div>
  )
}
