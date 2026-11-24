package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Claim checks (docs/device-data.md section 8.2 rule 2, slice S10). What the user said about the
// network (role, serves DHCP, no Wi-Fi radios, wiring) wins, but it is compared with what the
// devices last reported. A disagreement becomes one plain question. The user's answer is the
// only thing that changes the claim: never a silent overwrite. Everything here reads the store;
// no device is contacted and nothing is written to a device.

const (
	claimRole       = "role"
	claimDHCP       = "dhcp_host"
	claimWifiAbsent = "wifi_absent"
	claimWiring     = "wiring"
)

// claimFacts is what one device's claims and its stored records say. Built from the store by
// loadClaimFacts; checkClaims is a pure function of it.
type claimFacts struct {
	Name         string
	Role         string
	DHCPHost     bool
	WifiAbsent   bool
	ClaimedRole  bool // the user set role / dhcp_host / wifi_absent (ledger row exists)
	ClaimedWires bool // the user recorded wiring (ledger row exists)
	UplinkKind   string
	LocalPort    string
	HasConfig    bool
	Radios       int
	Interfaces   []map[string]string // network/interface records
	Subnets      []map[string]string // addresses/subnet records (dhcp sections)
	Observed     observedUplink      // devices-only uplink evidence, from the connections store (C7c)
}

// claimQuestion is one disagreement. Mine and Seen are plain words for the card; Signature
// identifies this exact disagreement so a "keep mine" answer silences it until it changes.
type claimQuestion struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Mine       string `json:"mine"`
	Seen       string `json:"seen"`
	UseLabel   string `json:"use_label"`
	Signature  string `json:"signature"`
	// useValue is what "use what the devices show" applies (kind-specific, server side only).
	useValue string
}

func wanLike(f map[string]string) bool {
	n := strings.ToLower(f["section"])
	if f["disabled"] == "1" || f["proto"] == "none" || n == "loopback" {
		return false
	}
	return strings.HasPrefix(n, "wan") || f["proto"] == "pppoe"
}

// servesDHCP reports whether any non-wan subnet hands out addresses.
func servesDHCP(subnets []map[string]string) bool {
	for _, s := range subnets {
		if strings.HasPrefix(strings.ToLower(s["interface"]), "wan") || s["ignore"] == "1" {
			continue
		}
		return true
	}
	return false
}

func hasWAN(ifaces []map[string]string) bool {
	for _, f := range ifaces {
		if wanLike(f) {
			return true
		}
	}
	return false
}

// checkClaims compares one device's claims with its stored records. Only claims the user made
// are checked, and only against records the devices really reported.
func checkClaims(id string, f claimFacts) []claimQuestion {
	var out []claimQuestion
	add := func(kind, title, mine, seen, use, value string) {
		out = append(out, claimQuestion{DeviceID: id, DeviceName: f.Name, Kind: kind, Title: title,
			Mine: mine, Seen: seen, UseLabel: use, useValue: value, Signature: kind + "|" + mine + "|" + seen})
	}
	if f.ClaimedRole && f.HasConfig {
		serving := servesDHCP(f.Subnets)
		wan := hasWAN(f.Interfaces)
		switch {
		case f.Role == "router" && !wan && !serving:
			add(claimRole, "You said "+f.Name+" is a router. Its settings look like an access point.",
				"A router", "An access point: no internet port and no address handing out", "Use access point", "access_point")
		case f.Role == "access_point" && wan && serving:
			add(claimRole, "You said "+f.Name+" is an access point. Its settings look like a router.",
				"An access point", "A router: it has an internet port and hands out addresses", "Use router", "router")
		}
		switch {
		case f.DHCPHost && !serving:
			add(claimDHCP, "You said "+f.Name+" hands out addresses. Its settings turn that off.",
				"Hands out addresses", "Does not hand out addresses", "Use does not hand out", "false")
		case !f.DHCPHost && serving:
			add(claimDHCP, "You said "+f.Name+" does not hand out addresses. Its settings show it does.",
				"Does not hand out addresses", "Hands out addresses", "Use hands out addresses", "true")
		}
		if f.WifiAbsent && f.Radios > 0 {
			add(claimWifiAbsent, "You said "+f.Name+" has no Wi-Fi. It reports Wi-Fi radios.",
				"No Wi-Fi", "Has Wi-Fi radios", "Use has Wi-Fi", "false")
		}
	}
	if f.ClaimedWires && f.Observed.Known {
		switch {
		case f.Observed.Medium == mediumWifiBackhaul && (f.UplinkKind == "router" || f.UplinkKind == "switch"):
			add(claimWiring, "You said "+f.Name+" is cabled to the "+f.UplinkKind+". It reaches the network over Wi-Fi.",
				"Cabled to the "+f.UplinkKind, "Connected over Wi-Fi", "Use automatic wiring", "auto")
		case f.Observed.Medium == mediumCable && f.LocalPort != "" && f.Observed.Port != "" && f.Observed.Port != f.LocalPort:
			add(claimWiring, "You said "+f.Name+" plugs in on port "+f.LocalPort+". The device sees its network on port "+f.Observed.Port+".",
				"Port "+f.LocalPort, "Port "+f.Observed.Port, "Use port "+f.Observed.Port, f.Observed.Port)
		}
	}
	return out
}

// loadClaimFacts reads every device's claims and records from the store.
func (a *app) loadClaimFacts(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) (map[string]*claimFacts, []string, error) {
	rows, err := q.Query(ctx, `SELECT d.id::text, d.name, d.role, d.dhcp_host, d.wifi_absent,
			EXISTS(SELECT 1 FROM user_facts u WHERE u.kind IN ('device_claim','device') AND u.key=d.id::text),
			EXISTS(SELECT 1 FROM user_facts u WHERE u.kind='wiring' AND u.key=d.id::text),
			COALESCE(up.kind,'auto'), COALESCE(up.local_port,'')
		FROM devices d LEFT JOIN device_uplinks up ON up.device_id=d.id ORDER BY d.name, d.id`)
	if err != nil {
		return nil, nil, err
	}
	facts := map[string]*claimFacts{}
	var order []string
	for rows.Next() {
		var id string
		f := &claimFacts{}
		if err := rows.Scan(&id, &f.Name, &f.Role, &f.DHCPHost, &f.WifiAbsent, &f.ClaimedRole, &f.ClaimedWires, &f.UplinkKind, &f.LocalPort); err != nil {
			rows.Close()
			return nil, nil, err
		}
		facts[id] = f
		order = append(order, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rec, err := q.Query(ctx, `SELECT device_id::text, category, entity, fields FROM device_records
		WHERE category IN ('network','addresses','wifi')`)
	if err != nil {
		return nil, nil, err
	}
	defer rec.Close()
	for rec.Next() {
		var id, cat, ent string
		var raw []byte
		if err := rec.Scan(&id, &cat, &ent, &raw); err != nil {
			return nil, nil, err
		}
		f := facts[id]
		if f == nil {
			continue
		}
		fields := map[string]string{}
		_ = json.Unmarshal(raw, &fields)
		switch {
		case cat == "network" && ent == "interface":
			f.HasConfig = true
			f.Interfaces = append(f.Interfaces, fields)
		case cat == "addresses" && ent == "subnet":
			f.HasConfig = true
			f.Subnets = append(f.Subnets, fields)
		case cat == "wifi" && ent == "radio":
			f.HasConfig = true
			f.Radios++
		}
	}
	if err := rec.Err(); err != nil {
		return nil, nil, err
	}
	ups, err := a.observedDeviceUplinks(ctx)
	if err != nil {
		return nil, nil, err
	}
	for id, f := range facts {
		if u, ok := ups[id]; ok {
			f.Observed = u
		}
	}
	return facts, order, nil
}

// openClaimQuestions lists the disagreements nobody has answered yet, in a stable order.
func (a *app) openClaimQuestions(ctx context.Context) ([]claimQuestion, error) {
	facts, order, err := a.loadClaimFacts(ctx, a.db)
	if err != nil {
		return nil, err
	}
	rows, err := a.db.Query(ctx, `SELECT device_id::text, kind, signature FROM claim_answers`)
	if err != nil {
		return nil, err
	}
	kept := map[string]string{}
	for rows.Next() {
		var id, kind, sig string
		if err := rows.Scan(&id, &kind, &sig); err != nil {
			rows.Close()
			return nil, err
		}
		kept[id+"|"+kind] = sig
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []claimQuestion
	for _, id := range order {
		for _, q := range checkClaims(id, *facts[id]) {
			if kept[id+"|"+q.Kind] == q.Signature {
				continue
			}
			out = append(out, q)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].DeviceName < out[j].DeviceName })
	return out, nil
}

// getClaimChecks serves GET /api/claim-checks: the one question to ask now and how many wait.
func (a *app) getClaimChecks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_claim_checks") {
		return
	}
	qs, err := a.openClaimQuestions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check what you told OpenManage")
		return
	}
	resp := map[string]any{"count": len(qs), "next": nil}
	if len(qs) > 0 {
		resp["next"] = qs[0]
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

// answerClaimCheck serves POST /api/claim-checks/answer. choice "mine" keeps the claim and
// silences the question until the devices show something else; "devices" applies what the devices
// show. The question is recomputed here, so a stale card cannot apply an old value.
func (a *app) answerClaimCheck(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "answer_claim_check") {
		return
	}
	var in struct {
		DeviceID  string `json:"device_id"`
		Kind      string `json:"kind"`
		Signature string `json:"signature"`
		Choice    string `json:"choice"`
	}
	if err := decodeJSONBody(w, r, 2048, &in); err != nil || !validUUID(in.DeviceID) || (in.Choice != "mine" && in.Choice != "devices") {
		writeError(w, http.StatusBadRequest, "invalid answer")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	defer tx.Rollback(ctx)
	facts, _, err := a.loadClaimFacts(ctx, tx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	f := facts[strings.ToLower(in.DeviceID)]
	var q *claimQuestion
	if f != nil {
		for _, c := range checkClaims(strings.ToLower(in.DeviceID), *f) {
			if c.Kind == in.Kind && c.Signature == in.Signature {
				c := c
				q = &c
			}
		}
	}
	if q == nil {
		writeError(w, http.StatusConflict, "this question has changed; reload and look again")
		return
	}
	if err := a.saveClaimAnswer(ctx, tx, user.ID, *q, in.Choice); err != nil {
		if errors.Is(err, errClaimStale) {
			writeError(w, http.StatusConflict, "this question has changed; reload and look again")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	if err = tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the answer")
		return
	}
	a.invalidateNetworkState()
	w.WriteHeader(http.StatusNoContent)
}

var errClaimStale = errors.New("claim question is stale")

// saveClaimAnswer writes the answer through the one user-fact writer and audits it.
func (a *app) saveClaimAnswer(ctx context.Context, tx pgx.Tx, userID string, q claimQuestion, choice string) error {
	factKind := ufDeviceClaim
	if q.Kind == claimWiring {
		factKind = ufWiring
	}
	if choice == "mine" {
		if _, err := tx.Exec(ctx, `INSERT INTO claim_answers(device_id,kind,signature,answered_by,answered_at) VALUES($1,$2,$3,NULLIF($4,'')::uuid,NOW())
			ON CONFLICT (device_id,kind) DO UPDATE SET signature=EXCLUDED.signature, answered_by=EXCLUDED.answered_by, answered_at=NOW()`,
			q.DeviceID, q.Kind, q.Signature, userID); err != nil {
			return err
		}
	} else {
		var err error
		switch q.Kind {
		case claimRole:
			_, err = tx.Exec(ctx, `UPDATE devices SET role=$2 WHERE id=$1`, q.DeviceID, q.useValue)
		case claimDHCP:
			_, err = tx.Exec(ctx, `UPDATE devices SET dhcp_host=$2 WHERE id=$1`, q.DeviceID, q.useValue == "true")
		case claimWifiAbsent:
			_, err = tx.Exec(ctx, `UPDATE devices SET wifi_absent=FALSE WHERE id=$1`, q.DeviceID)
		case claimWiring:
			if q.useValue == "auto" {
				_, err = tx.Exec(ctx, `UPDATE device_uplinks SET kind='auto', name='', port='', updated_at=NOW(), updated_by=NULLIF($2,'')::uuid WHERE device_id=$1`, q.DeviceID, userID)
			} else {
				_, err = tx.Exec(ctx, `UPDATE device_uplinks SET local_port=$2, updated_at=NOW(), updated_by=NULLIF($3,'')::uuid WHERE device_id=$1`, q.DeviceID, q.useValue, userID)
			}
		default:
			return errClaimStale
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM claim_answers WHERE device_id=$1 AND kind=$2`, q.DeviceID, q.Kind); err != nil {
			return err
		}
	}
	if err := setUserFact(ctx, tx, factKind, q.DeviceID, userID, false); err != nil {
		return err
	}
	return insertAuditEvent(ctx, tx, userID, "device.claim_check", "device", q.DeviceID,
		map[string]any{"kind": q.Kind, "choice": choice})
}
