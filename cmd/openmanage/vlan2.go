package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/vlanplan"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// VLAN phase 2 (docs/vlans.md V9 and V10), dark behind vlan2Unlocked. V9 is the opt-in
// mDNS reflector for one existing network; V10 is an AP-local guest zone for an access
// point on a wireless backhaul. Each has its own preview, apply and undo, uses the same
// Section 3 engine (baseline snapshot, 60 second rollback, fresh read-back, confirm) and
// stores its plan in vlan2_runs. A guest passphrase is sealed and never stored in the
// plan, the audit log or a change record.

const (
	vlan2BodyLimit          = 4 << 10
	vlan2PreviewTTL         = 10 * time.Minute
	vlan2RunBudget          = 2 * time.Minute
	vlan2DefaultGuestSubnet = "192.168.99.0/24"
)

type vlan2Run struct {
	ID           int64             `json:"id"`
	Kind         string            `json:"kind"` // mdns, ap_guest
	DeviceID     string            `json:"device_id"`
	DeviceName   string            `json:"device_name"`
	Network      string            `json:"network"`
	VLANID       int               `json:"vlan_id,omitempty"`
	Subnet       string            `json:"subnet,omitempty"`
	SSID         string            `json:"ssid,omitempty"`
	Status       string            `json:"status"`
	Detail       string            `json:"detail,omitempty"`
	Ops          []vlanApplyOp     `json:"ops"`
	UndoOps      []vlanApplyOp     `json:"undo_ops,omitempty"`
	Avahi        *avahiSpec        `json:"avahi,omitempty"`
	Changes      []configChange    `json:"changes"`
	Findings     []vlanPlanFinding `json:"findings"`
	CreatedAt    time.Time         `json:"created_at"`
	ExpiresAt    time.Time         `json:"expires_at"`
	StartedAt    *time.Time        `json:"started_at,omitempty"`
	FinishedAt   *time.Time        `json:"finished_at,omitempty"`
	UndoneAt     *time.Time        `json:"undone_at,omitempty"`
	guards       map[string]string
	appliedGuard map[string]string
}

const vlan2RunColumns = `id,kind,device_id::text,device_name,network,vlan_id,subnet,ssid,status,detail,
	guards,applied_guards,ops,undo_ops,changes,findings,created_at,expires_at,started_at,finished_at,undone_at,avahi`

func scanVLAN2Run(row pgx.Row) (vlan2Run, error) {
	var r vlan2Run
	var guards, appliedGuards, ops, undoOps, changes, findings, avahi []byte
	err := row.Scan(&r.ID, &r.Kind, &r.DeviceID, &r.DeviceName, &r.Network, &r.VLANID, &r.Subnet, &r.SSID,
		&r.Status, &r.Detail, &guards, &appliedGuards, &ops, &undoOps, &changes, &findings,
		&r.CreatedAt, &r.ExpiresAt, &r.StartedAt, &r.FinishedAt, &r.UndoneAt, &avahi)
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(guards, &r.guards)
	_ = json.Unmarshal(appliedGuards, &r.appliedGuard)
	var spec avahiSpec
	if json.Unmarshal(avahi, &spec) == nil && len(spec.Interfaces) > 0 {
		r.Avahi = &spec
	}
	if json.Unmarshal(ops, &r.Ops) != nil {
		log.Printf("vlan2 run %d: could not read the stored operations", r.ID)
		r.Ops = []vlanApplyOp{}
	}
	if json.Unmarshal(undoOps, &r.UndoOps) != nil {
		r.UndoOps = []vlanApplyOp{}
	}
	if json.Unmarshal(changes, &r.Changes) != nil {
		r.Changes = []configChange{}
	}
	if json.Unmarshal(findings, &r.Findings) != nil {
		r.Findings = []vlanPlanFinding{}
	}
	return r, nil
}

func vlan2AAD(id int64, deviceID string) string {
	return fmt.Sprintf("openmanage:vlan2:%d:%s", id, deviceID)
}

// vlan2FinalStatus keeps a failed undo retryable: the change is still applied, so the
// status returns to applied with the failure in detail.
func vlan2FinalStatus(undo, ok bool) string {
	if undo {
		if ok {
			return "undone"
		}
		return "applied"
	}
	if ok {
		return "applied"
	}
	return "failed"
}

func vlan2Input(cfg uciConfig, id, name, role, address string) vlanPlanInput {
	return vlanPlanInput{
		ID: id, Name: name, Role: role, Address: address, Reachable: true,
		Cfg: cfg, Net: parseNetworkConfig(cfg), Firewall: vlanplan.ParseFirewallConfig(cfg),
	}
}

// splitVLAN2SecretChanges separates the redacted SSID key changes from the rest, so the
// normal operation builder never sees a secret and the key is added as a placeholder.
func splitVLAN2SecretChanges(changes []configChange) (plain []configChange, secret []configChange) {
	for _, c := range changes {
		if c.Redacted {
			secret = append(secret, c)
			continue
		}
		plain = append(plain, c)
	}
	return plain, secret
}

func vlan2SecretOps(changes []configChange) []vlanApplyOp {
	var ops []vlanApplyOp
	for _, c := range changes {
		parts := strings.Split(c.Path, ".")
		if len(parts) != 3 {
			continue
		}
		ops = append(ops, vlanApplyOp{Kind: "set_option", Config: parts[0], Section: parts[1],
			Option: parts[2], Value: vlanSSIDKeyPlaceholder, Secret: true})
	}
	return ops
}

// storeVLAN2Preview writes one preview row. The caller has already built and checked the
// operations. secret is sealed with the row id, so it can only be opened for this run.
func (a *app) storeVLAN2Preview(ctx context.Context, key []byte, userID string, run vlan2Run, secret string) (vlan2Run, error) {
	now := time.Now().UTC()
	run.CreatedAt, run.ExpiresAt, run.Status = now, now.Add(vlan2PreviewTTL), "previewed"
	guardsJSON, _ := json.Marshal(run.guards)
	opsJSON, _ := json.Marshal(run.Ops)
	undoJSON, _ := json.Marshal(run.UndoOps)
	changesJSON, _ := json.Marshal(run.Changes)
	findingsJSON, _ := json.Marshal(run.Findings)
	avahiJSON := []byte("{}")
	if run.Avahi != nil {
		avahiJSON, _ = json.Marshal(run.Avahi)
	}
	var id int64
	err := a.db.QueryRow(ctx, `INSERT INTO vlan2_runs
		(kind,device_id,device_name,network,vlan_id,subnet,ssid,status,guards,ops,undo_ops,changes,findings,created_by,expires_at,avahi)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'previewed',$8,$9,$10,$11,$12,NULLIF($13,'')::uuid,$14,$15) RETURNING id`,
		run.Kind, run.DeviceID, run.DeviceName, run.Network, run.VLANID, run.Subnet, run.SSID,
		string(guardsJSON), string(opsJSON), string(undoJSON), string(changesJSON), string(findingsJSON), userID, run.ExpiresAt, string(avahiJSON)).Scan(&id)
	if err != nil {
		return run, err
	}
	run.ID = id
	if secret != "" {
		ciphertext, err := sealSecret(key, []byte(secret), vlan2AAD(id, run.DeviceID))
		if err != nil {
			_, _ = a.db.Exec(ctx, `DELETE FROM vlan2_runs WHERE id=$1`, id)
			return run, err
		}
		if _, err := a.db.Exec(ctx, `UPDATE vlan2_runs SET secret_ciphertext=$2 WHERE id=$1`, id, ciphertext); err != nil {
			_, _ = a.db.Exec(ctx, `DELETE FROM vlan2_runs WHERE id=$1`, id)
			return run, err
		}
	}
	return run, nil
}

type vlan2MDNSRequest struct {
	RouterRunID int64 `json:"router_run_id"`
}

// previewVLAN2MDNS serves POST /api/network/vlan2/mdns/preview. It extends an applied V4
// router run, so the network already exists and is never created here.
func (a *app) previewVLAN2MDNS(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation, opAvahiRead}) {
		return
	}
	var in vlan2MDNSRequest
	if err := decodeJSONBody(w, r, vlan2BodyLimit, &in); err != nil || in.RouterRunID <= 0 {
		writeError(w, http.StatusBadRequest, "router_run_id is required")
		return
	}
	routerRun, err := scanVLANApplyRun(a.db.QueryRow(r.Context(), `SELECT `+vlanApplyRunColumns+` FROM vlan_apply_runs WHERE id=$1`, in.RouterRunID))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "router apply not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the router apply")
		return
	}
	if routerRun.Status != "applied" {
		writeError(w, http.StatusConflict, "apply the router VLAN first")
		return
	}
	if routerRun.Preset == "guest" {
		writeError(w, http.StatusBadRequest, "mDNS reflection is not offered for a guest or isolated network.")
		return
	}
	cfg, msg := a.readVLANApplyConfig(r.Context(), routerRun.RouterDeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if _, ok := findInterface(cfg, routerRun.Name); !ok {
		writeError(w, http.StatusConflict, "the router no longer carries this network; apply the router change again")
		return
	}
	findings := []vlanPlanFinding{}
	input := vlan2Input(cfg, routerRun.RouterDeviceID, routerRun.RouterName, "router", "")
	plan := vlanplan.PlanMDNSReflector(&input, routerRun.Name, &findings)
	if plan.Status == "blocked" {
		writeError(w, http.StatusBadRequest, plan.Reason)
		return
	}
	lanDev, netDev := vlanplan.MDNSInterfaces(cfg, routerRun.Name)
	state, err := a.readAvahiState(r.Context(), routerRun.RouterDeviceID)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if state.Status == avahiStatusMissing {
		writeError(w, http.StatusConflict, "avahi is not installed on the router; install avahi-nodbus-daemon (or avahi-daemon) first (the VLAN plan page has an Install button)")
		return
	}
	// Avahi is already installed: drop the install hint, it would only confuse.
	kept := findings[:0]
	for _, f := range findings {
		if f.Code != "mdns_package" {
			kept = append(kept, f)
		}
	}
	findings = kept
	spec := avahiPlanFromState(state, []string{lanDev, netDev})
	if !validAvahiInterfaces(spec.Interfaces) {
		writeError(w, http.StatusBadRequest, "the interface names for the main network and "+routerRun.Name+" are not usable")
		return
	}
	if len(plan.Changes) == 0 && avahiAlreadyOn(state, spec) {
		writeError(w, http.StatusConflict, "the mDNS reflector is already on for this network")
		return
	}
	var ops, undo []vlanApplyOp
	if len(plan.Changes) > 0 {
		ops, undo, msg = buildVLANApplyOps(plan.Changes)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	run := vlan2Run{Kind: "mdns", DeviceID: routerRun.RouterDeviceID, DeviceName: routerRun.RouterName,
		Network: routerRun.Name, VLANID: routerRun.VLANID, Ops: ops, UndoOps: undo, Changes: plan.Changes, Avahi: &spec,
		Findings: findings, guards: vlanApplyGuards(cfg, ops)}
	run, err = a.storeVLAN2Preview(r.Context(), nil, user.ID, run, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the mDNS preview")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

type vlan2APGuestRequest struct {
	APDeviceID           string `json:"ap_device_id"`
	Name                 string `json:"name"`
	Subnet               string `json:"subnet,omitempty"`
	SSID                 string `json:"ssid"`
	Passphrase           string `json:"passphrase,omitempty"`
	AcknowledgeReconnect bool   `json:"acknowledge_reconnect,omitempty"`
}

// previewVLAN2APGuest serves POST /api/network/vlan2/ap-guest/preview. The access point
// must be on a wireless backhaul; a wired access point is refused and told to use the
// normal VLAN guest network.
func (a *app) previewVLAN2APGuest(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	var in vlan2APGuestRequest
	if err := decodeJSONBody(w, r, vlan2BodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid AP guest zone request")
		return
	}
	if !in.AcknowledgeReconnect {
		writeError(w, http.StatusBadRequest, "acknowledge that the Wi-Fi radios reload and clients may reconnect")
		return
	}
	if !validUUID(in.APDeviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !vlanplan.ValidNetworkName(in.Name) {
		writeError(w, http.StatusBadRequest, "name must be 1-12 lowercase letters, digits or underscores, and not lan, wan or loopback")
		return
	}
	if !validSSID(strings.TrimSpace(in.SSID)) {
		writeError(w, http.StatusBadRequest, "the SSID must be 1 to 32 printable characters")
		return
	}
	subnetRaw := strings.TrimSpace(in.Subnet)
	if subnetRaw == "" {
		subnetRaw = vlan2DefaultGuestSubnet
	}
	subnet, msg := vlanplan.ParseSubnet(subnetRaw)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var name, role, address string
	err := a.db.QueryRow(r.Context(), `SELECT name, role, address FROM devices WHERE id=$1`, in.APDeviceID).Scan(&name, &role, &address)
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the device")
		return
	}
	if role != "access_point" {
		writeError(w, http.StatusBadRequest, "choose an access point; the AP-local guest zone is only for an access point on a wireless backhaul")
		return
	}
	links, err := loadLinks(r.Context(), a.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the network links")
		return
	}
	wireless := false
	for _, l := range links {
		if l.ChildKind == linkDevice && l.ChildID == in.APDeviceID && l.Medium == mediumWifiBackhaul {
			wireless = true
			break
		}
	}
	cfg, msg := a.readVLANApplyConfig(r.Context(), in.APDeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	passphrase := in.Passphrase
	generated := passphrase == ""
	if generated {
		if passphrase, err = generateWifiPassphrase(); err != nil {
			writeError(w, http.StatusInternalServerError, "could not generate a passphrase")
			return
		}
	} else if !validWifiPassphrase(passphrase) {
		writeError(w, http.StatusBadRequest, "the passphrase must be 8 to 63 printable characters")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "guest Wi-Fi is disabled: server encryption key is not configured")
		return
	}
	findings := []vlanPlanFinding{}
	input := vlan2Input(cfg, in.APDeviceID, name, role, address)
	dnsmasqMissing := false
	if pkgs, ok := a.devicePackageNames(r.Context(), in.APDeviceID); ok {
		dnsmasqMissing = true
		for _, p := range pkgs {
			if p == "dnsmasq" || strings.HasPrefix(p, "dnsmasq-") {
				dnsmasqMissing = false
				break
			}
		}
	}
	plan := vlanplan.PlanAPGuestZone(&input, vlanplan.APGuestOptions{
		DnsmasqMissing: dnsmasqMissing,
		Name:           in.Name, Subnet: subnet, SSID: strings.TrimSpace(in.SSID),
		Encryption:       vlanSSIDEncryptionFor(a.deviceWifiPackageInfo(r.Context(), in.APDeviceID)),
		WirelessBackhaul: wireless,
	}, &findings)
	if plan.Status == "blocked" {
		writeError(w, http.StatusBadRequest, plan.Reason)
		return
	}
	plain, secretChanges := splitVLAN2SecretChanges(plan.Changes)
	ops, undo, msg := buildVLANApplyOps(plain)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ops = append(ops, vlan2SecretOps(secretChanges)...)
	user := r.Context().Value(userContextKey).(authUser)
	run := vlan2Run{Kind: "ap_guest", DeviceID: in.APDeviceID, DeviceName: name, Network: in.Name,
		Subnet: subnet.String(), SSID: strings.TrimSpace(in.SSID), Ops: ops, UndoOps: undo,
		Changes: plan.Changes, Findings: findings, guards: vlanApplyGuards(cfg, ops)}
	run, err = a.storeVLAN2Preview(r.Context(), key, user.ID, run, passphrase)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the guest zone preview")
		return
	}
	out := struct {
		vlan2Run
		Passphrase string `json:"passphrase,omitempty"`
	}{vlan2Run: run}
	if generated {
		out.Passphrase = passphrase
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) applyVLAN2(w http.ResponseWriter, r *http.Request) {
	a.startVLAN2(w, r, false)
}

func (a *app) undoVLAN2(w http.ResponseWriter, r *http.Request) {
	a.startVLAN2(w, r, true)
}

// startVLAN2 runs one stored preview or undo through the V4 engine. The guest passphrase
// is opened only for an apply and is never written to the run row or the audit log.
func (a *app) startVLAN2(w http.ResponseWriter, r *http.Request, undo bool) {
	if !require(w, r, "start_v_l_a_n2") {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	run, err := scanVLAN2Run(a.db.QueryRow(r.Context(), `SELECT `+vlan2RunColumns+` FROM vlan2_runs WHERE id=$1`, id))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "preview not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the preview")
		return
	}
	if run.Kind == "ap_guest" {
		var ack struct {
			AcknowledgeReconnect bool `json:"acknowledge_reconnect"`
		}
		if err := decodeJSONBody(w, r, 512, &ack); err != nil || !ack.AcknowledgeReconnect {
			writeError(w, http.StatusBadRequest, "acknowledge that the Wi-Fi radios reload and clients may reconnect")
			return
		}
	}
	if undo {
		if run.Status != "applied" {
			writeError(w, http.StatusConflict, "this change is not applied")
			return
		}
	} else {
		if run.Status != "previewed" {
			writeError(w, http.StatusConflict, "this preview is no longer runnable")
			return
		}
		if time.Now().After(run.ExpiresAt) {
			writeError(w, http.StatusConflict, "this preview expired; preview again")
			return
		}
	}
	cfg, msg := a.readVLANApplyConfig(r.Context(), run.DeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	want := run.guards
	if undo {
		want = run.appliedGuard
	}
	if len(want) > 0 || run.Avahi == nil {
		if !vlanApplyGuardsMatch(cfg, want) {
			writeError(w, http.StatusConflict, "the device configuration changed since this preview; preview again")
			return
		}
	}
	if !undo && run.Avahi != nil {
		lan, dev := vlanplan.MDNSInterfaces(cfg, run.Network)
		if len(run.Avahi.Interfaces) != 2 || run.Avahi.Interfaces[0] != lan || run.Avahi.Interfaces[1] != dev {
			writeError(w, http.StatusConflict, "the network interfaces changed since this preview; preview again")
			return
		}
	}
	ops := run.Ops
	if undo {
		ops = run.UndoOps
	}
	if len(ops) == 0 && run.Avahi == nil {
		writeError(w, http.StatusConflict, "this change has no recorded operations to run")
		return
	}
	var secret string
	if !undo && run.Kind == "ap_guest" {
		key, err := encryptionKey()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "guest Wi-Fi is disabled: server encryption key is not configured")
			return
		}
		var ciphertext []byte
		if err := a.db.QueryRow(r.Context(), `SELECT secret_ciphertext FROM vlan2_runs WHERE id=$1`, id).Scan(&ciphertext); err != nil || len(ciphertext) == 0 {
			writeError(w, http.StatusConflict, "the sealed passphrase is missing; preview again")
			return
		}
		plain, err := openSecret(key, ciphertext, vlan2AAD(id, run.DeviceID))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not open the sealed passphrase")
			return
		}
		secret = string(plain)
	}
	status := "applying"
	if undo {
		status = "undoing"
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	defer tx.Rollback(r.Context())
	if msg, err := claimDevice(r.Context(), tx, run.DeviceID, nil); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	var live int
	if err := tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM vlan2_runs WHERE status IN ('applying','undoing')`).Scan(&live); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if live > 0 {
		writeError(w, http.StatusConflict, "another VLAN phase 2 change is running")
		return
	}
	expectedStatus := "previewed"
	if undo {
		expectedStatus = "applied"
	}
	tag, err := tx.Exec(r.Context(), `UPDATE vlan2_runs SET status=$2, started_at=NOW(), finished_at=NULL, detail='' WHERE id=$1 AND status=$3`, id, status, expectedStatus)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "another VLAN phase 2 change is running")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "this change is no longer in a runnable state")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if err := insertAuditEvent(r.Context(), tx, user.ID, "vlan2."+run.Kind, "device", run.DeviceID,
		map[string]any{"run_id": id, "network": run.Network, "phase": "start", "undo": undo}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the change")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the change")
		return
	}
	started := time.Now().UTC()
	run.Status, run.StartedAt = status, &started
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), vlan2RunBudget)
		defer cancel()
		unlock := a.vlanAPApplyLocks.lock(run.DeviceID)
		defer unlock()
		var detail string
		var guards map[string]string
		if run.Avahi != nil {
			detail, guards = a.runVLAN2MDNS(ctx, run, ops, undo, user.ID)
		} else {
			detail, guards = a.applyVLANOps(ctx, run.DeviceID, ops, user.ID, secret)
		}
		final := vlan2FinalStatus(undo, guards != nil)
		a.finishVLAN2(id, run, final, detail, guards, undo, user.ID)
	}()
	writeJSON(w, http.StatusAccepted, run)
}

func (a *app) finishVLAN2(id int64, run vlan2Run, status, detail string, guards map[string]string, undo bool, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	guardsJSON, _ := json.Marshal(guards)
	a.finishRun(ctx, fmt.Sprintf("vlan2 run %d", id), func(ctx context.Context, q runResultExec) error {
		var err error
		if undo {
			_, err = q.Exec(ctx, `UPDATE vlan2_runs SET status=$2, detail=$3, secret_ciphertext=NULL,
				undone_at=CASE WHEN $2='undone' THEN NOW() ELSE undone_at END, finished_at=NOW() WHERE id=$1`, id, status, detail)
		} else {
			_, err = q.Exec(ctx, `UPDATE vlan2_runs SET status=$2, detail=$3, applied_guards=$4, secret_ciphertext=NULL,
				finished_at=NOW() WHERE id=$1`, id, status, detail, string(guardsJSON))
		}
		return err
	}, func(ctx context.Context, tx pgx.Tx) error {
		return insertAuditEvent(ctx, tx, userID, "vlan2."+run.Kind, "device", run.DeviceID,
			map[string]any{"run_id": id, "network": run.Network, "phase": "finish", "result": status, "undo": undo})
	})
}

// listVLAN2 serves GET /api/network/vlan2/runs.
func (a *app) listVLAN2(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_v_l_a_n2") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+vlan2RunColumns+` FROM vlan2_runs ORDER BY id DESC LIMIT 20`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load VLAN phase 2 runs")
		return
	}
	defer rows.Close()
	out := []vlan2Run{}
	for rows.Next() {
		run, err := scanVLAN2Run(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read VLAN phase 2 runs")
			return
		}
		out = append(out, run)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read VLAN phase 2 runs")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// readAvahiState reads /etc/avahi/avahi-daemon.conf and the init script state.
func (a *app) readAvahiState(ctx context.Context, deviceID string) (avahiState, error) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return avahiState{}, fmt.Errorf("could not load the device credential")
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return avahiState{}, fmt.Errorf("could not open a verified SSH session to the device")
	}
	defer session.Close()
	return readAvahi(session)
}

func (a *app) avahiDeps(ctx context.Context, deviceID string) avahiDeps {
	return avahiDeps{open: func() (*deviceSession, error) {
		target, err := a.loadDeviceTarget(ctx, deviceID)
		if err != nil {
			return nil, err
		}
		return openDeviceSession(ctx, target, changeStepTimeout)
	}}
}

// runVLAN2MDNS applies or undoes one V9 run: the avahi file first (own backup, timer and
// read-back), then the firewall rule through the V4 engine. If the second step fails the
// first is put back, so a failed run leaves nothing half done.
func (a *app) runVLAN2MDNS(ctx context.Context, run vlan2Run, ops []vlanApplyOp, undo bool, userID string) (string, map[string]string) {
	spec := *run.Avahi
	deps := a.avahiDeps(ctx, run.DeviceID)
	forward, back := func(c string) string { return avahiEnabledContent(c, spec) }, func(c string) string { return avahiRevertedContent(c, spec) }
	forwardOn, backOn := true, spec.WasEnabled
	hash := spec.BeforeHash
	if undo {
		forward, back = back, forward
		forwardOn, backOn = backOn, forwardOn
		hash = ""
	}
	if r := updateAvahiConf(deps, hash, forward, forwardOn); r.Status != avahiApplied {
		return "avahi reflector: " + r.Detail, nil
	}
	guards := map[string]string{}
	if len(ops) > 0 {
		detail, g := a.applyVLANOps(ctx, run.DeviceID, ops, userID, "")
		if g == nil {
			if r := updateAvahiConf(deps, "", back, backOn); r.Status != avahiApplied {
				detail += "; the avahi reflector settings could not be put back: " + r.Detail
			}
			return detail, nil
		}
		guards = g
	}
	return "applied, verified over a fresh connection, and confirmed", guards
}

// getFeatureGates serves GET /api/feature-gates. Always registered, so pages can say plainly
// when a feature still in lab testing is not available. It only reports compile-time gates.
func (a *app) getFeatureGates(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "feature_gates") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{
		"vlan2":            vlan2Unlocked,
		"ap_only":          apOnlyUnlocked,
		"guest_bot_create": guestBotCreateUnlocked,
		"led_status":       ledStatusUnlocked,
		"geo_block":        geoBlockUnlocked,
	})
}
