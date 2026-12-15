package main

import (
	"context"
	"sort"
	"time"
)

// Quiet hours: the three-hour stretch of the day when the WAN is usually least used, learned
// from usage_hourly. Scheduled line tests (night tune) start there so they do not lag the
// household. Works for any time zone and any habits: shift workers get their own window.

const (
	quietLearnDays = 21 // history looked at
	// Every hour of the day needs this many samples (about this many days of history) before
	// the learned window is trusted; otherwise the fixed hour is used.
	quietMinSamples = 3
)

type hourBytes struct {
	Hour  time.Time
	Bytes int64
}

type quietLearn struct {
	OK    bool `json:"ok"`
	Hour  int  `json:"hour"`
	Days  int  `json:"days"`
	Moved bool `json:"-"`
}

// quietWindowStart returns the local hour (0-23) at which the quietest sqmNightWindowHours
// stretch starts, plus how many days of history back it. The median per hour of day keeps the
// app's own speed tests and one-off downloads from moving the answer. ok is false until every
// hour of the day has quietMinSamples samples. Ties go to the hour nearest 03:00.
func quietWindowStart(rows []hourBytes, loc *time.Location) (start, days int, ok bool) {
	var per [24][]int64
	seen := map[string]bool{}
	for _, r := range rows {
		l := r.Hour.In(loc)
		per[l.Hour()] = append(per[l.Hour()], r.Bytes)
		seen[l.Format("2006-01-02")] = true
	}
	var med [24]int64
	for h := range per {
		if len(per[h]) < quietMinSamples {
			return 0, len(seen), false
		}
		s := append([]int64(nil), per[h]...)
		sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
		med[h] = s[len(s)/2]
	}
	best, bestSum, bestDist := 0, int64(-1), 0
	for h := 0; h < 24; h++ {
		var sum int64
		for k := 0; k < sqmNightWindowHours; k++ {
			sum += med[(h+k)%24]
		}
		d := (h - 3 + 24) % 24
		if d > 12 {
			d = 24 - d
		}
		if bestSum < 0 || sum < bestSum || (sum == bestSum && d < bestDist) {
			best, bestSum, bestDist = h, sum, d
		}
	}
	return best, len(seen), true
}

// loadWANHourly is received + sent bytes per clock hour on the device's WAN port(s).
func (a *app) loadWANHourly(ctx context.Context, deviceID string) ([]hourBytes, error) {
	rows, err := a.db.Query(ctx, `SELECT u.hour, SUM(u.rx_bytes+u.tx_bytes)::bigint
		FROM usage_hourly u JOIN usage_counters c ON c.device_id=u.device_id AND c.iface=u.iface AND c.is_wan
		WHERE u.device_id=$1 AND u.hour >= NOW() - $2 * INTERVAL '1 day' AND u.hour < date_trunc('hour', NOW())
		GROUP BY u.hour`, deviceID, quietLearnDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []hourBytes
	for rows.Next() {
		var h hourBytes
		if rows.Scan(&h.Hour, &h.Bytes) == nil {
			out = append(out, h)
		}
	}
	return out, rows.Err()
}

func zoneOrUTC(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.UTC
}

// learnQuiet learns the quiet window for the device in the zone. A read error counts as not
// learned, so callers fall back to the fixed hour.
func (a *app) learnQuiet(ctx context.Context, deviceID, tz string) quietLearn {
	rows, err := a.loadWANHourly(ctx, deviceID)
	if err != nil {
		return quietLearn{}
	}
	h, days, ok := quietWindowStart(rows, zoneOrUTC(tz))
	return quietLearn{OK: ok, Hour: h, Days: days}
}

// effectiveNightHour is the hour a night run starts: the learned quiet hour when auto is on
// and enough history exists, else the fixed hour.
func effectiveNightHour(fixed int, auto bool, l quietLearn) int {
	if auto && l.OK {
		return l.Hour
	}
	return fixed
}
