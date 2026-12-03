package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	statusEqualsRe = regexp.MustCompile(`\bstatus\s*(?:=|<>|!=)\s*'([a-z_]*)'`)
	statusInRe     = regexp.MustCompile(`\bstatus\s+(?:NOT\s+)?IN\s*\(([^)]*)\)`)
	quotedRe       = regexp.MustCompile(`'([a-z_]*)'`)
)

// C2: status lists live in SQL CHECKs and in Go queries. Every status value a Go query names must
// be allowed by some status CHECK in the migrated schema, so a renamed or mistyped state fails here
// instead of matching no rows in production.
func TestStatusValuesInGoMatchSQLChecks(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	rows, err := db.Query(context.Background(), `SELECT pg_get_constraintdef(c.oid)
		FROM pg_constraint c JOIN pg_class r ON r.oid=c.conrelid
		WHERE c.contype='c' AND r.relnamespace=current_schema()::regnamespace`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	allowed := map[string]bool{}
	for rows.Next() {
		var def string
		if err := rows.Scan(&def); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(def, "status") {
			continue
		}
		for _, m := range quotedRe.FindAllStringSubmatch(def, -1) {
			allowed[m[1]] = true
		}
	}
	if len(allowed) < 20 {
		t.Fatalf("read only %d status values from the schema", len(allowed))
	}

	files, _ := filepath.Glob("*.go")
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		var values []string
		for _, m := range statusEqualsRe.FindAllStringSubmatch(text, -1) {
			values = append(values, m[1])
		}
		for _, m := range statusInRe.FindAllStringSubmatch(text, -1) {
			for _, q := range quotedRe.FindAllStringSubmatch(m[1], -1) {
				values = append(values, q[1])
			}
		}
		for _, v := range values {
			checked++
			if v != "" && !allowed[v] {
				t.Errorf("%s: status %q is used in a query but no status CHECK allows it", f, v)
			}
		}
	}
	if checked < 50 {
		t.Fatalf("only %d status literals found in Go; the scan is broken", checked)
	}
}
