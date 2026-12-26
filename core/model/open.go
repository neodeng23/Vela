package model

import (
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

// Open opens the Vela SQLite database at path, applies the schema and returns
// the connection together with a Queries handle.
func Open(path string) (*sql.DB, *Queries, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, nil, fmt.Errorf("open sqlite: %w", err)
	}
	// One connection keeps the single-writer SQLite semantics trivially safe
	// for a single-user server.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("apply schema: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("migrate schema: %w", err)
	}
	return db, New(db), nil
}

// Now returns the current UTC time in the storage format (RFC3339).
func Now() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// DB returns the underlying *sql.DB when Queries wraps one (nil for tx-bound
// Queries). Holds the same connection pool the generated queries use.
func (q *Queries) DB() *sql.DB {
	if db, ok := q.db.(*sql.DB); ok {
		return db
	}
	return nil
}

// migrate applies the additive column migrations that CREATE TABLE IF NOT
// EXISTS cannot add to an existing database.
func migrate(db *sql.DB) error {
	if err := ensureJobTypes(db); err != nil {
		return err
	}
	if err := ensurePlayProgressFileFK(db); err != nil {
		return err
	}
	if err := ensureColumn(db, "image", "mid_path", "TEXT"); err != nil {
		return err
	}
	if err := ensureColumn(db, "person", "category", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := ensureColumn(db, "work", "region", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := ensureColumn(db, "library", "region", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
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
