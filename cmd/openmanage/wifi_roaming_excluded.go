package main

import (
	"context"
	"net/http"
)

// Networks the owner excluded from roaming (for example an IoT network that has devices
// which fail when 802.11r is on). The choice is stored on the server, survives restarts and
// is reversible. It only hides the network from roaming advice and from the combined
// "Make my Wi-Fi better" plan; it never changes any device or SSID setting.

func (a *app) loadRoamingExcluded(ctx context.Context) (map[string]bool, error) {
	rows, err := a.db.Query(ctx, `SELECT ssid FROM wifi_roaming_excluded`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var ssid string
		if err := rows.Scan(&ssid); err != nil {
			return nil, err
		}
		out[ssid] = true
	}
	return out, rows.Err()
}

// applyRoamingExclusions marks excluded networks in a report. Their issues are dropped: a
// network that is not meant to roam has nothing to keep uniform.
func applyRoamingExclusions(report *roamingReport, excluded map[string]bool) {
	for i := range report.Networks {
		if excluded[report.Networks[i].SSID] {
			report.Networks[i].Excluded = true
			report.Networks[i].Issues = []roamingIssue{}
			report.Networks[i].Uniform = true
		}
	}
}

// wifiRoamingExcluded serves GET /api/wifi/roaming-excluded.
func (a *app) getWifiRoamingExcluded(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "wifi_roaming_excluded") {
		return
	}
	a.wifiRoamingExcluded(w, r)
}

func (a *app) wifiRoamingExcluded(w http.ResponseWriter, r *http.Request) {
	excl, err := a.loadRoamingExcluded(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the excluded networks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ssids": advisorKeys(excl)})
}

// setWifiRoamingExcluded serves PUT /api/wifi/roaming-excluded.
func (a *app) setWifiRoamingExcluded(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "set_wifi_roaming_excluded") {
		return
	}
	var in struct {
		SSID     string `json:"ssid"`
		Excluded bool   `json:"excluded"`
	}
	if err := decodeJSONBody(w, r, 1<<10, &in); err != nil || !validSSID(in.SSID) {
		writeError(w, http.StatusBadRequest, "choose a Wi-Fi network name")
		return
	}
	user := currentUser(r)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the choice")
		return
	}
	defer tx.Rollback(ctx)
	if in.Excluded {
		_, err = tx.Exec(ctx, `INSERT INTO wifi_roaming_excluded (ssid, created_by) VALUES ($1, $2)
			ON CONFLICT (ssid) DO NOTHING`, in.SSID, user.ID)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM wifi_roaming_excluded WHERE ssid = $1`, in.SSID)
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufRoamingSkip, in.SSID, user.ID, !in.Excluded)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the choice")
		return
	}
	a.invalidateNetworkState()
	a.wifiRoamingExcluded(w, r)
}
