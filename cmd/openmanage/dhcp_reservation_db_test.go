package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const dbTestKey = "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE="

func reservationDBPlan(withImpact bool) reservationPlan {
	p := reservationPlan{Op: "add", Section: "om_0011223344",
		New: &dhcpHostValues{Name: "secret-cam", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:dd:ee:ff"}}}
	if withImpact {
		p.ClientImpact = []string{"192.168.1.30 is currently used by another device."}
	}
	return p
}

func TestReservationPreviewIsStoredSealedAndAudited(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()
	rec, err := a.storeReservationPreview(ctx, key, deviceID, userID, reservationDBPlan(false), "digest", false)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != "previewed" || rec.Old != nil || rec.New == nil || rec.New.Name != "secret-cam" || rec.New.MACHints[0] != maskMAC("aa:bb:cc:dd:ee:ff") {
		t.Fatalf("record = %+v", rec)
	}
	var stored, audit, setting string
	if err := db.QueryRow(ctx, `SELECT reservation_change::text, setting FROM config_changes WHERE id=$1`, rec.ID).Scan(&stored, &setting); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT details::text FROM audit_events WHERE action='device.dhcp_reservation.preview'`).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	for label, text := range map[string]string{"row": stored, "audit": audit} {
		for _, secret := range []string{"aa:bb:cc:dd:ee:ff", "AA:BB:CC:DD:EE:FF", "secret-cam"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s contains plaintext %q: %s", label, secret, text)
			}
		}
	}
	if setting != dhcpReservationSetting || !strings.Contains(audit, "aa:bb:cc") || !strings.Contains(audit, `"client_impact": false`) {
		t.Fatalf("setting %q audit %s", setting, audit)
	}

	// The history lists it with the full MAC for the admin (like LuCI); other config-change lists keep working.
	rr := httptest.NewRecorder()
	req := userRequest(http.MethodGet, "/x", "", "admin")
	req.SetPathValue("id", deviceID)
	a.listDHCPReservationChanges(rr, req)
	if rr.Code != http.StatusOK || !strings.Contains(strings.ToLower(rr.Body.String()), "aa:bb:cc:dd:ee:ff") || !strings.Contains(rr.Body.String(), "secret-cam") {
		t.Fatalf("history %d %s", rr.Code, rr.Body.String())
	}
	for name, h := range map[string]http.HandlerFunc{"batches": a.listConfigChangeBatches} {
		rr = httptest.NewRecorder()
		req = userRequest(http.MethodGet, "/x", "", "admin")
		req.SetPathValue("id", deviceID)
		h(rr, req)
		if rr.Code != http.StatusOK {
			t.Errorf("%s list with a reservation row: %d %s", name, rr.Code, rr.Body.String())
		}
	}
}

func TestReservationApplyNeedsClientImpactAcknowledgement(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `UPDATE devices SET dhcp_host=TRUE WHERE id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	a := &app{db: db}
	key, _ := encryptionKey()

	unack, err := a.storeReservationPreview(ctx, key, deviceID, userID, reservationDBPlan(true), "d", false)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, status, code, _ := a.claimDHCPReservation(ctx, key, unack.ID, userID)
	if status != http.StatusConflict || code != reservationAckCode {
		t.Fatalf("unacknowledged claim: %d %q", status, code)
	}
	var st string
	if err := db.QueryRow(ctx, `SELECT status FROM config_changes WHERE id=$1`, unack.ID).Scan(&st); err != nil || st != "previewed" {
		t.Fatalf("row after refused claim: %q %v", st, err)
	}

	acked, err := a.storeReservationPreview(ctx, key, deviceID, userID, reservationDBPlan(true), "d", true)
	if err != nil || !acked.ClientImpactAcknowledged {
		t.Fatalf("ack preview: %+v %v", acked, err)
	}
	rec, _, sec, status, _, msg := a.claimDHCPReservation(ctx, key, acked.ID, userID)
	if status != 0 || rec.Status != "applying" || sec.New == nil || sec.New.IP != "192.168.1.30" {
		t.Fatalf("acknowledged claim: %d %s %+v", status, msg, rec)
	}

	// One applying change per device, across every kind of configuration change.
	other, err := a.storeReservationPreview(ctx, key, deviceID, userID, reservationDBPlan(false), "d", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, status, _, _ = a.claimDHCPReservation(ctx, key, other.ID, userID); status != http.StatusConflict {
		t.Fatalf("second claim while applying: %d", status)
	}
	var single int64
	if err := db.QueryRow(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,batch_changes,base_versions)
		VALUES($1,'batch','','','previewed','[{"setting":"system.hostname","old_value":"a","new_value":"b"}]'::jsonb,'{"system":"v1"}'::jsonb) RETURNING id`, deviceID).Scan(&single); err != nil {
		t.Fatal(err)
	}
	if _, _, status, _ := a.claimConfigChangeBatch(ctx, deviceID, single, userID); status != http.StatusConflict {
		t.Fatalf("hostname batch while a reservation applies: %d", status)
	}
}

func TestReservationOnlyOnDHCPHost(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	// With another device holding the router role and DHCP host flag the install is in router mode, so the
	// non-router device under test is refused by the DHCP-host rule (422), not by AP-only
	// mode (409 router_required).
	if _, err := db.Exec(ctx, "INSERT INTO devices(name,address,role,dhcp_host) VALUES('real-router','192.168.1.254','router',true)"); err != nil {
		t.Fatal(err)
	}
	a := &app{db: db}
	key, _ := encryptionKey()

	preview := func(id string) int {
		req := userRequest(http.MethodPost, "/x", `{"op":"remove","section":"nas"}`, "admin")
		req.SetPathValue("id", id)
		rr := httptest.NewRecorder()
		a.previewDHCPReservation(rr, req)
		return rr.Code
	}
	if code := preview(deviceID); code != http.StatusUnprocessableEntity {
		t.Fatalf("non-router preview: %d", code)
	}
	if code := preview("550e8400-e29b-41d4-a716-446655440000"); code != http.StatusNotFound {
		t.Fatalf("unknown device preview: %d", code)
	}
	rec, err := a.storeReservationPreview(ctx, key, deviceID, userID, reservationDBPlan(false), "d", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, status, _, _ := a.claimDHCPReservation(ctx, key, rec.ID, userID); status != http.StatusUnprocessableEntity {
		t.Fatalf("apply on a non-router: %d", status)
	}
	if _, _, _, status, _, _ := a.claimDHCPReservation(ctx, key, 999999, userID); status != http.StatusNotFound {
		t.Fatalf("unknown change: %d", status)
	}
}
