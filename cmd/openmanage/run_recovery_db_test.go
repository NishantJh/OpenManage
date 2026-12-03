package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"os"
	"regexp"
	"strings"
	"testing"
)

// insertRunRow inserts one row with the given status into table, filling every NOT NULL
// column that has no default from its type, so the test does not depend on each table's shape.
func insertRunRow(t *testing.T, a *app, table, status, deviceID string) {
	t.Helper()
	ctx := context.Background()
	rows, err := a.db.Query(ctx, `SELECT column_name, data_type FROM information_schema.columns
		WHERE table_schema=current_schema() AND table_name=$1 AND is_nullable='NO' AND column_default IS NULL
		AND is_identity='NO' AND is_generated='NEVER'`, table)
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	var vals []any
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, name)
		switch {
		case name == "status":
			vals = append(vals, status)
		case name == "rule":
			vals = append(vals, "reservation")
		case name == "kind":
			vals = append(vals, "apply")
		case strings.HasSuffix(name, "device_id") || name == "target_id" || name == "source_id":
			vals = append(vals, deviceID)
		case typ == "uuid":
			vals = append(vals, deviceID)
		case typ == "jsonb" || typ == "json":
			vals = append(vals, "[]")
		case typ == "bytea":
			vals = append(vals, []byte("x"))
		case typ == "bigint" || typ == "integer" || typ == "smallint":
			vals = append(vals, 1)
		case typ == "boolean":
			vals = append(vals, false)
		case strings.HasPrefix(typ, "timestamp"):
			vals = append(vals, "2026-01-01T00:00:00Z")
		case typ == "ARRAY":
			vals = append(vals, "{}")
		default:
			vals = append(vals, "x")
		}
	}
	rows.Close()
	if !contains(cols, "status") {
		cols = append(cols, "status")
		vals = append(vals, status)
	}
	ph := make([]string, len(cols))
	for i := range ph {
		ph[i] = fmt.Sprintf("$%d", i+1)
	}
	if _, err := a.db.Exec(ctx, "INSERT INTO "+table+" ("+strings.Join(cols, ",")+") VALUES ("+strings.Join(ph, ",")+")", vals...); err != nil {
		t.Fatalf("insert %s (%s): %v", table, status, err)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// A restart must settle every run table, so a stuck row never blocks a restore or a flash.
func TestRecoverInterruptedRunsSettlesEveryRunTable(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	device := ids["AP1"]
	cases := []struct{ table, from, to string }{
		{"vlan_apply_runs", "applying", "failed"},
		{"vlan_ap_apply_runs", "applying", "failed"},
		{"vlan_ssid_runs", "applying", "failed"},
		{"vlan_path_tests", "running", "failed"},
		{"shared_wifi_runs", "applying", "failed"},
		{"template_runs", "applying", "failed"},
		{"shared_settings_runs", "applying", "failed"},
		{"roaming_profile_runs", "applying", "failed"},
		{"wifi_optimize_runs", "applying", "failed"},
		{"config_changes", "applying", "failed"},
		{"wifi_secret_changes", "applying", "failed"},
		{"setup_runs", "applying", "failed"},
		{"device_restores", "running", "interrupted"},
		{"ipam_auto_changes", "applying", "failed"},
		{"ipam_plan_auto_changes", "applying", "failed"},
	}
	for _, c := range cases {
		insertRunRow(t, a, c.table, c.from, device)
	}
	a.recoverInterruptedRuns(ctx)
	for _, c := range cases {
		var status string
		if err := a.db.QueryRow(ctx, "SELECT status FROM "+c.table).Scan(&status); err != nil {
			t.Fatalf("%s: %v", c.table, err)
		}
		if status != c.to {
			t.Errorf("%s: status = %q, want %q", c.table, status, c.to)
		}
	}
	// A stuck VLAN run no longer counts as a busy device.
	var busy string
	if err := a.db.QueryRow(ctx, `SELECT count(*)::text FROM vlan_apply_runs WHERE status IN ('applying','undoing')`).Scan(&busy); err != nil || busy != "0" {
		t.Fatalf("live VLAN runs after recovery = %s, err %v", busy, err)
	}
}

var writeSQLRe = regexp.MustCompile(`UPDATE [a-z_]+ SET|DELETE FROM|INSERT INTO|tx\.Commit|reap[A-Z]\w*\(`)

// GET handlers must not write. Interrupted runs are settled at start-up and by the clean-up loop.
func TestGetHandlersDoNotWrite(t *testing.T) {
	t.Parallel()
	main, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	var handlers []string
	for _, m := range regexp.MustCompile(`handle\("GET /api/[^"]*", a\.(\w+)\)`).FindAllStringSubmatch(string(main), -1) {
		handlers = append(handlers, m[1])
	}
	if len(handlers) < 50 {
		t.Fatalf("found only %d GET handlers", len(handlers))
	}
	files, _ := os.ReadDir(".")
	var src strings.Builder
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".go") && !strings.HasSuffix(f.Name(), "_test.go") {
			b, _ := os.ReadFile(f.Name())
			src.Write(b)
			src.WriteString("\n")
		}
	}
	all := src.String()
	for _, h := range handlers {
		re := regexp.MustCompile(`(?s)\nfunc \(a \*app\) ` + h + `\(.*?\n}\n`)
		body := re.FindString(all)
		if body == "" {
			continue
		}
		if loc := writeSQLRe.FindString(body); loc != "" {
			t.Errorf("GET handler %s writes (%q); move the write to start-up or the clean-up loop", h, loc)
		}
	}
}

// If the audit insert fails, the run must still leave "running".
func TestFinishRunSavesStatusWhenAuditFails(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	insertRunRow(t, a, "vlan_path_tests", "running", ids["AP1"])
	a.finishRun(ctx, "test run", func(ctx context.Context, q runResultExec) error {
		_, err := q.Exec(ctx, `UPDATE vlan_path_tests SET status='passed'`)
		return err
	}, func(ctx context.Context, tx pgx.Tx) error {
		return errors.New("audit insert failed")
	})
	var status string
	if err := a.db.QueryRow(ctx, `SELECT status FROM vlan_path_tests`).Scan(&status); err != nil || status != "passed" {
		t.Fatalf("status = %q, err = %v; want passed", status, err)
	}
}
