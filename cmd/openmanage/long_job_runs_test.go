package main

import (
	"context"
	"testing"
	"time"
)

func TestRunSourceView(t *testing.T) {
	now := time.Now().UTC()
	start, end := now.Add(-3*time.Minute), now.Add(-time.Minute)
	s := runSources["restore"]
	running := s.view(runRow{id: "r", status: "running", step: "rebooting", name: "AP1", started: &start}, "d", now)
	if running.Status != "running" || running.Devices[0].Step != "Rebooting" || !running.StartedAt.Equal(start) {
		t.Fatalf("running = %+v", running)
	}
	for status, want := range map[string]string{"done": "done", "failed": "failed", "interrupted": "interrupted"} {
		if v := s.view(runRow{status: status, started: &start, finished: &end}, "d", now); v == nil || v.Status != want {
			t.Fatalf("%s = %+v", status, v)
		}
	}
	old := now.Add(-time.Hour)
	if s.view(runRow{status: "done", started: &old, finished: &old}, "d", now) != nil {
		t.Fatal("an old run must not show as a result")
	}
}

// Every source query must fit the current tables.
func TestRunSourceQueries(t *testing.T) {
	a := &app{db: newEnrollmentTestDB(t)}
	ctx := context.Background()
	var device string
	if err := a.db.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES('AP1','192.0.2.1') RETURNING id::text`).Scan(&device); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO device_restores(device_id,backup_id,status,step) VALUES($1,gen_random_uuid(),'running','restoring')`,
		`INSERT INTO firmware_upgrades(device_id,version,status,step) VALUES($1,'1','preparing','building')`,
	} {
		if _, err := a.db.Exec(ctx, q, device); err != nil {
			t.Fatal(err)
		}
	}
	for kind, s := range runSources {
		job, _, err := a.readRunJob(ctx, s, device, time.Now())
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if (kind == "restore" || kind == "firmware_prepare") && (job == nil || job.Status != "running") {
			t.Fatalf("%s = %+v", kind, job)
		}
	}
}
