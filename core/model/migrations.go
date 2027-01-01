package model

import (
	"database/sql"
	"fmt"
	"strings"
)

// migration is one ordered, additive schema change. Versions never change and
// are never reused: every new schema change appends a migration and a fresh
// database records all of them as applied the first time Open runs.
//
// The apply function must be idempotent — older databases that predate the
// schema_migration table record nothing, so Open replays every migration once
// and relies on each step detecting "already applied" (column exists / DDL
// already has the new shape).
type migration struct {
	version int
	name    string
	apply   func(*sql.DB) error
}

// migrations is the single ordered list of schema migrations (replaces the
// ad-hoc ensure* calls that used to run unconditionally on every Open).
var migrations = []migration{
	{1, "job: add organize type", ensureJobTypes},
	{2, "play_progress: media_file_id ON DELETE SET NULL", ensurePlayProgressFileFK},
	{3, "image: add mid_path", ensureColumnMigration("image", "mid_path", "TEXT")},
	{4, "person: add category", ensureColumnMigration("person", "category", "TEXT NOT NULL DEFAULT ''")},
	{5, "work: add region", ensureColumnMigration("work", "region", "TEXT NOT NULL DEFAULT ''")},
	{6, "library: add region", ensureColumnMigration("library", "region", "TEXT NOT NULL DEFAULT ''")},
	{7, "media_file: allow image file_kind", ensureMediaFileImageKind},
	{8, "work: add scrapable", ensureColumnMigration("work", "scrapable", "INTEGER NOT NULL DEFAULT 1")},
	{9, "job: add frame_cover type", ensureJobFrameCoverType},
	{10, "job: add thumbs type", ensureJobThumbsType},
	{11, "media_file: add play check columns", ensurePlayCheckColumns},
}

// LatestSchemaVersion returns the highest migration version known to this
// build (used by tests and diagnostics).
func LatestSchemaVersion() int {
	if len(migrations) == 0 {
		return 0
	}
	return migrations[len(migrations)-1].version
}

// migrate brings the database up to LatestSchemaVersion:
//
//	CREATE TABLE IF NOT EXISTS schema_migration (...)
//	for each migration not yet recorded: apply, then record (version, name, applied_at)
//
// A database created before schema_migration existed simply has no rows, so
// every (idempotent) migration runs once and is recorded.
func migrate(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migration (
  version    INTEGER PRIMARY KEY,
  name       TEXT NOT NULL,
  applied_at TEXT NOT NULL
)`); err != nil {
		return fmt.Errorf("create schema_migration: %w", err)
	}
	applied := map[int]bool{}
	rows, err := db.Query(`SELECT version FROM schema_migration`)
	if err != nil {
		return fmt.Errorf("read schema_migration: %w", err)
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		if err := m.apply(db); err != nil {
			return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := db.Exec(
			`INSERT OR REPLACE INTO schema_migration (version, name, applied_at) VALUES (?,?,?)`,
			m.version, m.name, Now(),
		); err != nil {
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
	}
	return nil
}

func ensureColumnMigration(table, column, decl string) func(*sql.DB) error {
	return func(db *sql.DB) error { return ensureColumn(db, table, column, decl) }
}

// ensurePlayCheckColumns adds the three play-check columns to media_file.
func ensurePlayCheckColumns(db *sql.DB) error {
	for _, c := range []struct{ name, decl string }{
		{"play_check", "TEXT NOT NULL DEFAULT ''"},
		{"play_check_detail", "TEXT NOT NULL DEFAULT ''"},
		{"play_checked_at", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := ensureColumn(db, "media_file", c.name, c.decl); err != nil {
			return err
		}
	}
	return nil
}

func ensureColumn(db *sql.DB, table, column, decl string) error {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	_, err = db.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + decl)
	return err
}

// ensurePlayProgressFileFK rebuilds an existing play_progress table whose
// media_file_id lacks ON DELETE SET NULL, so purging invalid media_file rows
// keeps the watch progress row instead of failing with a foreign key error.
func ensurePlayProgressFileFK(db *sql.DB) error {
	var ddl string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'play_progress'`).Scan(&ddl); err != nil {
		return err
	}
	if strings.Contains(ddl, "ON DELETE SET NULL") {
		return nil
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	stmts := []string{
		`CREATE TABLE play_progress_new (
  work_id               INTEGER PRIMARY KEY REFERENCES work(id) ON DELETE CASCADE,
  media_file_id         INTEGER REFERENCES media_file(id) ON DELETE SET NULL,
  position_sec          INTEGER NOT NULL,
  duration_sec          INTEGER,
  finished              INTEGER NOT NULL DEFAULT 0,
  audio_stream_index    INTEGER,
  subtitle_stream_index INTEGER,
  updated_at            TEXT NOT NULL
)`,
		`INSERT INTO play_progress_new SELECT work_id, media_file_id, position_sec, duration_sec, finished, audio_stream_index, subtitle_stream_index, updated_at FROM play_progress`,
		`DROP TABLE play_progress`,
		`ALTER TABLE play_progress_new RENAME TO play_progress`,
	}
	for _, st := range stmts {
		if _, err := tx.Exec(st); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ensureJobTypes rebuilds an existing job table whose CHECK constraint predates
// the 'organize' job type. New databases already carry it in schema.sql.
func ensureJobTypes(db *sql.DB) error {
	var ddl string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'job'`).Scan(&ddl); err != nil {
		return err
	}
	if strings.Contains(ddl, "'organize'") {
		return nil
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	stmts := []string{
		`CREATE TABLE job_new (
  id          INTEGER PRIMARY KEY,
  type        TEXT NOT NULL CHECK (type IN ('scan', 'scrape', 'organize', 'thumbnail', 'probe', 'move', 'delete', 'rename', 'mkdir')),
  library_id  INTEGER REFERENCES library(id) ON DELETE SET NULL,
  status      TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed', 'canceled', 'interrupted')),
  progress    REAL NOT NULL DEFAULT 0,
  detail      TEXT,
  error       TEXT,
  created_at  TEXT NOT NULL,
  started_at  TEXT,
  finished_at TEXT
)`,
		`INSERT INTO job_new SELECT id, type, library_id, status, progress, detail, error, created_at, started_at, finished_at FROM job`,
		`DROP TABLE job`,
		`ALTER TABLE job_new RENAME TO job`,
		`CREATE INDEX IF NOT EXISTS job_status ON job(status)`,
		`CREATE INDEX IF NOT EXISTS job_library ON job(library_id, type, status)`,
	}
	for _, st := range stmts {
		if _, err := tx.Exec(st); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ensureJobFrameCoverType rebuilds an existing job table whose type CHECK
// predates the 'frame_cover' job type (截帧封面).
func ensureJobFrameCoverType(db *sql.DB) error {
	var ddl string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'job'`).Scan(&ddl); err != nil {
		return err
	}
	if strings.Contains(ddl, "'frame_cover'") {
		return nil
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	stmts := []string{
		`CREATE TABLE job_new (
  id          INTEGER PRIMARY KEY,
  type        TEXT NOT NULL CHECK (type IN ('scan', 'scrape', 'organize', 'thumbnail', 'probe', 'move', 'delete', 'rename', 'mkdir', 'frame_cover')),
  library_id  INTEGER REFERENCES library(id) ON DELETE SET NULL,
  status      TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed', 'canceled', 'interrupted')),
  progress    REAL NOT NULL DEFAULT 0,
  detail      TEXT,
  error       TEXT,
  created_at  TEXT NOT NULL,
  started_at  TEXT,
  finished_at TEXT
)`,
		`INSERT INTO job_new SELECT id, type, library_id, status, progress, detail, error, created_at, started_at, finished_at FROM job`,
		`DROP TABLE job`,
		`ALTER TABLE job_new RENAME TO job`,
		`CREATE INDEX IF NOT EXISTS job_status ON job(status)`,
		`CREATE INDEX IF NOT EXISTS job_library ON job(library_id, type, status)`,
	}
	for _, st := range stmts {
		if _, err := tx.Exec(st); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ensureJobThumbsType rebuilds an existing job table whose type CHECK
// predates the 'thumbs' job type (时间轴预览).
func ensureJobThumbsType(db *sql.DB) error {
	var ddl string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'job'`).Scan(&ddl); err != nil {
		return err
	}
	if strings.Contains(ddl, "'thumbs'") {
		return nil
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	stmts := []string{
		`CREATE TABLE job_new (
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
)`,
		`INSERT INTO job_new SELECT id, type, library_id, status, progress, detail, error, created_at, started_at, finished_at FROM job`,
		`DROP TABLE job`,
		`ALTER TABLE job_new RENAME TO job`,
		`CREATE INDEX IF NOT EXISTS job_status ON job(status)`,
		`CREATE INDEX IF NOT EXISTS job_library ON job(library_id, type, status)`,
	}
	for _, st := range stmts {
		if _, err := tx.Exec(st); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ensureMediaFileImageKind rebuilds an existing media_file table whose
// file_kind CHECK predates the 'image' kind used for folder-view image files.
func ensureMediaFileImageKind(db *sql.DB) error {
	var ddl string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'media_file'`).Scan(&ddl); err != nil {
		return err
	}
	if strings.Contains(ddl, "'image'") {
		return nil
	}
	if _, err := db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() { _, _ = db.Exec(`PRAGMA foreign_keys = ON`) }()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	stmts := []string{
		`CREATE TABLE media_file_new (
  id                INTEGER PRIMARY KEY,
  library_id        INTEGER NOT NULL REFERENCES library(id),
  work_id           INTEGER REFERENCES work(id),
  file_kind         TEXT NOT NULL DEFAULT 'video' CHECK (file_kind IN ('video', 'subtitle', 'audio', 'nfo', 'image', 'other')),
  cid               TEXT,
  pickcode          TEXT,
  parent_cid        TEXT,
  mtime_ns          INTEGER,
  sha1              TEXT,
  size_bytes        INTEGER NOT NULL,
  relative_path     TEXT NOT NULL,
  file_name         TEXT NOT NULL,
  parsed_number     TEXT,
  edition           TEXT CHECK (edition IN ('leaked', 'uncensored', 'regular') OR edition IS NULL),
  parse_error       TEXT,
  match_status      TEXT NOT NULL DEFAULT 'unmatched' CHECK (match_status IN ('matched', 'unmatched', 'ignored')),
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
  disc_index        INTEGER,
  disc_index_pinned INTEGER NOT NULL DEFAULT 0,
  episode_range     TEXT,
  valid             INTEGER NOT NULL DEFAULT 1,
  probe_error       TEXT,
  probed_at         TEXT,
  created_at        TEXT NOT NULL
)`,
		`INSERT INTO media_file_new SELECT id, library_id, work_id, file_kind, cid, pickcode, parent_cid, mtime_ns, sha1, size_bytes, relative_path, file_name, parsed_number, edition, parse_error, match_status, container, video_codec, audio_codec, pixel_format, width, height, bitrate, fps, has_bframes_no_ctts, duration_sec, projection, disc_index, disc_index_pinned, episode_range, valid, probe_error, probed_at, created_at FROM media_file`,
		`DROP TABLE media_file`,
		`ALTER TABLE media_file_new RENAME TO media_file`,
		`CREATE UNIQUE INDEX IF NOT EXISTS media_file_cid ON media_file(library_id, cid) WHERE cid IS NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS media_file_local_path ON media_file(library_id, relative_path) WHERE cid IS NULL`,
		`CREATE INDEX IF NOT EXISTS media_file_work ON media_file(work_id)`,
		`CREATE INDEX IF NOT EXISTS media_file_sha1 ON media_file(sha1)`,
		`CREATE INDEX IF NOT EXISTS media_file_parent ON media_file(library_id, parent_cid)`,
		`CREATE INDEX IF NOT EXISTS media_file_unmatched ON media_file(library_id) WHERE match_status = 'unmatched' AND valid = 1`,
	}
	for _, st := range stmts {
		if _, err := tx.Exec(st); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
