package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestRotateKeyCoversEverySealedColumn ensures every table with an AES-256-GCM sealed column
// registered in sealedColumns is also locked in sealedTables, and every known sealed table
// added in migrations is represented in rotate_key.go (AUD-001).
func TestRotateKeyCoversEverySealedColumn(t *testing.T) {
	t.Parallel()

	colTables := map[string]bool{}
	for _, col := range sealedColumns {
		tbl, _, ok := strings.Cut(col.label, ".")
		if !ok || tbl == "" {
			t.Fatalf("sealedColumns entry %q must be formatted as table.column", col.label)
		}
		colTables[tbl] = true
	}

	locked := map[string]bool{}
	for _, tbl := range sealedTables {
		locked[tbl] = true
	}

	for tbl := range colTables {
		if !locked[tbl] {
			t.Errorf("table %q is in sealedColumns but missing from sealedTables", tbl)
		}
	}

	// Scan all migrations for *_ciphertext columns and verify each table is covered.
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	createRe := regexp.MustCompile(`(?i)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-z0-9_]+)`)
	alterRe := regexp.MustCompile(`(?i)ALTER\s+TABLE\s+(?:IF\s+EXISTS\s+)?([a-z0-9_]+)`)
	cipherRe := regexp.MustCompile(`\b([a-z0-9_]*ciphertext)\b`)

	requiredTables := map[string]bool{
		"mesh_apply_undo": true, // sealed JSON blob in column "state"
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		curTable := ""
		for _, line := range strings.Split(string(raw), "\n") {
			if m := createRe.FindStringSubmatch(line); len(m) == 2 {
				curTable = strings.ToLower(m[1])
			} else if m := alterRe.FindStringSubmatch(line); len(m) == 2 {
				curTable = strings.ToLower(m[1])
			}
			if curTable != "" && cipherRe.MatchString(line) {
				requiredTables[curTable] = true
			}
		}
	}

	var missing []string
	for tbl := range requiredTables {
		if !colTables[tbl] {
			missing = append(missing, tbl)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("tables with sealed columns missing from rotate_key.go sealedColumns: %v", missing)
	}
}
