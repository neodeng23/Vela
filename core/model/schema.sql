-- Vela database schema — 唯一真相（sqlc 读此文件生成代码）。
--
-- 约定：
--   * 时间列为 UTC RFC3339 字符串（TEXT）
--   * JSON 列为 TEXT（内容为 JSON）
--   * media_file 软删除：valid = 0（不删行）
--   * field_owners 为 JSON：{"字段": "user|merge:<id>|scrape:<source>|path"}
--
-- 08/09 两份模型合并时去重的同义列（保留前者）：
--   work.year（不另设 production_year）/ work.critic_rating（不另设 rating）
--   work.release_date（不另设 premiere_date；episode 用 air_date）
--   work 的 series/episode 关系只用 series_id + season_id + episode_number
--   （不设 parent_id / season_number；季号在 season 表）
--   work_person.role 即 09 的 person_kind（不另设列；character_name 另存）

CREATE TABLE IF NOT EXISTS library (
  id            INTEGER PRIMARY KEY,
  name          TEXT NOT NULL,
  kind          TEXT NOT NULL CHECK (kind IN ('jav', 'jav_western', 'jav_fc2', 'movie', 'series', 'mixed')),
  source        TEXT NOT NULL CHECK (source IN ('115', 'local')),
  root_cid      TEXT,
  root_path     TEXT,
  scan_settings TEXT NOT NULL DEFAULT '{}',
  visibility    TEXT NOT NULL DEFAULT 'all',
  region        TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL,
  CHECK (
    (source = '115'   AND root_cid IS NOT NULL AND root_path IS NULL) OR
    (source = 'local' AND root_path IS NOT NULL AND root_cid IS NULL)
  )
);

CREATE TABLE IF NOT EXISTS collection (
  id              INTEGER PRIMARY KEY,
  name            TEXT NOT NULL UNIQUE,
  tmdb_id         TEXT,
  poster_image_id INTEGER REFERENCES image(id)
);

CREATE TABLE IF NOT EXISTS work (
  id                   INTEGER PRIMARY KEY,
  kind                 TEXT NOT NULL CHECK (kind IN ('movie', 'series', 'episode', 'jav')),
  -- 身份
  tmdb_id              TEXT,
  jav_number           TEXT,
  imdb_id              TEXT,
  external_ids         TEXT,                 -- JSON: {'tmdb':..., 'imdb':...}
  -- 标题
  title                TEXT NOT NULL,
  original_title       TEXT,
  sort_title           TEXT,
  tagline              TEXT,
  -- 时间
  year                 INTEGER,
  release_date         TEXT,                 -- YYYY-MM-DD（电影上映日 / 剧集首播日）
  end_date             TEXT,                 -- 剧集完结日
  duration_sec         INTEGER,
  -- 简介 / 评分
  synopsis             TEXT,
  critic_rating        REAL,                 -- TMDB vote_average / DMM 评分
  community_rating     REAL,
  official_rating      TEXT,                 -- 'R' / 'TV-MA' / 'PG-13'
  -- 常规影视
  homepage_url         TEXT,
  production_companies TEXT,                 -- JSON array
  production_countries TEXT,                 -- JSON array
  genres               TEXT,                 -- JSON array（TMDB genre 名；不进 tag 表）
  status               TEXT,                 -- 剧集: continuing | ended | upcoming
  air_day_of_week      TEXT,
  air_time             TEXT,
  display_order        TEXT NOT NULL DEFAULT 'aired' CHECK (display_order IN ('aired', 'dvd', 'absolute')),
  is_hd                INTEGER,
  aspect_ratio         TEXT,
  collection_id        INTEGER REFERENCES collection(id),
  -- 剧集层级（kind='episode'）
  series_id            INTEGER REFERENCES work(id),
  season_id            INTEGER REFERENCES season(id),
  episode_number       INTEGER,
  episode_number_end   INTEGER,              -- 一文件多集时的结束集号（Emby IndexNumberEnd）
  air_date             TEXT,
  airs_before_season   INTEGER,              -- 特别篇逻辑位置（Emby 三字段）
  airs_before_episode  INTEGER,
  airs_after_season    INTEGER,
  -- JAV 专属
  maker                TEXT,
  label                TEXT,
  director             TEXT,
  series_name          TEXT,                 -- JAV 系列（文本，不建表）
  release_family       TEXT CHECK (release_family IN ('censored', 'amateur', 'uncensored', 'fc2', 'western') OR release_family IS NULL),
  region               TEXT NOT NULL DEFAULT '',
  climax_count         INTEGER,              -- 用户维度：高潮次数（1-10，Peach 自定义 0009）
  is_decoded           INTEGER NOT NULL DEFAULT 0,  -- 无码破解（任一 file 为 leaked/uncensored）
  user_rating          INTEGER,              -- 用户 1-5 星
  -- 状态
  is_favorite          INTEGER NOT NULL DEFAULT 0,
  is_watched           INTEGER NOT NULL DEFAULT 0,
  scrapable            INTEGER NOT NULL DEFAULT 1,  -- 可刮削（0 = 不参与库级刮削）
  -- 主权
  field_owners         TEXT NOT NULL DEFAULT '{}',
  updated_at           TEXT NOT NULL,
  created_at           TEXT NOT NULL,
  CHECK (kind <> 'episode' OR (series_id IS NOT NULL AND season_id IS NOT NULL AND episode_number IS NOT NULL))
);

CREATE UNIQUE INDEX IF NOT EXISTS work_jav_number ON work(jav_number) WHERE jav_number IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS work_tmdb_id ON work(tmdb_id) WHERE tmdb_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS work_title ON work(title);
CREATE INDEX IF NOT EXISTS work_kind ON work(kind);
CREATE INDEX IF NOT EXISTS work_series ON work(series_id, season_id, episode_number);

CREATE TABLE IF NOT EXISTS season (
  id              INTEGER PRIMARY KEY,
  series_id       INTEGER NOT NULL REFERENCES work(id) ON DELETE CASCADE,
  season_number   INTEGER NOT NULL,
  name            TEXT,
  overview        TEXT,
  poster_image_id INTEGER REFERENCES image(id),
  air_date        TEXT,
  episode_count   INTEGER,
  external_ids    TEXT,
  UNIQUE (series_id, season_number)
);

CREATE TABLE IF NOT EXISTS media_file (
  id                INTEGER PRIMARY KEY,
  library_id        INTEGER NOT NULL REFERENCES library(id),
  work_id           INTEGER REFERENCES work(id),          -- NULL = 未匹配
  file_kind         TEXT NOT NULL DEFAULT 'video' CHECK (file_kind IN ('video', 'subtitle', 'audio', 'nfo', 'image', 'other')),
  -- 存储身份（115 有 cid/pickcode/parent_cid；local 这几个 NULL，身份 = relative_path）
  cid               TEXT,
  pickcode          TEXT,
  parent_cid        TEXT,
  mtime_ns          INTEGER,                              -- local 对账用；115 = NULL
  sha1              TEXT,
  size_bytes        INTEGER NOT NULL,
  relative_path     TEXT NOT NULL,                        -- 相对库根，NFC 归一
  file_name         TEXT NOT NULL,
  -- 解析结果
  parsed_number     TEXT,
  edition           TEXT CHECK (edition IN ('leaked', 'uncensored', 'regular') OR edition IS NULL),  -- 文件属性：版本
  parse_error       TEXT,
  match_status      TEXT NOT NULL DEFAULT 'unmatched' CHECK (match_status IN ('matched', 'unmatched', 'ignored')),
  -- ffprobe 画像（扫描时探一次）
  container         TEXT,
  video_codec       TEXT,
  audio_codec       TEXT,
  pixel_format      TEXT,
  width             INTEGER,
  height            INTEGER,
  bitrate           INTEGER,
  fps               REAL,
  has_bframes_no_ctts INTEGER NOT NULL DEFAULT 0,
  duration_sec      INTEGER,
  projection        TEXT NOT NULL DEFAULT 'flat' CHECK (projection IN ('flat', 'equirect180', 'equirect360', 'stereo_sbs', 'stereo_tb')),
  -- 多碟片
  disc_index        INTEGER,
  disc_index_pinned INTEGER NOT NULL DEFAULT 0,
  -- 多集
  episode_range     TEXT,                                 -- JSON [1,2,3]
  -- 有效性
  valid             INTEGER NOT NULL DEFAULT 1,
  probe_error       TEXT,                                 -- 空/NULL = 成功或未探
  probed_at         TEXT,
  -- 播放体检（mp4check）：'' 未查 | checking 检查中 | ok | bad | error
  play_check        TEXT NOT NULL DEFAULT '',
  play_check_detail TEXT NOT NULL DEFAULT '',            -- JSON: [{"code","text"}]；error 时一条 code=error
  play_checked_at   TEXT NOT NULL DEFAULT '',            -- UTC
  created_at        TEXT NOT NULL
);

-- 115 库允许同目录同名文件（身份 = cid，见下方 media_file_cid）；local 库身份才是 relative_path。
CREATE UNIQUE INDEX IF NOT EXISTS media_file_cid ON media_file(library_id, cid) WHERE cid IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS media_file_local_path ON media_file(library_id, relative_path) WHERE cid IS NULL;
CREATE INDEX IF NOT EXISTS media_file_work ON media_file(work_id);
CREATE INDEX IF NOT EXISTS media_file_sha1 ON media_file(sha1);
CREATE INDEX IF NOT EXISTS media_file_parent ON media_file(library_id, parent_cid);
CREATE INDEX IF NOT EXISTS media_file_unmatched ON media_file(library_id) WHERE match_status = 'unmatched' AND valid = 1;

CREATE TABLE IF NOT EXISTS media_stream (
  id              INTEGER PRIMARY KEY,
  media_file_id   INTEGER NOT NULL REFERENCES media_file(id) ON DELETE CASCADE,
  "index"         INTEGER NOT NULL,                       -- ffprobe stream index
  kind            TEXT NOT NULL CHECK (kind IN ('video', 'audio', 'subtitle')),
  codec           TEXT,
  language        TEXT,
  title           TEXT,
  channels        INTEGER,
  is_default      INTEGER NOT NULL DEFAULT 0,
  forced          INTEGER NOT NULL DEFAULT 0,
  external_path   TEXT,                                   -- 外挂字幕/音轨在 115 上的 cid
  UNIQUE (media_file_id, "index")
);

CREATE TABLE IF NOT EXISTS file_episode (
  media_file_id   INTEGER NOT NULL REFERENCES media_file(id) ON DELETE CASCADE,
  episode_work_id INTEGER NOT NULL REFERENCES work(id) ON DELETE CASCADE,
  PRIMARY KEY (media_file_id, episode_work_id)
);

CREATE TABLE IF NOT EXISTS person (
  id                    INTEGER PRIMARY KEY,
  name                  TEXT NOT NULL,
  normalized_name       TEXT NOT NULL UNIQUE,
  kind                  TEXT NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'jav_performer')),
  category              TEXT NOT NULL DEFAULT '',       -- domestic | western | western_adult | japanese_adult | other | ''
  tmdb_id               TEXT,
  gender                TEXT CHECK (gender IN ('female', 'male', 'other') OR gender IS NULL),
  birthday              TEXT,
  height_cm             INTEGER,
  bust_cm               INTEGER,
  waist_cm              INTEGER,
  hips_cm               INTEGER,
  cup                   TEXT,
  birthplace            TEXT,
  blood_type            TEXT,
  kana                  TEXT,
  romaji                TEXT,
  debut_year            INTEGER,
  image_id              INTEGER REFERENCES image(id),
  image_override_id     INTEGER REFERENCES image(id),
  display_name_override TEXT,
  merged_into           INTEGER REFERENCES person(id),
  field_owners          TEXT NOT NULL DEFAULT '{}',
  updated_at            TEXT NOT NULL,
  created_at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS person_alias (
  id                INTEGER PRIMARY KEY,
  person_id         INTEGER NOT NULL REFERENCES person(id) ON DELETE CASCADE,
  alias             TEXT NOT NULL,
  normalized_alias  TEXT NOT NULL UNIQUE,
  source            TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS person_alias_person ON person_alias(person_id);

-- 用户标记「不是同一演员」的候选对（a < b 规范化存储），之后不再作为合并候选出现。
CREATE TABLE IF NOT EXISTS person_merge_dismissal (
  person_a    INTEGER NOT NULL REFERENCES person(id) ON DELETE CASCADE,
  person_b    INTEGER NOT NULL REFERENCES person(id) ON DELETE CASCADE,
  created_at  TEXT NOT NULL,
  PRIMARY KEY (person_a, person_b)
);

CREATE TABLE IF NOT EXISTS work_person (
  work_id         INTEGER NOT NULL REFERENCES work(id) ON DELETE CASCADE,
  person_id       INTEGER NOT NULL REFERENCES person(id) ON DELETE CASCADE,
  role            TEXT NOT NULL DEFAULT 'actor' CHECK (role IN ('actor', 'actress', 'director', 'writer', 'producer', 'guest_star', 'composer', 'creator')),
  character_name  TEXT,
  order_index     INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (work_id, person_id, role)
);

CREATE INDEX IF NOT EXISTS work_person_person ON work_person(person_id);

CREATE TABLE IF NOT EXISTS tag (
  id               INTEGER PRIMARY KEY,
  name             TEXT NOT NULL UNIQUE,
  normalized_name  TEXT NOT NULL UNIQUE,
  source           TEXT
);

CREATE TABLE IF NOT EXISTS work_tag (
  work_id  INTEGER NOT NULL REFERENCES work(id) ON DELETE CASCADE,
  tag_id   INTEGER NOT NULL REFERENCES tag(id) ON DELETE CASCADE,
  source   TEXT,
  PRIMARY KEY (work_id, tag_id)
);

CREATE INDEX IF NOT EXISTS work_tag_tag ON work_tag(tag_id);

CREATE TABLE IF NOT EXISTS image (
  id             INTEGER PRIMARY KEY,
  kind           TEXT NOT NULL CHECK (kind IN ('poster', 'backdrop', 'still', 'avatar', 'thumbnail', 'logo')),
  work_id        INTEGER REFERENCES work(id) ON DELETE CASCADE,
  person_id      INTEGER REFERENCES person(id) ON DELETE CASCADE,
  media_file_id  INTEGER REFERENCES media_file(id) ON DELETE CASCADE,
  path           TEXT NOT NULL,                          -- 相对 data_dir
  source_url     TEXT,
  source         TEXT,
  width          INTEGER,
  height         INTEGER,
  thumb_path     TEXT,
  mid_path       TEXT,
  created_at     TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS image_work ON image(work_id);
CREATE INDEX IF NOT EXISTS image_person ON image(person_id);
CREATE INDEX IF NOT EXISTS image_media_file ON image(media_file_id);

-- Per-folder cover: either a work inside the folder (auto follows its poster)
-- or a custom uploaded image stored under dataDir/folder-covers.
CREATE TABLE IF NOT EXISTS folder_cover (
  library_id  INTEGER NOT NULL REFERENCES library(id) ON DELETE CASCADE,
  folder_path TEXT NOT NULL,
  work_id     INTEGER REFERENCES work(id) ON DELETE SET NULL,
  custom_path TEXT NOT NULL DEFAULT '',
  updated_at  TEXT NOT NULL,
  PRIMARY KEY (library_id, folder_path)
);

CREATE TABLE IF NOT EXISTS duplicate_dismissal (
  kind       TEXT NOT NULL CHECK (kind IN ('media', 'works')),
  group_key  TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (kind, group_key)
);

CREATE TABLE IF NOT EXISTS play_progress (
  work_id               INTEGER PRIMARY KEY REFERENCES work(id) ON DELETE CASCADE,
  media_file_id         INTEGER REFERENCES media_file(id) ON DELETE SET NULL,
  position_sec          INTEGER NOT NULL,
  duration_sec          INTEGER,
  finished              INTEGER NOT NULL DEFAULT 0,
  audio_stream_index    INTEGER,
  subtitle_stream_index INTEGER,
  updated_at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS scrape_record (
  id           INTEGER PRIMARY KEY,
  work_id      INTEGER NOT NULL REFERENCES work(id) ON DELETE CASCADE,
  source       TEXT NOT NULL,
  source_id    TEXT,
  source_url   TEXT,
  status       TEXT NOT NULL CHECK (status IN ('ok', 'not_found', 'error', 'skipped')),
  message      TEXT,
  scraped_at   TEXT NOT NULL,
  UNIQUE (work_id, source)
);

CREATE TABLE IF NOT EXISTS source_cooldown (
  source      TEXT PRIMARY KEY,
  reason      TEXT,
  until       TEXT NOT NULL,
  strikes     INTEGER NOT NULL DEFAULT 1,
  updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS job (
  id          INTEGER PRIMARY KEY,
  type        TEXT NOT NULL CHECK (type IN ('scan', 'scrape', 'organize', 'thumbnail', 'probe', 'move', 'delete', 'rename', 'mkdir', 'frame_cover', 'thumbs')),
  library_id  INTEGER REFERENCES library(id) ON DELETE SET NULL,
  status      TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed', 'canceled', 'interrupted')),
  progress    REAL NOT NULL DEFAULT 0,
  detail      TEXT,
  error       TEXT,
  created_at  TEXT NOT NULL,
  started_at  TEXT,
  finished_at TEXT
);

CREATE INDEX IF NOT EXISTS job_status ON job(status);
CREATE INDEX IF NOT EXISTS job_library ON job(library_id, type, status);

CREATE TABLE IF NOT EXISTS setting (
  key         TEXT PRIMARY KEY,
  value       TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
