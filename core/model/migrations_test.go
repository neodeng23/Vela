package model

import "testing"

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
