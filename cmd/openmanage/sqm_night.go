package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	_ "time/tzdata" // the container may have no zoneinfo; the night window needs the user's zone
)

// SQM night tune and "Find best settings" (docs/dev/design/one-button-setup.md 7.5).
// A speed test measured while SQM is on reads the capped rate, so the real line speed is
// only known with SQM paused. A run pauses SQM, measures the line, tries a few rates below
// it, scores each by throughput and latency under load, then either keeps the best (night
// run, Auto mode only) or puts the old values back and offers the best (manual run). Any
// failure puts the old values back. Wi-Fi is never touched.

const (
	sqmNightTriggerSchedule = "schedule"
	sqmNightTriggerManual   = "manual"

	sqmNightRunning     = "running"
	sqmNightKept        = "kept"
	sqmNightUnchanged   = "unchanged"
	sqmNightSuggested   = "suggested"
	sqmNightFailed      = "failed"
	sqmNightSkipped     = "skipped" // stopped before any change: nothing to restore
	sqmNightRestoreFail = "restore_failed"
	sqmNightApplied     = "applied" // a suggestion the user accepted
	sqmNightSuperseded  = "superseded"

	sqmNightWindowHours = 3
	sqmNightMinGap      = 20 * time.Hour
	sqmNightRunLimit    = 30 * time.Minute
	// Loaded latency at most this far above idle counts as good (bufferbloat grade A/B).
	sqmNightGoodBloatMs = 15
	// A WAN that moves more than this many bytes per second is busy.
	sqmBusyFloorBytesPerSec = 250_000
	sqmNightSuggestionAge   = 24 * time.Hour
	// The speed test pulls 64 MiB; at least this much must arrive on the device's WAN port.
	sqmNightMinPathBytes = 8 << 20
)

// sqmNightFractions are the shaped rates tried, as a share of the measured line speed.
// cake guidance is a rate a little under the line rate; 95% down to 85% covers it.
var sqmNightFractions = []float64{0.95, 0.90, 0.85}

// Replaceable in tests.
var (
	sqmNightSettle   = 6 * time.Second
	sqmNightIdleWait = 20 * time.Second
)

type sqmNightCandidate struct {
	Fraction float64 `json:"fraction"`
	DownKbps int     `json:"down_kbps"`
	UpKbps   int     `json:"up_kbps"`
	DownMbps float64 `json:"down_mbps"`
	IdleMs   int     `json:"idle_ms"`
	LoadedMs int     `json:"loaded_ms"`
	BloatMs  int     `json:"bloat_ms"`
	Error    string  `json:"error,omitempty"`
}

// pickNightCandidate returns the index of the best candidate and why, or -1. Candidates
// whose loaded latency is within sqmNightGoodBloatMs of idle are good, and the fastest good
// one wins; with no good one the least laggy wins.
func pickNightCandidate(cands []sqmNightCandidate) (int, string) {
	best, bestGood := -1, false
	for i, c := range cands {
		if c.Error != "" || c.LoadedMs <= 0 || c.IdleMs <= 0 || c.DownKbps <= 0 {
			continue
		}
		good := c.BloatMs <= sqmNightGoodBloatMs
		switch {
		case best < 0:
			best, bestGood = i, good
		case good && !bestGood:
			best, bestGood = i, true
		case good && bestGood && c.DownKbps > cands[best].DownKbps:
			best = i
		case !good && !bestGood && c.BloatMs < cands[best].BloatMs:
			best = i
		}
	}
	if best < 0 {
		return -1, "No rate could be scored: the latency test did not answer."
	}
	if bestGood {
		return best, "Fastest rate that keeps lag under load low."
	}
	return best, "Every tried rate still lagged under load; this one lags least."
}

// sqmNightWindowOpen says whether now is inside the three-hour window that starts at hour
// (0-23) in the zone. An unknown zone is UTC.
func sqmNightWindowOpen(now time.Time, hour int, tz string) bool {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	h := now.In(loc).Hour()
	return (h-hour+24)%24 < sqmNightWindowHours
}

func validNightZone(tz string) bool {
	if tz == "" || len(tz) > 64 || strings.ContainsAny(tz, " \\") {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

// sqmNightOps is what a run does to the device and the line, so tests use a fake.
type sqmNightOps interface {
	SetQueue(ctx context.Context, enabled bool, downKbps, upKbps int) error
	// Measure runs one speed test. unshaped is true for the paused baseline.
	Measure(ctx context.Context, unshaped bool) (speedTestResult, error)
	// ReadBack reads the live queue rates after a change.
	ReadBack(ctx context.Context) (enabled bool, downKbps, upKbps int, err error)
	// CPU reads the device's live load and its shaping ceiling. A read error is not a veto.
	CPU(ctx context.Context) (sqmCPUState, error)
}

// sqmCPUState is the device CPU as a night run needs it: the 1-minute load per core and the
// shaping ceiling for this CPU family (0 when unknown).
type sqmCPUState struct {
	LoadPerCore float64
	CeilingKbps int
}

const (
	// A device already above this load per core has no room for cake: do not start a run.
	sqmNightMaxStartLoad = 0.7
	// After the new rate is on, a load per core above this means the CPU cannot keep up.
	sqmNightMaxAppliedLoad = 0.9
	// Baseline probes; the median is the line speed. One slow or lucky probe must not set rates.
	sqmNightBaselineProbes = 3
	// The recheck after applying reverts when the shaped download falls under this share of
	// the tested rate's result, or the lag under load is this much worse than when it was tested.
	sqmNightRecheckMinShare = 0.8
	sqmNightRecheckBloatMs  = 25
	// A host this far away (idle round trip) reads a single line low, so its numbers must
	// not lower a rate on their own.
	sqmNightFarHostMs = 120
	// A baseline under this share of the plan speed from the ISP means the test, not the line,
	// is probably the problem. Above the plan speed is capped at the plan (plus overhead slack).
	sqmNightMinPlanShare = 0.7
	sqmNightPlanSlack    = 1.05
)

// sqmNightOpts are per-device facts a run uses besides the device itself.
type sqmNightOpts struct {
	// PlanDownKbps / PlanUpKbps are the speeds the ISP sells (0 = not set).
	PlanDownKbps, PlanUpKbps int
}

// errSQMNightUnverified means the path check could not run, so the run stops rather than
// trusting numbers it cannot place.
var errSQMNightUnverified = errors.New("could not confirm that the speed test passes through this device (its internet port counter could not be read)")

// errSQMNightPath means the speed test did not go through the device being tuned (the app
// host sits elsewhere on the network), so its numbers say nothing about this device's line.
var errSQMNightPath = errors.New("the speed test did not pass through this device: the OpenManage host must be behind the device being tuned")

type sqmNightOutcome struct {
	Status                   string
	Note                     string
	BaseDownMbps, BaseUpMbps float64
	BaseBloatMs              int
	Candidates               []sqmNightCandidate
	ChosenDown, ChosenUp     int
}

func nightPause(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// runSQMNight is the whole run. keep=true applies the winner; keep=false puts the old
// values back and only reports the winner. Every error path puts the old values back.
func runSQMNight(ctx context.Context, ops sqmNightOps, priorDown, priorUp int, keep bool, opts sqmNightOpts) sqmNightOutcome {
	out := sqmNightOutcome{}
	restore := func() bool {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
		defer cancel()
		return ops.SetQueue(rctx, true, priorDown, priorUp) == nil
	}
	fail := func(note string) sqmNightOutcome {
		if restore() {
			out.Status, out.Note = sqmNightFailed, note+" Your old SQM settings are back."
		} else {
			out.Status, out.Note = sqmNightRestoreFail, note+" Could not put the old SQM settings back: check smart queue on the device."
		}
		return out
	}
	if priorDown <= 0 || priorUp <= 0 {
		out.Status, out.Note = sqmNightFailed, "Smart queue has no rates set yet."
		return out
	}
	// CPU check before anything changes: a device that is already busy, or whose CPU cannot
	// shape this fast, gets no new queue rates. Cannot read it: carry on (the offer already
	// checked the CPU family) but do not trust a ceiling we do not have.
	cpuState, cpuErr := ops.CPU(ctx)
	if cpuErr == nil && cpuState.LoadPerCore > sqmNightMaxStartLoad {
		out.Status, out.Note = sqmNightSkipped, "The device CPU is busy right now, so no new rates were tried. Nothing was changed."
		return out
	}
	if err := ops.SetQueue(ctx, false, priorDown, priorUp); err != nil {
		return fail("Could not pause smart queue: " + err.Error() + ".")
	}
	nightPause(ctx, sqmNightSettle)
	// Several probes; the median is the line speed. A single surviving sample never
	// auto-lowers the rate without explicit confirmation.
	var base speedTestResult
	var lastErr error
	var good []speedTestResult
	for i := 0; i < sqmNightBaselineProbes; i++ {
		if ctx.Err() != nil {
			break
		}
		res, err := ops.Measure(ctx, true)
		if err != nil {
			lastErr = err
			if errors.Is(err, errSQMNightPath) || errors.Is(err, errSQMNightBusyLine) || errors.Is(err, errSQMNightUnverified) {
				break // a wrong path or a busy line will not fix itself in a minute
			}
			continue
		}
		if res.DownMbps > 0 {
			good = append(good, res)
		}
	}
	goodBase := len(good)
	base = medianProbe(good)
	if base.DownMbps <= 0 {
		note := "The speed test did not finish while smart queue was paused."
		if errors.Is(lastErr, errSQMNightPath) || errors.Is(lastErr, errSQMNightBusyLine) || errors.Is(lastErr, errSQMNightUnverified) {
			note = upperFirst(lastErr.Error()) + "."
		} else if lastErr != nil {
			note = "The speed test did not finish while smart queue was paused (" + lastErr.Error() + ")."
		}
		return fail(note)
	}
	// The ISP plan is a sanity check on the test: a reading above it is capped (no rate above
	// what is sold), a reading far below it is not trusted to lower anything on its own.
	unreliable := ""
	if opts.PlanDownKbps > 0 {
		plan := float64(opts.PlanDownKbps) / 1000
		if base.DownMbps > plan*sqmNightPlanSlack {
			base.DownMbps = plan * sqmNightPlanSlack
		} else if base.DownMbps < plan*sqmNightMinPlanShare {
			unreliable = "The speed test read far below the speed your ISP plan lists, so the test may be the problem."
		}
	}
	if opts.PlanUpKbps > 0 && base.UpMbps > float64(opts.PlanUpKbps)/1000*sqmNightPlanSlack {
		base.UpMbps = float64(opts.PlanUpKbps) / 1000 * sqmNightPlanSlack
	}
	if unreliable == "" && base.IdleMs > sqmNightFarHostMs {
		unreliable = "The speed test host is far away (" + strconv.Itoa(base.IdleMs) + " ms), which reads a line low."
	}
	out.BaseDownMbps, out.BaseUpMbps = base.DownMbps, base.UpMbps
	if base.LoadedMs > 0 && base.IdleMs > 0 {
		out.BaseBloatMs = base.LoadedMs - base.IdleMs
	}
	for _, f := range sqmNightFractions {
		if ctx.Err() != nil {
			return fail("The run was cancelled.")
		}
		c := sqmNightCandidate{Fraction: f, DownKbps: int(math.Round(base.DownMbps * 1000 * f))}
		if base.UpMbps > 0 {
			c.UpKbps = int(math.Round(base.UpMbps * 1000 * f))
		} else {
			c.UpKbps = int(float64(priorUp) * float64(c.DownKbps) / float64(priorDown))
		}
		if c.UpKbps < 64 {
			c.UpKbps = 64
		}
		if cpuErr == nil && cpuState.CeilingKbps > 0 && c.DownKbps > cpuState.CeilingKbps {
			c.Error = "above what this CPU can shape"
			out.Candidates = append(out.Candidates, c)
			continue
		}
		if err := ops.SetQueue(ctx, true, c.DownKbps, c.UpKbps); err != nil {
			c.Error = err.Error()
			out.Candidates = append(out.Candidates, c)
			return fail("Could not try a rate: " + err.Error() + ".")
		}
		nightPause(ctx, sqmNightSettle)
		res, err := ops.Measure(ctx, false)
		if err != nil {
			c.Error = err.Error()
		} else {
			c.DownMbps, c.IdleMs, c.LoadedMs = res.DownMbps, res.IdleMs, res.LoadedMs
			if res.LoadedMs > 0 && res.IdleMs > 0 {
				c.BloatMs = res.LoadedMs - res.IdleMs
			}
		}
		out.Candidates = append(out.Candidates, c)
	}
	idx, why := pickNightCandidate(out.Candidates)
	if idx < 0 {
		return fail(why)
	}
	win := out.Candidates[idx]
	out.ChosenDown, out.ChosenUp = win.DownKbps, win.UpKbps
	if keep && win.DownKbps < priorDown {
		// Never auto-lower on a single baseline sample or below 50% of the prior rate;
		// restore the old settings and ask the owner to confirm instead.
		if goodBase < 2 {
			if !restore() {
				out.Status, out.Note = sqmNightRestoreFail, "Only one baseline speed test succeeded, so the lower rate was not kept automatically, and the old settings could not be restored: check smart queue on the device."
				return out
			}
			out.Status = sqmNightSuggested
			out.Note = "Only one baseline speed test succeeded, so the lower rate was not applied automatically. Your old settings are back until you confirm."
			return out
		}
		if unreliable != "" {
			if !restore() {
				out.Status, out.Note = sqmNightRestoreFail, unreliable+" The lower rate was not kept, and the old settings could not be restored: check smart queue on the device."
				return out
			}
			out.Status = sqmNightSuggested
			out.Note = unreliable + " The lower rate was not applied automatically. Your old settings are back until you confirm."
			return out
		}
		if sqmRateBelowHalfUnshaped(win.DownKbps, priorDown) {
			if !restore() {
				out.Status, out.Note = sqmNightRestoreFail, "The tested rate is below half of your current rate, so it was not kept automatically, and the old settings could not be restored: check smart queue on the device."
				return out
			}
			out.Status = sqmNightSuggested
			out.Note = "The tested rate is below half of your current rate, so it was not applied automatically. Your old settings are back until you confirm."
			return out
		}
	}
	if !keep {
		if !restore() {
			out.Status, out.Note = sqmNightRestoreFail, "Could not put the old SQM settings back: check smart queue on the device."
			return out
		}
		out.Status = sqmNightSuggested
		out.Note = why + " Your old settings are back until you apply this."
		return out
	}
	if idx != len(out.Candidates)-1 {
		if err := ops.SetQueue(ctx, true, win.DownKbps, win.UpKbps); err != nil {
			return fail("Could not set the best rate: " + err.Error() + ".")
		}
	}
	on, down, up, err := ops.ReadBack(ctx)
	if err != nil || !on || down != win.DownKbps || up != win.UpKbps {
		return fail("The device did not keep the new rate.")
	}
	same := within(priorDown, win.DownKbps, 0.02) && within(priorUp, win.UpKbps, 0.02)
	if !same {
		if note := recheckApplied(ctx, ops, win); note != "" {
			return fail(note)
		}
	}
	if same {
		out.Status, out.Note = sqmNightUnchanged, "Your rate was already about the best. "+why
		return out
	}
	out.Status, out.Note = sqmNightKept, why
	return out
}

// medianProbe returns the middle probe by download speed (the lower middle for an even
// count, so rates are never set from the faster half). It returns the zero value for none.
func medianProbe(rs []speedTestResult) speedTestResult {
	if len(rs) == 0 {
		return speedTestResult{}
	}
	s := append([]speedTestResult(nil), rs...)
	sort.Slice(s, func(i, j int) bool { return s[i].DownMbps < s[j].DownMbps })
	return s[(len(s)-1)/2]
}

// recheckApplied is the admin's last look after a rate change: wait, test again with the new
// rates on, read the CPU. It returns a reason to revert, or "" when the rate holds. A busy
// line or an unreadable device is inconclusive, not a reason: the rate was already tested.
func recheckApplied(ctx context.Context, ops sqmNightOps, win sqmNightCandidate) string {
	nightPause(ctx, sqmNightSettle)
	res, err := ops.Measure(ctx, false)
	if err == nil && res.DownMbps > 0 {
		if win.DownMbps > 0 && res.DownMbps < win.DownMbps*sqmNightRecheckMinShare {
			return "After the change the line was slower than in the test, so the old rates were put back."
		}
		if res.LoadedMs > 0 && res.IdleMs > 0 && res.LoadedMs-res.IdleMs > win.BloatMs+sqmNightRecheckBloatMs {
			return "After the change the connection lagged more under load than in the test, so the old rates were put back."
		}
	}
	if c, cerr := ops.CPU(ctx); cerr == nil && c.LoadPerCore > sqmNightMaxAppliedLoad {
		return "With the new rates the device CPU is overloaded, so the old rates were put back."
	}
	return ""
}

// validPlanKbps accepts 0 (not set) or 1 Mbit/s to 100 Gbit/s.
func validPlanKbps(k int) bool { return k == 0 || (k >= 1000 && k <= 100_000_000) }

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func within(a, b int, frac float64) bool {
	if a <= 0 {
		return false
	}
	return math.Abs(float64(a-b)) <= float64(a)*frac
}

// ---- device ops ----

type deviceNightOps struct {
	a        *app
	deviceID string
	userID   string
}

func (o deviceNightOps) SetQueue(ctx context.Context, enabled bool, downKbps, upKbps int) error {
	status, detail, err := o.a.setSQMQueue(ctx, o.deviceID, o.userID, configNightBatchSetting, &enabled, downKbps, upKbps)
	if err != nil {
		return err
	}
	if status != "applied" {
		return errors.New(plainBatchDetail(status, detail))
	}
	return nil
}

func plainBatchDetail(status, detail string) string {
	if detail == "" {
		return "the change was " + status
	}
	if len(detail) > 160 {
		detail = detail[:160]
	}
	return detail
}

var errSQMNightBusyLine = errors.New("the internet line is busy: other devices are using it, so the speed test would read low and lag them")

// sqmBusyLimit is the received rate above which the line counts as busy: 2 Mbit/s (a few
// cameras or IoT devices must not stop every run) or 3% of the best known line speed,
// whichever is more. A fast line tolerates more background use than a slow one. An expert can
// set the limit per device (busy_limit_kbps); 0 means automatic.
func (a *app) sqmBusyLimit(ctx context.Context, deviceID string) float64 {
	var custom int
	if err := a.db.QueryRow(ctx, `SELECT busy_limit_kbps FROM sqm_tuner_settings WHERE device_id=$1`, deviceID).Scan(&custom); err == nil && custom > 0 {
		return float64(custom) * 1000 / 8 // expert setting wins
	}
	limit := float64(sqmBusyFloorBytesPerSec)
	if hist, err := a.loadSpeedHistory(ctx, deviceID); err == nil {
		if k := bestMeasuredKbps(hist, nil); k > 0 {
			if v := float64(k) * 1000 / 8 * 0.03; v > limit {
				limit = v
			}
		}
	}
	return limit
}

// sqmBusySample is how long the line is watched before a test.
const sqmBusySample = 3 * time.Second

// wanRate is the received bytes per second on the WAN port over sqmBusySample. ok is false
// when the counter cannot be read, so the caller decides whether to go on.
func (a *app) wanRate(ctx context.Context, deviceID string) (rate float64, ok bool) {
	iface, before, err := a.nightWANCounter(ctx, deviceID)
	if err != nil {
		return 0, false
	}
	nightPause(ctx, sqmBusySample)
	after, err := a.ifaceRxBytes(ctx, deviceID, iface)
	if err != nil || after < before {
		return 0, false
	}
	return float64(after-before) / sqmBusySample.Seconds(), true
}

func (o deviceNightOps) Measure(ctx context.Context, unshaped bool) (speedTestResult, error) {
	mctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	// A test while other devices use the line reads low and lags them: stop the run.
	if rate, ok := o.a.wanRate(ctx, o.deviceID); ok && rate > o.a.sqmBusyLimit(ctx, o.deviceID) {
		return speedTestResult{}, errSQMNightBusyLine
	}
	// The test runs on the device itself, so its traffic crosses the device's WAN port by
	// construction. Only the app-host fallback (device without uclient-fetch) needs the
	// path check. Fail closed: a counter that cannot be read or an interface that does not
	// exist is not proof, and a wrong path would set rates from another line's speed.
	iface, before, err := o.a.nightWANCounter(ctx, o.deviceID)
	if err != nil {
		return speedTestResult{}, errSQMNightUnverified
	}
	res, viaRouter, err := sqmSpeedTest(mctx, o.a, o.deviceID, false)
	if err != nil {
		return res, err
	}
	if !viaRouter {
		after, aerr := o.a.ifaceRxBytes(ctx, o.deviceID, iface)
		if aerr != nil {
			return speedTestResult{}, errSQMNightUnverified
		}
		if after-before < sqmNightMinPathBytes {
			return speedTestResult{}, errSQMNightPath
		}
	}
	if unshaped {
		// Only the paused baseline is the line speed; shaped probes stay in the run record.
		o.a.storeSpeedHistory(ctx, o.deviceID, res)
		o.a.storeSpeedLatest(ctx, o.deviceID, res)
	}
	return res, nil
}

func (o deviceNightOps) CPU(ctx context.Context) (sqmCPUState, error) {
	p, err := o.a.probeSQM(ctx, o.deviceID)
	if err != nil {
		return sqmCPUState{}, err
	}
	if p.CPU.Cores <= 0 || p.Load1 < 0 {
		return sqmCPUState{}, errors.New("load not readable")
	}
	st := sqmCPUState{LoadPerCore: p.Load1 / float64(p.CPU.Cores)}
	st.CeilingKbps, _ = sqmCPUCeiling(p.CPU)
	return st, nil
}

func (o deviceNightOps) ReadBack(ctx context.Context) (bool, int, int, error) {
	_, cfg, err := readDeviceUCIExport(ctx, o.a, o.deviceID)
	if err != nil {
		return false, 0, 0, err
	}
	down, up := currentSQMRates(cfg)
	return down > 0, down, up, nil
}

// ---- store ----

type sqmNightRun struct {
	ID             int64               `json:"id"`
	Trigger        string              `json:"trigger"`
	Status         string              `json:"status"`
	StartedAt      time.Time           `json:"started_at"`
	FinishedAt     *time.Time          `json:"finished_at"`
	PriorDownKbps  int                 `json:"prior_down_kbps"`
	PriorUpKbps    int                 `json:"prior_up_kbps"`
	BaseDownMbps   float64             `json:"base_down_mbps"`
	BaseUpMbps     float64             `json:"base_up_mbps"`
	BaseBloatMs    int                 `json:"base_bloat_ms"`
	ChosenDownKbps int                 `json:"chosen_down_kbps"`
	ChosenUpKbps   int                 `json:"chosen_up_kbps"`
	Candidates     []sqmNightCandidate `json:"candidates"`
	Note           string              `json:"note"`
}

const sqmNightCols = `id,trigger,status,started_at,finished_at,prior_down_kbps,prior_up_kbps,
	base_down_mbps::float8,base_up_mbps::float8,base_bloat_ms,chosen_down_kbps,chosen_up_kbps,candidates,note`

func scanSQMNightRun(row pgx.Row) (sqmNightRun, error) {
	var r sqmNightRun
	var cands []byte
	err := row.Scan(&r.ID, &r.Trigger, &r.Status, &r.StartedAt, &r.FinishedAt, &r.PriorDownKbps, &r.PriorUpKbps,
		&r.BaseDownMbps, &r.BaseUpMbps, &r.BaseBloatMs, &r.ChosenDownKbps, &r.ChosenUpKbps, &cands, &r.Note)
	if err != nil {
		return r, err
	}
	r.Candidates = []sqmNightCandidate{}
	_ = json.Unmarshal(cands, &r.Candidates)
	return r, nil
}

func (a *app) loadSQMNightRuns(ctx context.Context, deviceID string, limit int) ([]sqmNightRun, error) {
	rows, err := a.db.Query(ctx, `SELECT `+sqmNightCols+` FROM sqm_night_runs WHERE device_id=$1
		ORDER BY started_at DESC, id DESC LIMIT $2`, deviceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sqmNightRun{}
	for rows.Next() {
		r, err := scanSQMNightRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// sqmNightActive tracks runs of this process; a "running" row not listed here is an orphan
// from a restart and gets its old values put back.
var sqmNightActive sync.Map

func (a *app) finishSQMNightRun(deviceID string, id int64, o sqmNightOutcome) {
	cands, _ := json.Marshal(o.Candidates)
	if o.Candidates == nil {
		cands = []byte("[]")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(context.Background()), 10*time.Second)
	defer cancel()
	_, _ = a.db.Exec(ctx, `UPDATE sqm_night_runs SET status=$2,finished_at=NOW(),base_down_mbps=$3,base_up_mbps=$4,
		base_bloat_ms=$5,chosen_down_kbps=$6,chosen_up_kbps=$7,candidates=$8,note=$9 WHERE id=$1`,
		id, o.Status, o.BaseDownMbps, o.BaseUpMbps, o.BaseBloatMs, o.ChosenDown, o.ChosenUp, cands, o.Note)
	if o.Status == sqmNightSuggested {
		// An older unapplied suggestion is replaced by this one.
		_, _ = a.db.Exec(ctx, `UPDATE sqm_night_runs SET status=$3 WHERE device_id=$1 AND status=$4 AND id<>$2`,
			deviceID, id, sqmNightSuperseded, sqmNightSuggested)
	}
	if o.Status == sqmNightKept || o.Status == sqmNightFailed || o.Status == sqmNightRestoreFail || o.Status == sqmNightUnchanged {
		_, _ = a.db.Exec(ctx, `UPDATE sqm_night_runs SET status=$3 WHERE device_id=$1 AND status=$4 AND id<>$2`,
			deviceID, id, sqmNightSuperseded, sqmNightSuggested)
	}
	if tx, err := a.db.Begin(ctx); err == nil {
		defer tx.Rollback(ctx)
		if insertAuditEvent(ctx, tx, "", "device.sqm.night_run", "device", deviceID,
			map[string]any{"run_id": id, "status": o.Status, "chosen_down_kbps": o.ChosenDown, "chosen_up_kbps": o.ChosenUp}) == nil {
			_ = tx.Commit(ctx)
		}
	}
}

var (
	errSQMNightBusy    = errors.New("another change or test is running on this device; try again in a few minutes")
	errSQMNightRunning = errors.New("a smart queue test is already running on this device")
)

// startSQMNight checks the device, records the run and runs it in the background. It
// returns the run id. A scheduled run also needs an idle line and a non-metered one.
func (a *app) startSQMNight(ctx context.Context, deviceID, userID, trigger string) (int64, error) {
	if _, running := sqmNightActive.Load(deviceID); running {
		return 0, errSQMNightRunning
	}
	if a.scheduledJobBusy(ctx, deviceID) {
		return 0, errSQMNightBusy
	}
	if status, msg := a.readSQMLive(ctx, deviceID); status != 0 {
		return 0, errors.New(msg)
	}
	state, err := a.loadSQMState(ctx, deviceID)
	if err != nil {
		return 0, errors.New("could not read the SQM state")
	}
	if !state.Installed || state.CurrentDownKbps <= 0 || state.CurrentUpKbps <= 0 {
		return 0, errors.New("smart queue is not on for this device, turn it on first")
	}
	if trigger == sqmNightTriggerSchedule {
		if state.Speed != nil && state.Speed.Metered {
			return 0, errors.New("metered line")
		}
		if !a.nightWANIdle(ctx, deviceID) {
			return 0, errors.New("the line is busy")
		}
	}
	if _, loaded := sqmNightActive.LoadOrStore(deviceID, true); loaded {
		return 0, errSQMNightRunning
	}
	var id int64
	err = a.db.QueryRow(ctx, `INSERT INTO sqm_night_runs(device_id,trigger,status,prior_down_kbps,prior_up_kbps,started_by)
		VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::uuid) RETURNING id`,
		deviceID, trigger, sqmNightRunning, state.CurrentDownKbps, state.CurrentUpKbps, userID).Scan(&id)
	if err != nil {
		sqmNightActive.Delete(deviceID)
		return 0, errors.New("could not record the run")
	}
	keep := trigger == sqmNightTriggerSchedule
	set, _, _ := a.loadSQMNightSettings(ctx, deviceID)
	opts := sqmNightOpts{PlanDownKbps: set.PlanDownKbps, PlanUpKbps: set.PlanUpKbps}
	go func() {
		defer sqmNightActive.Delete(deviceID)
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sqmNightRunLimit)
		defer cancel()
		ops := deviceNightOps{a: a, deviceID: deviceID, userID: userID}
		o := runSQMNight(rctx, ops, state.CurrentDownKbps, state.CurrentUpKbps, keep, opts)
		a.finishSQMNightRun(deviceID, id, o)
		// Refresh the store so the card shows the live rates the run left.
		_, _ = a.readSQMLive(context.WithoutCancel(ctx), deviceID)
	}()
	return id, nil
}

// nightWANIdle compares two live tc samples. Without tc counters it cannot tell and the
// off-peak window alone decides.
func (a *app) nightWANIdle(ctx context.Context, deviceID string) bool {
	p1, err := a.probeSQM(ctx, deviceID)
	if err != nil || !p1.Stats.Known {
		return err == nil
	}
	nightPause(ctx, sqmNightIdleWait)
	p2, err := a.probeSQM(ctx, deviceID)
	if err != nil || !p2.Stats.Known {
		return false
	}
	perSec := float64(p2.Stats.SentBytes-p1.Stats.SentBytes) / sqmNightIdleWait.Seconds()
	return perSec < a.sqmBusyLimit(ctx, deviceID)
}

// recoverOrphanNightRuns puts the old values back for runs the app lost (restart mid-run).
func (a *app) recoverOrphanNightRuns(ctx context.Context) {
	rows, err := a.db.Query(ctx, `SELECT id,device_id::text,prior_down_kbps,prior_up_kbps,COALESCE(started_by::text,'')
		FROM sqm_night_runs WHERE status=$1`, sqmNightRunning)
	if err != nil {
		return
	}
	type orphan struct {
		id        int64
		dev, user string
		down, up  int
	}
	var list []orphan
	for rows.Next() {
		var o orphan
		if rows.Scan(&o.id, &o.dev, &o.down, &o.up, &o.user) == nil {
			if _, active := sqmNightActive.Load(o.dev); !active {
				list = append(list, o)
			}
		}
	}
	rows.Close()
	for _, o := range list {
		ops := deviceNightOps{a: a, deviceID: o.dev, userID: o.user}
		out := sqmNightOutcome{Status: sqmNightFailed, Note: "OpenManage restarted during the run. Your old SQM settings are back."}
		if err := ops.SetQueue(ctx, true, o.down, o.up); err != nil {
			out.Status, out.Note = sqmNightRestoreFail, "OpenManage restarted during the run and could not put the old SQM settings back: check smart queue on the device."
		}
		a.finishSQMNightRun(o.dev, o.id, out)
	}
}

// runDueSQMNight starts the opt-in night runs whose window is open. Auto mode only.
func (a *app) runDueSQMNight(ctx context.Context) {
	if !sqmUnlocked {
		return
	}
	a.recoverOrphanNightRuns(ctx)
	rows, err := a.db.Query(ctx, `SELECT s.device_id::text,s.night_hour,s.night_tz,s.night_by::text,s.night_hour_auto,
		COALESCE((SELECT MAX(r.started_at) FROM sqm_night_runs r WHERE r.device_id=s.device_id AND r.trigger=$1),'epoch'::timestamptz)
		FROM sqm_tuner_settings s WHERE s.night_tune AND s.mode='auto' AND s.night_by IS NOT NULL`, sqmNightTriggerSchedule)
	if err != nil {
		return
	}
	type due struct {
		id, tz, user string
		hour         int
		auto         bool
		last         time.Time
	}
	var list []due
	for rows.Next() {
		var d due
		if rows.Scan(&d.id, &d.hour, &d.tz, &d.user, &d.auto, &d.last) == nil {
			list = append(list, d)
		}
	}
	rows.Close()
	now := time.Now()
	for _, d := range list {
		if now.Sub(d.last) < sqmNightMinGap {
			continue
		}
		hour := d.hour
		if d.auto {
			hour = effectiveNightHour(d.hour, true, a.learnQuiet(ctx, d.id, d.tz))
		}
		if !sqmNightWindowOpen(now, hour, d.tz) {
			continue
		}
		if _, err := a.startSQMNight(ctx, d.id, d.user, sqmNightTriggerSchedule); err != nil {
			continue
		}
	}
}

// ---- HTTP ----

type sqmNightSettings struct {
	NightTune     bool   `json:"night_tune"`
	NightHour     int    `json:"night_hour"`
	NightTZ       string `json:"night_tz"`
	NightHourAuto bool   `json:"night_hour_auto"`
	BusyLimitKbps int    `json:"busy_limit_kbps"` // 0 = automatic
	// Speeds the ISP sells, kbit/s; 0 = not set. A sanity check for the speed test.
	PlanDownKbps int `json:"plan_down_kbps"`
	PlanUpKbps   int `json:"plan_up_kbps"`
}

func (a *app) loadSQMNightSettings(ctx context.Context, deviceID string) (sqmNightSettings, string, error) {
	out := sqmNightSettings{NightHour: 3, NightTZ: "UTC", NightHourAuto: true}
	mode := sqmTunerAsk
	err := a.db.QueryRow(ctx, `SELECT night_tune,night_hour,night_tz,night_hour_auto,busy_limit_kbps,plan_down_kbps,plan_up_kbps,mode FROM sqm_tuner_settings WHERE device_id=$1`, deviceID).
		Scan(&out.NightTune, &out.NightHour, &out.NightTZ, &out.NightHourAuto, &out.BusyLimitKbps, &out.PlanDownKbps, &out.PlanUpKbps, &mode)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, mode, err
	}
	return out, mode, nil
}

func (a *app) getSQMNight(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_sqm_night") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	set, mode, err := a.loadSQMNightSettings(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the night tune settings")
		return
	}
	runs, err := a.loadSQMNightRuns(r.Context(), deviceID, 10)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the run history")
		return
	}
	_, running := sqmNightActive.Load(deviceID)
	var suggestion *sqmNightRun
	if len(runs) > 0 && runs[0].Status == sqmNightSuggested && time.Since(runs[0].StartedAt) < sqmNightSuggestionAge {
		suggestion = &runs[0]
	}
	learned := a.learnQuiet(r.Context(), deviceID, set.NightTZ)
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": set, "mode": mode, "running": running, "runs": runs, "suggestion": suggestion,
		"quiet":           learned,
		"effective_hour":  effectiveNightHour(set.NightHour, set.NightHourAuto, learned),
		"busy_limit_kbps": int(a.sqmBusyLimit(r.Context(), deviceID) * 8 / 1000),
	})
}

func (a *app) putSQMNight(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_sqm_night") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		NightTune             bool   `json:"night_tune"`
		NightHour             int    `json:"night_hour"`
		NightTZ               string `json:"night_tz"`
		NightHourAuto         *bool  `json:"night_hour_auto"`
		BusyLimitKbps         *int   `json:"busy_limit_kbps"`
		PlanDownKbps          *int   `json:"plan_down_kbps"`
		PlanUpKbps            *int   `json:"plan_up_kbps"`
		AcknowledgeDisconnect bool   `json:"acknowledge_disconnect"`
	}
	if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid night tune settings")
		return
	}
	if in.NightHour < 0 || in.NightHour > 23 || !validNightZone(in.NightTZ) {
		writeError(w, http.StatusBadRequest, "pick an hour from 0 to 23 and a valid time zone")
		return
	}
	prev, mode, err := a.loadSQMNightSettings(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the night tune settings")
		return
	}
	auto, limit := prev.NightHourAuto, prev.BusyLimitKbps
	if in.NightHourAuto != nil {
		auto = *in.NightHourAuto
	}
	if in.BusyLimitKbps != nil {
		limit = *in.BusyLimitKbps
	}
	planDown, planUp := prev.PlanDownKbps, prev.PlanUpKbps
	if in.PlanDownKbps != nil {
		planDown = *in.PlanDownKbps
	}
	if in.PlanUpKbps != nil {
		planUp = *in.PlanUpKbps
	}
	if !validPlanKbps(planDown) || !validPlanKbps(planUp) {
		writeError(w, http.StatusBadRequest, "the plan speed must be between 1 and 100000 Mbit/s, or empty")
		return
	}
	if limit != 0 && (limit < 100 || limit > 1_000_000) {
		writeError(w, http.StatusBadRequest, "the busy limit must be between 0.1 and 1000 Mbit/s, or automatic")
		return
	}
	if in.NightTune && mode != sqmTunerAuto {
		writeError(w, http.StatusConflict, "turn Auto on first: the night run changes the rate on its own")
		return
	}
	if in.NightTune && !prev.NightTune && !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: each night run pauses SQM and the internet pauses for a few seconds several times")
		return
	}
	user := currentUser(r)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the night tune settings")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `INSERT INTO sqm_tuner_settings(device_id,night_tune,night_hour,night_tz,night_hour_auto,busy_limit_kbps,plan_down_kbps,plan_up_kbps,night_by,updated_by,updated_at)
		VALUES($1,$2,$3,$4,$5,$6,$8,$9,$7,$7,NOW()) ON CONFLICT (device_id) DO UPDATE SET night_tune=EXCLUDED.night_tune,
		night_hour=EXCLUDED.night_hour, night_tz=EXCLUDED.night_tz, night_hour_auto=EXCLUDED.night_hour_auto,
		busy_limit_kbps=EXCLUDED.busy_limit_kbps, plan_down_kbps=EXCLUDED.plan_down_kbps,
		plan_up_kbps=EXCLUDED.plan_up_kbps, night_by=EXCLUDED.night_by,
		updated_by=EXCLUDED.updated_by, updated_at=NOW()`,
		deviceID, in.NightTune, in.NightHour, in.NightTZ, auto, limit, user.ID, planDown, planUp); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the night tune settings")
		return
	}
	if err = insertAuditEvent(r.Context(), tx, user.ID, "device.sqm.night_settings", "device", deviceID,
		map[string]any{"night_tune": in.NightTune, "night_hour": in.NightHour, "night_tz": in.NightTZ,
			"night_hour_auto": auto, "busy_limit_kbps": limit, "plan_down_kbps": planDown, "plan_up_kbps": planUp}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the night tune settings")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the night tune settings")
		return
	}
	writeJSON(w, http.StatusOK, sqmNightSettings{NightTune: in.NightTune, NightHour: in.NightHour, NightTZ: in.NightTZ,
		NightHourAuto: auto, BusyLimitKbps: limit, PlanDownKbps: planDown, PlanUpKbps: planUp})
}

// runSQMNightNow is "Find best settings": the same run, any time, that only suggests.
func (a *app) runSQMNightNow(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "run_sqm_night") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		AcknowledgeDisconnect bool `json:"acknowledge_disconnect"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: the test pauses smart queue and the internet pauses for a few seconds several times")
		return
	}
	id, err := a.startSQMNight(r.Context(), deviceID, currentUser(r).ID, sqmNightTriggerManual)
	if err != nil {
		writeError(w, http.StatusConflict, upperFirst(err.Error()))
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run_id": id, "running": true})
}

// applySQMNightSuggestion sets the rates a manual run suggested, if nothing changed since.
func (a *app) applySQMNightSuggestion(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_sqm_night") {
		return
	}
	deviceID := strings.ToLower(r.PathValue("id"))
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		RunID                 int64 `json:"run_id"`
		AcknowledgeDisconnect bool  `json:"acknowledge_disconnect"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil || in.RunID <= 0 {
		writeError(w, http.StatusBadRequest, "a run is required")
		return
	}
	if !in.AcknowledgeDisconnect {
		writeError(w, http.StatusBadRequest, "tick the confirmation: applying SQM restarts the shaper and the internet pauses for a few seconds")
		return
	}
	run, err := scanSQMNightRun(a.db.QueryRow(r.Context(), `SELECT `+sqmNightCols+` FROM sqm_night_runs WHERE id=$1 AND device_id=$2`, in.RunID, deviceID))
	if err != nil {
		writeError(w, http.StatusNotFound, "that test result was not found")
		return
	}
	if run.Status != sqmNightSuggested || time.Since(run.StartedAt) > sqmNightSuggestionAge || run.ChosenDownKbps <= 0 {
		writeError(w, http.StatusConflict, "that suggestion is no longer current: run the test again")
		return
	}
	if _, running := sqmNightActive.Load(deviceID); running || a.scheduledJobBusy(r.Context(), deviceID) {
		writeError(w, http.StatusConflict, errSQMNightBusy.Error())
		return
	}
	_, cfg, err := readDeviceUCIExport(r.Context(), a, deviceID)
	if err != nil {
		status, msg := settingsReadError(err)
		writeError(w, status, msg)
		return
	}
	down, up := currentSQMRates(cfg)
	if down != run.PriorDownKbps || up != run.PriorUpKbps {
		writeError(w, http.StatusConflict, "the SQM rates changed since the test: run it again")
		return
	}
	on := true
	status, detail, err := a.setSQMQueue(r.Context(), deviceID, currentUser(r).ID, configBatchSetting, &on, run.ChosenDownKbps, run.ChosenUpKbps)
	if err != nil {
		writeError(w, http.StatusConflict, upperFirst(err.Error()))
		return
	}
	if status == "applied" {
		_, _ = a.db.Exec(r.Context(), `UPDATE sqm_night_runs SET status=$2 WHERE id=$1`, run.ID, sqmNightApplied)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "detail": detail,
		"down_kbps": run.ChosenDownKbps, "up_kbps": run.ChosenUpKbps, "previous_down_kbps": down, "previous_up_kbps": up})
}

// sqmIfaceBytesOperation reads the received-byte counter of every interface. It is fixed
// and takes no input; the caller picks the WAN interface from the output.
var sqmIfaceBytesOperation = operation{
	Name: "sqm_iface_bytes", Label: "Interface counters", Class: operationRead, Roles: rolesAdmin,
	Timeout: healthCheckTimeout, OutputLimit: 8 * 1024, Audit: auditBestEffort,
	command: `w=$(ubus call network.interface.wan status 2>/dev/null | jsonfilter -e '@.l3_device' 2>/dev/null); [ -n "$w" ] && echo "livewan $w"; for d in /sys/class/net/*; do [ -r "$d/statistics/rx_bytes" ] && echo "$(basename "$d") $(cat "$d/statistics/rx_bytes")"; done; true`,
}

// parseIfaceBytes returns the received bytes of one interface from the operation output.
func parseIfaceBytes(out, iface string) (int64, bool) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == iface {
			n, err := strconv.ParseInt(f[1], 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// parseLiveWAN returns the device the logical wan interface runs on right now ("livewan NAME").
func parseLiveWAN(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "livewan" {
			return f[1]
		}
	}
	return ""
}

// storeLiveWAN keeps the live WAN device in the store, so pages know it without a new read.
func (a *app) storeLiveWAN(ctx context.Context, deviceID, dev string) {
	a.ingestFactRecord(ctx, "wan_live", deviceID, deviceRecord{Category: "network", Entity: "wan live", Key: "wan",
		Fields: map[string]string{"device": dev, "read_at": time.Now().UTC().Format(time.RFC3339)}}, false)
}

// nightWANCounter picks the interface the test must cross and reads its received bytes.
// Candidates: the queue's interface, then the WAN device. The first one that exists on the
// device wins; a queue left on a name the device does not have (stock sqm.eth1 on a box
// without eth1) must not switch the check off.
func (a *app) nightWANCounter(ctx context.Context, deviceID string) (string, int64, error) {
	out, err := a.readIfaceBytes(ctx, deviceID)
	if err != nil {
		return "", 0, err
	}
	// The device is the truth: the live WAN device first (PPPoE, DHCP, VLAN or a second
	// WAN all show up here). The stored configuration is only a fallback, so a fresh enrol
	// works before any config read.
	var candidates []string
	if live := parseLiveWAN(out); live != "" {
		candidates = append(candidates, live)
		a.storeLiveWAN(ctx, deviceID, live)
	}
	if sc, found, cerr := a.stateConfigOf(ctx, deviceID); cerr == nil && found {
		if section, ok := sqmQueueSection(sc.Cfg); ok {
			if v := sc.Cfg["sqm."+section+".interface"]; v != "" {
				candidates = append(candidates, v)
			}
		}
		if w := sqmWANInterface(sc.Cfg); w != "" {
			candidates = append(candidates, w)
		}
	}
	for _, c := range candidates {
		if n, ok := parseIfaceBytes(out, c); ok {
			return c, n, nil
		}
	}
	return "", 0, errors.New("no WAN interface found")
}

func (a *app) readIfaceBytes(ctx context.Context, deviceID string) (string, error) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return "", err
	}
	session, err := openDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return "", errors.New("could not open a verified SSH session to the device")
	}
	defer session.Close()
	res := session.run(sqmIfaceBytesOperation)
	if res.Status != "ok" {
		return "", errors.New("could not read the interface counters")
	}
	return res.Output, nil
}

func (a *app) ifaceRxBytes(ctx context.Context, deviceID, iface string) (int64, error) {
	out, err := a.readIfaceBytes(ctx, deviceID)
	if err != nil {
		return 0, err
	}
	n, ok := parseIfaceBytes(out, iface)
	if !ok {
		return 0, errors.New("interface not found")
	}
	return n, nil
}
