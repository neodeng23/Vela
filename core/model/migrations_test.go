package model

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestMigrationsRecordedAndIdempotent(t *testing.T) {
	db, _ := openTemp(t)
	want := LatestSchemaVersion()
	if want < len(migrations) || want == 0 {
		t.Fatalf("LatestSchemaVersion = %d (migrations %d)", want, len(migrations))
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migration`).Scan(&n); err != nil {
		t.Fatalf("count schema_migration: %v", err)
	}
	if n != len(migrations) {
		t.Fatalf("schema_migration rows = %d, want %d", n, len(migrations))
	}
	if err := migrate(db); err != nil {
		t.Fatalf("re-run migrate: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migration`).Scan(&n); err != nil || n != len(migrations) {
		t.Fatalf("schema_migration rows after re-run = %d err=%v", n, err)
	}
	// A database that predates schema_migration has no rows: every migration
	// replays (idempotently) and gets recorded.
	if _, err := db.Exec(`DELETE FROM schema_migration`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate from empty schema_migration: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migration`).Scan(&n); err != nil || n != len(migrations) {
		t.Fatalf("after replay rows = %d err=%v", n, err)
	}
	// Every migration step must be safe to call twice (the replay path above
	// relies on it): rebuild migrations included.
	for _, m := range migrations {
		if err := m.apply(db); err != nil {
			t.Fatalf("migration %d (%s) not idempotent: %v", m.version, m.name, err)
		}
	}
}

// TestEnsureMediaFileImageKindRebuildsOldTable covers the rebuild branch of
// migration 7, which the fresh-schema idempotency test above never reaches
// (schema.sql already contains image).
func TestEnsureMediaFileImageKindRebuildsOldTable(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const oldDDL = `CREATE TABLE media_file (
  id                INTEGER PRIMARY KEY,
  library_id        INTEGER NOT NULL,
  work_id           INTEGER,
  file_kind         TEXT NOT NULL DEFAULT 'video' CHECK (file_kind IN ('video', 'subtitle', 'audio', 'nfo', 'other')),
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
)`
	if _, err := db.Exec(oldDDL); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE library (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE work (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO library (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, duration_sec, created_at)
		VALUES (1, 'video', 123, 'movies/a.mp4', 'a.mp4', 'matched', 1, 60, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, created_at)
		VALUES (1, 'image', 10, 'pic.png', 'pic.png', '2026-01-01T00:00:00Z')`); err == nil {
		t.Fatal("old media_file unexpectedly accepted image kind")
	}
	if err := ensureMediaFileImageKind(db); err != nil {
		t.Fatalf("ensureMediaFileImageKind: %v", err)
	}
	// Existing row survives the table rebuild.
	var kind, rel string
	var size, dur int64
	if err := db.QueryRow(`SELECT file_kind, size_bytes, relative_path, duration_sec FROM media_file WHERE file_name = 'a.mp4'`).Scan(&kind, &size, &rel, &dur); err != nil {
		t.Fatalf("preserved row: %v", err)
	}
	if kind != "video" || size != 123 || rel != "movies/a.mp4" || dur != 60 {
		t.Fatalf("preserved row = %s %d %s %d", kind, size, rel, dur)
	}
	// New CHECK accepts image and still rejects unknown kinds.
	if _, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, created_at)
		VALUES (1, 'image', 10, 'pic.png', 'pic.png', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("image kind rejected after migration: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, created_at)
		VALUES (1, 'bogus', 10, 'x.bin', 'x.bin', '2026-01-01T00:00:00Z')`); err == nil {
		t.Fatal("unknown file_kind accepted after migration")
	}
	// All six media_file indexes are recreated.
	rows, err := db.Query(`PRAGMA index_list(media_file)`)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for rows.Next() {
		var seq, unique, partial int
		var name, origin string
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatal(err)
		}
		names[name] = true
	}
	rows.Close()
	for _, want := range []string{"media_file_cid", "media_file_local_path", "media_file_work", "media_file_sha1", "media_file_parent", "media_file_unmatched"} {
		if !names[want] {
			t.Fatalf("index %s missing after migration: %v", want, names)
		}
	}
	// Calling it again is a no-op.
	if err := ensureMediaFileImageKind(db); err != nil {
		t.Fatalf("second ensureMediaFileImageKind: %v", err)
	}
}

// TestEnsureJobThumbsTypeRebuildsOldTable covers the rebuild branch of the
// job 'thumbs' migration: an existing job table whose CHECK predates 'thumbs'
// gets rebuilt with row data preserved.
func TestEnsureJobThumbsTypeRebuildsOldTable(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE job (
  id          INTEGER PRIMARY KEY,
  type        TEXT NOT NULL CHECK (type IN ('scan', 'scrape', 'organize', 'thumbnail', 'probe', 'move', 'delete', 'rename', 'mkdir', 'frame_cover')),
  library_id  INTEGER,
  status      TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed', 'canceled', 'interrupted')),
  progress    REAL NOT NULL DEFAULT 0,
  detail      TEXT,
  error       TEXT,
  created_at  TEXT NOT NULL,
  started_at  TEXT,
  finished_at TEXT
)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE library (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO job (type, status, progress, created_at) VALUES ('scan', 'done', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO job (type, status, progress, created_at) VALUES ('thumbs', 'queued', 0, '2026-01-01T00:00:00Z')`); err == nil {
		t.Fatal("old job table unexpectedly accepted thumbs")
	}
	if err := ensureJobThumbsType(db); err != nil {
		t.Fatalf("ensureJobThumbsType: %v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM job WHERE type = 'scan'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("preserved row count = %d err=%v", n, err)
	}
	if _, err := db.Exec(`INSERT INTO job (type, status, progress, created_at) VALUES ('thumbs', 'queued', 0, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("thumbs rejected after migration: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO job (type, status, progress, created_at) VALUES ('bogus', 'queued', 0, '2026-01-01T00:00:00Z')`); err == nil {
		t.Fatal("unknown job type accepted after migration")
	}
	if err := ensureJobThumbsType(db); err != nil {
		t.Fatalf("second ensureJobThumbsType: %v", err)
	}
}
