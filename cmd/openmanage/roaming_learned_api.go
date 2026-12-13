package main

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
)

// GET /api/wifi/roaming-learned (R8). Admin and operator: it names networks (SSIDs) and
// access points. It reads the database and decrypts stored snapshots in memory for the SSID
// list; it contacts no device and changes nothing.
func (a *app) wifiRoamingLearned(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "wifi_roaming_learned") {
		return
	}
	now := time.Now()
	in, err := a.loadLearnedInput(r.Context(), now)
	if err != nil {
		log.Printf("learned roaming could not load its data")
		writeError(w, http.StatusInternalServerError, "could not build learned roaming settings")
		return
	}
	rep := analyzeLearned(in, now)
	writeJSON(w, http.StatusOK, rep)
}

func (a *app) loadLearnedInput(ctx context.Context, now time.Time) (learnedInput, error) {
	adv, err := a.loadAdvisorInputSince(ctx, now.Add(-learnedReadWindow))
	if err != nil {
		return learnedInput{}, err
	}
	in := learnedInput{Advisor: adv}

	// Applied and not undone roaming profile runs.
	rows, err := a.db.Query(ctx, `SELECT r.id, r.ssid, r.finished_at FROM roaming_profile_runs r
		WHERE r.kind='apply' AND r.status IN ('applied','partial') AND r.finished_at IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM roaming_profile_runs u WHERE u.kind='undo' AND u.source_run_id=r.id AND u.status IN ('applied','partial'))
		ORDER BY r.finished_at DESC LIMIT 50`)
	if err != nil {
		return in, err
	}
	applied := map[string]bool{}
	for rows.Next() {
		var run learnedAppliedRun
		if err := rows.Scan(&run.ID, &run.SSID, &run.AppliedAt); err != nil {
			rows.Close()
			return in, err
		}
		in.Applied = append(in.Applied, run)
		applied[run.SSID] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return in, err
	}

	// Networks come from the stored snapshots. Without the key, or an undecryptable snapshot,
	// only the comparisons are shown.
	if key, err := encryptionKey(); err == nil {
		if devices, status, _ := a.loadRoamingDevices(ctx, key); status == 0 {
			in.Networks = learnedNetworks(devices, applied, in.Advisor.RoamingExcluded)
		}
	}
	return in, nil
}

// learnedNetworks lists the SSIDs offered by access points in a personal-security mode,
// excluding user-excluded networks and marking networks whose UCI config already has
// roaming enabled as applied so "Apply to all access points" is never a no-op.
func learnedNetworks(devices []roamingDevice, applied, excluded map[string]bool) []learnedNetwork {
	byName := map[string]map[string]bool{}
	needsChange := map[string]bool{}
	for _, d := range devices {
		for path, typ := range d.Cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
				continue
			}
			if mode := d.Cfg[path+".mode"]; mode != "" && mode != "ap" {
				continue
			}
			ssid := d.Cfg[path+".ssid"]
			if ssid == "" || d.Cfg[path+".disabled"] == "1" || excluded[ssid] {
				continue
			}
			enc := d.Cfg[path+".encryption"]
			ok, psk := roamingEncryptionOK(enc)
			if !ok {
				continue
			}
			if byName[ssid] == nil {
				byName[ssid] = map[string]bool{}
			}
			byName[ssid][d.Name] = true
			if sectionNeedsRoamingProfile(d.Cfg, path, psk) {
				needsChange[ssid] = true
			}
		}
	}
	out := make([]learnedNetwork, 0, len(byName))
	for ssid, aps := range byName {
		n := learnedNetwork{SSID: ssid, Applied: applied[ssid] || !needsChange[ssid]}
		for ap := range aps {
			n.APs = append(n.APs, ap)
		}
		sort.Strings(n.APs)
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SSID < out[j].SSID })
	return out
}

// sectionNeedsRoamingProfile reports whether a wifi-iface section is missing any of the
// core 802.11r/k roaming options that the profile would apply.
func sectionNeedsRoamingProfile(cfg uciConfig, path string, psk bool) bool {
	if !roamingValueEqual("ieee80211r", cfg[path+".ieee80211r"], "1") ||
		!roamingValueEqual("ieee80211k", cfg[path+".ieee80211k"], "1") ||
		!roamingValueEqual("ft_over_ds", cfg[path+".ft_over_ds"], "0") ||
		strings.TrimSpace(cfg[path+".mobility_domain"]) == "" {
		return true
	}
	if psk && !roamingValueEqual("ft_psk_generate_local", cfg[path+".ft_psk_generate_local"], "1") {
		return true
	}
	return false
}
