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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// VLAN Wi-Fi mapping, phase V5b (plan.md Section 10, docs/vlans.md). One AP at a
// time: add a new SSID as one wifi-iface section per radio, mapped to the VLAN interface
// that V5a created. The passphrase is sealed at rest and never stored in ops or changes;
// a placeholder in the operations is replaced only while staging on the device. Apply and
// undo use the V4 engine's 60 second rollback, fresh read-back and inverse.

const (
	vlanSSIDBodyLimit      = 4 << 10
	vlanSSIDPreviewTTL     = 10 * time.Minute
	vlanSSIDRunBudget      = 2 * time.Minute
	vlanSSIDKeyPlaceholder = "omv"
	vlanSSIDEncryption     = "sae-mixed"
)

type vlanSSIDRun struct {
	ID              int64          `json:"id"`
	APApplyID       int64          `json:"ap_apply_id,omitempty"`
	RouterApplyID   int64          `json:"router_apply_id,omitempty"`
	APDeviceID      string         `json:"ap_device_id"`
	APName          string         `json:"ap_name"`
	VLANID          int            `json:"vlan_id"`
	Name            string         `json:"name"`
	SSID            string         `json:"ssid"`
	Generated       bool           `json:"generated"`
	Mode            string         `json:"mode,omitempty"`
	ExistingSection string         `json:"existing_section,omitempty"`
	Status          string         `json:"status"`
	Detail          string         `json:"detail,omitempty"`
	Ops             []vlanApplyOp  `json:"ops"`
	UndoOps         []vlanApplyOp  `json:"undo_ops,omitempty"`
	Changes         []configChange `json:"changes"`
	CreatedAt       time.Time      `json:"created_at"`
	ExpiresAt       time.Time      `json:"expires_at"`
	StartedAt       *time.Time     `json:"started_at,omitempty"`
	FinishedAt      *time.Time     `json:"finished_at,omitempty"`
	UndoneAt        *time.Time     `json:"undone_at,omitempty"`
	guards          map[string]string
	appliedGuard    map[string]string
}

const vlanSSIDColumns = `id,COALESCE(ap_apply_id,0),COALESCE(router_apply_id,0),ap_device_id::text,ap_name,vlan_id,name,ssid,generated,mode,existing_section,status,detail,
	guards,applied_guards,ops,undo_ops,changes,created_at,expires_at,started_at,finished_at,undone_at`

func scanVLANSSIDRun(row pgx.Row) (vlanSSIDRun, error) {
	var r vlanSSIDRun
	var guards, appliedGuards, ops, undoOps, changes []byte
	err := row.Scan(&r.ID, &r.APApplyID, &r.RouterApplyID, &r.APDeviceID, &r.APName, &r.VLANID, &r.Name, &r.SSID, &r.Generated, &r.Mode, &r.ExistingSection,
		&r.Status, &r.Detail, &guards, &appliedGuards, &ops, &undoOps, &changes,
		&r.CreatedAt, &r.ExpiresAt, &r.StartedAt, &r.FinishedAt, &r.UndoneAt)
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(guards, &r.guards)
	_ = json.Unmarshal(appliedGuards, &r.appliedGuard)
	if json.Unmarshal(ops, &r.Ops) != nil {
		log.Printf("vlan SSID run %d: could not read the stored operations", r.ID)
		r.Ops = []vlanApplyOp{}
	}
	if json.Unmarshal(undoOps, &r.UndoOps) != nil {
		r.UndoOps = []vlanApplyOp{}
	}
	if json.Unmarshal(changes, &r.Changes) != nil {
		r.Changes = []configChange{}
	}
	return r, nil
}

func vlanSSIDAAD(id int64, deviceID string) string {
	return fmt.Sprintf("openmanage:vlan-ssid:%d:%s", id, deviceID)
}

func vlanSSIDSlug(ssid string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(ssid) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
		if b.Len() >= 8 {
			break
		}
	}
	if b.Len() == 0 {
		return "ssid"
	}
	return b.String()
}

func vlanSSIDEncryptionFor(info wifiPackageInfo) string {
	if info.Variant == variantBasic || info.Variant == variantMini {
		return "psk2"
	}
	return vlanSSIDEncryption
}

func vlanRADIUSConfigured(cfg uciConfig, sec string) bool {
	base := "wireless." + sec + "."
	for _, opt := range []string{"auth_server", "acct_server", "dae_server", "auth_secret", "acct_secret"} {
		if strings.TrimSpace(cfg[base+opt]) != "" {
			return true
		}
	}
	enc := strings.ToLower(strings.TrimSpace(cfg[base+"encryption"]))
	switch enc {
	case "wpa", "wpa2", "wpa3", "wpa-mixed", "wpa3-mixed", "wpa3-192":
		return true
	}
	return strings.Contains(enc, "eap")
}

// checkVLANSSIDSafety enforces V5b/V7 Wi-Fi guards before generating ops: fail closed on
// unknown wpad variant, refuse DFS channels (52-144), and keep RADIUS disabled.
func checkVLANSSIDSafety(cfg uciConfig, info wifiPackageInfo, mode, existingSec, existingSSID string) string {
	if info.Variant == variantUnknown {
		return "cannot tell which Wi-Fi package (wpad) is installed on this device; run an inventory check on Updates first"
	}
	for _, radio := range uciSections(cfg, "wireless", "wifi-device") {
		band := strings.ToLower(strings.TrimSpace(cfg["wireless."+radio+".band"]))
		if band == "2g" || band == "6g" {
			continue
		}
		rawCh := strings.TrimSpace(cfg["wireless."+radio+".channel"])
		if ch, err := strconv.Atoi(rawCh); err == nil && advisorDFSChannel("5g", ch) {
			return fmt.Sprintf("radio %s is on DFS channel %d (52-144); move it to a non-DFS channel first", radio, ch)
		}
	}
	if mode == "move" {
		if existingSec != "" {
			if !uciSectionPattern.MatchString(existingSec) || cfg["wireless."+existingSec] != "wifi-iface" {
				return "choose an existing Wi-Fi SSID section on this device"
			}
			if vlanRADIUSConfigured(cfg, existingSec) {
				return "RADIUS/enterprise authentication is off and is not supported here"
			}
		} else if existingSSID != "" {
			matched := false
			for _, sec := range uciSections(cfg, "wireless", "wifi-iface") {
				if strings.TrimSpace(cfg["wireless."+sec+".ssid"]) != existingSSID {
					continue
				}
				if m := strings.TrimSpace(cfg["wireless."+sec+".mode"]); m != "" && m != "ap" {
					continue
				}
				matched = true
				if vlanRADIUSConfigured(cfg, sec) {
					return "RADIUS/enterprise authentication is off and is not supported here"
				}
			}
			if !matched {
				return "no AP Wi-Fi network with that name was found on this device"
			}
		} else {
			return "choose an existing Wi-Fi name or section on this device"
		}
	}
	return ""
}

// vlanSSIDPlan builds the sections and operations. The key is a placeholder; the real
// passphrase is supplied only when staging.
func vlanSSIDPlan(cfg uciConfig, name, ssid, slug string, isolate bool, encryption string) ([]vlanApplyOp, []vlanApplyOp, []configChange, string) {
	if encryption == "" {
		encryption = vlanSSIDEncryption
	}
	radios := uciSections(cfg, "wireless", "wifi-device")
	if len(radios) == 0 {
		return nil, nil, nil, "the device reports no Wi-Fi radios"
	}
	if len(radios) > 8 {
		return nil, nil, nil, "the device reports too many radios"
	}
	for _, sec := range uciSections(cfg, "wireless", "wifi-iface") {
		if cfg["wireless."+sec+".ssid"] == ssid {
			return nil, nil, nil, "this SSID already exists on the device"
		}
	}
	var ops, undo []vlanApplyOp
	var changes []configChange
	for _, radio := range radios {
		if !uciSectionPattern.MatchString(radio) {
			return nil, nil, nil, "an unexpected radio name was returned by the device"
		}
		section := freeSectionName(cfg, "wireless", "omv_"+slug+"_"+radio)
		if sectionExists(cfg, "wireless", section) {
			return nil, nil, nil, "a Wi-Fi section named " + section + " already exists on the device"
		}
		ops = append(ops, vlanApplyOp{Kind: "add_section", Config: "wireless", Section: section, Type: "wifi-iface"})
		changes = append(changes, configChange{Path: "wireless." + section, Kind: "added", New: "wifi-iface"})
		options := []struct{ key, value string }{
			{"device", radio},
			{"mode", "ap"},
			{"ssid", ssid},
			{"network", name},
			{"encryption", encryption},
		}
		if isolate {
			options = append(options, struct{ key, value string }{"isolate", "1"})
		}
		for _, o := range options {
			ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "wireless", Section: section, Option: o.key, Value: o.value})
			changes = append(changes, configChange{Path: "wireless." + section + "." + o.key, Kind: "added", New: o.value})
		}
		ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "wireless", Section: section, Option: "key",
			Value: vlanSSIDKeyPlaceholder, Secret: true})
		changes = append(changes, configChange{Path: "wireless." + section + ".key", Kind: "added", Redacted: true})
		undo = append([]vlanApplyOp{{Kind: "delete_section", Config: "wireless", Section: section}}, undo...)
	}
	return ops, undo, changes, ""
}

// vlanSSIDMovePlan implements V7: reassign an existing wifi-iface section's network to
// targetNetwork without altering its SSID or passphrase.
func vlanSSIDMovePlan(cfg uciConfig, targetNetwork, existingSec string) (string, []vlanApplyOp, []vlanApplyOp, []configChange, string) {
	if !uciSectionPattern.MatchString(existingSec) || cfg["wireless."+existingSec] != "wifi-iface" {
		return "", nil, nil, nil, "choose an existing Wi-Fi section on this device"
	}
	if mode := strings.TrimSpace(cfg["wireless."+existingSec+".mode"]); mode != "" && mode != "ap" {
		return "", nil, nil, nil, "only AP Wi-Fi sections can be moved to a VLAN"
	}
	if vlanRADIUSConfigured(cfg, existingSec) {
		return "", nil, nil, nil, "RADIUS/enterprise authentication is off and is not supported here"
	}
	oldNet := cfg["wireless."+existingSec+".network"]
	if oldNet == targetNetwork {
		return "", nil, nil, nil, "this SSID already points to " + targetNetwork
	}
	ssid := strings.TrimSpace(cfg["wireless."+existingSec+".ssid"])
	if ssid == "" {
		ssid = existingSec
	}
	ops := []vlanApplyOp{{
		Kind: "set_option", Config: "wireless", Section: existingSec,
		Option: "network", Value: targetNetwork,
	}}
	var undo []vlanApplyOp
	changeKind := "changed"
	if oldNet == "" {
		changeKind = "added"
		undo = []vlanApplyOp{{Kind: "delete_option", Config: "wireless", Section: existingSec, Option: "network"}}
	} else {
		undo = []vlanApplyOp{{Kind: "set_option", Config: "wireless", Section: existingSec, Option: "network", Value: oldNet}}
	}
	changes := []configChange{{
		Path: "wireless." + existingSec + ".network",
		Kind: changeKind,
		Old:  oldNet,
		New:  targetNetwork,
	}}
	return ssid, ops, undo, changes, ""
}

// vlanSSIDMoveBySSIDPlan moves every AP wifi-iface section matching targetSSID on this device
// onto targetNetwork in one atomic batch, keeping the Wi-Fi name and passphrase unchanged.
func vlanSSIDMoveBySSIDPlan(cfg uciConfig, targetNetwork, targetSSID string) (string, string, []vlanApplyOp, []vlanApplyOp, []configChange, string) {
	targetSSID = strings.TrimSpace(targetSSID)
	if targetSSID == "" {
		return "", "", nil, nil, nil, "choose an existing Wi-Fi name on this device"
	}
	var matchedSections []string
	var ops, undo []vlanApplyOp
	var changes []configChange
	foundAny := false
	for _, sec := range uciSections(cfg, "wireless", "wifi-iface") {
		if strings.TrimSpace(cfg["wireless."+sec+".ssid"]) != targetSSID {
			continue
		}
		if mode := strings.TrimSpace(cfg["wireless."+sec+".mode"]); mode != "" && mode != "ap" {
			continue
		}
		foundAny = true
		if vlanRADIUSConfigured(cfg, sec) {
			return "", "", nil, nil, nil, "RADIUS/enterprise authentication is off and is not supported here"
		}
		oldNet := cfg["wireless."+sec+".network"]
		if oldNet == targetNetwork {
			continue
		}
		matchedSections = append(matchedSections, sec)
		ops = append(ops, vlanApplyOp{
			Kind: "set_option", Config: "wireless", Section: sec,
			Option: "network", Value: targetNetwork,
		})
		changeKind := "changed"
		if oldNet == "" {
			changeKind = "added"
			undo = append(undo, vlanApplyOp{Kind: "delete_option", Config: "wireless", Section: sec, Option: "network"})
		} else {
			undo = append(undo, vlanApplyOp{Kind: "set_option", Config: "wireless", Section: sec, Option: "network", Value: oldNet})
		}
		changes = append(changes, configChange{
			Path: "wireless." + sec + ".network",
			Kind: changeKind,
			Old:  oldNet,
			New:  targetNetwork,
		})
	}
	if !foundAny {
		return "", "", nil, nil, nil, "no AP Wi-Fi network with that name was found on this device"
	}
	if len(ops) == 0 {
		return "", "", nil, nil, nil, "this SSID already points to " + targetNetwork
	}
	return targetSSID, strings.Join(matchedSections, ","), ops, undo, changes, ""
}

// readWifiPackageInfoLive reads the installed package list from the device when no stored
// inventory names the Wi-Fi package. The SSID preview needs the variant to choose the
// encryption, so a missing inventory must not block it. The read is the same read-only
// inventory the Updates page uses, and it is stored for the pages that read the store.
func (a *app) readWifiPackageInfoLive(ctx context.Context, deviceID string) wifiPackageInfo {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return wifiPackageInfo{Variant: variantUnknown}
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return wifiPackageInfo{Variant: variantUnknown}
	}
	defer session.Close()
	res := session.run(firmwareInventoryOperation)
	if res.Status != "ok" {
		return wifiPackageInfo{Variant: variantUnknown}
	}
	a.ingestInventoryOutput(ctx, ingestSourceRefresh, deviceID, res.Output)
	manifest, err := parseFirmwareInventory(res.Output)
	if err != nil {
		return wifiPackageInfo{Variant: variantUnknown}
	}
	names := make([]string, 0, len(manifest.Packages))
	for _, p := range manifest.Packages {
		names = append(names, p.Name)
	}
	return classifyHostapd(names)
}

type vlanSSIDPreviewRequest struct {
	APApplyID            int64  `json:"ap_apply_id,omitempty"`
	RouterApplyID        int64  `json:"router_apply_id,omitempty"`
	Mode                 string `json:"mode,omitempty"` // "" / "new", or "move" (V7)
	ExistingSection      string `json:"existing_section,omitempty"`
	SSID                 string `json:"ssid,omitempty"`
	Passphrase           string `json:"passphrase,omitempty"`
	AcknowledgeReconnect bool   `json:"acknowledge_reconnect,omitempty"`
}

type vlanSSIDPreview struct {
	vlanSSIDRun
	Passphrase string `json:"passphrase,omitempty"`
}

// previewVLANSSID serves POST /api/network/vlan-ssid-applies/preview.
func (a *app) previewVLANSSID(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{vlanObservationOperation, settingsExportOperation}) {
		return
	}
	var in vlanSSIDPreviewRequest
	if err := decodeJSONBody(w, r, vlanSSIDBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid Wi-Fi mapping request")
		return
	}
	if (in.APApplyID <= 0 && in.RouterApplyID <= 0) || (in.APApplyID > 0 && in.RouterApplyID > 0) {
		writeError(w, http.StatusBadRequest, "choose either an applied AP run or a router VLAN apply run")
		return
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = "new"
	}
	if mode != "new" && mode != "move" {
		writeError(w, http.StatusBadRequest, "mode must be new or move")
		return
	}
	if mode == "move" && !in.AcknowledgeReconnect {
		writeError(w, http.StatusBadRequest, "acknowledge that moving an existing SSID makes its clients reconnect")
		return
	}

	var targetDeviceID, targetDeviceName, netName, preset string
	var vlanID int
	var apApplyID, routerApplyID int64
	if in.APApplyID > 0 {
		apRun, err := scanVLANAPApplyRun(a.db.QueryRow(r.Context(), `SELECT `+vlanAPApplyColumns+` FROM vlan_ap_apply_runs WHERE id=$1`, in.APApplyID))
		if err == pgx.ErrNoRows {
			writeError(w, http.StatusNotFound, "AP apply not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the AP apply")
			return
		}
		if apRun.Status != "applied" {
			writeError(w, http.StatusConflict, "apply the VLAN on this access point first")
			return
		}
		apApplyID = apRun.ID
		targetDeviceID, targetDeviceName, vlanID, netName, preset = apRun.APDeviceID, apRun.APName, apRun.VLANID, apRun.Name, apRun.Preset
	} else {
		rRun, err := scanVLANApplyRun(a.db.QueryRow(r.Context(), `SELECT `+vlanApplyRunColumns+` FROM vlan_apply_runs WHERE id=$1`, in.RouterApplyID))
		if err == pgx.ErrNoRows {
			writeError(w, http.StatusNotFound, "router VLAN apply not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not load the router VLAN apply")
			return
		}
		if rRun.Status != "applied" {
			writeError(w, http.StatusConflict, "apply the VLAN on the router first")
			return
		}
		routerApplyID = rRun.ID
		targetDeviceID, targetDeviceName, vlanID, netName, preset = rRun.RouterDeviceID, rRun.RouterName, rRun.VLANID, rRun.Name, rRun.Preset
	}

	cfg, msg := a.readVLANApplyConfig(r.Context(), targetDeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	netInfo := parseNetworkConfig(cfg)
	iface, ok := findInterface(cfg, netName)
	wantBridgeVLAN := netInfo.Bridge + "." + strconv.Itoa(vlanID)
	wantRouterBridge := "br-" + netName
	devOpt := cfg["network."+iface+".device"]
	if !ok || (in.APApplyID > 0 && devOpt != wantBridgeVLAN) || (in.RouterApplyID > 0 && devOpt != wantBridgeVLAN && devOpt != wantRouterBridge) {
		writeError(w, http.StatusConflict, "the device does not carry this VLAN interface yet; apply the VLAN first")
		return
	}

	pkgInfo := a.deviceWifiPackageInfo(r.Context(), targetDeviceID)
	if pkgInfo.Variant == variantUnknown {
		pkgInfo = a.readWifiPackageInfoLive(r.Context(), targetDeviceID)
	}
	if safetyMsg := checkVLANSSIDSafety(cfg, pkgInfo, mode, strings.TrimSpace(in.ExistingSection), strings.TrimSpace(in.SSID)); safetyMsg != "" {
		writeError(w, http.StatusConflict, safetyMsg)
		return
	}

	var ssid string
	var existingSecRecord string
	var generated bool
	var passphrase string
	var ops, undo []vlanApplyOp
	var changes []configChange
	if mode == "move" {
		existingSec := strings.TrimSpace(in.ExistingSection)
		if existingSec != "" {
			existingSecRecord = existingSec
			ssid, ops, undo, changes, msg = vlanSSIDMovePlan(cfg, netName, existingSec)
		} else {
			ssid, existingSecRecord, ops, undo, changes, msg = vlanSSIDMoveBySSIDPlan(cfg, netName, strings.TrimSpace(in.SSID))
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	} else {
		ssid = strings.TrimSpace(in.SSID)
		if !validSSID(ssid) {
			writeError(w, http.StatusBadRequest, "the SSID must be 1 to 32 printable characters")
			return
		}
		generated = in.Passphrase == ""
		passphrase = in.Passphrase
		if generated {
			var err error
			if passphrase, err = generateWifiPassphrase(); err != nil {
				writeError(w, http.StatusInternalServerError, "could not generate a passphrase")
				return
			}
		} else if !validWifiPassphrase(passphrase) {
			writeError(w, http.StatusBadRequest, "the passphrase must be 8 to 63 printable characters")
			return
		}
		isolate := preset == "guest"
		ops, undo, changes, msg = vlanSSIDPlan(cfg, netName, ssid, vlanSSIDSlug(ssid), isolate, vlanSSIDEncryptionFor(pkgInfo))
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}

	guards := vlanApplyGuards(cfg, ops)
	var key []byte
	if mode == "new" {
		var err error
		if key, err = encryptionKey(); err != nil {
			writeError(w, http.StatusServiceUnavailable, "Wi-Fi passphrases are disabled: server encryption key is not configured")
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	now := time.Now().UTC()
	changesJSON, _ := json.Marshal(changes)
	opsJSON, _ := json.Marshal(ops)
	undoJSON, _ := json.Marshal(undo)
	guardsJSON, _ := json.Marshal(guards)
	if _, err := a.db.Exec(r.Context(), `UPDATE vlan_ssid_runs SET status='expired', detail='replaced by a newer preview',
		secret_ciphertext=NULL, finished_at=NOW() WHERE ap_device_id=$1 AND status='previewed'`, targetDeviceID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Wi-Fi mapping preview")
		return
	}
	var id int64
	err := a.db.QueryRow(r.Context(), `INSERT INTO vlan_ssid_runs
		(ap_apply_id,router_apply_id,ap_device_id,ap_name,vlan_id,name,ssid,generated,mode,existing_section,status,guards,ops,undo_ops,changes,created_by,expires_at)
		VALUES (NULLIF($1,0),NULLIF($2,0),$3,$4,$5,$6,$7,$8,$9,$10,'previewed',$11,$12,$13,$14,$15,$16) RETURNING id`,
		apApplyID, routerApplyID, targetDeviceID, targetDeviceName, vlanID, netName, ssid, generated, mode, existingSecRecord,
		string(guardsJSON), string(opsJSON), string(undoJSON), string(changesJSON), user.ID, now.Add(vlanSSIDPreviewTTL)).Scan(&id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Wi-Fi mapping preview")
		return
	}
	if mode == "new" {
		ciphertext, err := sealSecret(key, []byte(passphrase), vlanSSIDAAD(id, targetDeviceID))
		if err != nil {
			_, _ = a.db.Exec(r.Context(), `DELETE FROM vlan_ssid_runs WHERE id=$1`, id)
			writeError(w, http.StatusInternalServerError, "could not seal the passphrase")
			return
		}
		if _, err := a.db.Exec(r.Context(), `UPDATE vlan_ssid_runs SET secret_ciphertext=$2 WHERE id=$1`, id, ciphertext); err != nil {
			_, _ = a.db.Exec(r.Context(), `DELETE FROM vlan_ssid_runs WHERE id=$1`, id)
			writeError(w, http.StatusInternalServerError, "could not save the Wi-Fi mapping preview")
			return
		}
	}
	run := vlanSSIDRun{ID: id, APApplyID: apApplyID, RouterApplyID: routerApplyID, APDeviceID: targetDeviceID, APName: targetDeviceName,
		VLANID: vlanID, Name: netName, SSID: ssid, Generated: generated, Mode: mode, ExistingSection: existingSecRecord,
		Status: "previewed", Ops: ops, UndoOps: undo, Changes: changes, CreatedAt: now, ExpiresAt: now.Add(vlanSSIDPreviewTTL), guards: guards}
	out := vlanSSIDPreview{vlanSSIDRun: run}
	if generated {
		out.Passphrase = passphrase
	}
	writeJSON(w, http.StatusOK, out)
}

type vlanSSIDAck struct {
	AcknowledgeReconnect bool `json:"acknowledge_reconnect"`
}

func (a *app) applyVLANSSID(w http.ResponseWriter, r *http.Request) {
	a.startVLANSSID(w, r, false)
}

func (a *app) undoVLANSSID(w http.ResponseWriter, r *http.Request) {
	a.startVLANSSID(w, r, true)
}

// vlanSSIDAPReady re-checks the V5a/V4 precondition at apply time: the underlying VLAN
// run is still applied and the target device still carries the VLAN interface.
func (a *app) vlanSSIDAPReady(ctx context.Context, run vlanSSIDRun) string {
	if run.APApplyID > 0 {
		apRun, err := scanVLANAPApplyRun(a.db.QueryRow(ctx, `SELECT `+vlanAPApplyColumns+` FROM vlan_ap_apply_runs WHERE id=$1`, run.APApplyID))
		if err != nil || apRun.Status != "applied" {
			return "the access point VLAN run is no longer applied; apply V5a again"
		}
		cfg, msg := a.readVLANApplyConfig(ctx, run.APDeviceID)
		if msg != "" {
			return msg
		}
		netInfo := parseNetworkConfig(cfg)
		iface, ok := findInterface(cfg, run.Name)
		want := netInfo.Bridge + "." + strconv.Itoa(run.VLANID)
		if !ok || cfg["network."+iface+".device"] != want {
			return "the access point no longer carries the VLAN interface; apply V5a again"
		}
		return ""
	}
	rRun, err := scanVLANApplyRun(a.db.QueryRow(ctx, `SELECT `+vlanApplyRunColumns+` FROM vlan_apply_runs WHERE id=$1`, run.RouterApplyID))
	if err != nil || rRun.Status != "applied" {
		return "the router VLAN run is no longer applied; apply the router change again"
	}
	cfg, msg := a.readVLANApplyConfig(ctx, run.APDeviceID)
	if msg != "" {
		return msg
	}
	netInfo := parseNetworkConfig(cfg)
	iface, ok := findInterface(cfg, run.Name)
	wantBridgeVLAN := netInfo.Bridge + "." + strconv.Itoa(run.VLANID)
	wantRouterBridge := "br-" + run.Name
	devOpt := cfg["network."+iface+".device"]
	if !ok || (devOpt != wantBridgeVLAN && devOpt != wantRouterBridge) {
		return "the router no longer carries this VLAN interface; apply the router change again"
	}
	return ""
}

func (a *app) startVLANSSID(w http.ResponseWriter, r *http.Request, undo bool) {
	if !require(w, r, "start_v_l_a_n_s_s_i_d") {
		return
	}
	var ack vlanSSIDAck
	if err := decodeJSONBody(w, r, 512, &ack); err != nil || !ack.AcknowledgeReconnect {
		writeError(w, http.StatusBadRequest, "acknowledge that Wi-Fi clients may briefly reconnect")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid Wi-Fi mapping id")
		return
	}
	run, err := scanVLANSSIDRun(a.db.QueryRow(r.Context(), `SELECT `+vlanSSIDColumns+` FROM vlan_ssid_runs WHERE id=$1`, id))
	if err == pgx.ErrNoRows {
		writeError(w, http.StatusNotFound, "Wi-Fi mapping preview not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the Wi-Fi mapping")
		return
	}
	if undo {
		if run.Status != "applied" && run.Status != "failed" {
			writeError(w, http.StatusConflict, "this SSID is not applied")
			return
		}
	} else {
		if run.Status != "previewed" {
			writeError(w, http.StatusConflict, "this preview is no longer runnable")
			return
		}
		if time.Now().After(run.ExpiresAt) {
			a.wipeVLANSSIDSecret(r.Context(), id)
			writeError(w, http.StatusConflict, "this preview expired; preview again")
			return
		}
		if msg := a.vlanSSIDAPReady(r.Context(), run); msg != "" {
			// Transient: the AP may be unreachable now. Keep the sealed passphrase so a
			// retry does not generate a different one that was already shared.
			writeError(w, http.StatusConflict, msg)
			return
		}
	}
	cfg, msg := a.readVLANApplyConfig(r.Context(), run.APDeviceID)
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if undo && len(run.appliedGuard) > 0 && !vlanApplyGuardsMatch(cfg, run.appliedGuard) {
		writeError(w, http.StatusConflict, "the access point configuration changed since the SSID was applied; remove it by hand or preview again")
		return
	}
	if !undo && !vlanApplyGuardsMatch(cfg, run.guards) {
		a.wipeVLANSSIDSecret(r.Context(), id)
		writeError(w, http.StatusConflict, "the access point configuration changed since this preview; preview again")
		return
	}
	ops := run.Ops
	if undo {
		ops = run.UndoOps
	}
	if len(ops) == 0 {
		writeError(w, http.StatusConflict, "this change has no recorded operations to run")
		return
	}
	var passphrase string
	if !undo && run.Mode != "move" {
		key, err := encryptionKey()
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "Wi-Fi passphrases are disabled: server encryption key is not configured")
			return
		}
		var ciphertext []byte
		if err := a.db.QueryRow(r.Context(), `SELECT secret_ciphertext FROM vlan_ssid_runs WHERE id=$1`, id).Scan(&ciphertext); err != nil || len(ciphertext) == 0 {
			writeError(w, http.StatusConflict, "the sealed passphrase is missing; preview again")
			return
		}
		plain, err := openSecret(key, ciphertext, vlanSSIDAAD(id, run.APDeviceID))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not open the sealed passphrase")
			return
		}
		passphrase = string(plain)
	}
	status := "applying"
	if undo {
		status = "undoing"
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	defer tx.Rollback(r.Context())
	if msg, err := claimDevice(r.Context(), tx, run.APDeviceID, nil); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	var live int
	if err := tx.QueryRow(r.Context(), `SELECT COUNT(*) FROM vlan_ssid_runs WHERE status IN ('applying','undoing')`).Scan(&live); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	if live > 0 {
		writeError(w, http.StatusConflict, "another Wi-Fi mapping change is running")
		return
	}
	before := "previewed"
	if undo {
		before = run.Status
	}
	tag, err := tx.Exec(r.Context(), `UPDATE vlan_ssid_runs SET status=$2, started_at=NOW(), finished_at=NULL, detail='' WHERE id=$1 AND status=$3`, id, status, before)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "another Wi-Fi mapping change is running")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "this Wi-Fi mapping changed; preview again")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if err := insertAuditEvent(r.Context(), tx, user.ID, "vlan.ssid_apply", "device", run.APDeviceID,
		map[string]any{"run_id": id, "vlan_id": run.VLANID, "ssid": run.SSID, "phase": "start", "undo": undo}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the Wi-Fi change")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the Wi-Fi change")
		return
	}
	started := time.Now().UTC()
	run.Status, run.StartedAt = status, &started
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), vlanSSIDRunBudget)
		defer cancel()
		unlock := a.vlanAPApplyLocks.lock(run.APDeviceID)
		defer unlock()
		detail, guards := a.applyVLANOps(ctx, run.APDeviceID, ops, user.ID, passphrase)
		final := "applied"
		if undo {
			final = "undone"
		}
		if guards == nil {
			final = "failed"
		}
		a.finishVLANSSID(id, run.VLANID, run.APDeviceID, final, detail, guards, undo, user.ID)
	}()
	writeJSON(w, http.StatusAccepted, run)
}

// wipeVLANSSIDSecret clears the sealed passphrase when a preview can no longer be
// applied. It is best effort: the preview row stays for history, and the next list call
// the clean-up loop (run_recovery.go) also clears expired previews.
func (a *app) wipeVLANSSIDSecret(ctx context.Context, id int64) {
	if _, err := a.db.Exec(ctx, `UPDATE vlan_ssid_runs SET secret_ciphertext=NULL WHERE id=$1 AND status='previewed'`, id); err != nil {
		log.Printf("vlan SSID run %d: could not clear the sealed passphrase: %v", id, err)
	}
}

func (a *app) finishVLANSSID(id int64, vlanID int, deviceID, status, detail string, guards map[string]string, undo bool, userID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	guardsJSON, _ := json.Marshal(guards)
	a.finishRun(ctx, fmt.Sprintf("vlan SSID run %d", id), func(ctx context.Context, q runResultExec) error {
		var err error
		if undo {
			_, err = q.Exec(ctx, `UPDATE vlan_ssid_runs SET status=$2, detail=$3, secret_ciphertext=NULL,
				undone_at=CASE WHEN $2='undone' THEN NOW() ELSE undone_at END, finished_at=NOW() WHERE id=$1`, id, status, detail)
		} else {
			_, err = q.Exec(ctx, `UPDATE vlan_ssid_runs SET status=$2, detail=$3, applied_guards=$4, secret_ciphertext=NULL,
				finished_at=NOW() WHERE id=$1`, id, status, detail, string(guardsJSON))
		}
		return err
	}, func(ctx context.Context, tx pgx.Tx) error {
		return insertAuditEvent(ctx, tx, userID, "vlan.ssid_apply", "device", deviceID,
			map[string]any{"run_id": id, "vlan_id": vlanID, "phase": "finish", "result": status, "undo": undo})
	})
}

// listVLANSSID serves GET /api/network/vlan-ssid-applies.
func (a *app) listVLANSSID(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_v_l_a_n_s_s_i_d") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+vlanSSIDColumns+` FROM vlan_ssid_runs ORDER BY id DESC LIMIT 20`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load SSID applies")
		return
	}
	defer rows.Close()
	out := []vlanSSIDRun{}
	for rows.Next() {
		run, err := scanVLANSSIDRun(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read SSID applies")
			return
		}
		out = append(out, run)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read SSID applies")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
