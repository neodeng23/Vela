export type WorkCard = {
  id: number
  kind: string
  title: string
  year?: number
  jav_number?: string
  rating?: number
  rating_source?: string
  release_family?: string
  region?: string
  region_label?: string
  duration_sec?: number
  cover_shape?: 'landscape' | 'portrait'
  poster_aspect?: number
  poster_id?: number
  poster?: string
  position_sec?: number
  progress_duration?: number
  finished?: boolean
  episode_count?: number
  season_count?: number
}

export type WorkList = {
  items: WorkCard[]
  total: number
  page: number
  limit: number
}

export type Library = {
  id: number
  name: string
  kind: string
  source: string
  root_cid?: string
  root_path?: string
  scan_settings?: Record<string, unknown>
  visibility?: string
  region?: string
  region_label?: string
  video_count: number
  matched_count: number
  unmatched_count: number
  /** 下次定时运行时间（RFC3339 UTC）；定时关闭时缺省 */
  next_scheduled_at?: string
}

export type WorkFile = {
  id: number
  library_id: number
  library_name?: string
  file_kind: string
  relative_path: string
  file_name: string
  size_bytes: number
  valid: number
  projection?: string
}

export type WorkDetail = {
  id: number
  kind: string
  title: string
  original_title?: string
  year?: number
  release_date?: string
  duration_sec?: number
  synopsis?: string
  critic_rating?: number
  critic_rating_source?: string
  jav_number?: string
  maker?: string
  label?: string
  director?: string
  genres?: string[]
  series_name?: string
  series_id?: number
  season_id?: number
  season_number?: number
  episode_number?: number
  series_title?: string
  category_path?: string
  category_label?: string
  library_id?: number
  library_name?: string
  library_kind?: string
  release_family?: string
  region?: string
  region_label?: string
  is_favorite?: number
  is_watched?: number
  user_rating?: number
  climax_count?: number
  cover_shape?: 'landscape' | 'portrait'
  images?: { id: number; kind: string; path: string; width?: number; height?: number }[]
  persons?: { person_id: number; name: string; role: string; character?: string; image_id?: number }[]
  tags?: { id: number; name: string }[]
  files?: WorkFile[]
  scrape_records?: { source: string; status: string; scraped_at: string; source_id?: string }[]
  progress?: {
    position_sec: number
    duration_sec: number
    finished: boolean
    audio_stream_index?: number
    subtitle_stream_index?: number
    updated_at: string
  }
  /** 播放体检：'' 未查 | checking | ok | bad | error */
  play_check?: string
  play_check_detail?: { code: string; text: string }[]
  play_checked_at?: string
}

export type LibraryCategory = {
  path: string
  label: string
  kind: 'series' | 'movie' | 'mixed'
  work_count: number
  video_count: number
  episode_count?: number
  series_count?: number
  movie_count?: number
  poster_id?: number
  poster?: string
}

export type SeriesEpisode = {
  id: number
  title: string
  episode_number: number
  duration_sec?: number
  position_sec?: number
  progress_duration?: number
  finished?: boolean
  file_id?: number
  relative_path?: string
  /** Episode still (scraped from TMDB) when one exists. */
  poster?: string
}

export type SeriesSeason = {
  id: number
  season_number: number
  name?: string
  episodes: SeriesEpisode[]
}

export type SeriesDetail = {
  id: number
  kind: string
  title: string
  original_title?: string
  year?: number
  release_date?: string
  end_date?: string
  synopsis?: string
  critic_rating?: number
  critic_rating_source?: string
  genres?: string[]
  production_countries?: string[]
  tmdb_id?: string
  poster_id?: number
  poster?: string
  backdrop_id?: number
  backdrop?: string
  library_id?: number
  library_name?: string
  category_path?: string
  category_label?: string
  episode_count: number
  seasons: SeriesSeason[]
  scrape_records?: { source: string; status: string; scraped_at: string; source_id?: string }[]
}

export type FolderDir = {
  name: string
  path: string
  count: number
  work_count: number
  cover?: string
  cover_mode?: 'custom' | 'work'
  cover_work_id?: number
}

export type FolderCoverCandidate = {
  work_id: number
  title: string
  kind: string
  year?: number
  poster_id: number
  poster: string
}

export type FolderCoverCandidates = {
  folder: string
  items: FolderCoverCandidate[]
}
export type FolderFile = {
  file_id: number
  work_id: number
  file_name: string
  title: string
  kind: string
  relative_path: string
  poster_id?: number
  poster?: string
  cover_shape?: 'landscape' | 'portrait'
  year?: number
  duration_sec?: number
  series_title?: string
  episode_number?: number
  size_bytes?: number
  width?: number
  height?: number
}
export type FolderBrowse = {
  library_id: number
  library_name: string
  path: string
  segments: { name: string; path: string }[]
  dirs: FolderDir[]
  files: FolderFile[]
}

export type Plan = {
  level: number
  protocol: 'range' | 'hls' | 'transcode'
  src?: string
  fallbackSrc?: string
  originalSrc?: string
  processing: boolean
  reason?: string
}

export type Job = {
  id: number
  type: string
  library_id?: number
  status: string
  progress: number
  detail?: unknown
  error?: string
  created_at: string
  started_at?: string
  finished_at?: string
}

export type ScrapeSource = {
  name: string
  policy: {
    host_interval_sec: number
    search_interval_sec?: number
    refuse_pause_sec: number
    refuse_cap_sec: number
    rate_limit_pause_sec: number
    max_requests: number
  }
  cooldown?: { source: string; active: boolean; until: string; strikes: number; reason?: string; updated_at: string }
}

export type Routing = {
  items: {
    kind: string
    route: string[]
    priority: Record<string, string[]>
    default_route: string[]
    default_priority: Record<string, string[]>
  }[]
  overrides: unknown
  sources: string[]
}

export class ApiError extends Error {
  status: number
  code?: string
  constructor(status: number, message: string, code?: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

// isUpstreamUnavailable: the server answered 503 + code=115_unavailable —
// 115 is temporarily unable to hand out a play link; retry later.
export function isUpstreamUnavailable(err: unknown): boolean {
  return err instanceof ApiError && err.status === 503 && err.code === '115_unavailable'
}

export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = { ...(init?.headers as Record<string, string> | undefined) }
  if (init?.body && !headers['Content-Type']) headers['Content-Type'] = 'application/json'
  const res = await fetch(path, { ...init, headers })
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    let code: string | undefined
    try {
      const data = await res.json()
      if (data && typeof data.error === 'string') msg = data.error
      if (data && typeof data.code === 'string') code = data.code
    } catch {
      /* keep status text */
    }
    throw new ApiError(res.status, msg, code)
  }
  if (res.status === 204) return undefined as T
  return (await res.json()) as T
}

export function posterSrc(id?: number, width?: number): string | undefined {
  if (!id) return undefined
  return `/image/${id}${width ? `?w=${width}` : ''}`
}

export function fmtDuration(sec?: number): string {
  if (!sec) return ''
  const s = Math.round(sec)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  return h > 0 ? `${h}h ${m}m` : `${m}m`
}

export type Person = { id: number; name: string; kind?: string; category?: string; image_id?: number; work_count?: number; birthday?: string; height_cm?: number; bust_cm?: number; waist_cm?: number; hips_cm?: number; cup?: string; birthplace?: string; debut_year?: number; kana?: string; romaji?: string; blood_type?: string; aliases?: string[]; scrape_profile?: boolean }
export type Tag = { id: number; name: string; work_count?: number }

/** GET /api/makers 的一行：片商名 + 当前筛选范围内的作品数。 */
export type MakerCount = { name: string; work_count: number }

export type AudioTrack = {
  ordinal: number
  index: number
  codec: string
  language?: string
  title?: string
  channels?: number
  default?: boolean
}

export type SubtitleTrack = {
  key: string
  source: 'embedded' | 'external'
  ordinal: number
  index?: number
  codec: string
  language?: string
  title?: string
  default?: boolean
  file_name?: string
  convertible: boolean
  /** 115 内嵌文本字幕：按 60 秒窗口从服务端取 cue，不整片下载 */
  chunked?: boolean
  /** 图形字幕（PGS/DVD/DVB） */
  bitmap?: boolean
  /** 内嵌图形字幕：服务端转码烧录进画面 */
  burnable?: boolean
  url?: string
}

export type Tracks = {
  audio: AudioTrack[]
  subtitles: SubtitleTrack[]
}

export function fmtClock(sec?: number): string {
  if (!sec || !isFinite(sec) || sec < 0) return '0:00'
  const s = Math.floor(sec)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const r = s % 60
  const two = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${two(m)}:${two(r)}` : `${m}:${two(r)}`
}

export type PreviewField = {
  key: string
  current: unknown
  proposed: unknown
  changed: boolean
}

export type ScrapePreview = {
  token: string
  work_id: number
  kind: string
  status: string
  message?: string
  sources: { source: string; status: string; error?: string }[]
  fields: PreviewField[]
}

export type ScrapeCandidate = {
  source: string
  id: string
  title: string
  year?: number
  overview?: string
  poster_url?: string
}

export type MergeCandidate = {
  person: Person
  score: number
  reasons: string[]
}

export type GfriendsItem = {
  category: string
  file: string
  display: string
  url: string
}

export type ThumbsMeta = {
  ready: boolean
  duration_sec: number
  interval_sec: number
  count: number
  cols: number
  rows: number
  tile_width: number
  tile_height: number
  width: number
  height: number
  src?: string
}
