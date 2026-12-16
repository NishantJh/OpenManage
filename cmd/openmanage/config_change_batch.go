package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	configBatchSetting = "settings.batch"
	// configNightBatchSetting marks the batches a smart-queue night run makes (pause, each
	// candidate, restore). The history groups them under one "Smart queue test" row.
	configNightBatchSetting = "sqm.night_batch"
	configBatchBodyLimit    = 32 * 1024
	configBatchMaxItems     = 64
	configBatchMaxGroups    = 32
	configBatchMaxPackages  = 128
	// The roaming profile writes several options on every radio of an access point in one
	// batch, so its batches may be larger than the ones the settings editor accepts.
	roamingBatchMaxItems  = 48
	roamingBatchMaxGroups = 8
	// A management-address move needs the write, the reconnect at the new address inside
	// the 60 s rollback window, and the response. handleLong extends this route to match.
	configBatchApplyTimeout = 90 * time.Second
)

type configBatchInput struct {
	Setting        string `json:"setting"`
	Value          string `json:"value"`
	UnlockExisting bool   `json:"unlock_existing"`
	// Remove deletes the option instead of setting it; Value must be empty. Only
	// fields marked Removable accept it.
	Remove bool `json:"remove,omitempty"`
	// Restore marks the value as the original one an undo puts back, so a value the editor does not
	// offer (an open network's "none") is accepted. Set by the server only, never read from a request.
	Restore bool `json:"-"`
	// L3 section operations: Op is ""/"set", "unset", "add_section", "delete_section",
	// "edit_section", or "reorder".
	// Section and Order always use real UCI section IDs (cfgXXXXXX or named IDs), never @type[n].
	Op          string            `json:"op,omitempty"`
	Config      string            `json:"config,omitempty"`
	Section     string            `json:"section,omitempty"`
	SectionType string            `json:"section_type,omitempty"`
	Values      map[string]string `json:"values,omitempty"`
	Order       []string          `json:"order,omitempty"`
}

type configBatchRequest struct {
	BaseVersions          map[string]string  `json:"base_versions"`
	Changes               []configBatchInput `json:"changes"`
	AcknowledgeDisruption bool               `json:"acknowledge_disruption"`
	// ConfirmName is the typed device name, required when a change touches the
	// management address. It is checked again on apply.
	ConfirmName string `json:"confirm_name,omitempty"`
	// AcknowledgeRouterMove is the extra tick for moving the address of the router or the
	// DHCP host: every device on the network loses its gateway until it reconnects.
	AcknowledgeRouterMove bool `json:"acknowledge_router_move,omitempty"`
}

type configBatchItem struct {
	Setting        string `json:"setting"`
	Label          string `json:"label"`
	OldValue       string `json:"old_value"`
	NewValue       string `json:"new_value"`
	UnlockExisting bool   `json:"unlock_existing,omitempty"`
	Remove         bool   `json:"remove,omitempty"`
	Restore        bool   `json:"restore,omitempty"`
	// AddressChange marks a network address field; the apply request must carry the typed
	// device name. Management marks the interface that carries the management address, so
	// the engine verifies a reconnect at the new address and disables the generic undo.
	AddressChange bool `json:"address_change,omitempty"`
	Management    bool `json:"management,omitempty"`
	// Setup marks a router-setup item that the guided flow may write although the settings
	// editor keeps it read-only (the WAN protocol). It is set by the server only.
	Setup bool `json:"setup,omitempty"`
	// L3 section-operation fields (empty for ordinary field edits).
	Op          string            `json:"op,omitempty"`
	Config      string            `json:"config,omitempty"`
	Section     string            `json:"section,omitempty"`
	SectionType string            `json:"section_type,omitempty"`
	Values      map[string]string `json:"values,omitempty"`
	// OldValues holds the section's values before an edit_section, so Undo can put
	// each one back without a second read.
	OldValues      map[string]string `json:"old_values,omitempty"`
	Order          []string          `json:"order,omitempty"`
	OldOrder       []string          `json:"old_order,omitempty"`
	CreatedSection string            `json:"created_section,omitempty"`
	// Note is a plain preview line for a DFS channel change (radio, connected-device count,
	// radar wait). It is set only when the DFS gate is open.
	Note string `json:"note,omitempty"`
	// DefaultRoute marks a route or rule that replaces the default route; applying it
	// needs the typed device name.
	DefaultRoute bool `json:"default_route,omitempty"`
	// ManagementPath marks every item of a batch that touches the path OpenManage manages the
	// device through (L4 managementImpact): applying needs the typed device name.
	ManagementPath bool `json:"management_path,omitempty"`
}

type configChangeBatch struct {
	configChangeRecord
	Changes                []configBatchItem `json:"changes"`
	DisruptionAcknowledged bool              `json:"disruption_acknowledged"`
	// UndoOf is set on a batch that restores an earlier one; CanUndo on an applied batch
	// that can still be undone (history list only).
	// Impact lists the plain reasons the batch touches the management path or makes devices
	// reconnect (preview only).
	Impact           []string `json:"impact,omitempty"`
	ClientsReconnect bool     `json:"clients_reconnect,omitempty"`
	UndoOf           *int64   `json:"undo_of,omitempty"`
	CanUndo          bool     `json:"can_undo,omitempty"`
}

func validateConfigBatch(in configBatchRequest) (bool, string) {
	return validateConfigBatchLimits(in, configBatchMaxItems, configBatchMaxGroups)
}

// emptyValueMeansRemove turns "set to nothing" on an option that may be absent into a removal, so
// clearing the LAN gateway in the editor removes it instead of failing the address check. It
// edits the shared Changes slice in place, before validation and before the items are built.
func emptyValueMeansRemove(changes []configBatchInput) {
	for i := range changes {
		ch := &changes[i]
		if ch.Op != "" && ch.Op != "set" || ch.Remove || ch.Value != "" || isSectionOpInput(*ch) {
			continue
		}
		if f, ok := settingsField(ch.Setting); ok && f.Removable {
			ch.Remove = true
		}
	}
}

func validateConfigBatchLimits(in configBatchRequest, maxItems, maxGroups int) (bool, string) {
	emptyValueMeansRemove(in.Changes)
	if len(in.Changes) == 0 || len(in.Changes) > maxItems {
		return false, "a batch must contain between 1 and " + strconv.Itoa(maxItems) + " settings"
	}
	if len(in.BaseVersions) == 0 || len(in.BaseVersions) > configBatchMaxPackages {
		return false, "refresh the settings page before previewing changes"
	}
	seen := make(map[string]bool, len(in.Changes))
	groups := make(map[string]bool, len(in.Changes))
	addDelTypes := make(map[string]bool)
	reorderTypes := make(map[string]bool)
	needsDisruptionAck := false
	for i, change := range in.Changes {
		if isSectionOpInput(change) {
			if msg := validateSectionOpInput(change); msg != "" {
				return false, msg
			}
			dupKey := ""
			groupKey := change.Config + "\x00" + change.Section
			typeKey := change.Config + "\x00" + change.SectionType
			switch change.Op {
			case "delete_section":
				dupKey = "section:" + change.Config + "." + change.Section
				if change.SectionType != "" {
					addDelTypes[typeKey] = true
				}
			case "edit_section":
				dupKey = "section:" + change.Config + "." + change.Section
			case "reorder":
				dupKey = "reorder:" + change.Config + "." + change.SectionType
				groupKey = change.Config + "\x00@order:" + change.SectionType
				reorderTypes[typeKey] = true
			case "add_section":
				addDelTypes[typeKey] = true
				if change.Section != "" {
					dupKey = "add:" + change.Config + "." + change.Section
				} else {
					groupKey = change.Config + "\x00@add#" + strconv.Itoa(i)
				}
			}
			if reorderTypes[typeKey] && addDelTypes[typeKey] {
				return false, "reorder cannot be combined with add_section or delete_section for the same section type in one batch"
			}
			if dupKey != "" {
				if seen[dupKey] {
					return false, "a section operation may not target the same section twice in one batch"
				}
				seen[dupKey] = true
			}
			groups[groupKey] = true
			continue
		}
		if seen[change.Setting] {
			return false, "a setting may appear only once in a batch"
		}
		seen[change.Setting] = true
		f, ok := settingsField(change.Setting)
		if !ok || (!batchEditableField(f) && !addressEditableField(f)) {
			return false, "one or more selected settings cannot be changed through this workflow"
		}
		if change.UnlockExisting && !f.UnlockRequired {
			return false, "unlock_existing is only accepted for fields that require an explicit unlock"
		}
		groups[f.Config+"\x00"+f.Section] = true
		if f.Risk == riskDisruptive {
			needsDisruptionAck = true
		}
		if change.Remove {
			if !f.Removable || change.Value != "" {
				return false, "this setting cannot be removed through this workflow"
			}
		} else if msg := validateBatchValue(f, change.Value, change.Restore); msg != "" {
			return false, msg
		}
	}
	if len(groups) > maxGroups {
		return false, "a batch may update at most " + strconv.Itoa(maxGroups) + " UCI sections"
	}
	if needsDisruptionAck && !in.AcknowledgeDisruption {
		return false, "acknowledge that these changes may disrupt client or management connectivity"
	}
	for pkg, version := range in.BaseVersions {
		if pkg == "" || len(pkg) > 64 || version == "" || len(version) > 128 {
			return false, "refresh the settings page before previewing changes"
		}
	}
	return needsDisruptionAck, ""
}

// routerMoveMessage is the refusal for an address move on the router or DHCP host without its
// own acknowledgement.
const routerMoveMessage = "this device is the router or hands out addresses: every device on the network loses internet until it reconnects; confirm that you understand"

// routerMoveNeedsAck says whether an address move needs the extra acknowledgement: the device
// is the gateway or hands out the leases that point at it.
func routerMoveNeedsAck(role string, dhcpHost, addressMove bool) bool {
	return addressMove && (role == "router" || dhcpHost)
}

// anyAddressChange reports whether the batch needs the typed device name.
func anyAddressChange(items []configBatchItem) bool {
	for _, item := range items {
		if item.AddressChange {
			return true
		}
	}
	return false
}

// hasManagementChanges reports whether the batch touches the management address.
func anyManagementPath(items []configBatchItem) bool {
	for _, item := range items {
		if item.ManagementPath {
			return true
		}
	}
	return false
}

func hasManagementChanges(items []configBatchItem) bool {
	for _, item := range items {
		if item.Management {
			return true
		}
	}
	return false
}

func settingsVersionsMatch(cfg uciConfig, key []byte, expected map[string]string) bool {
	current := groupSettings(cfg, key)
	if len(current) != len(expected) || len(current) > configBatchMaxPackages {
		return false
	}
	for pkg, settings := range current {
		if expected[pkg] != settings.Version {
			return false
		}
	}
	return true
}

func readSettingFromConfig(cfg uciConfig, f settingField) (string, bool) {
	sectionPath := settingSectionPath(cfg, f)
	typ, ok := cfg[sectionPath]
	// "disabled" is one option on both a Wi-Fi network and a radio; setup switches radios on.
	radioOnOff := f.Config == "wireless" && f.Option == "disabled" && typ == "wifi-device"
	if !ok || (f.SectionType != "" && typ != f.SectionType && !radioOnOff) {
		return "", false
	}
	// Only access-point networks are editable; a client or mesh link may carry management.
	if f.SectionType == "wifi-iface" {
		// Exception: a mesh link may be switched off (best-practice mesh fix, which proves
		// a wired uplink first). Nothing else on a mesh link is editable.
		mode := cfg[sectionPath+".mode"]
		if mode == "mesh" && f.Option == "disabled" {
			mode = "ap"
		}
		if mode != "" && mode != "ap" {
			return "", false
		}
	}
	value, ok := cfg[sectionPath+"."+f.Option]
	if !ok {
		return "", true
	}
	return value, true
}

func requiresExistingValueUnlock(f settingField, current string) bool {
	return f.UnlockRequired && current != ""
}

func settingUnlockMatches(f settingField, current string, unlocked bool) bool {
	return requiresExistingValueUnlock(f, current) == unlocked
}

func configBatchOldValuesMatch(cfg uciConfig, fields []settingField, changes []configBatchItem) bool {
	if len(fields) != len(changes) {
		return false
	}
	for i, f := range fields {
		if isSectionOpItem(changes[i]) {
			continue
		}
		value, exists := readSettingFromConfig(cfg, f)
		if !exists || value != changes[i].OldValue {
			return false
		}
	}
	return true
}

func readDeviceUCIExport(ctx context.Context, a *app, deviceID string) (deviceTarget, uciConfig, error) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		return target, nil, err
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return target, nil, errors.New("could not open a verified SSH session to the device")
	}
	defer session.Close()
	cfg, text, err := exportDeviceConfigText(session)
	if err == nil {
		// Every full read is stored, also a pre-write safety read (docs/device-data.md 9.2 rule 1).
		a.ingestLiveExport(ctx, ingestSourceRefresh, deviceID, "", false, text)
	}
	return target, cfg, err
}

// readInsideRollbackWindow reads the configuration between apply and confirm. This one read is
// not stored (docs/device-data.md section 4): the device may still roll back, and the apply
// stores its own read once the change is confirmed.
func readInsideRollbackWindow(session *deviceSession) (uciConfig, error) {
	cfg, _, err := exportDeviceConfigText(session)
	return cfg, err
}

// exportDeviceConfigText reads the full configuration and returns it parsed and as raw text.
// The caller must store the text through ingestLiveExport (docs/device-data.md S0); the guard
// test lists the one read that may not. Never return the text to a client.
func exportDeviceConfigText(session *deviceSession) (uciConfig, string, error) {
	result := session.run(settingsExportOperation)
	if result.Status != "ok" {
		return nil, "", errors.New("configuration export failed")
	}
	cfg, err := parseUCIExport(result.Output)
	if err != nil {
		return nil, "", errors.New("the device did not return a UCI configuration export")
	}
	return cfg, result.Output, nil
}

func (a *app) previewConfigChangeBatch(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "preview_config_change_batch") {
		return
	}
	var in configBatchRequest
	if err := decodeJSONBody(w, r, configBatchBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid settings batch")
		return
	}
	needsDisruptionAck, msg := validateConfigBatch(in)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "settings changes are disabled: server encryption key is not configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	target, cfg, err := readDeviceUCIExport(ctx, a, deviceID)
	if err != nil {
		status, msg := settingsReadError(err)
		writeError(w, status, msg)
		return
	}
	if !settingsVersionsMatch(cfg, key, in.BaseVersions) {
		writeError(w, http.StatusConflict, "device settings changed since this page was loaded; refresh and review the current values")
		return
	}
	var liveSections map[string][]uciConfigSection
	if pkgs := sectionOpPackagesFromInputs(in.Changes); len(pkgs) > 0 {
		liveSections, err = readUCIConfigPackages(ctx, target, pkgs)
		if err != nil {
			writeError(w, http.StatusBadGateway, "could not read section IDs from the device")
			return
		}
	}
	items, status, msg := buildConfigBatchItemsWithSections(cfg, liveSections, in.Changes)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	var role string
	var dhcpHost bool
	if err := a.db.QueryRow(ctx, `SELECT role,dhcp_host FROM devices WHERE id=$1`, deviceID).Scan(&role, &dhcpHost); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if msg := settingsGuardMessage(role, dhcpHost, cfg, items); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := sectionGuardMessage(target.Address, items); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	impact := managementImpact(cfg, positionalSectionItems(items, liveSections), target.Address, a.takenAddresses(ctx, deviceID, cfg))
	if impact.Refuse != "" {
		writeError(w, http.StatusBadRequest, impact.Refuse)
		return
	}
	// Making clients reconnect needs the tick, whichever path the change took: the browser
	// asks for it, and the server does not trust the browser to have asked.
	if impact.ClientsReconnect {
		if !in.AcknowledgeDisruption {
			writeError(w, http.StatusBadRequest, "acknowledge that devices on this network will reconnect")
			return
		}
		needsDisruptionAck = true
	}
	// A management-path batch needs the typed device name at apply, not at preview: the
	// review shows why (Impact) and then asks for it.
	if impact.Management {
		for i := range items {
			items[i].ManagementPath = true
		}
	}
	if msg := wifiSecurityGuard(a.deviceWifiPackageInfo(ctx, deviceID).Variant, cfg, items); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// While the DFS gate is closed the refusal is exactly today's and needs no device read.
	// With it open, radioListMessage judges the DFS channel against the same live list.
	if !dfsUnlocked {
		if msg := dfsChannelGuard(cfg, items, dfsGuard{}); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	allowDFS := false
	if dfsUnlocked {
		set, err := a.loadACSettings(ctx)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not read the DFS setting")
			return
		}
		allowDFS = set.AllowDFS
	}
	if msg := a.radioListMessage(ctx, deviceID, target, cfg, items, allowDFS, true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	needsName := false
	for i := range items {
		f, ok := settingsField(items[i].Setting)
		if !ok || !addressEditableField(f) {
			continue
		}
		if !interfaceIsManagement(cfg, f.Section, target.Address) {
			writeError(w, http.StatusBadRequest, "addresses can only be changed on the interface that carries the management address")
			return
		}
		if cfg["network."+f.Section+".proto"] != "static" {
			writeError(w, http.StatusBadRequest, "the management interface is not static; make it static on the device first")
			return
		}
		if f.Option == "ipaddr" {
			plain, _ := splitCIDR(items[i].NewValue)
			if strings.Contains(items[i].OldValue, "/") && !strings.Contains(items[i].NewValue, "/") {
				plain = strings.TrimSpace(items[i].NewValue)
			}
			if !isPrivateDeviceIP(plain) {
				writeError(w, http.StatusBadRequest, "the management address must be a private IPv4 address")
				return
			}
			merged, msg := withOldPrefix(items[i].OldValue, items[i].NewValue)
			if msg != "" {
				writeError(w, http.StatusBadRequest, msg)
				return
			}
			items[i].NewValue = merged
		}
		items[i].AddressChange = true
		items[i].Management = true
		needsName = true
	}
	// Replacing the default route can cut every other device's internet, so it carries
	// the same typed-name confirmation as a management address change.
	if anyDefaultRoute(items) {
		needsName = true
	}
	if needsName {
		newAddr, newMask, section := "", "", ""
		for _, item := range items {
			f, ok := settingsField(item.Setting)
			if !ok || !item.Management {
				continue
			}
			section = f.Section
			if f.Option == "ipaddr" {
				var prefixMask string
				newAddr, prefixMask = splitCIDR(item.NewValue)
				if prefixMask != "" {
					newMask = prefixMask
				}
			}
			if f.Option == "netmask" {
				newMask = item.NewValue
			}
		}
		if newAddr != "" {
			if newMask == "" {
				newMask = cfg["network."+section+".netmask"]
			}
			if msg := unicastInSubnet(newAddr, newMask); msg != "" {
				writeError(w, http.StatusBadRequest, msg)
				return
			}
		}
	}
	if routerMoveNeedsAck(role, dhcpHost, anyAddressChange(items)) && !in.AcknowledgeRouterMove {
		writeError(w, http.StatusBadRequest, routerMoveMessage)
		return
	}
	if routerMoveNeedsAck(role, dhcpHost, anyAddressChange(items)) {
		var oldVal, newVal, oldMask, newMask string
		for _, item := range items {
			f, ok := settingsField(item.Setting)
			if !ok || !item.AddressChange {
				continue
			}
			switch f.Option {
			case "ipaddr":
				oldVal, newVal = item.OldValue, item.NewValue
				oldMask = cfg["network."+f.Section+".netmask"]
			case "netmask":
				newMask = item.NewValue
			}
		}
		if newMask == "" {
			newMask = oldMask
		}
		oldNet, newNet := routerMoveSubnets(oldVal, oldMask, newVal, newMask)
		if oldAddr, _ := splitCIDR(firstAddressValue(oldVal)); oldAddr != "" {
			if names := a.strandedByRouterMove(ctx, deviceID, oldAddr, oldNet, newNet); len(names) > 0 {
				writeError(w, http.StatusBadRequest, "these devices have a fixed address, gateway or DNS in the old network and would lose their connection: "+
					strings.Join(names, ", ")+". Change them first (set their gateway and DNS to the new router address), then move the router")
				return
			}
		}
	}
	if needsName && in.ConfirmName != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm this network change")
		return
	}
	management := hasManagementChanges(items)
	if status, msg := a.meshGateLive(ctx, deviceID, cfg, items); status != 0 {
		writeError(w, status, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the settings preview")
		return
	}
	defer tx.Rollback(ctx)
	record, err := insertConfigBatchPreview(ctx, tx, user.ID, deviceID, items, in.BaseVersions, needsDisruptionAck)
	if err == nil && !management {
		_, err = tx.Exec(ctx, `UPDATE config_changes SET editor_batch=TRUE WHERE id=$1`, record.ID)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the settings preview")
		return
	}
	writeJSON(w, http.StatusCreated, configChangeBatch{configChangeRecord: record, Changes: items, DisruptionAcknowledged: needsDisruptionAck, Impact: impact.Reasons, ClientsReconnect: impact.ClientsReconnect})
}

// buildConfigBatchItems compares requested changes with the live configuration. A non-zero
// status is the HTTP status for the returned message.
func buildConfigBatchItems(cfg uciConfig, changes []configBatchInput) ([]configBatchItem, int, string) {
	return buildConfigBatchItemsWithSections(cfg, nil, changes)
}

func buildConfigBatchItemsWithSections(cfg uciConfig, liveSections map[string][]uciConfigSection, changes []configBatchInput) ([]configBatchItem, int, string) {
	items := make([]configBatchItem, 0, len(changes))
	for _, change := range changes {
		if isSectionOpInput(change) {
			item, status, msg := buildSectionBatchItem(liveSections, change)
			if status != 0 {
				return nil, status, msg
			}
			items = append(items, item)
			continue
		}
		f, _ := settingsField(change.Setting)
		oldValue, sectionExists := readSettingFromConfig(cfg, f)
		if !sectionExists {
			return nil, http.StatusConflict, f.Label + " is not available on this device (its section or package is missing)"
		}
		if oldValue == change.Value {
			return nil, http.StatusConflict, "one or more selected settings already have the requested value"
		}
		if !settingUnlockMatches(f, oldValue, change.UnlockExisting) {
			return nil, http.StatusBadRequest, "unlock status does not match this setting's current value"
		}
		items = append(items, configBatchItem{Setting: f.Key, Label: f.Label, OldValue: oldValue, NewValue: change.Value, UnlockExisting: change.UnlockExisting, Remove: change.Remove, Restore: change.Restore})
	}
	return items, 0, ""
}

// insertConfigBatchPreview stores one previewed batch and its audit event in tx.
func insertConfigBatchPreview(ctx context.Context, tx pgx.Tx, userID, deviceID string, items []configBatchItem, versions map[string]string, ack bool) (configChangeRecord, error) {
	return insertConfigBatchPreviewAs(ctx, tx, userID, deviceID, configBatchSetting, items, versions, ack)
}

// insertConfigBatchPreviewAs is insertConfigBatchPreview with a caller-chosen setting label,
// so the history can group a smart-queue night run's batches.
func insertConfigBatchPreviewAs(ctx context.Context, tx pgx.Tx, userID, deviceID, setting string, items []configBatchItem, versions map[string]string, ack bool) (configChangeRecord, error) {
	var record configChangeRecord
	changesJSON, err := json.Marshal(items)
	if err != nil {
		return record, err
	}
	versionsJSON, err := json.Marshal(versions)
	if err != nil {
		return record, err
	}
	err = scanConfigChange(tx.QueryRow(ctx, `INSERT INTO config_changes
		(device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,disruption_acknowledged)
		VALUES($1,$2,'','', 'previewed',$3,$4,$5,$6) RETURNING `+configChangeColumns,
		deviceID, setting, userID, changesJSON, versionsJSON, ack), &record)
	if err != nil {
		return record, err
	}
	keys := make([]string, 0, len(items))
	unlocked := make([]string, 0)
	for _, item := range items {
		keys = append(keys, item.Setting)
		if item.UnlockExisting {
			unlocked = append(unlocked, item.Setting)
		}
	}
	sort.Strings(keys)
	sort.Strings(unlocked)
	err = insertAuditEvent(ctx, tx, userID, "device.config_batch.preview", "device", deviceID,
		map[string]any{"change_id": record.ID, "settings": keys, "unlocked_settings": unlocked,
			"count": len(keys), "disruption_acknowledged": ack})
	return record, err
}

func scanConfigChangeBatch(row pgx.Row, out *configChangeBatch, versions *map[string]string, extra ...any) error {
	var rawChanges, rawVersions []byte
	c := &out.configChangeRecord
	err := row.Scan(append([]any{&c.ID, &c.DeviceID, &c.Setting, &c.OldValue, &c.NewValue, &c.Status, &c.Detail, &c.CreatedAt, &c.FinishedAt,
		&rawChanges, &rawVersions, &out.DisruptionAcknowledged}, extra...)...)
	if err != nil {
		return err
	}
	c.Label = configChangeLabel(c.Setting)
	c.ExpiresAt = c.CreatedAt.Add(changePreviewTTL)
	if err := json.Unmarshal(rawChanges, &out.Changes); err != nil {
		return err
	}
	if versions != nil {
		if err := json.Unmarshal(rawVersions, versions); err != nil {
			return err
		}
	}
	return nil
}

func settingsReadError(err error) (int, string) {
	switch {
	case errors.Is(err, errTargetNotFound), errors.Is(err, errTargetNotPrivate), errors.Is(err, errTargetNotEnrolled),
		errors.Is(err, errTargetKeyUnavailable), errors.Is(err, errTargetDecrypt), errors.Is(err, errTargetBadCredential):
		return targetError(err)
	default:
		return http.StatusBadGateway, "could not read current settings from the device over verified SSH"
	}
}

func (a *app) listConfigChangeBatches(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !require(w, r, "list_config_change_batches") {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT `+configChangeColumns+`, batch_changes, base_versions, disruption_acknowledged, undo_of,
			(`+batchUndoableSQL+`)
		FROM config_changes c WHERE device_id=$1 AND batch_changes IS NOT NULL
		ORDER BY created_at DESC,id DESC LIMIT 50`, deviceID, practiceUndoWindow.Seconds())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load settings history")
		return
	}
	defer rows.Close()
	out := []configChangeBatch{}
	for rows.Next() {
		var batch configChangeBatch
		err := scanConfigChangeBatch(rows, &batch, nil, &batch.UndoOf, &batch.CanUndo)
		if err == nil && batch.CanUndo {
			batch.CanUndo = batchItemsRestorable(batch.Changes)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read settings history")
			return
		}
		out = append(out, batch)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read settings history")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) applyConfigChangeBatch(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	changeID, err := strconv.ParseInt(r.PathValue("change"), 10, 64)
	if !validUUID(deviceID) || err != nil || changeID < 1 {
		writeError(w, http.StatusBadRequest, "invalid device or change ID")
		return
	}
	if !require(w, r, "apply_config_change_batch") {
		return
	}
	var in struct {
		ConfirmName string `json:"confirm_name"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, 4*1024, &in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid confirmation")
			return
		}
	}
	needsName, deviceName, found := a.batchTypedNameRequirement(r.Context(), deviceID, changeID)
	if found && needsName && in.ConfirmName != deviceName {
		writeError(w, http.StatusBadRequest, "type the device name to confirm this network change")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	batch, status, msg := a.executeConfigChangeBatchAsync(r.Context(), deviceID, changeID, user.ID)
	if status == http.StatusAccepted {
		writeJSON(w, http.StatusAccepted, batch)
		return
	}
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

// batchTypedNameRequirement reports whether the stored batch touches the management address
// and returns the device name the administrator must type. found is false when the change
// does not exist for this device, so the normal claim path reports the error.
func (a *app) batchTypedNameRequirement(ctx context.Context, deviceID string, changeID int64) (needsName bool, deviceName string, found bool) {
	var raw []byte
	err := a.db.QueryRow(ctx, `SELECT d.name, c.batch_changes FROM config_changes c JOIN devices d ON d.id=c.device_id
		WHERE c.id=$1 AND c.device_id=$2`, changeID, deviceID).Scan(&deviceName, &raw)
	if err != nil {
		return false, "", false
	}
	var items []configBatchItem
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &items)
	}
	return anyAddressChange(items) || anyDefaultRoute(items) || anyManagementPath(items), deviceName, true
}

// executeConfigChangeBatch claims a previewed batch, applies it with the rollback timer,
// and records the outcome and its audit event. A non-zero status is an HTTP status with a
// message; otherwise the returned batch holds the final record (which may be failed or
// rolled back: those are outcomes, not errors).
func (a *app) executeConfigChangeBatch(ctx context.Context, deviceID string, changeID int64, userID string) (configChangeBatch, int, string) {
	return a.executeConfigChangeBatchSecrets(ctx, deviceID, changeID, userID, nil)
}

// executeConfigChangeBatchSecrets is executeConfigChangeBatch plus Wi-Fi passphrases staged in
// the same apply. secrets maps a wifi-iface section to its passphrase; the values live in
// memory only (never in the batch row, audit or logs) and are written and read back as the
// section's key option. One-button setup uses it so a new network never comes up open.
func (a *app) executeConfigChangeBatchSecrets(ctx context.Context, deviceID string, changeID int64, userID string, secrets map[string]string) (configChangeBatch, int, string) {
	return a.executeConfigChangeBatchWithSecrets(ctx, deviceID, changeID, userID, batchSecrets{Wifi: secrets})
}

// batchSecrets carries the values that are staged in the same apply but never stored in the
// batch row: Wi-Fi passphrases (wifi-iface section -> passphrase) and the PPPoE login
// password (network interface section -> password).
type batchSecrets struct {
	Wifi    map[string]string
	Network map[string]string
}

func (a *app) executeConfigChangeBatchWithSecrets(ctx context.Context, deviceID string, changeID int64, userID string, secrets batchSecrets) (configChangeBatch, int, string) {
	batch, versions, status, msg := a.claimConfigChangeBatch(ctx, deviceID, changeID, userID)
	if status != 0 {
		return batch, status, msg
	}
	runCtx, cancelRun := detachedApplyContextFor(ctx, batchApplyLimit(batch.Changes))
	defer cancelRun()
	return a.finishConfigChangeBatch(runCtx, batch, versions, userID, secrets)
}

// executeConfigChangeBatchAsync is the HTTP path. A batch that waits for a radar check can
// outlast the request deadline (docs/dfs-india.md section 6), so it is claimed and then
// finished on a detached context: the request returns 202 at once and the browser polls the
// change status. Every other batch stays synchronous, exactly as before.
func (a *app) executeConfigChangeBatchAsync(ctx context.Context, deviceID string, changeID int64, userID string) (configChangeBatch, int, string) {
	return a.executeConfigChangeBatchAsyncFor(ctx, deviceID, changeID, userID, dfsUnlocked)
}

// executeConfigChangeBatchAsyncFor is executeConfigChangeBatchAsync with the gate value passed
// in, so tests can cover both values of the compile-time constant.
func (a *app) executeConfigChangeBatchAsyncFor(ctx context.Context, deviceID string, changeID int64, userID string, unlocked bool) (configChangeBatch, int, string) {
	batch, versions, status, msg := a.claimConfigChangeBatch(ctx, deviceID, changeID, userID)
	if status != 0 {
		return batch, status, msg
	}
	runCtx, cancelRun := detachedApplyContextFor(ctx, batchApplyLimitFor(batch.Changes, unlocked))
	if !batchWantsDFSWindow(batch.Changes, unlocked) {
		defer cancelRun()
		return a.finishConfigChangeBatch(runCtx, batch, versions, userID, batchSecrets{})
	}
	// The goroutine owns its own copy of the changes: the handler encodes `batch` for the 202
	// body while the apply writes CreatedSection into the items.
	run := batch
	run.Changes = slices.Clone(batch.Changes)
	a.applyWG.Add(1)
	go func() {
		defer a.applyWG.Done()
		defer cancelRun()
		defer func() {
			// A panic in a detached apply must not take the server down or leave the row
			// stuck in "applying" until the stale-apply sweep.
			if rec := recover(); rec != nil {
				log.Printf("config batch %d panicked in the detached apply", batch.ID)
				c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				tag, err := a.db.Exec(c, `UPDATE config_changes SET status='failed',detail=$2,finished_at=NOW() WHERE id=$1 AND status='applying'`,
					batch.ID, "the apply stopped unexpectedly; check the device")
				if err == nil && tag.RowsAffected() == 1 {
					if tx, terr := a.db.Begin(c); terr == nil {
						defer tx.Rollback(c)
						if insertAuditEvent(c, tx, userID, "device.config_batch.failed", "device", batch.DeviceID,
							map[string]any{"change_id": batch.ID, "detail": "the apply stopped unexpectedly"}) == nil {
							_ = tx.Commit(c)
						}
					}
				}
			}
		}()
		if detachedApplyHook != nil {
			detachedApplyHook(run)
		}
		_, _, _ = a.finishConfigChangeBatch(runCtx, run, versions, userID, batchSecrets{})
	}()
	return batch, http.StatusAccepted, ""
}

// detachedApplyHook is nil outside tests; a test sets it to make the detached apply panic.
var detachedApplyHook func(configChangeBatch)

// finishConfigChangeBatch runs the claimed batch on runCtx and records its outcome. runCtx is
// already detached from the request, so a closed browser tab does not stop the apply.
func (a *app) finishConfigChangeBatch(runCtx context.Context, batch configChangeBatch, versions map[string]string, userID string, secrets batchSecrets) (configChangeBatch, int, string) {
	outcome, detail := a.runConfigChangeBatchWithSecrets(runCtx, &batch, versions, userID, secrets)
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, err := a.db.Begin(saveCtx)
	if err == nil {
		defer tx.Rollback(saveCtx)
		updated := batch.configChangeRecord
		if rawChanges, merr := json.Marshal(batch.Changes); merr == nil {
			err = scanConfigChange(tx.QueryRow(saveCtx, `UPDATE config_changes SET status=$2,detail=$3,batch_changes=$4,finished_at=NOW()
				WHERE id=$1 RETURNING `+configChangeColumns, batch.ID, outcome, detail, rawChanges), &updated)
		} else {
			err = scanConfigChange(tx.QueryRow(saveCtx, `UPDATE config_changes SET status=$2,detail=$3,finished_at=NOW()
				WHERE id=$1 RETURNING `+configChangeColumns, batch.ID, outcome, detail), &updated)
		}
		if err == nil {
			keys := make([]string, 0, len(batch.Changes))
			unlocked := make([]string, 0)
			for _, item := range batch.Changes {
				keys = append(keys, item.Setting)
				if item.UnlockExisting {
					unlocked = append(unlocked, item.Setting)
				}
			}
			sort.Strings(keys)
			sort.Strings(unlocked)
			err = insertAuditEvent(saveCtx, tx, userID, "device.config_batch."+outcome, "device", batch.DeviceID,
				map[string]any{"change_id": batch.ID, "settings": keys, "unlocked_settings": unlocked, "detail": detail,
					"disruption_acknowledged": batch.DisruptionAcknowledged})
		}
		if err == nil {
			err = tx.Commit(saveCtx)
		}
		if err == nil {
			batch.configChangeRecord = updated
			if outcome == "applied" {
				a.recordSetupUndone(saveCtx, userID, batch.DeviceID, batch.ID)
			}
		}
	}
	if err != nil {
		return batch, http.StatusInternalServerError, "the settings batch finished as " + outcome + " but could not be recorded"
	}
	return batch, 0, ""
}

// detachedApplyContext is the context a claimed batch runs on. It no longer ends when the
// caller goes away (a closed browser tab), because stopping half way leaves the device to roll
// back a change that was fine. It keeps the caller's values and its own time limit.
func detachedApplyContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return detachedApplyContextFor(ctx, configBatchApplyTimeout)
}

// detachedApplyContextFor is detachedApplyContext with an explicit time limit.
func detachedApplyContextFor(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), limit)
}

// batchApplyLimit is how long the detached run may take. A DFS batch waits for the radar
// check inside its own rollback window, so the normal 90 s response limit would cut the run
// short and leave the device to roll back a change that was fine.
func batchApplyLimit(items []configBatchItem) time.Duration {
	return batchApplyLimitFor(items, dfsUnlocked)
}

// batchApplyLimitFor is batchApplyLimit with the gate value passed in, so tests can cover both
// values of the compile-time constant. A DFS batch gets the radar window plus one minute, so
// the detached run can finish the confirm and the read-back after the window.
func batchApplyLimitFor(items []configBatchItem, unlocked bool) time.Duration {
	if batchWantsDFSWindow(items, unlocked) {
		return time.Duration(dfsRollbackSeconds)*time.Second + time.Minute
	}
	return configBatchApplyTimeout
}

// batchWantsDFSWindow reports whether the stored batch moves a radio to a DFS channel while
// the gate is open. It is deliberately conservative: the live band is not read here, and a
// 2.4 GHz channel 52-144 is invalid anyway.
func batchWantsDFSWindow(items []configBatchItem, unlocked bool) bool {
	if !unlocked {
		return false
	}
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "wireless" || f.Option != "channel" || item.Remove {
			continue
		}
		if ch, err := strconv.Atoi(item.NewValue); err == nil && ch >= 52 && ch <= 144 {
			return true
		}
	}
	return false
}

func (a *app) claimConfigChangeBatch(ctx context.Context, deviceID string, changeID int64, userID string) (configChangeBatch, map[string]string, int, string) {
	var batch configChangeBatch
	var versions map[string]string
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return batch, nil, http.StatusInternalServerError, "could not start the settings batch"
	}
	defer tx.Rollback(ctx)
	var locked int
	err = tx.QueryRow(ctx, lockDeviceSQL, deviceID).Scan(&locked)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return batch, nil, http.StatusNotFound, "device not found"
		}
		return batch, nil, http.StatusInternalServerError, "could not start the settings batch"
	}
	if _, err = tx.Exec(ctx, `UPDATE config_changes SET status='failed',finished_at=NOW(),
		detail='interrupted while applying; check the device'
		WHERE device_id=$1 AND status='applying' AND COALESCE(applied_at,created_at) < NOW() - ($2 * INTERVAL '1 second')`, deviceID, int(staleApplyAfter.Seconds())); err != nil {
		return batch, nil, http.StatusInternalServerError, "could not start the settings batch"
	}
	if _, err = tx.Exec(ctx, `UPDATE config_changes SET status='expired',finished_at=NOW()
		WHERE device_id=$1 AND status='previewed' AND created_at < NOW() - ($2 * INTERVAL '1 second')`, deviceID, int(changePreviewTTL.Seconds())); err != nil {
		return batch, nil, http.StatusInternalServerError, "could not start the settings batch"
	}
	busyMsg, err := deviceBusy(ctx, tx, deviceID)
	if err == nil && busyMsg != "" {
		return batch, nil, http.StatusConflict, busyMsg
	}
	if err != nil {
		return batch, nil, http.StatusInternalServerError, "could not start the settings batch"
	}
	var rawChanges, rawVersions []byte
	var pgErr *pgconn.PgError
	err = tx.QueryRow(ctx, `UPDATE config_changes SET status='applying',applied_at=NOW(),applied_by=$3
		WHERE id=$1 AND device_id=$2 AND status='previewed' AND batch_changes IS NOT NULL
		RETURNING `+configChangeColumns+`,batch_changes,base_versions,disruption_acknowledged`, changeID, deviceID, userID).
		Scan(&batch.ID, &batch.DeviceID, &batch.Setting, &batch.OldValue, &batch.NewValue, &batch.Status, &batch.Detail,
			&batch.CreatedAt, &batch.FinishedAt, &rawChanges, &rawVersions, &batch.DisruptionAcknowledged)
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return batch, nil, http.StatusConflict, "another configuration change is being applied to this device"
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return batch, nil, http.StatusConflict, "this settings preview was already used or has expired; preview the changes again"
	}
	if err != nil {
		return batch, nil, http.StatusInternalServerError, "could not start the settings batch"
	}
	if err = json.Unmarshal(rawChanges, &batch.Changes); err == nil {
		err = json.Unmarshal(rawVersions, &versions)
	}
	if err != nil || len(batch.Changes) == 0 || len(batch.Changes) > configBatchMaxItems {
		return batch, nil, http.StatusInternalServerError, "could not read the settings batch"
	}
	batch.Label = "Settings batch"
	batch.ExpiresAt = batch.CreatedAt.Add(changePreviewTTL)
	if err := tx.Commit(ctx); err != nil {
		return batch, nil, http.StatusInternalServerError, "could not start the settings batch"
	}
	return batch, versions, 0, ""
}

func (a *app) runConfigChangeBatchWithSecrets(ctx context.Context, batch *configChangeBatch, versions map[string]string, userID string, secrets batchSecrets) (string, string) {
	key, err := encryptionKey()
	if err != nil {
		return "failed", "server encryption key is not configured"
	}
	target, cfg, err := readDeviceUCIExport(ctx, a, batch.DeviceID)
	if err != nil {
		return "failed", "could not read current settings over a verified SSH connection"
	}
	if !settingsVersionsMatch(cfg, key, versions) {
		return "failed", "device settings changed after preview; nothing was applied"
	}
	var liveSections map[string][]uciConfigSection
	if pkgs := sectionOpPackagesFromItems(batch.Changes); len(pkgs) > 0 {
		liveSections, err = readUCIConfigPackages(ctx, target, pkgs)
		if err != nil {
			return "failed", "could not read current UCI sections; nothing was applied"
		}
	}
	fields := make([]settingField, len(batch.Changes))
	needsDisruptionAck := false
	for i, item := range batch.Changes {
		if isSectionOpItem(item) {
			if msg := sectionBatchItemMatchesLive(liveSections, item); msg != "" {
				return "failed", msg + "; nothing was applied"
			}
			continue
		}
		f, ok := settingsField(item.Setting)
		if !ok || (!batchEditableField(f) && !(item.Management && addressEditableField(f)) && !(item.Setup && setupRouterField(f))) {
			return "failed", "a setting is no longer allowed; nothing was applied"
		}
		needsDisruptionAck = needsDisruptionAck || f.Risk == riskDisruptive
		current, sectionExists := readSettingFromConfig(cfg, f)
		if !sectionExists || current != item.OldValue {
			return "failed", "a setting changed after preview; nothing was applied"
		}
		if !settingUnlockMatches(f, item.OldValue, item.UnlockExisting) {
			return "failed", "setting unlock state did not match its preview; nothing was applied"
		}
		if item.Remove {
			if !f.Removable || item.NewValue != "" || item.OldValue == "" {
				return "failed", "a setting can no longer be removed; nothing was applied"
			}
		} else if msg := validateBatchValue(f, item.NewValue, item.Restore); msg != "" {
			return "failed", "a setting no longer passes validation; nothing was applied"
		}
		fields[i] = f
	}
	if needsDisruptionAck && !batch.DisruptionAcknowledged {
		return "failed", "disruptive changes were not acknowledged; nothing was applied"
	}
	var role string
	var dhcpHost bool
	if err := a.db.QueryRow(ctx, `SELECT role,dhcp_host FROM devices WHERE id=$1`, batch.DeviceID).Scan(&role, &dhcpHost); err != nil {
		return "failed", "could not read the device role; nothing was applied"
	}
	if msg := settingsGuardMessage(role, dhcpHost, cfg, batch.Changes); msg != "" {
		return "failed", msg + "; nothing was applied"
	}
	if msg := sectionGuardMessage(target.Address, batch.Changes); msg != "" {
		return "failed", msg + "; nothing was applied"
	}
	if impact := managementImpact(cfg, positionalSectionItems(batch.Changes, liveSections), target.Address, a.takenAddresses(ctx, batch.DeviceID, cfg)); impact.Refuse != "" {
		return "failed", impact.Refuse + "; nothing was applied"
	}
	if msg := wifiSecurityGuard(a.deviceWifiPackageInfo(ctx, batch.DeviceID).Variant, cfg, batch.Changes, secrets.Wifi); msg != "" {
		return "failed", msg + "; nothing was applied"
	}
	// Re-check the DFS switch at apply time when the gate is open: a DFS channel accepted at
	// preview must still be allowed now, against a fresh live channel list.
	allowDFS := false
	if dfsUnlocked {
		set, err := a.loadACSettings(ctx)
		if err != nil {
			return "failed", "could not read the DFS setting; nothing was applied"
		}
		allowDFS = set.AllowDFS
	}
	if msg := a.radioListMessage(ctx, batch.DeviceID, target, cfg, batch.Changes, allowDFS, false); msg != "" {
		return "failed", msg + "; nothing was applied"
	}
	// Meshing may only be switched off while the cable to the router is proven, and the
	// preview-time proof can be stale by now, so check again on the live device.
	if status, msg := a.meshGateLive(ctx, batch.DeviceID, cfg, batch.Changes); status != 0 {
		return "failed", msg + "; nothing was applied"
	}
	if _, fail := a.captureSnapshot(ctx, batch.DeviceID, userID, false); fail != nil {
		return "failed", "could not take a baseline configuration snapshot"
	}
	// A management-address change is written like any other batch, but the device is then
	// reachable only at the new address. Check that address first and reconnect there before
	// confirming; the normal rollback timer stays armed the whole time.
	var move *managementMove
	var storedAddress string
	if err := a.db.QueryRow(ctx, `SELECT address FROM devices WHERE id=$1`, batch.DeviceID).Scan(&storedAddress); err != nil {
		return "failed", "could not read the stored device address; nothing was applied"
	}
	if move = batchManagementMove(cfg, storedAddress, batch.Changes); move != nil {
		if msg := a.addressConflict(ctx, target, move.To); msg != "" {
			return "failed", msg + "; nothing was applied"
		}
	}
	session, err := openDeviceSession(ctx, target, changeStepTimeout)
	if err != nil {
		return "failed", "could not open a verified SSH session to the device"
	}
	defer session.Close()
	// A DFS channel (the editor with the gate open, or auto channel with DFS on) keeps the
	// radio off for the radar check. While the gate is closed the old no-health rule stands;
	// with it open the health step waits for the radar check on that radio only.
	var radarMoves []string
	dfsTargets := dfsApplyTargets(cfg, batch.Changes, dfsUnlocked)
	for i := range dfsTargets {
		radio := dfsTargets[i].Radio
		dfsTargets[i].Moved = func(channel int) {
			radarMoves = append(radarMoves, "radar moved radio "+radio+" to channel "+strconv.Itoa(channel))
		}
	}
	spec := stagedApplySpec{
		Target: target, Session: session,
		Grants:       batchAllGrantObjects(fields, batch.Changes),
		Touched:      batchAllConfigs(fields, batch.Changes),
		NoHealth:     dfsNoHealth(cfg, batch.Changes, dfsUnlocked),
		DFS:          dfsTargets,
		Rollback:     dfsRollback(dfsTargets),
		GrantFailMsg: "could not grant access to the selected settings",
		// After an address move the old connection is gone; rpcd expires the session on its own.
		NoDestroy: move != nil,
		Stage: func(rpcID string) string {
			for i := range batch.Changes {
				if isSectionOpItem(batch.Changes[i]) {
					if msg := stageSectionBatchItem(session, rpcID, &batch.Changes[i]); msg != "" {
						return msg
					}
				}
			}
			for _, change := range batchSetGroups(fields, batch.Changes) {
				if res := session.runWrite(opUCISet, map[string]any{"ubus_rpc_session": rpcID, "config": change.Config,
					"section": change.Section, "values": change.Values}); res.Status != "ok" {
					return "could not stage the selected settings"
				}
			}
			for _, removal := range batchRemovals(fields, batch.Changes) {
				if res := session.runWrite(opUCIDelete, map[string]any{"ubus_rpc_session": rpcID, "config": removal.Config,
					"section": removal.Section, "option": removal.Option}); res.Status != "ok" {
					return "could not stage the selected settings"
				}
			}
			for section, pass := range secrets.Wifi {
				if res := session.runWrite(opUCISet, map[string]any{"ubus_rpc_session": rpcID, "config": "wireless",
					"section": section, "values": map[string]string{"key": pass}}); res.Status != "ok" {
					return "could not stage the Wi-Fi password"
				}
			}
			for section, pass := range secrets.Network {
				if res := session.runWrite(opUCISet, map[string]any{"ubus_rpc_session": rpcID, "config": "network",
					"section": section, "values": map[string]string{"password": pass}}); res.Status != "ok" {
					return "could not stage the internet password"
				}
			}
			return ""
		},
		// Recheck the exact page snapshot after staging but before committing UCI. This
		// narrows the race with LuCI or another configuration writer during preflight.
		BeforeApply: func() string {
			preapply, err := openDeviceSession(ctx, target, changeStepTimeout)
			if err != nil {
				return "could not recheck settings before applying; nothing was applied"
			}
			preapplyConfig, preapplyText, err := exportDeviceConfigText(preapply)
			preapply.Close()
			if err == nil {
				// Staged changes live in the rpcd session: this is still the running config.
				a.ingestLiveExport(ctx, ingestSourceRefresh, batch.DeviceID, "", false, preapplyText)
			}
			if err != nil || !settingsVersionsMatch(preapplyConfig, key, versions) || !configBatchOldValuesMatch(preapplyConfig, fields, batch.Changes) {
				return "device settings changed while preparing; nothing was applied"
			}
			if move != nil {
				// Re-probe just before writing: the target may have been taken while we staged.
				if msg := a.addressConflict(ctx, target, move.To); msg != "" {
					return msg + "; nothing was applied"
				}
				if err := a.recordAddressMove(ctx, batch.DeviceID, move.From, move.To); err != nil {
					return "could not record the address move; nothing was applied"
				}
			}
			return ""
		},
		OnNotApplied: func() {
			if move != nil {
				_ = a.finishAddressMove(ctx, userID, batch.DeviceID, move.From, move.To, "failed")
			}
		},
		Open: func() (*deviceSession, error) {
			if move != nil {
				// Retry while the new address settles. Leave half the rollback window for the
				// read-back and the confirm itself.
				return openSessionAtAddress(ctx, target, move.To, time.Now().Add(changeRollbackSeconds*time.Second/2))
			}
			return openDeviceSession(ctx, target, changeStepTimeout)
		},
		Verify: func(verify *deviceSession, appliedAt time.Time) string {
			verifiedConfig, err := readInsideRollbackWindow(verify)
			if err != nil {
				return "OpenManage could not read settings after applying"
			}
			for i, item := range batch.Changes {
				if isSectionOpItem(item) {
					continue
				}
				got, sectionExists := readSettingFromConfig(verifiedConfig, fields[i])
				if !sectionExists || got != item.NewValue {
					return "the new settings did not read back"
				}
			}
			if pkgs := sectionOpPackagesFromItems(batch.Changes); len(pkgs) > 0 {
				verifiedSections, err := readUCIConfigPackagesOnSession(verify, pkgs)
				if err != nil {
					return "OpenManage could not read section order after applying"
				}
				if msg := verifySectionBatchItems(verifiedSections, batch.Changes); msg != "" {
					return msg
				}
			}
			for section, pass := range secrets.Wifi {
				if verifiedConfig["wireless."+section+".key"] != pass {
					return "the Wi-Fi password did not read back"
				}
			}
			for section, pass := range secrets.Network {
				if verifiedConfig["network."+section+".password"] != pass {
					return "the internet password did not read back"
				}
			}
			if move != nil && time.Since(appliedAt) > (changeRollbackSeconds-10)*time.Second {
				return "the rollback window was too close to confirm the address move safely"
			}
			return ""
		},
		AppliedDetail: "settings applied, read back over a fresh connection, and confirmed",
	}
	if move != nil {
		spec.ReconnectFailMsg = "OpenManage could not reach the device at the new address"
	}
	status, detail := runStagedApply(spec)
	if status != "applied" {
		return status, detail
	}
	if len(radarMoves) > 0 {
		a.recordRadarAfterApply(ctx, batch.DeviceID, target)
		for _, move := range radarMoves {
			detail += "; " + move
		}
	}
	if move != nil {
		if err := a.finishAddressMove(ctx, userID, batch.DeviceID, move.From, move.To, "confirmed"); err != nil {
			detail += "; the device moved to " + move.To + " but the inventory address could not be saved"
		} else {
			detail += "; the device is now managed at " + move.To
		}
	}
	if _, fail := a.captureSnapshot(ctx, batch.DeviceID, userID, true); fail != nil {
		detail += "; the follow-up snapshot failed, so the next snapshot may show drift"
	}
	return "applied", detail
}

type batchUCISet struct {
	Config  string
	Section string
	Values  map[string]any
}

func batchAllGrantObjects(fields []settingField, changes []configBatchItem) [][]string {
	configs := map[string]bool{}
	for _, f := range fields {
		if f.Config != "" {
			configs[f.Config] = true
		}
	}
	for _, ch := range changes {
		if isSectionOpItem(ch) && ch.Config != "" {
			configs[ch.Config] = true
		}
	}
	names := make([]string, 0, len(configs))
	for name := range configs {
		names = append(names, name)
	}
	sort.Strings(names)
	objects := make([][]string, 0, len(names)*2)
	for _, name := range names {
		objects = append(objects, []string{name, "read"}, []string{name, "write"})
	}
	return objects
}

func batchSetGroups(fields []settingField, changes []configBatchItem) []batchUCISet {
	groups := map[string]*batchUCISet{}
	for i, f := range fields {
		if changes[i].Remove || isSectionOpItem(changes[i]) {
			continue
		}
		groupKey := f.Config + "\x00" + f.Section
		group := groups[groupKey]
		if group == nil {
			group = &batchUCISet{Config: f.Config, Section: f.Section, Values: map[string]any{}}
			groups[groupKey] = group
		}
		if f.Kind == kindList {
			group.Values[f.Option] = strings.Split(changes[i].NewValue, "\n")
		} else {
			group.Values[f.Option] = changes[i].NewValue
		}
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]batchUCISet, 0, len(keys))
	for _, key := range keys {
		out = append(out, *groups[key])
	}
	return out
}

type batchUCIRemoval struct {
	Config  string
	Section string
	Option  string
}

// batchRemovals lists the options a batch deletes. rpcd's uci delete takes one option name
// and fails when the option is absent, which is why a removal is only accepted for an
// option that was present at preview and is rechecked before applying.
func batchRemovals(fields []settingField, changes []configBatchItem) []batchUCIRemoval {
	var out []batchUCIRemoval
	for i, f := range fields {
		if changes[i].Remove && !isSectionOpItem(changes[i]) {
			out = append(out, batchUCIRemoval{Config: f.Config, Section: f.Section, Option: f.Option})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Section != out[j].Section {
			return out[i].Section < out[j].Section
		}
		return out[i].Option < out[j].Option
	})
	return out
}

// batchAllConfigs lists the UCI configs a batch writes.
func batchAllConfigs(fields []settingField, changes []configBatchItem) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range fields {
		if f.Config != "" && !seen[f.Config] {
			seen[f.Config] = true
			out = append(out, f.Config)
		}
	}
	for _, ch := range changes {
		if isSectionOpItem(ch) && ch.Config != "" && !seen[ch.Config] {
			seen[ch.Config] = true
			out = append(out, ch.Config)
		}
	}
	sort.Strings(out)
	return out
}

// validateBatchValue checks a value for a batch. A restoring undo may put back an open network
// (encryption "none"), which the editor never offers; nothing else is relaxed.
func validateBatchValue(f settingField, v string, restore bool) string {
	if restore && f.Config == "wireless" && f.Option == "encryption" && v == "none" {
		return ""
	}
	return f.Validate(v)
}

var positionalSectionPattern = regexp.MustCompile(`^@([A-Za-z0-9_-]+)\[0\]$`)

// settingSectionPath is the cfg key of a field's section. A field names its section as
// @type[0] (UCI's own way to reach a package's one section), but a device may give that
// section a name: stock miniupnpd ships `config upnpd 'config'`, and the export then has no
// @upnpd[0]. When the positional key is missing and exactly one named section of that
// type exists, the field means that section. The match is by type on the live device, not
// by any fixed name. With several candidates nothing is guessed.
func settingSectionPath(cfg uciConfig, f settingField) string {
	path := f.Config + "." + f.Section
	if _, ok := cfg[path]; ok {
		return path
	}
	m := positionalSectionPattern.FindStringSubmatch(f.Section)
	if m == nil {
		return path
	}
	found := ""
	for key, typ := range cfg {
		parts := strings.Split(key, ".")
		if len(parts) != 2 || parts[0] != f.Config || typ != m[1] {
			continue
		}
		if found != "" {
			return path
		}
		found = key
	}
	if found == "" {
		return path
	}
	return found
}
