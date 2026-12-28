package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// A long job records what a long action is doing: one entry per device, with its current
// step and result. The web app reads it while it waits, and again after a reload.

type jobDevice struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	State      string     `json:"state"` // waiting, running, ok, failed, skipped
	Step       string     `json:"step,omitempty"`
	Detail     string     `json:"detail,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type longJob struct {
	a       *app
	id      string
	mu      sync.Mutex
	devices []jobDevice
}

var errJobRunning = errors.New("this is already running; wait for it to finish")

// startLongJob records a new job. Only one job of a kind and target runs at a time
// (errJobRunning). Any other storage problem returns a nil job: progress is a convenience
// and must not stop the action. Every method is safe on a nil job.
func (a *app) startLongJob(ctx context.Context, kind, target string, devices []jobDevice) (*longJob, error) {
	if a.db == nil {
		return nil, nil
	}
	ctx = context.WithoutCancel(ctx)
	for i := range devices {
		devices[i].State = "waiting"
	}
	raw, err := json.Marshal(devices)
	if err != nil {
		return nil, nil
	}
	_, _ = a.db.Exec(ctx, `DELETE FROM long_jobs WHERE started_at < NOW() - INTERVAL '90 days'`)
	var id string
	err = a.db.QueryRow(ctx, `INSERT INTO long_jobs(kind, target, devices) VALUES($1,$2,$3)
		ON CONFLICT (kind, target) WHERE status='running' DO NOTHING RETURNING id::text`, kind, target, raw).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errJobRunning
	}
	if err != nil {
		log.Printf("long job %s: %v", kind, err)
		return nil, nil
	}
	return &longJob{a: a, id: id, devices: slices.Clone(devices)}, nil
}

// step marks a device as running and names what it is doing now.
func (j *longJob) step(deviceID, step string) {
	j.update(deviceID, func(d *jobDevice, now time.Time) {
		if d.StartedAt == nil {
			d.StartedAt = &now
		}
		d.State, d.Step = "running", step
	})
}

// done records a device's result: ok, failed or skipped.
func (j *longJob) done(deviceID, state, detail string) {
	j.update(deviceID, func(d *jobDevice, now time.Time) {
		d.State, d.Step, d.Detail, d.FinishedAt = state, "", detail, &now
	})
}

func (j *longJob) update(deviceID string, change func(*jobDevice, time.Time)) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for i := range j.devices {
		if j.devices[i].ID == deviceID {
			change(&j.devices[i], time.Now().UTC())
		}
	}
	j.save("running")
}

// finish closes the job. Devices with no result yet count as failed.
func (j *longJob) finish() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	status := "done"
	now := time.Now().UTC()
	for i := range j.devices {
		d := &j.devices[i]
		if d.State == "waiting" || d.State == "running" {
			d.State, d.Step, d.FinishedAt = "failed", "", &now
		}
		if d.State == "failed" {
			status = "failed"
		}
	}
	j.save(status)
}

func (j *longJob) save(status string) {
	raw, err := json.Marshal(j.devices)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := j.a.db.Exec(ctx, `UPDATE long_jobs SET status=$2, devices=$3,
		finished_at=CASE WHEN $2='running' THEN NULL ELSE NOW() END WHERE id=$1`, j.id, status, raw); err != nil {
		log.Printf("long job update: %v", err)
	}
}

// recoverLongJobs closes jobs a restart cut off.
func (a *app) recoverLongJobs(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := a.db.Exec(ctx, `UPDATE long_jobs SET status='interrupted', finished_at=NOW() WHERE status='running'`); err != nil {
		log.Printf("long job recovery: %v", err)
	}
}

// usualTime is how long one device took in earlier successful runs: the middle 60%.
type usualTime struct {
	Runs        int `json:"runs"`
	LowSeconds  int `json:"low_seconds"`
	HighSeconds int `json:"high_seconds"`
}

const usualMinRuns = 3

func usualFrom(seconds []int) *usualTime {
	if len(seconds) < usualMinRuns {
		return nil
	}
	s := slices.Sorted(slices.Values(seconds))
	at := func(p int) int { return s[(len(s)-1)*p/100] }
	return &usualTime{Runs: len(s), LowSeconds: max(1, at(20)), HighSeconds: max(1, at(80))}
}

type longJobView struct {
	ID         string      `json:"id"`
	Status     string      `json:"status"`
	Devices    []jobDevice `json:"devices"`
	StartedAt  time.Time   `json:"started_at"`
	FinishedAt *time.Time  `json:"finished_at,omitempty"`
}

// getLongJob returns the newest job of a kind and target from the last 10 minutes (or still
// running), and the usual time per device from earlier runs.
func (a *app) getLongJob(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "view_long_jobs") {
		return
	}
	kind, target := r.URL.Query().Get("kind"), r.URL.Query().Get("target")
	if kind == "" || len(kind) > 60 || len(target) > 60 {
		writeError(w, http.StatusBadRequest, "invalid kind or target")
		return
	}
	out := struct {
		Now   time.Time    `json:"now"`
		Job   *longJobView `json:"job"`
		Usual *usualTime   `json:"usual"`
	}{Now: time.Now().UTC()}
	if source, ok := runSources[kind]; ok {
		job, past, err := a.readRunJob(r.Context(), source, target, out.Now)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read progress")
			return
		}
		out.Job, out.Usual = job, usualFrom(past)
		writeJSON(w, http.StatusOK, out)
		return
	}
	var job longJobView
	var raw []byte
	err := a.db.QueryRow(r.Context(), `SELECT id::text, status, devices, started_at, finished_at FROM long_jobs
		WHERE kind=$1 AND target=$2 AND (status='running' OR finished_at > NOW() - INTERVAL '10 minutes')
		ORDER BY started_at DESC LIMIT 1`, kind, target).Scan(&job.ID, &job.Status, &raw, &job.StartedAt, &job.FinishedAt)
	switch {
	case err == nil:
		if json.Unmarshal(raw, &job.Devices) == nil {
			out.Job = &job
		}
	case !errors.Is(err, pgx.ErrNoRows):
		writeError(w, http.StatusInternalServerError, "could not read progress")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT devices FROM long_jobs
		WHERE kind=$1 AND status<>'running' ORDER BY started_at DESC LIMIT 30`, kind)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read progress")
		return
	}
	defer rows.Close()
	var seconds []int
	for rows.Next() {
		var past []jobDevice
		if rows.Scan(&raw) != nil || json.Unmarshal(raw, &past) != nil {
			continue
		}
		for _, d := range past {
			if d.State == "ok" && d.StartedAt != nil && d.FinishedAt != nil {
				seconds = append(seconds, int(d.FinishedAt.Sub(*d.StartedAt).Round(time.Second)/time.Second))
			}
		}
	}
	out.Usual = usualFrom(seconds)
	writeJSON(w, http.StatusOK, out)
}

type jobCtxKey struct{}

// withJobStep lets code deep in an action name its step without passing the job around.
func withJobStep(ctx context.Context, j *longJob) context.Context {
	return context.WithValue(ctx, jobCtxKey{}, j)
}

// jobStep names the step a device is on; without a job in ctx it does nothing.
func jobStep(ctx context.Context, deviceID, step string) {
	j, _ := ctx.Value(jobCtxKey{}).(*longJob)
	j.step(deviceID, step)
}

func jobDone(ctx context.Context, deviceID, state, detail string) {
	j, _ := ctx.Value(jobCtxKey{}).(*longJob)
	j.done(deviceID, state, detail)
}

// jobResponse remembers how a handler answered, so its job can record the result.
type jobResponse struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (j *jobResponse) WriteHeader(code int) {
	j.status = code
	j.ResponseWriter.WriteHeader(code)
}

func (j *jobResponse) Write(b []byte) (int, error) {
	if j.status >= 400 && len(j.body) < 2048 {
		j.body = append(j.body, b...)
	}
	return j.ResponseWriter.Write(b)
}

func (j *jobResponse) Unwrap() http.ResponseWriter { return j.ResponseWriter }

// trackDevice records a one-device action that answers its own request. The returned request
// keeps the route's time limit but outlives the browser, so leaving the page does not cancel
// the work. Call end when the handler returns. ok is false when the same action is already
// running; the reply is then written.
func (a *app) trackDevice(w http.ResponseWriter, r *http.Request, kind, deviceID, name, step string) (http.ResponseWriter, *http.Request, func(), bool) {
	if name == "" && a.db != nil {
		_ = a.db.QueryRow(r.Context(), `SELECT name FROM devices WHERE id=$1`, deviceID).Scan(&name)
	}
	job, err := a.startLongJob(r.Context(), kind, deviceID, []jobDevice{{ID: deviceID, Name: name}})
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return w, r, func() {}, false
	}
	job.step(deviceID, step)
	ctx, cancel := outlivingBrowser(r.Context())
	res := &jobResponse{ResponseWriter: w}
	return res, r.WithContext(withJobStep(ctx, job)), func() {
		defer cancel()
		switch {
		case res.status >= 400:
			var reply struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(res.body, &reply)
			job.done(deviceID, "failed", reply.Error)
		case res.status != 0:
			job.done(deviceID, "ok", "")
		}
		job.finish()
	}, true
}

// outlivingBrowser keeps a request's time limit and values but not its cancellation.
func outlivingBrowser(parent context.Context) (context.Context, context.CancelFunc) {
	ctx := context.WithoutCancel(parent)
	if deadline, ok := parent.Deadline(); ok {
		return context.WithDeadline(ctx, deadline)
	}
	return ctx, func() {}
}
