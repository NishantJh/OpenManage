package main

import (
	"context"
	"io/fs"
	"strings"
	"testing"
)

// A database from before schema_migrations has every file re-run once, so each file must
// stay re-runnable until all installs have been through that first recorded start.
func TestMigrationsAreRerunnable(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, "DELETE FROM schema_migrations"); err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationsRunOnceAndRefuseNewerSchema(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	// A second start runs no migration SQL: poison one recorded file's effect and check it stays.
	if _, err := db.Exec(ctx, "DROP TABLE chat_destinations CASCADE"); err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(ctx, db); err != nil {
		t.Fatalf("second start: %v", err)
	}
	var n int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name='chat_destinations'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("a recorded migration must not run again (err %v, table count %d)", err, n)
	}
	// An older binary on a newer schema must stop with a clear message.
	if _, err := db.Exec(ctx, "INSERT INTO schema_migrations(name) VALUES('999_from_the_future.sql')"); err != nil {
		t.Fatal(err)
	}
	err := applyMigrations(ctx, db)
	if err == nil || !strings.Contains(err.Error(), "newer OpenManage") {
		t.Fatalf("want a newer-schema refusal, got %v", err)
	}
}

// Two branches adding the same number merge silently, so new duplicates fail CI.
func TestMigrationNumbersAreUnique(t *testing.T) {
	legacy := map[string]bool{"031": true, "063": true, "066": true, "068": true}
	files, _ := fs.Glob(migrationFS, "migrations/*.sql")
	seen := map[string]int{}
	for _, f := range files {
		seen[strings.SplitN(strings.TrimPrefix(f, "migrations/"), "_", 2)[0]]++
	}
	for prefix, count := range seen {
		if count > 1 && !legacy[prefix] {
			t.Errorf("migration number %s is used %d times; pick the next free number", prefix, count)
		}
	}
}
