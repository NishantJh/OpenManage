package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Tidy-up cards (docs/device-data.md section 8.2 rule 4, slice S11). Choices the user made are
// keyed to a real thing: a Wi-Fi network, a client, a device. When that thing is gone OpenManage
// asks once, in plain words. Nothing user-made is deleted without a click. Reads the store only.

const (
	tidyRoamingSkip  = "roaming_skip"
	tidyClientLabel  = "client_label"
	tidyPlacement    = "placement"
	tidyClientMaxAge = 90 * 24 * time.Hour
)

type tidyItem struct {
	Kind        string `json:"kind"`
	Key         string `json:"key"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	RemoveLabel string `json:"remove_label"`
}

// tidyFacts is what tidyItems judges; loadTidyFacts fills it from the store.
type tidyFacts struct {
	KnownSSIDs     map[string]bool // every SSID any device's stored config has
	ExcludedSSIDs  []string
	Clients        []tidyClient
	PlacedDevices  []string // device IDs in the floor plan
	ExistingDevice map[string]string
	Now            time.Time
}

type tidyClient struct {
	Key, Label, Hint string
	LastSeen         time.Time
}

func tidyItems(f tidyFacts) []tidyItem {
	var out []tidyItem
	// An SSID is "gone" only when some device has stored Wi-Fi config and none names it. With no
	// stored config at all we know nothing, so we ask nothing.
	if len(f.KnownSSIDs) > 0 {
		for _, s := range f.ExcludedSSIDs {
			if !f.KnownSSIDs[s] {
				out = append(out, tidyItem{Kind: tidyRoamingSkip, Key: s,
					Title:       "You left \"" + s + "\" out of roaming. No device has that Wi-Fi network now.",
					Detail:      "Remove the choice, or keep it in case the network comes back.",
					RemoveLabel: "Remove the choice"})
			}
		}
	}
	for _, c := range f.Clients {
		if c.Label != "" && f.Now.Sub(c.LastSeen) > tidyClientMaxAge {
			out = append(out, tidyItem{Kind: tidyClientLabel, Key: c.Key,
				Title:       "\"" + c.Label + "\" has not been on your Wi-Fi for over 90 days.",
				Detail:      "Device " + c.Hint + ". Remove its name, or keep it.",
				RemoveLabel: "Remove its name"})
		}
	}
	for _, id := range f.PlacedDevices {
		if _, ok := f.ExistingDevice[id]; !ok {
			out = append(out, tidyItem{Kind: tidyPlacement, Key: id,
				Title:       "The Map shows a device that you deleted.",
				Detail:      "Remove it from the Map, or keep it.",
				RemoveLabel: "Remove from the Map"})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func (a *app) loadTidyFacts(ctx context.Context) (tidyFacts, map[string]bool, error) {
	f := tidyFacts{KnownSSIDs: map[string]bool{}, ExistingDevice: map[string]string{}, Now: time.Now()}
	kept := map[string]bool{}
	rows, err := a.db.Query(ctx, `SELECT DISTINCT fields->>'ssid' FROM device_records
		WHERE category='wifi' AND entity='network on AP' AND COALESCE(fields->>'ssid','')<>''`)
	if err != nil {
		return f, nil, err
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return f, nil, err
		}
		f.KnownSSIDs[s] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return f, nil, err
	}
	// While any device's records lag its newest snapshot, the SSID list is incomplete: ask
	// nothing about Wi-Fi networks rather than call a real one gone (store review R2).
	var stale bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(`+staleRecordsSQL+`)`, recordsVersion).Scan(&stale); err != nil {
		return f, nil, err
	}
	if stale {
		f.KnownSSIDs = map[string]bool{}
	}
	if rows, err = a.db.Query(ctx, `SELECT ssid FROM wifi_roaming_excluded`); err != nil {
		return f, nil, err
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return f, nil, err
		}
		f.ExcludedSSIDs = append(f.ExcludedSSIDs, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return f, nil, err
	}
	if rows, err = a.db.Query(ctx, `SELECT encode(client_key,'hex'), label, mac_hint, last_seen FROM wifi_clients
		WHERE label<>'' AND last_seen < NOW() - INTERVAL '90 days'`); err != nil {
		return f, nil, err
	}
	for rows.Next() {
		var c tidyClient
		if err := rows.Scan(&c.Key, &c.Label, &c.Hint, &c.LastSeen); err != nil {
			rows.Close()
			return f, nil, err
		}
		f.Clients = append(f.Clients, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return f, nil, err
	}
	if rows, err = a.db.Query(ctx, `SELECT id::text, name FROM devices`); err != nil {
		return f, nil, err
	}
	for rows.Next() {
		var id, n string
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return f, nil, err
		}
		f.ExistingDevice[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return f, nil, err
	}
	var raw []byte
	if err := a.db.QueryRow(ctx, `SELECT layout FROM floor_plan WHERE id=TRUE`).Scan(&raw); err == nil {
		var l floorLayout
		if json.Unmarshal(raw, &l) == nil {
			for _, p := range l.Placements {
				f.PlacedDevices = append(f.PlacedDevices, strings.ToLower(p.DeviceID))
			}
		}
	}
	if rows, err = a.db.Query(ctx, `SELECT kind, key FROM tidy_keeps`); err != nil {
		return f, nil, err
	}
	for rows.Next() {
		var k, key string
		if err := rows.Scan(&k, &key); err != nil {
			rows.Close()
			return f, nil, err
		}
		kept[k+"|"+key] = true
	}
	rows.Close()
	return f, kept, rows.Err()
}

// openTidyItems lists the cards nobody has answered yet.
func (a *app) openTidyItems(ctx context.Context) ([]tidyItem, error) {
	if err := a.pruneOrphanLedger(ctx); err != nil {
		return nil, err
	}
	f, kept, err := a.loadTidyFacts(ctx)
	if err != nil {
		return nil, err
	}
	var out []tidyItem
	for _, it := range tidyItems(f) {
		if !kept[it.Kind+"|"+it.Key] {
			out = append(out, it)
		}
	}
	return out, nil
}

// getTidyUp serves GET /api/tidy-up: the one card to show now and how many wait.
func (a *app) getTidyUp(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_tidy_up") {
		return
	}
	items, err := a.openTidyItems(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check for leftovers")
		return
	}
	resp := map[string]any{"count": len(items), "next": nil}
	if len(items) > 0 {
		resp["next"] = items[0]
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

// answerTidyUp serves POST /api/tidy-up/answer. "remove" deletes that one user choice; "keep"
// silences the card for good. The card is recomputed here, so a stale click cannot remove
// something that is in use again.
func (a *app) answerTidyUp(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "answer_tidy_up") {
		return
	}
	var in struct {
		Kind   string `json:"kind"`
		Key    string `json:"key"`
		Choice string `json:"choice"`
	}
	if err := decodeJSONBody(w, r, 2048, &in); err != nil || (in.Choice != "keep" && in.Choice != "remove") {
		writeError(w, http.StatusBadRequest, "invalid answer")
		return
	}
	user := currentUser(r)
	ctx := r.Context()
	items, err := a.openTidyItems(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	found := false
	for _, it := range items {
		if it.Kind == in.Kind && it.Key == in.Key {
			found = true
		}
	}
	if !found {
		writeError(w, http.StatusConflict, "this card has changed; reload and look again")
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	defer tx.Rollback(ctx)
	if in.Choice == "keep" {
		_, err = tx.Exec(ctx, `INSERT INTO tidy_keeps(kind,key,answered_by) VALUES($1,$2,NULLIF($3,'')::uuid)
			ON CONFLICT (kind,key) DO NOTHING`, in.Kind, in.Key, user.ID)
	} else {
		err = a.removeTidyItem(ctx, tx, user.ID, in.Kind, in.Key)
	}
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "device.tidy_up", "tidy_up", in.Key,
			map[string]any{"kind": in.Kind, "choice": in.Choice})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	a.invalidateNetworkState()
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) removeTidyItem(ctx context.Context, tx pgx.Tx, userID, kind, key string) error {
	switch kind {
	case tidyRoamingSkip:
		if _, err := tx.Exec(ctx, `DELETE FROM wifi_roaming_excluded WHERE ssid=$1`, key); err != nil {
			return err
		}
		return setUserFact(ctx, tx, ufRoamingSkip, key, userID, true)
	case tidyClientLabel:
		if _, err := tx.Exec(ctx, `UPDATE wifi_clients SET label='' WHERE client_key=decode($1,'hex')`, key); err != nil {
			return err
		}
		return setUserFact(ctx, tx, ufClient, key, userID, false)
	case tidyPlacement:
		var raw []byte
		if err := tx.QueryRow(ctx, `SELECT layout FROM floor_plan WHERE id=TRUE FOR UPDATE`).Scan(&raw); err != nil {
			return err
		}
		var l floorLayout
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		kept := l.Placements[:0]
		for _, p := range l.Placements {
			if !strings.EqualFold(p.DeviceID, key) {
				kept = append(kept, p)
			}
		}
		l.Placements = kept
		out, _ := json.Marshal(l)
		if _, err := tx.Exec(ctx, `UPDATE floor_plan SET layout=$1, updated_by=NULLIF($2,'')::uuid, updated_at=NOW() WHERE id=TRUE`, out, userID); err != nil {
			return err
		}
		return setUserFact(ctx, tx, ufFloorPlan, "layout", userID, false)
	}
	return errors.New("unknown tidy-up kind")
}

// pruneOrphanLedger drops ledger rows (who/when, not the user's choices) for devices that no
// longer exist. Runs before each tidy-up read; no user choice is touched.
func (a *app) pruneOrphanLedger(ctx context.Context) error {
	_, err := a.db.Exec(ctx, `DELETE FROM user_facts WHERE kind IN ('device_claim','device','wiring','package_set')
		AND key ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
		AND NOT EXISTS (SELECT 1 FROM devices d WHERE d.id::text=user_facts.key)`)
	return err
}
