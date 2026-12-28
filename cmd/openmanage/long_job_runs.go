package main

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Firmware updates, restores and Wi-Fi package swaps keep their own run tables, with a step
// and times. These read one device's newest run as a long job, so their progress looks like
// every other long action and survives a restart that resumes the run.

type runRow struct {
	id, status, step, name string
	started                *time.Time
	finished               *time.Time
}

type runSource struct {
	// newest run of the target device: id, status, step, device name, started, finished
	newest string
	// seconds of earlier successful runs, newest first
	past    string
	running []string
	ok      []string
}

var runSources = map[string]runSource{
	"restore": {
		newest: `SELECT 'restore-'||r.id, r.status, r.step, d.name, r.created_at, r.finished_at
			FROM device_restores r JOIN devices d ON d.id=r.device_id
			WHERE r.device_id::text=$1 ORDER BY r.created_at DESC, r.id DESC LIMIT 1`,
		past: `SELECT EXTRACT(EPOCH FROM finished_at-created_at)::int FROM device_restores
			WHERE status='done' AND finished_at IS NOT NULL ORDER BY created_at DESC LIMIT 30`,
		running: []string{"running"}, ok: []string{"done"},
	},
	"wifi_swap": {
		newest: `SELECT 'swap-'||r.id, r.status, r.step, d.name, r.created_at, r.finished_at
			FROM wifi_package_upgrades r JOIN devices d ON d.id=r.device_id
			WHERE r.device_id::text=$1 ORDER BY r.created_at DESC LIMIT 1`,
		past: `SELECT EXTRACT(EPOCH FROM finished_at-created_at)::int FROM wifi_package_upgrades
			WHERE status='done' AND finished_at IS NOT NULL ORDER BY created_at DESC LIMIT 30`,
		running: []string{"running"}, ok: []string{"done"},
	},
	// Getting ready: build, download, back up and stage.
	"firmware_prepare": {
		newest: `SELECT 'prepare-'||u.id, u.status, u.step, d.name, u.created_at, COALESCE(u.ready_at, u.finished_at)
			FROM firmware_upgrades u JOIN devices d ON d.id=u.device_id
			WHERE u.device_id::text=$1 ORDER BY u.created_at DESC, u.id LIMIT 1`,
		past: `SELECT EXTRACT(EPOCH FROM ready_at-created_at)::int FROM firmware_upgrades
			WHERE ready_at IS NOT NULL ORDER BY created_at DESC LIMIT 30`,
		running: []string{"preparing"}, ok: []string{"ready"},
	},
	// Installing: from the flash command until the checks after the restart end.
	"firmware_flash": {
		newest: `SELECT 'flash-'||u.id, u.status, u.step, d.name, u.flash_sent_at, u.finished_at
			FROM firmware_upgrades u JOIN devices d ON d.id=u.device_id
			WHERE u.device_id::text=$1 ORDER BY u.created_at DESC, u.id LIMIT 1`,
		past: `SELECT EXTRACT(EPOCH FROM finished_at-flash_sent_at)::int FROM firmware_upgrades
			WHERE status IN ('done','done_with_warnings') AND flash_sent_at IS NOT NULL AND finished_at IS NOT NULL
			ORDER BY created_at DESC LIMIT 30`,
		running: []string{"flashing", "verifying"}, ok: []string{"done", "done_with_warnings"},
	},
}

// view turns a run row into a one-device job. It returns nil for a run that ended more than
// 10 minutes ago.
func (s runSource) view(row runRow, deviceID string, now time.Time) *longJobView {
	d := jobDevice{ID: deviceID, Name: row.name, StartedAt: row.started, FinishedAt: row.finished}
	job := &longJobView{ID: row.id, StartedAt: now, FinishedAt: row.finished}
	if row.started != nil {
		job.StartedAt = *row.started
	}
	switch {
	case slices.Contains(s.running, row.status):
		job.Status, job.FinishedAt, d.FinishedAt, d.State = "running", nil, nil, "running"
		if row.step != "" {
			d.Step = strings.ToUpper(row.step[:1]) + row.step[1:]
		}
	case row.finished == nil || now.Sub(*row.finished) > 10*time.Minute:
		return nil
	case slices.Contains(s.ok, row.status):
		job.Status, d.State = "done", "ok"
	case row.status == "interrupted":
		job.Status, d.State = "interrupted", "failed"
	default:
		job.Status, d.State = "failed", "failed"
	}
	job.Devices = []jobDevice{d}
	return job
}

func (a *app) readRunJob(ctx context.Context, s runSource, deviceID string, now time.Time) (*longJobView, []int, error) {
	var job *longJobView
	var row runRow
	err := a.db.QueryRow(ctx, s.newest, deviceID).Scan(&row.id, &row.status, &row.step, &row.name, &row.started, &row.finished)
	switch {
	case err == nil:
		job = s.view(row, deviceID, now)
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, err
	}
	rows, err := a.db.Query(ctx, s.past)
	if err != nil {
		return nil, nil, err
	}
	past, err := pgx.CollectRows(rows, pgx.RowTo[int])
	return job, past, err
}

// wifiJobID names one entry of a Wi-Fi run that can touch a device more than once.
func wifiJobID(parts ...any) string {
	out := make([]string, len(parts))
	for i, p := range parts {
		switch v := p.(type) {
		case string:
			out[i] = v
		case int64:
			out[i] = strconv.FormatInt(v, 10)
		}
	}
	return strings.Join(out, "/")
}

// jobResult turns a run's outcome word into a job state.
func jobResult(outcome string) string {
	switch outcome {
	case "applied", "unchanged", "undone":
		return "ok"
	case "skipped", "not_attempted":
		return "skipped"
	}
	return "failed"
}

func (a *app) startOptimizeJob(ctx context.Context, kind string, items []optimizeApplyItem) *longJob {
	devices := make([]jobDevice, len(items))
	for i, item := range items {
		name := item.DeviceName
		if name == "" {
			name = item.SSID
		}
		devices[i] = jobDevice{ID: wifiJobID(item.ID), Name: name}
	}
	job, _ := a.startLongJob(ctx, kind, "", devices)
	return job
}
