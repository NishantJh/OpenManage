package main

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// Pillar 11 (docs/guided-care.md S5a): per-room coverage from the stored calibration
// fingerprints. Read-only; no device is contacted. A room is judged from the best AP that
// heard it, and an AP with no reading is "unknown", never "weak".

type coverageAP struct {
	DeviceID  string `json:"device_id"`
	Name      string `json:"name"`
	MedianDBM *int   `json:"median_dbm"`
	Samples   int    `json:"samples"`
}

type coverageRoom struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Verdict    string       `json:"verdict"` // good, fair, weak, none, unknown, uncalibrated
	Best       *coverageAP  `json:"best,omitempty"`
	APs        []coverageAP `json:"aps"`
	Samples    int          `json:"samples"`
	LastSample *time.Time   `json:"last_sample,omitempty"`
	Stale      bool         `json:"stale"`
}

type coverageHint struct {
	Code     string `json:"code"`
	Text     string `json:"text"`
	RoomID   string `json:"room_id,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
}

type coverageView struct {
	Rooms  []coverageRoom `json:"rooms"`
	Hints  []coverageHint `json:"hints"`
	Source string         `json:"source"`
}

const (
	coverageSamplesPerRoom = 20
	coverageGoodDBM        = -65.0 // voice/video fine (common guidance -67)
	coverageFairDBM        = -75.0 // browsing + streaming fine (lab: -73 dBm phone = 136 Mbit/s)
	coverageWeakDBM        = -82.0 // slow but connected; below = no usable signal
	coverageStaleAfter     = 30 * 24 * time.Hour
)

func coverageMedian(values []float64) *int {
	if len(values) == 0 {
		return nil
	}
	sort.Float64s(values)
	mid := len(values) / 2
	median := values[mid]
	if len(values)%2 == 0 {
		median = (values[mid-1] + values[mid]) / 2
	}
	rounded := int(math.Round(median))
	return &rounded
}

func coverageVerdict(best *coverageAP) string {
	if best == nil || best.MedianDBM == nil {
		return "unknown"
	}
	dbm := float64(*best.MedianDBM)
	switch {
	case dbm >= coverageGoodDBM:
		return "good"
	case dbm >= coverageFairDBM:
		return "fair"
	case dbm >= coverageWeakDBM:
		return "weak"
	default:
		return "none"
	}
}

// buildCoverage is pure so thresholds, stale data and hints can be table-tested.
func buildCoverage(layout floorLayout, samples []roomSample, names map[string]string, now time.Time) coverageView {
	out := coverageView{Rooms: []coverageRoom{}, Hints: []coverageHint{}, Source: "Estimate from calibration samples"}

	byRoom := map[string][]roomSample{}
	for _, sample := range samples {
		byRoom[sample.RoomID] = append(byRoom[sample.RoomID], sample)
	}

	apIDs := make([]string, 0, len(names))
	for id := range names {
		apIDs = append(apIDs, id)
	}
	sort.Slice(apIDs, func(i, j int) bool { return names[apIDs[i]] < names[apIDs[j]] })

	for _, lr := range layout.logicalRooms() {
		room := lr.Canonical
		var list []roomSample
		for _, member := range lr.Members {
			list = append(list, byRoom[member.ID]...)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
		if len(list) > coverageSamplesPerRoom {
			list = list[:coverageSamplesPerRoom]
		}
		cr := coverageRoom{ID: room.ID, Name: room.Name, APs: []coverageAP{}, Samples: len(list)}
		if len(list) > 0 {
			last := list[0].CreatedAt
			cr.LastSample = &last
			cr.Stale = now.Sub(last) > coverageStaleAfter
		}
		var best *coverageAP
		for _, id := range apIDs {
			ap := coverageAP{DeviceID: id, Name: names[id]}
			var readings []float64
			for _, sample := range list {
				if dbm, ok := sample.Signals[id]; ok {
					readings = append(readings, dbm)
				}
			}
			ap.Samples = len(readings)
			ap.MedianDBM = coverageMedian(readings)
			cr.APs = append(cr.APs, ap)
			if ap.MedianDBM != nil && (best == nil || *ap.MedianDBM > *best.MedianDBM) {
				copy := ap
				best = &copy
			}
		}
		cr.Best = best
		if len(list) == 0 {
			cr.Verdict = "uncalibrated"
			out.Hints = append(out.Hints, coverageHint{
				Code: "calibrate", RoomID: room.ID,
				Text: "Stand in " + room.Name + " with a tracked device and calibrate the room.",
			})
		} else {
			cr.Verdict = coverageVerdict(best)
		}
		out.Rooms = append(out.Rooms, cr)
	}

	// A single phone's calibration samples cannot prove that an AP is missing, so v1 only
	// suggests moving an AP that is best in several rooms but weak in most of them.
	bestIn := map[string]int{}
	weakIn := map[string]int{}
	knownIn := map[string]int{}
	for _, room := range out.Rooms {
		if room.Best != nil {
			bestIn[room.Best.DeviceID]++
		}
		for _, ap := range room.APs {
			if ap.MedianDBM == nil {
				continue
			}
			knownIn[ap.DeviceID]++
			if *ap.MedianDBM < coverageWeakDBM {
				weakIn[ap.DeviceID]++
			}
		}
	}
	for _, id := range apIDs {
		if bestIn[id] >= 2 && knownIn[id] > 0 && weakIn[id] > bestIn[id] {
			out.Hints = append(out.Hints, coverageHint{
				Code: "move_closer", DeviceID: id,
				Text: names[id] + " is the best access point in " + strconv.Itoa(bestIn[id]) + " rooms but weak in " + strconv.Itoa(weakIn[id]) + ". Consider moving it closer to where devices are used.",
			})
		}
	}
	return out
}

func (a *app) wifiCoverage(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "wifi_coverage") {
		return
	}
	layout, err := a.loadFloorLayout(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the floor plan")
		return
	}
	samples, err := a.loadRoomSamples(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load calibration samples")
		return
	}
	names := map[string]string{}
	rows, err := a.db.Query(r.Context(), `SELECT id::text, name FROM devices ORDER BY name, id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load devices")
			return
		}
		names[id] = name
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	writeJSON(w, http.StatusOK, buildCoverage(layout, samples, names, time.Now()))
}
