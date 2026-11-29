package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func templateFixture() (uciConfig, uciConfig) {
	src := uciConfig{
		"wireless.radio0":                    "wifi-device",
		"wireless.radio0.band":               "5g",
		"wireless.radio0.country":            "IN",
		"wireless.default_radio0":            "wifi-iface",
		"wireless.default_radio0.device":     "radio0",
		"wireless.default_radio0.mode":       "ap",
		"wireless.default_radio0.ssid":       "HomeWiFi",
		"wireless.default_radio0.encryption": "psk2",
		"wireless.default_radio0.key":        "correct-horse-battery",
		"system.@system[0]":                  "system",
		"system.@system[0].timezone":         "IST-5:30",
	}
	tgt := uciConfig{
		"wireless.radio0":                    "wifi-device",
		"wireless.radio0.band":               "5g",
		"wireless.default_radio0":            "wifi-iface",
		"wireless.default_radio0.device":     "radio0",
		"wireless.default_radio0.mode":       "ap",
		"wireless.default_radio0.ssid":       "OpenWrt",
		"wireless.default_radio0.encryption": "psk2",
		"wireless.default_radio0.key":        "another-passphrase",
		"system.@system[0]":                  "system",
		"system.@system[0].timezone":         "UTC",
	}
	return src, tgt
}

func TestTemplatePlanCopiesValuesButNeverThePassphrase(t *testing.T) {
	src, tgt := templateFixture()
	plan := templatePlan{Settings: []templateSetting{}, Wifi: []templateWifi{}, Skipped: []templateSkip{}}
	(&app{}).templatePlanSettings(&plan, "access_point", "access_point", src, tgt)

	if len(plan.Wifi) != 1 || plan.Wifi[0].TargetSection != "default_radio0" {
		t.Fatalf("expected one passphrase item, got %+v", plan.Wifi)
	}
	if plan.Wifi[0].SSID != "HomeWiFi" {
		t.Fatalf("passphrase item must name the source network: %+v", plan.Wifi[0])
	}
	foundSSID := false
	for _, item := range plan.Settings {
		if item.Key == "wireless.default_radio0.ssid" && item.After == "HomeWiFi" {
			foundSSID = true
		}
	}
	if !foundSSID {
		t.Fatalf("expected an SSID change, got %+v", plan.Settings)
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"correct-horse-battery", "another-passphrase"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("plan JSON leaked a passphrase: %s", encoded)
		}
	}
}

func TestTemplateSkipsNonCanonicalSystemSection(t *testing.T) {
	src, tgt := templateFixture()
	delete(src, "system.@system[0]")
	delete(src, "system.@system[0].timezone")
	delete(tgt, "system.@system[0]")
	delete(tgt, "system.@system[0].timezone")
	src["system.system"] = "system"
	src["system.system.timezone"] = "IST-5:30"
	tgt["system.system"] = "system"
	tgt["system.system.timezone"] = "UTC"
	plan := templatePlan{Settings: []templateSetting{}, Wifi: []templateWifi{}, Skipped: []templateSkip{}}
	(&app{}).templatePlanSettings(&plan, "access_point", "access_point", src, tgt)
	for _, item := range plan.Settings {
		if item.Key == "system.timezone" {
			t.Fatalf("a named system section must not produce a timezone item: %+v", item)
		}
	}
	skipped := false
	for _, s := range plan.Skipped {
		if s.Label == "Timezone" {
			skipped = true
		}
	}
	if !skipped {
		t.Fatalf("expected a skip note for the non-standard system section: %+v", plan.Skipped)
	}
}

func TestTemplateRadiosMapsBandOnce(t *testing.T) {
	cfg := uciConfig{
		"wireless.radio0":      "wifi-device",
		"wireless.radio0.band": "5g",
		"wireless.radio1":      "wifi-device",
		"wireless.radio1.band": "5g",
		"wireless.radio2":      "wifi-device",
		"wireless.radio2.band": "2g",
	}
	radios := templateRadios(cfg)
	if radios["5g"] != "" {
		t.Fatalf("an ambiguous band must not resolve: %+v", radios)
	}
	if radios["2g"] != "radio2" {
		t.Fatalf("expected radio2 on 2.4 GHz: %+v", radios)
	}
}

func TestFinishTemplateResultsAlwaysGivesReasons(t *testing.T) {
	got := finishTemplateResults([]templateResult{
		{Key: "a", Status: "failed"},
		{Key: "b", Status: "pending"},
		{Key: "c", Status: "applied"},
	}, "failed", "boom")
	if got[0].Detail != "boom" {
		t.Fatalf("failed item detail = %q", got[0].Detail)
	}
	if got[1].Status != "not_attempted" || got[1].Detail == "" {
		t.Fatalf("pending item = %+v", got[1])
	}
	if got[2].Status != "applied" || got[2].Detail != "" {
		t.Fatalf("applied item = %+v", got[2])
	}
	if templateReason("  ") != templateFailureFallback || templateReason("x") != "x" {
		t.Fatal("templateReason must replace blank text only")
	}
}

func TestReleaseTemplateBackup(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	deviceID, userID := seedDeviceAndUser(t, db)
	var backupID string
	if err := db.QueryRow(ctx, `INSERT INTO device_backups(id,device_id,digest,size_bytes,file_count,board_name,target,release,hardware_id,hostkey_fingerprint,key_version,ciphertext,pinned)
		VALUES(gen_random_uuid(),$1,'d',1,1,'b','t','24.10.4','','fp',1,'\x00',TRUE) RETURNING id::text`, deviceID).Scan(&backupID); err != nil {
		t.Fatal(err)
	}
	newRun := func(status string) int64 {
		var id int64
		if err := db.QueryRow(ctx, `INSERT INTO template_runs(source_id,target_id,status,backup_id,created_by) VALUES($1,$1,$2,$3,$4) RETURNING id`,
			deviceID, status, backupID, userID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	release := func(run int64, role string) int {
		req := httptest.NewRequest(http.MethodPost, "/x", nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: role}))
		req.SetPathValue("id", deviceID)
		req.SetPathValue("run", fmt.Sprint(run))
		rec := httptest.NewRecorder()
		a.releaseTemplateBackup(rec, req)
		return rec.Code
	}
	pinned := func() bool {
		var p bool
		if err := db.QueryRow(ctx, `SELECT pinned FROM device_backups WHERE id=$1`, backupID).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	failed, applied := newRun("failed"), newRun("applied")
	if c := release(failed, "viewer"); c != http.StatusForbidden || !pinned() {
		t.Fatalf("viewer: code %d pinned %v", c, pinned())
	}
	if c := release(applied, "admin"); c != http.StatusConflict || !pinned() {
		t.Fatalf("applied run: code %d pinned %v", c, pinned())
	}
	if c := release(failed, "admin"); c != http.StatusOK || pinned() {
		t.Fatalf("failed run: code %d pinned %v", c, pinned())
	}
	if c := release(failed, "admin"); c != http.StatusConflict {
		t.Fatalf("second release code %d", c)
	}
}

// A safe-only batch is valid even though validateConfigBatchLimits reports no disruption.
func TestTemplateBatchLimitsAcceptSafeOnlyBatch(t *testing.T) {
	req := configBatchRequest{
		BaseVersions:          map[string]string{"system": "v1"},
		Changes:               []configBatchInput{{Setting: "system.timezone", Value: "UTC"}},
		AcknowledgeDisruption: true,
	}
	disruptive, msg := validateConfigBatchLimits(req, templateMaxItems, templateMaxGroups)
	if msg != "" || disruptive {
		t.Fatalf("disruptive=%v msg=%q; a safe timezone batch must be valid", disruptive, msg)
	}
}

func TestTemplateReapScopedAndListRuns(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	devA, userID := seedDeviceAndUser(t, db)
	var devB string
	if err := db.QueryRow(ctx, "INSERT INTO devices(name,address) VALUES('test-ap','192.168.1.2') RETURNING id").Scan(&devB); err != nil {
		t.Fatal(err)
	}

	planA, _ := json.Marshal(templatePlan{SourceID: devB, TargetID: devA, Settings: []templateSetting{{Key: "system.timezone", After: "UTC"}}})
	var runA, runB int64
	if err := db.QueryRow(ctx, `INSERT INTO template_runs(source_id,target_id,status,plan,created_by,started_at)
		VALUES($1,$2,'applying',$3,$4,NOW() - INTERVAL '2 hours') RETURNING id`, devB, devA, planA, userID).Scan(&runA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO template_runs(source_id,target_id,status,created_by,started_at)
		VALUES($1,$2,'applying',$3,NOW() - INTERVAL '2 hours') RETURNING id`, devA, devB, userID).Scan(&runB); err != nil {
		t.Fatal(err)
	}

	if err := reapTemplateRuns(ctx, db, devA); err != nil {
		t.Fatal(err)
	}
	var statusA, statusB string
	if err := db.QueryRow(ctx, `SELECT status FROM template_runs WHERE id=$1`, runA).Scan(&statusA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT status FROM template_runs WHERE id=$1`, runB).Scan(&statusB); err != nil {
		t.Fatal(err)
	}
	if statusA != "failed" || statusB != "applying" {
		t.Fatalf("scoped reap = (devA=%s, devB=%s), want (failed, applying)", statusA, statusB)
	}

	list := func(deviceID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/devices/"+deviceID+"/template/runs", nil)
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
		req.SetPathValue("id", deviceID)
		rec := httptest.NewRecorder()
		a.listDeviceTemplateRuns(rec, req)
		return rec
	}
	rec := list(devA)
	if rec.Code != http.StatusOK {
		t.Fatalf("list devA code = %d: %s", rec.Code, rec.Body.String())
	}
	var runs []templateRun
	if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].ID != runA || runs[0].Status != "failed" || len(runs[0].Plan.Settings) != 1 {
		t.Fatalf("list devA = %+v", runs)
	}
	emptyRec := list("00000000-0000-0000-0000-000000000001")
	if emptyRec.Code != http.StatusOK || strings.TrimSpace(emptyRec.Body.String()) != "[]" {
		t.Fatalf("empty list = (%d, %q), want (200, [])", emptyRec.Code, emptyRec.Body.String())
	}
}
