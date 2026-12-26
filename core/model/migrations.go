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
