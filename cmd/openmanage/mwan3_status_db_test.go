package main

import (
	"context"
	"testing"
)

// The stored-status read used a column that does not exist, so it always failed on a real database.
// Skips without OPENMANAGE_TEST_DATABASE_URL.
func TestLoadStoredMwan3Status(t *testing.T) {
	a, ids := newConnectionTestApp(t)
	ctx := context.Background()
	if err := a.ingestMwan3Status(ctx, ingestSourceManual, ids["router"], []mwan3InterfaceStatus{{Name: "wan", Status: "online"}}); err != nil {
		t.Fatal(err)
	}
	got, err := a.loadStoredMwan3Status(ctx, ids["router"])
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Interfaces) != 1 || got.Interfaces[0].Status != "online" || got.CheckedAt == "" {
		t.Fatalf("got %+v", got)
	}
}
