package model

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sort"
	"testing"
)

func openTemp(t *testing.T) (*sql.DB, *Queries) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vela.db")
	db, q, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, q
}

func TestOpenAppliesSchemaAndSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vela.db")
	db, q, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctx := context.Background()
	if err := q.SetSetting(ctx, SetSettingParams{Key: "115.cookie", Value: "v1", UpdatedAt: Now()}); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := q.SetSetting(ctx, SetSettingParams{Key: "115.cookie", Value: "v2", UpdatedAt: Now()}); err != nil {
		t.Fatalf("SetSetting upsert: %v", err)
	}
	got, err := q.GetSetting(ctx, "115.cookie")
	if err != nil || got != "v2" {
		t.Fatalf("GetSetting = %q, %v", got, err)
	}
	_ = db.Close()

	// Re-opening the same file must be idempotent and keep data.
	db2, q2, err := Open(path)
	if err != nil {
		t.Fatalf("re-Open: %v", err)
	}
	defer db2.Close()
	if got, err := q2.GetSetting(ctx, "115.cookie"); err != nil || got != "v2" {
		t.Fatalf("after reopen GetSetting = %q, %v", got, err)
	}
	if _, err := q2.GetSetting(ctx, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing setting err = %v", err)
	}
	if err := q2.DeleteSetting(ctx, "115.cookie"); err != nil {
		t.Fatalf("DeleteSetting: %v", err)
	}
	if _, err := q2.GetSetting(ctx, "115.cookie"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted setting still present: %v", err)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	db, _ := openTemp(t)
	_, err := db.Exec(`INSERT INTO media_file (library_id, size_bytes, relative_path, file_name, created_at)
		VALUES (999, 1, 'a.mp4', 'a.mp4', 'now')`)
	if err == nil {
		t.Fatal("expected foreign key violation for missing library")
	}
}

func TestSchemaTables(t *testing.T) {
	db, _ := openTemp(t)
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	want := []string{
		"collection", "duplicate_dismissal", "file_episode", "folder_cover", "image", "job", "library", "media_file", "media_stream",
		"person", "person_alias", "person_merge_dismissal", "play_progress", "schema_migration", "scrape_record", "season", "setting",
		"source_cooldown", "tag", "work", "work_person", "work_tag",
	}
	if len(names) != len(want) {
		t.Fatalf("tables = %v", names)
	}
	sort.Strings(names)
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("table %d = %s, want %s (all: %v)", i, names[i], want[i], names)
		}
	}
}

func TestLibraryCheckConstraint(t *testing.T) {
	db, _ := openTemp(t)
	// source=115 requires root_cid and forbids root_path.
	if _, err := db.Exec(`INSERT INTO library (name, kind, source, root_cid, root_path, created_at)
		VALUES ('bad', 'jav', '115', '123', '/tmp/x', 'now')`); err == nil {
		t.Fatal("expected CHECK violation for 115 library with root_path")
	}
	if _, err := db.Exec(`INSERT INTO library (name, kind, source, root_cid, created_at)
		VALUES ('J', 'jav', '115', '3368614887171294840', 'now')`); err != nil {
		t.Fatalf("valid library rejected: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at)
		VALUES ('PVR', 'jav_fc2', 'local', '/Volumes/Media/PVR', 'now')`); err != nil {
		t.Fatalf("valid local library rejected: %v", err)
	}
}
