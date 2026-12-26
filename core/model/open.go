package model

import (
	"database/sql"
	_ "embed"
	"fmt"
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
