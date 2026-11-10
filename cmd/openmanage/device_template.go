package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// New device from template (pillar 7, T). A plan is built on demand from two live reads:
// curated system, DHCP/DNS, interface (no addresses), radio and Wi-Fi values from the
// source, diffed against the target. Applying takes a pinned encrypted backup, runs one
// ordinary config_changes batch, then copies Wi-Fi passphrases through the sealed S4 path.
// Nothing secret enters the plan JSON, audit details or the change history.

const (
	templateMaxItems  = 48
	templateMaxGroups = 24
)

type templateSetting struct {
	Key     string `json:"key"`
	Group   string `json:"group"`
	Label   string `json:"label"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Section string `json:"section,omitempty"`
}

type templateWifi struct {
	Key           string `json:"key"`
	Group         string `json:"group"`
	Label         string `json:"label"`
	Before        string `json:"before"`
	After         string `json:"after"`
	Band          string `json:"band"`
	SourceSection string `json:"source_section"`
	TargetSection string `json:"target_section"`
	SSID          string `json:"ssid"`
	Encryption    string `json:"encryption"`
}

type templateSkip struct {
	Label  string `json:"label"`
	Reason string `json:"reason"`
}

type templateResult struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type templatePlan struct {
	SourceID   string            `json:"source_id"`
	SourceName string            `json:"source_name"`
	TargetID   string            `json:"target_id"`
	TargetName string            `json:"target_name"`
	Settings   []templateSetting `json:"settings"`
	Wifi       []templateWifi    `json:"wifi"`
	Skipped    []templateSkip    `json:"skipped"`
	Warnings   []string          `json:"warnings"`
	Results    []templateResult  `json:"results,omitempty"`
}

type templateRun struct {
	ID        int64      `json:"id"`
	Status    string     `json:"status"`
	Detail    string     `json:"detail"`
	BackupID  *string    `json:"backup_id"`
	CreatedAt time.Time  `json:"created_at"`
	StartedAt *time.Time `json:"started_at"`
	Finished  *time.Time `json:"finished_at"`
	// BackupReleased is set once a person released the pinned backup of a failed run.
	BackupReleased *time.Time   `json:"backup_released_at"`
	Plan           templatePlan `json:"plan"`
}

// templateAPSections lists access-point networks with their band, in a stable order.
func templateAPSections(cfg uciConfig) []apSection {
	var out []apSection
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
			continue
		}
		section := parts[1]
		if mode := cfg[path+".mode"]; mode != "" && mode != "ap" {
			continue
		}
		if cfg[path+".ssid"] == "" {
			continue
		}
		out = append(out, apSection{
			Name:       section,
			Band:       radioBand(cfg, "wireless."+cfg[path+".device"]),
			Encryption: cfg[path+".encryption"],
			Disabled:   cfg[path+".disabled"] == "1",
		})
	}
	sort.Slice(out, func(i, j int) bool { return naturalLess(out[i].Name, out[j].Name) })
	return out
}

func (p *templatePlan) addSkip(label, reason string) {
	p.Skipped = append(p.Skipped, templateSkip{Label: label, Reason: reason})
}

// addSetting diffs one curated option between the source and target live configs.
func (p *templatePlan) addSetting(group, label string, srcField, tgtField settingField, srcCfg, tgtCfg uciConfig) {
	want, exists := readSettingFromConfig(srcCfg, srcField)
	if !exists {
		p.addSkip(label, "Not available on the source device.")
		return
	}
	if want == "" {
		p.addSkip(label, "Not set on the source device.")
		return
	}
	if tgtField.validate != nil && tgtField.validate(want) != "" {
		p.addSkip(label, tgtField.validate(want))
		return
	}
	if !batchEditableField(tgtField) {
		p.addSkip(label, "This option cannot be applied in a batch.")
		return
	}
	cur, exists := readSettingFromConfig(tgtCfg, tgtField)
	if !exists {
		p.addSkip(label, "Not available on the target device.")
		return
	}
	if cur == want {
		return
	}
	if _, present := tgtCfg[tgtField.Config+"."+tgtField.Section+"."+tgtField.Option]; present && tgtField.validate != nil {
		if tgtField.validate(cur) != "" {
			p.addSkip(label, "The target value could not be replaced safely; change it on the device page.")
			return
		}
	}
	p.Settings = append(p.Settings, templateSetting{
		Key: tgtField.Key, Group: group, Label: label, Before: cur, After: want, Section: tgtField.Section,
	})
}

// buildTemplatePlan compares a source device's live configuration with the target's.
func (a *app) buildTemplatePlan(ctx context.Context, sourceID, targetID string) (templatePlan, int, string) {
	plan := templatePlan{SourceID: sourceID, TargetID: targetID, Settings: []templateSetting{}, Wifi: []templateWifi{}, Skipped: []templateSkip{}, Warnings: []string{}}
	if sourceID == targetID {
		return plan, http.StatusBadRequest, "choose a different source device"
	}
	var sourceRole, targetRole string
	var enrolled bool
	if err := a.db.QueryRow(ctx, `SELECT name,role FROM devices WHERE id=$1`, sourceID).Scan(&plan.SourceName, &sourceRole); err != nil {
		return plan, http.StatusNotFound, "source device not found"
	}
	if err := a.db.QueryRow(ctx, `SELECT name,role,EXISTS(SELECT 1 FROM device_credentials WHERE device_id=d.id) FROM devices d WHERE id=$1`, targetID).
		Scan(&plan.TargetName, &targetRole, &enrolled); err != nil {
		return plan, http.StatusNotFound, "target device not found"
	}
	if !enrolled {
		return plan, http.StatusConflict, "enroll the target device before copying a setup to it"
	}
	_, srcCfg, err := readDeviceUCIExport(ctx, a, sourceID)
	if err != nil {
		return plan, http.StatusBadGateway, "could not read the source device"
	}
	if _, tgtCfg, err := readDeviceUCIExport(ctx, a, targetID); err != nil {
		return plan, http.StatusBadGateway, "could not read the target device"
	} else {
		a.templatePlanSettings(&plan, sourceRole, targetRole, srcCfg, tgtCfg)
	}
	plan.Warnings = append(plan.Warnings,
		"Only curated values are copied. Host keys, passwords, VPN keys, management addresses and any option that looks secret are never copied.",
		"A pinned encrypted backup of the target is taken before anything is applied. There is no one-click undo: restore that backup from the Backups tab.",
		"Roaming helpers and 802.11w are not copied here; apply them from Settings > Shared Wi-Fi keys.")
	return plan, 0, ""
}

func (a *app) templatePlanSettings(plan *templatePlan, sourceRole, targetRole string, srcCfg, tgtCfg uciConfig) {
	// System and NTP. The batch engine resolves these keys to their canonical sections, so
	// only copy them when both live configs use those sections. A named section is skipped
	// instead of producing a plan that the batch would reject halfway through.
	for _, key := range []string{"system.timezone", "system.zonename", "system.ntp.enabled", "system.ntp.server"} {
		f, ok := settingsField(key)
		if !ok {
			continue
		}
		if _, ok := srcCfg[f.Config+"."+f.Section]; !ok {
			plan.addSkip(f.Label, "Not available on the source device.")
			continue
		}
		if _, ok := tgtCfg[f.Config+"."+f.Section]; !ok {
			plan.addSkip(f.Label, "Not available on the target device (non-standard section name).")
			continue
		}
		plan.addSetting("System", f.Label, f, f, srcCfg, tgtCfg)
	}

	// DHCP and DNS.
	if srcSection, _ := detectDNSService(srcCfg); srcSection != "" {
		if tgtSection, _ := detectDNSService(tgtCfg); tgtSection != "" {
			for _, option := range []string{"domain", "server"} {
				srcF, ok := dhcpField(srcSection, option)
				if !ok {
					continue
				}
				tgtF, ok := dhcpField(tgtSection, option)
				if !ok {
					continue
				}
				plan.addSetting("DHCP and DNS", tgtF.Label, srcF, tgtF, srcCfg, tgtCfg)
			}
		}
	}
	// An access point always ends with DHCP off, whatever the source does; it never copies
	// pool allocation. A router copies the pool it actually serves.
	if targetRole == "access_point" {
		if f, ok := dhcpField("lan", "ignore"); ok {
			if cur, exists := readSettingFromConfig(tgtCfg, f); exists && cur != "1" {
				plan.Settings = append(plan.Settings, templateSetting{Key: f.Key, Group: "DHCP and DNS", Label: f.Label, Before: cur, After: "1", Section: f.Section})
			}
		}
	} else if sourceRole == targetRole {
		for _, option := range []string{"start", "limit", "leasetime", "ignore"} {
			srcF, ok := dhcpField("lan", option)
			if !ok {
				continue
			}
			tgtF, ok := dhcpField("lan", option)
			if !ok {
				continue
			}
			plan.addSetting("DHCP and DNS", tgtF.Label, srcF, tgtF, srcCfg, tgtCfg)
		}
	} else {
		plan.addSkip("DHCP pool", "The source and target roles differ, so DHCP pools are not copied.")
	}

	// Interfaces: only options that cannot move the management address.
	for _, path := range sortedInterfaceSections(tgtCfg) {
		section := strings.TrimPrefix(path, "network.")
		for _, option := range []string{"dns", "mtu", "peerdns", "ipv6"} {
			srcF, ok := networkInterfaceField(section, option)
			if !ok {
				continue
			}
			tgtF, ok := networkInterfaceField(section, option)
			if !ok {
				continue
			}
			plan.addSetting("Interfaces (no addresses)", tgtF.Label, srcF, tgtF, srcCfg, tgtCfg)
		}
	}

	// Radio-wide settings, mapped by band.
	srcRadios := templateRadios(srcCfg)
	tgtRadios := templateRadios(tgtCfg)
	for _, band := range []string{"2g", "5g", "6g"} {
		srcRadio, tgtRadio := srcRadios[band], tgtRadios[band]
		if srcRadio == "" || tgtRadio == "" {
			continue
		}
		srcF, ok := wirelessField(srcRadio, "country")
		if !ok {
			continue
		}
		tgtF, ok := wirelessField(tgtRadio, "country")
		if !ok {
			continue
		}
		plan.addSetting("Radios", "Country ("+bandName(band)+")", srcF, tgtF, srcCfg, tgtCfg)
	}

	// Wi-Fi networks, one per band. More than one network on a band is left to the
	// device page so the target's radio layout is never guessed.
	srcByBand, tgtByBand := map[string][]apSection{}, map[string][]apSection{}
	for _, sec := range templateAPSections(srcCfg) {
		if !sec.Disabled {
			srcByBand[sec.Band] = append(srcByBand[sec.Band], sec)
		}
	}
	for _, sec := range templateAPSections(tgtCfg) {
		if !sec.Disabled {
			tgtByBand[sec.Band] = append(tgtByBand[sec.Band], sec)
		}
	}
	for _, band := range []string{"2g", "5g", "6g"} {
		srcs, tgts := srcByBand[band], tgtByBand[band]
		if len(srcs) == 0 {
			continue
		}
		if len(srcs) > 1 {
			plan.addSkip("Wi-Fi "+bandName(band), "The source has more than one network on this band; change the target on its device page.")
			continue
		}
		if len(tgts) == 0 {
			plan.addSkip("Wi-Fi "+bandName(band), "The target has no access point on this band.")
			continue
		}
		if len(tgts) > 1 {
			plan.addSkip("Wi-Fi "+bandName(band), "The target has more than one network on this band; change it on its device page.")
			continue
		}
		src, tgt := srcs[0], tgts[0]
		group := "Wi-Fi " + bandName(band)
		afterSSID, afterEnc := srcCfg["wireless."+src.Name+".ssid"], srcCfg["wireless."+src.Name+".encryption"]
		if afterSSID != tgtCfg["wireless."+tgt.Name+".ssid"] {
			if srcF, ok := wirelessField(src.Name, "ssid"); ok {
				if tgtF, ok := wirelessField(tgt.Name, "ssid"); ok {
					plan.addSetting(group, tgtF.Label, srcF, tgtF, srcCfg, tgtCfg)
				}
			}
		}
		// The passphrase can only move between the same security mode: switching mode and
		// passphrase in one run would leave the new mode without a password option.
		srcMode := strings.SplitN(afterEnc, "+", 2)[0]
		tgtMode := strings.SplitN(tgtCfg["wireless."+tgt.Name+".encryption"], "+", 2)[0]
		if srcMode != tgtMode {
			plan.addSkip("Wi-Fi "+bandName(band), "The security mode differs ("+tgtMode+" on the target, "+srcMode+" on the source); change it on the device page first.")
			continue
		}
		if afterEnc != tgtCfg["wireless."+tgt.Name+".encryption"] {
			if srcF, ok := wirelessField(src.Name, "encryption"); ok {
				if tgtF, ok := wirelessField(tgt.Name, "encryption"); ok {
					plan.addSetting(group, tgtF.Label, srcF, tgtF, srcCfg, tgtCfg)
				}
			}
		}

		srcSSID, srcOptions, srcCurrent, srcReason := wifiSecretOptions(srcCfg, src.Name)
		tgtSSID, tgtOptions, tgtCurrent, tgtReason := wifiSecretOptions(tgtCfg, tgt.Name)
		if srcReason != "" {
			plan.addSkip("Passphrase ("+bandName(band)+")", "The source passphrase cannot be copied: "+srcReason)
			continue
		}
		if tgtReason != "" {
			plan.addSkip("Passphrase ("+bandName(band)+")", "The target passphrase cannot be replaced: "+tgtReason)
			continue
		}
		if len(srcOptions) == 0 || len(tgtOptions) == 0 {
			plan.addSkip("Passphrase ("+bandName(band)+")", "No passphrase option was found on one of the devices.")
			continue
		}
		if subtle.ConstantTimeCompare([]byte(srcCurrent[srcOptions[0]]), []byte(tgtCurrent[tgtOptions[0]])) == 1 {
			plan.addSkip("Passphrase ("+bandName(band)+")", "Already matches the source.")
			continue
		}
		plan.Wifi = append(plan.Wifi, templateWifi{
			Key: "passphrase:" + tgt.Name, Group: group, Label: "Passphrase (" + bandName(band) + ")",
			Before: "set on " + tgtSSID, After: "copied from " + srcSSID,
			Band: band, SourceSection: src.Name, TargetSection: tgt.Name, SSID: srcSSID, Encryption: afterEnc,
		})
	}
}

// sortedInterfaceSections lists network interface sections in a stable order.
func sortedInterfaceSections(cfg uciConfig) []string {
	var out []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "network" && typ == "interface" {
			out = append(out, path)
		}
	}
	sort.Strings(out)
	return out
}

// templateRadios maps each band to one radio section; an ambiguous band maps to "".
func templateRadios(cfg uciConfig) map[string]string {
	out := map[string]string{}
	var sections []string
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) == 2 && parts[0] == "wireless" && typ == "wifi-device" {
			sections = append(sections, parts[1])
		}
	}
	sort.Slice(sections, func(i, j int) bool { return naturalLess(sections[i], sections[j]) })
	for _, section := range sections {
		band := radioBand(cfg, "wireless."+section)
		if band == "" {
			continue
		}
		if _, seen := out[band]; seen {
			out[band] = ""
			continue
		}
		out[band] = section
	}
	return out
}

func (a *app) previewDeviceTemplate(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	targetID := strings.ToLower(r.PathValue("id"))
	if !validUUID(targetID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		SourceID string `json:"source_id"`
	}
	if err := decodeJSONBody(w, r, 8*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid template request")
		return
	}
	in.SourceID = strings.ToLower(in.SourceID)
	plan, status, msg := a.buildTemplatePlan(r.Context(), in.SourceID, targetID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	if len(plan.Settings)+len(plan.Wifi) == 0 {
		writeError(w, http.StatusConflict, "there is nothing safe to copy from this source; check the skipped items")
		return
	}
	if len(plan.Settings)+len(plan.Wifi) > templateMaxItems {
		writeError(w, http.StatusConflict, "this setup has too many differences; copy it in smaller steps")
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (a *app) applyDeviceTemplate(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	targetID := strings.ToLower(r.PathValue("id"))
	if !validUUID(targetID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var in struct {
		SourceID              string   `json:"source_id"`
		Keys                  []string `json:"keys"`
		AcknowledgeDisruption bool     `json:"acknowledge_disruption"`
	}
	if err := decodeJSONBody(w, r, 32*1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid template request")
		return
	}
	if !in.AcknowledgeDisruption {
		writeError(w, http.StatusBadRequest, "tick the confirmation: the target's Wi-Fi restarts and its clients disconnect")
		return
	}
	in.SourceID = strings.ToLower(in.SourceID)
	plan, status, msg := a.buildTemplatePlan(r.Context(), in.SourceID, targetID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	selected := map[string]bool{}
	for _, key := range in.Keys {
		selected[key] = true
	}
	chosen := templatePlan{SourceID: plan.SourceID, SourceName: plan.SourceName, TargetID: plan.TargetID, TargetName: plan.TargetName,
		Settings: []templateSetting{}, Wifi: []templateWifi{}, Skipped: plan.Skipped, Warnings: plan.Warnings}
	for _, item := range plan.Settings {
		if selected[item.Key] {
			chosen.Settings = append(chosen.Settings, item)
			delete(selected, item.Key)
		}
	}
	for _, item := range plan.Wifi {
		if selected[item.Key] {
			chosen.Wifi = append(chosen.Wifi, item)
			delete(selected, item.Key)
		}
	}
	if len(selected) > 0 {
		writeError(w, http.StatusConflict, "a selected item changed after the preview; preview again")
		return
	}
	if len(chosen.Settings)+len(chosen.Wifi) == 0 {
		writeError(w, http.StatusBadRequest, "select at least one item to copy")
		return
	}
	encoded, err := json.Marshal(chosen)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the template run")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the template run")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), lockDeviceSQL, targetID); err != nil {
		writeError(w, http.StatusNotFound, "target device not found")
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE template_runs SET status='failed', detail='interrupted before it finished', finished_at=NOW()
		WHERE target_id=$1 AND status='applying' AND started_at < NOW() - INTERVAL '1 hour'`, targetID); err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the template run")
		return
	}
	var busy bool
	checks := []string{
		`SELECT EXISTS(SELECT 1 FROM device_restores WHERE device_id=$1 AND status='running')`,
		openUpgradeSQL,
		`SELECT ` + packageInstallRunningSQL,
		`SELECT EXISTS(SELECT 1 FROM config_changes WHERE device_id=$1 AND status='applying')`,
		`SELECT EXISTS(SELECT 1 FROM wifi_secret_changes WHERE device_id=$1 AND status='applying')`,
		`SELECT EXISTS(SELECT 1 FROM template_runs WHERE target_id=$1 AND status='applying')`,
	}
	for i, query := range checks {
		if err = tx.QueryRow(r.Context(), query, targetID).Scan(&busy); err != nil {
			writeError(w, http.StatusInternalServerError, "could not start the template run")
			return
		}
		if busy {
			switch i {
			case 0:
				writeError(w, http.StatusConflict, "a backup restore is running on this device")
			case 1:
				writeError(w, http.StatusConflict, openUpgradeMessage)
			case 2:
				writeError(w, http.StatusConflict, packageInstallBusyMessage)
			default:
				writeError(w, http.StatusConflict, "another change is being applied to this device")
			}
			return
		}
	}
	var runID int64
	err = tx.QueryRow(r.Context(), `INSERT INTO template_runs (source_id,target_id,status,plan,created_by,started_at)
		VALUES($1,$2,'applying',$3,$4,NOW()) RETURNING id`, in.SourceID, targetID, encoded, user.ID).Scan(&runID)
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "device.template.apply", "device", targetID,
			map[string]any{"run_id": runID, "source_id": in.SourceID, "items": len(chosen.Settings) + len(chosen.Wifi),
				"wifi_passphrases": len(chosen.Wifi), "phase": "started"})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start the template run")
		return
	}
	go a.runDeviceTemplate(runID, user.ID, chosen)
	writeJSON(w, http.StatusAccepted, map[string]any{"id": runID, "status": "applying"})
}

// templateFailureFallback is recorded when a failed step gave no reason of its own.
const templateFailureFallback = "the copy stopped without a reason; check the server log"

// finishTemplateResults settles a run's per-item results. Items still pending become
// not_attempted, and every item that failed or was not attempted gets a reason, so a
// failed run never shows a bare status.
func finishTemplateResults(results []templateResult, runStatus, runDetail string) []templateResult {
	for i := range results {
		switch results[i].Status {
		case "pending":
			results[i].Status = "not_attempted"
			if results[i].Detail == "" && runStatus != "applied" {
				results[i].Detail = "not tried because the copy stopped: " + runDetail
			}
		case "failed":
			if results[i].Detail == "" {
				results[i].Detail = runDetail
			}
		}
	}
	return results
}

// runDeviceTemplate backs up, applies the settings batch, then copies passphrases.
func (a *app) runDeviceTemplate(runID int64, userID string, plan templatePlan) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	results := []templateResult{}
	var backupID *string
	done := false
	finish := func(status, detail string) {
		done = true
		if status != "applied" && strings.TrimSpace(detail) == "" {
			detail = templateFailureFallback
		}
		plan.Results = finishTemplateResults(results, status, detail)
		data, _ := json.Marshal(plan)
		// A fresh short context: the run context may be what ran out.
		saveCtx, saveCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer saveCancel()
		if _, err := a.db.Exec(saveCtx, `UPDATE template_runs SET status=$2,detail=$3,plan=$4,backup_id=$5,finished_at=NOW() WHERE id=$1`,
			runID, status, detail, data, backupID); err != nil {
			log.Printf("template run %d: could not record its result: %v", runID, err)
		}
		a.auditTemplate(saveCtx, userID, plan.TargetID, runID, status, detail)
	}
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("template run %d: panic: %v", runID, rec)
			finish("failed", "internal error while copying; check the server log")
		} else if !done {
			finish("failed", "the copy ended without recording a result")
		}
	}()
	for _, item := range plan.Settings {
		results = append(results, templateResult{Key: item.Key, Status: "pending"})
	}
	for _, item := range plan.Wifi {
		results = append(results, templateResult{Key: item.Key, Status: "pending"})
	}

	backup, failure := a.captureBackup(ctx, plan.TargetID, userID)
	if failure != nil {
		finish("failed", "could not back up the target before copying: "+failure.msg)
		return
	}
	id := backup.Backup.ID
	backupID = &id
	if _, err := a.db.Exec(ctx, `UPDATE device_backups SET pinned=TRUE WHERE id=$1 AND device_id=$2`, id, plan.TargetID); err != nil {
		finish("failed", "could not pin the pre-apply backup")
		return
	}

	results, status, detail := a.runTemplateBatch(ctx, plan.TargetID, userID, plan.Settings, results)
	if status != "applied" {
		finish("failed", detail)
		return
	}
	results, status, detail = a.runTemplatePassphrases(ctx, plan, userID, results)
	finish(status, detail)
}

// releaseTemplateBackup lets a person acknowledge a failed or partly copied run, which
// unpins the pre-apply backup that run left behind. Admin only; once per run.
func (a *app) releaseTemplateBackup(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	targetID := strings.ToLower(r.PathValue("id"))
	var runID int64
	if _, err := fmt.Sscanf(r.PathValue("run"), "%d", &runID); err != nil || !validUUID(targetID) || runID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid device or copy run")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not release the backup")
		return
	}
	defer tx.Rollback(r.Context())
	var backupID *string
	err = tx.QueryRow(r.Context(), `UPDATE template_runs SET backup_released_at=NOW(), backup_released_by=$3
		WHERE id=$1 AND target_id=$2 AND status IN ('failed','partial') AND backup_id IS NOT NULL AND backup_released_at IS NULL
		RETURNING backup_id::text`, runID, targetID, user.ID).Scan(&backupID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "this run has no pinned backup to release, or it was already released")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not release the backup")
		return
	}
	// Keep the pin while the same backup is still held by an unacknowledged firmware upgrade or another unreleased run.
	if _, err = tx.Exec(r.Context(), `UPDATE device_backups SET pinned=FALSE WHERE id=$1 AND device_id=$2
		AND NOT EXISTS (SELECT 1 FROM firmware_upgrades WHERE backup_id=$1 AND backup_pinned_by_job AND acknowledged_at IS NULL)
		AND NOT EXISTS (SELECT 1 FROM template_runs WHERE backup_id=$1 AND id<>$3 AND status IN ('failed','partial','applying') AND backup_released_at IS NULL)`,
		*backupID, targetID, runID); err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "device.template.release_backup", "device", targetID, map[string]any{"run_id": runID})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not release the backup")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"released": true})
}

// templateReason never returns an empty string.
func templateReason(s string) string {
	if strings.TrimSpace(s) == "" {
		return templateFailureFallback
	}
	return s
}

func (a *app) auditTemplate(ctx context.Context, userID, targetID string, runID int64, status, detail string) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	if insertAuditEvent(ctx, tx, userID, "device.template.apply", "device", targetID,
		map[string]any{"run_id": runID, "status": status, "detail": detail}) == nil {
		_ = tx.Commit(ctx)
	}
}

// runTemplateBatch builds and applies the ordinary config batch for the selected items.
func (a *app) runTemplateBatch(ctx context.Context, targetID, userID string, settings []templateSetting, results []templateResult) ([]templateResult, string, string) {
	mark := func(key, status, detail string) {
		for i := range results {
			if results[i].Key == key {
				results[i].Status, results[i].Detail = status, detail
				return
			}
		}
	}
	if len(settings) == 0 {
		return results, "applied", ""
	}
	_, cfg, err := readDeviceUCIExport(ctx, a, targetID)
	if err != nil {
		for _, item := range settings {
			mark(item.Key, "failed", "could not read the target")
		}
		return results, "failed", "could not read the target before applying"
	}
	key, err := encryptionKey()
	if err != nil {
		return results, "failed", "the server encryption key is not configured"
	}
	var changes []configBatchInput
	sent := map[string]bool{}
	for _, item := range settings {
		f, ok := settingsField(item.Key)
		if !ok {
			mark(item.Key, "failed", "this setting is no longer available")
			return results, "failed", "a selected setting is no longer available on the target"
		}
		if item.Section != "" {
			f.Section = item.Section
		}
		cur, exists := readSettingFromConfig(cfg, f)
		if !exists {
			mark(item.Key, "failed", "the section is missing on the target")
			return results, "failed", "a selected setting's section is missing on the target"
		}
		if cur == item.After {
			mark(item.Key, "unchanged", "already matched the source")
			continue
		}
		if _, present := cfg[f.Config+"."+f.Section+"."+f.Option]; present && f.validate != nil && f.validate(cur) != "" {
			mark(item.Key, "failed", "the target value cannot be replaced safely")
			return results, "failed", "a target value cannot be replaced safely"
		}
		changes = append(changes, configBatchInput{Setting: f.Key, Value: item.After, UnlockExisting: requiresExistingValueUnlock(f, cur)})
		sent[item.Key] = true
	}
	if len(changes) == 0 {
		return results, "applied", "the target already matched every selected setting"
	}
	versions := settingsVersionMap(cfg, key)
	request := configBatchRequest{BaseVersions: versions, Changes: changes, AcknowledgeDisruption: true}
	// The first result says whether the batch is disruptive, not whether it is valid; a
	// non-empty message is the only failure signal. Safe-only batches (timezone) return false.
	if _, msg := validateConfigBatchLimits(request, templateMaxItems, templateMaxGroups); msg != "" {
		return results, "failed", msg
	}
	items, code, msg := buildConfigBatchItems(cfg, changes)
	if code != 0 {
		return results, "failed", msg
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return results, "failed", "could not prepare the settings batch"
	}
	defer tx.Rollback(ctx)
	record, err := insertConfigBatchPreview(ctx, tx, userID, targetID, items, versions, true)
	if err != nil {
		return results, "failed", "could not prepare the settings batch"
	}
	if err = tx.Commit(ctx); err != nil {
		return results, "failed", "could not prepare the settings batch"
	}
	batch, status, msg := a.executeConfigChangeBatch(ctx, targetID, record.ID, userID)
	if status != 0 {
		return results, "failed", templateReason(msg)
	}
	if batch.Status != "applied" {
		for _, item := range settings {
			if sent[item.Key] {
				mark(item.Key, "failed", templateReason(batch.Detail))
			}
		}
		return results, "failed", "the settings batch ended as " + batch.Status + ": " + templateReason(batch.Detail)
	}
	for _, item := range settings {
		if sent[item.Key] {
			mark(item.Key, "applied", "")
		}
	}
	return results, "applied", ""
}

// runTemplatePassphrases copies each selected network's passphrase through the sealed S4
// path. The passphrase is read from the source live and sealed straight into the change row.
func (a *app) runTemplatePassphrases(ctx context.Context, plan templatePlan, userID string, results []templateResult) ([]templateResult, string, string) {
	mark := func(key, status, detail string) {
		for i := range results {
			if results[i].Key == key {
				results[i].Status, results[i].Detail = status, detail
				return
			}
		}
	}
	if len(plan.Wifi) == 0 {
		return results, "applied", "the copied settings were applied and the backup is pinned"
	}
	key, err := encryptionKey()
	if err != nil {
		return results, "partial", "the settings were applied but the server encryption key is not configured for passphrases"
	}
	_, srcCfg, err := readDeviceUCIExport(ctx, a, plan.SourceID)
	if err != nil {
		for _, item := range plan.Wifi {
			mark(item.Key, "failed", "could not read the source")
		}
		return results, "partial", "the settings were applied but the source could not be read for passphrases"
	}
	_, tgtCfg, err := readDeviceUCIExport(ctx, a, plan.TargetID)
	if err != nil {
		for _, item := range plan.Wifi {
			mark(item.Key, "failed", "could not read the target")
		}
		return results, "partial", "the settings were applied but the target could not be read for passphrases"
	}
	for _, item := range plan.Wifi {
		if !templateSectionExists(srcCfg, item.SourceSection) || !templateSectionExists(tgtCfg, item.TargetSection) {
			mark(item.Key, "failed", "the network no longer exists on both devices")
			return results, "partial", "the settings were applied but a network disappeared before its passphrase was copied"
		}
		_, srcOptions, srcCurrent, srcReason := wifiSecretOptions(srcCfg, item.SourceSection)
		if srcReason != "" || len(srcOptions) == 0 {
			mark(item.Key, "failed", srcReason)
			return results, "partial", "the settings were applied but the source passphrase is no longer copyable"
		}
		_, tgtOptions, tgtCurrent, tgtReason := wifiSecretOptions(tgtCfg, item.TargetSection)
		if tgtReason != "" || len(tgtOptions) == 0 {
			mark(item.Key, "failed", tgtReason)
			return results, "partial", "the settings were applied but the target passphrase cannot be replaced"
		}
		tgtSSID := tgtCfg["wireless."+item.TargetSection+".ssid"]
		tgtEnc := tgtCfg["wireless."+item.TargetSection+".encryption"]
		pass := srcCurrent[srcOptions[0]]
		if subtle.ConstantTimeCompare([]byte(pass), []byte(tgtCurrent[tgtOptions[0]])) == 1 {
			mark(item.Key, "unchanged", "already matched the source")
			continue
		}
		tx, err := a.db.Begin(ctx)
		if err != nil {
			mark(item.Key, "failed", "could not prepare the passphrase change")
			return results, "partial", "the settings were applied but the passphrase change could not be prepared"
		}
		var changeID int64
		err = tx.QueryRow(ctx, `INSERT INTO wifi_secret_changes (device_id,section,ssid,options,generated,status,created_by,new_ssid,new_encryption)
			VALUES($1,$2,$3,$4,false,'previewed',$5,$3,$6) RETURNING id`,
			plan.TargetID, item.TargetSection, tgtSSID, tgtOptions, userID, tgtEnc).Scan(&changeID)
		if err == nil {
			var newCT, oldCT []byte
			newCT, err = sealSecret(key, []byte(pass), wifiSecretAAD("new", plan.TargetID, changeID))
			if err == nil {
				oldCT, err = sealSecret(key, []byte(tgtCurrent[tgtOptions[0]]), wifiSecretAAD("old", plan.TargetID, changeID))
			}
			if err == nil {
				_, err = tx.Exec(ctx, `UPDATE wifi_secret_changes SET new_ciphertext=$2,old_ciphertext=$3 WHERE id=$1`, changeID, newCT, oldCT)
			}
		}
		if err == nil {
			err = tx.Commit(ctx)
		} else {
			tx.Rollback(ctx)
		}
		if err != nil {
			mark(item.Key, "failed", "could not prepare the passphrase change")
			return results, "partial", "the settings were applied but the passphrase change could not be prepared"
		}
		if code, msg := a.claimFleetWifiChange(ctx, changeID, plan.TargetID, userID); code != 0 {
			_, _ = a.db.Exec(ctx, `UPDATE wifi_secret_changes SET status='expired', finished_at=NOW(),
				new_ciphertext=NULL, old_ciphertext=NULL WHERE id=$1`, changeID)
			mark(item.Key, "failed", msg)
			return results, "partial", "the settings were applied but the passphrase change was refused"
		}
		a.runWifiSecretChange(changeID, userID)
		var status, detail string
		if err := a.db.QueryRow(ctx, `SELECT status,detail FROM wifi_secret_changes WHERE id=$1`, changeID).Scan(&status, &detail); err != nil {
			mark(item.Key, "failed", "could not read the passphrase result")
			return results, "partial", "the settings were applied but the passphrase result could not be read"
		}
		if status != "applied" {
			mark(item.Key, "failed", detail)
			return results, "partial", "the settings were applied but a passphrase change failed: " + detail
		}
		mark(item.Key, "applied", "")
	}
	return results, "applied", "every selected setting and passphrase was copied; the pre-apply backup is pinned"
}

func templateSectionExists(cfg uciConfig, section string) bool {
	_, ok := cfg["wireless."+section]
	return ok
}

func (a *app) listDeviceTemplateRuns(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	targetID := strings.ToLower(r.PathValue("id"))
	if !validUUID(targetID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT id,status,detail,backup_id::text,created_at,started_at,finished_at,backup_released_at,plan
		FROM template_runs WHERE target_id=$1 ORDER BY created_at DESC, id DESC LIMIT 20`, targetID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load template history")
		return
	}
	defer rows.Close()
	out := []templateRun{}
	for rows.Next() {
		var run templateRun
		var plan []byte
		if err := rows.Scan(&run.ID, &run.Status, &run.Detail, &run.BackupID, &run.CreatedAt, &run.StartedAt, &run.Finished, &run.BackupReleased, &plan); err != nil {
			writeError(w, http.StatusInternalServerError, "could not load template history")
			return
		}
		_ = json.Unmarshal(plan, &run.Plan)
		out = append(out, run)
	}
	writeJSON(w, http.StatusOK, out)
}
