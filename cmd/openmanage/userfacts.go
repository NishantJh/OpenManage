package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// User layer of the device-data store (docs/device-data.md section 8, slice S9).
//
// Every user edit of a fact in the 8.1 tables (labels, claims, wanted state, rules) calls
// setUserFact inside the same transaction as the write. That records who and when in user_facts
// and bumps state_version, so every page sees the change at once and can print a plain source
// line. A guard test (userfacts_guard_test.go) fails when a function writes one of those tables
// without calling setUserFact.

// userFactKind names a group of user-entered facts. Keep these short and stable: they are stored.
const (
	ufDevice       = "device"        // device added or removed
	ufDeviceClaim  = "device_claim"  // role, dhcp_host, wifi_absent
	ufWiring       = "wiring"        // uplinks and port labels
	ufSwitch       = "switch"        // switches on the wiring card
	ufIPAMNote     = "ipam_note"     // label and note per address
	ufIPAMPlan     = "ipam_plan"     // address plan roles and tags
	ufIPAMRule     = "ipam_rule"     // auto and stale-address rules
	ufRoamingSkip  = "roaming_skip"  // SSIDs left out of roaming
	ufAutoChannel  = "auto_channel"  // auto channel settings
	ufDismissal    = "dismissal"     // best practice and attention dismissals
	ufClient       = "client"        // client label, hidden, pinned room
	ufPerson       = "person"        // People (guest Wi-Fi users)
	ufFloorPlan    = "floor_plan"    // rooms, walls, placements, image
	ufHomeAssist   = "home_assist"   // Home Assistant area and anchor choices
	ufSharedSet    = "shared_set"    // fleet wanted settings and Wi-Fi
	ufPackageSet   = "package_set"   // wanted software per device
	ufWifiUsteer   = "wifi_usteer"   // usteer steering and tuning preferences
	ufWifiSchedule = "wifi_schedule" // Wi-Fi on-times per network
	ufOffload      = "offload"       // faster-routing offload opt-in per device
)

// setUserFact records one user edit inside tx. removed true drops the ledger row (the user
// deleted the thing). userID may be empty for a system actor. Call a.invalidateNetworkState
// after the commit so the next read is fresh.
func setUserFact(ctx context.Context, tx pgx.Tx, kind, key, userID string, removed bool) error {
	var err error
	if removed {
		_, err = tx.Exec(ctx, `DELETE FROM user_facts WHERE kind=$1 AND key=$2`, kind, key)
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO user_facts(kind,key,updated_by,updated_at) VALUES($1,$2,NULLIF($3,'')::uuid,NOW())
			ON CONFLICT (kind,key) DO UPDATE SET updated_by=EXCLUDED.updated_by, updated_at=NOW()`, kind, key, userID)
	}
	if err != nil {
		return err
	}
	err = bumpStateVersion(ctx, tx)
	return err
}

// userFactView is one ledger row as pages read it.
type userFactView struct {
	Kind      string    `json:"kind"`
	Key       string    `json:"key"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by,omitempty"`
}

// maxUserFactsServed bounds the snapshot. The newest edits come first.
const maxUserFactsServed = 500

// loadUserFacts returns the newest user edits with the editor's username ("" when unknown).
func (a *app) loadUserFacts(ctx context.Context) ([]userFactView, error) {
	rows, err := a.db.Query(ctx, `SELECT f.kind,f.key,f.updated_at,COALESCE(u.username,'')
		FROM user_facts f LEFT JOIN users u ON u.id=f.updated_by
		ORDER BY f.updated_at DESC LIMIT $1`, maxUserFactsServed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []userFactView{}
	for rows.Next() {
		var v userFactView
		if err := rows.Scan(&v.Kind, &v.Key, &v.UpdatedAt, &v.UpdatedBy); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
