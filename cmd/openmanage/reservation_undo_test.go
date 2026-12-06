package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func hostsWith(section string, v dhcpHostValues) []dhcpHost {
	return []dhcpHost{{Section: section, dhcpHostValues: v}}
}

func TestReservationUndoRequestFor(t *testing.T) {
	oldV := dhcpHostValues{Name: "cam", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:dd:ee:01"}}
	newV := dhcpHostValues{Name: "cam", IP: "192.168.1.31", MACs: []string{"aa:bb:cc:dd:ee:01"}}

	req, verify, why := reservationUndoRequestFor(reservationStored{Op: reservationOpAdd, Section: "om_1"}, reservationSecret{New: &newV})
	if why != "" || req.Op != reservationOpRemove || req.Section != "om_1" {
		t.Fatalf("add undo = %+v %q", req, why)
	}
	if verify(hostsWith("om_1", newV)) != "" || verify(hostsWith("om_1", oldV)) == "" || verify(nil) == "" {
		t.Fatal("verify must pass only while the live host still has the written values")
	}

	req, verify, why = reservationUndoRequestFor(reservationStored{Op: reservationOpEdit, Section: "om_1"}, reservationSecret{Old: &oldV, New: &newV})
	if why != "" || req.Op != reservationOpEdit || req.IP != oldV.IP || req.Name != "cam" || len(req.MACs) != 1 {
		t.Fatalf("edit undo = %+v %q", req, why)
	}
	if verify(hostsWith("om_1", newV)) != "" || verify(hostsWith("om_1", oldV)) == "" {
		t.Fatal("edit verify wrong")
	}

	noMAC := dhcpHostValues{Name: "cam", IP: "192.168.1.30"}
	if _, _, why = reservationUndoRequestFor(reservationStored{Op: reservationOpEdit, Section: "om_1"}, reservationSecret{Old: &noMAC, New: &newV}); why == "" {
		t.Fatal("an edit that added a MAC to a MAC-less reservation must not be undoable")
	}
	five := dhcpHostValues{Name: "cam", IP: "192.168.1.30", MACs: []string{"aa:bb:cc:dd:ee:01", "aa:bb:cc:dd:ee:02", "aa:bb:cc:dd:ee:03", "aa:bb:cc:dd:ee:04", "aa:bb:cc:dd:ee:05"}}
	if _, _, why = reservationUndoRequestFor(reservationStored{Op: reservationOpEdit, Section: "om_1"}, reservationSecret{Old: &five, New: &newV}); why == "" {
		t.Fatal("more than four prior MACs must not be undoable")
	}
	if batchItemsRestorable([]configBatchItem{{Setting: "system.ntp.enabled", OldValue: "not-a-bool", NewValue: "1"}}) {
		t.Fatal("an invalid original value cannot be restored")
	}
	if batchItemsRestorable([]configBatchItem{{Setting: "wireless.w0.ssid", OldValue: "", NewValue: "x"}}) {
		t.Fatal("an unset SSID cannot be restored")
	}
	if !batchItemsRestorable([]configBatchItem{{Setting: "system.ntp.enabled", OldValue: "0", NewValue: "1"}}) {
		t.Fatal("a plain value should be restorable")
	}
	if _, _, why = reservationUndoRequestFor(reservationStored{Op: reservationOpRemove, Section: "om_1"}, reservationSecret{Old: &oldV}); why == "" {
		t.Fatal("a removal must not be undoable (unread host options)")
	}

	if _, _, why = reservationUndoRequestFor(reservationStored{Op: reservationOpPool}, reservationSecret{}); why == "" {
		t.Fatal("a pool change without stored values must refuse")
	}
	if _, _, why = reservationUndoRequestFor(reservationStored{Op: reservationOpEdit}, reservationSecret{}); why == "" {
		t.Fatal("missing old values must refuse")
	}
}

func TestReservationUndoRequiresAdmin(t *testing.T) {
	rr := httptest.NewRecorder()
	req := userRequest(http.MethodPost, "/x", `{}`, "viewer")
	req.SetPathValue("id", "00000000-0000-0000-0000-000000000001")
	req.SetPathValue("change", "1")
	(&app{}).undoDHCPReservation(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("code %d", rr.Code)
	}
	rr = httptest.NewRecorder()
	req = userRequest(http.MethodPost, "/x", `{}`, "viewer")
	req.SetPathValue("id", "00000000-0000-0000-0000-000000000001")
	req.SetPathValue("change", "1")
	(&app{}).undoBatchPreview(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("batch code %d", rr.Code)
	}
}

func TestReservationUndoRejectsUnsupportedBody(t *testing.T) {
	rr := httptest.NewRecorder()
	req := userRequest(http.MethodPost, "/x", `{"admin_password":"secret"}`, "admin")
	req.SetPathValue("id", "00000000-0000-0000-0000-000000000001")
	req.SetPathValue("change", "1")
	(&app{}).undoDHCPReservation(rr, req)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "takes no body") {
		t.Fatalf("code %d body %s", rr.Code, rr.Body.String())
	}
}

func TestHistoryListsCanUndoOnlyForUndoableChanges(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()

	// Batch history: an applied batch is undoable until an applied undo exists.
	items := `[{"setting":"system.ntp.enabled","label":"NTP enabled","old_value":"0","new_value":"1"}]`
	var batchID, undoID int64
	if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,finished_at,editor_batch)
		VALUES($1,'batch','','','applied',$2,$3,'{}',NOW(),TRUE) RETURNING id`, deviceID, userID, items).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	listBatches := func() string {
		rr := httptest.NewRecorder()
		req := userRequest(http.MethodGet, "/x", "", "admin")
		req.SetPathValue("id", deviceID)
		a.listConfigChangeBatches(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("list %d %s", rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	if !strings.Contains(listBatches(), `"can_undo":true`) {
		t.Fatalf("applied batch not undoable: %s", listBatches())
	}
	if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,undo_of,finished_at)
		VALUES($1,'batch','','','applied',$2,$3,'{}',$4,NOW()) RETURNING id`, deviceID, userID, items, batchID).Scan(&undoID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(listBatches(), `"can_undo":true`) || !strings.Contains(listBatches(), `"undo_of"`) {
		t.Fatalf("undone batch still undoable: %s", listBatches())
	}

	// A later applied batch touching the same setting supersedes it, even if it sets the same value.
	if _, err := db.Exec(ctx, `UPDATE config_changes SET status='failed' WHERE id=$1`, undoID); err != nil {
		t.Fatal(err)
	}
	var laterID int64
	if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,finished_at)
		VALUES($1,'batch','','','applied',$2,$3,'{}',NOW()) RETURNING id`, deviceID, userID, items).Scan(&laterID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(listBatches(), `"can_undo":true`) {
		t.Fatalf("superseded batch offered undo: %s", listBatches())
	}
	if _, err := db.Exec(ctx, `DELETE FROM config_changes WHERE id=$1`, laterID); err != nil {
		t.Fatal(err)
	}
	// A batch not made in the editor (fix, run, auto channel) gets no history Undo.
	if _, err := db.Exec(ctx, `UPDATE config_changes SET editor_batch=FALSE WHERE id=$1`, batchID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(listBatches(), `"can_undo":true`) {
		t.Fatalf("run-owned batch offered undo: %s", listBatches())
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET editor_batch=TRUE WHERE id=$1`, batchID); err != nil {
		t.Fatal(err)
	}

	// A later standalone change to the same setting supersedes it too.
	var standaloneID int64
	if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,finished_at)
		VALUES($1,'system.ntp.enabled','1','0','applied',$2,NOW()) RETURNING id`, deviceID, userID).Scan(&standaloneID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(listBatches(), `"can_undo":true`) {
		t.Fatalf("batch superseded by standalone change offered undo: %s", listBatches())
	}
	if _, err := db.Exec(ctx, `DELETE FROM config_changes WHERE id=$1`, standaloneID); err != nil {
		t.Fatal(err)
	}
	// A batch that unlocked an existing locked value is offered Undo (the person unlocked it on purpose).
	if _, err := db.Exec(ctx, `UPDATE config_changes SET batch_changes='[{"setting":"wireless.w0.ssid","label":"SSID","old_value":"a","new_value":"b","unlock_existing":true}]' WHERE id=$1`, batchID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listBatches(), `"can_undo":true`) {
		t.Fatalf("unlocked batch not offered undo: %s", listBatches())
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET batch_changes=$2 WHERE id=$1`, batchID, items); err != nil {
		t.Fatal(err)
	}

	// A best-practice fix batch is undone from the checks page, not from history.
	if _, err := db.Exec(ctx, `UPDATE config_changes SET fix_code='ntp_off' WHERE id=$1`, batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET status='failed' WHERE id=$1`, undoID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(listBatches(), `"can_undo":true`) {
		t.Fatalf("fix batch offered generic undo: %s", listBatches())
	}

	// Reservation history: applied add is undoable; pool change is not.
	rec, err := a.storeReservationPreview(ctx, key, deviceID, userID, reservationDBPlan(false), "d", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET status='applied', finished_at=NOW() WHERE id=$1`, rec.ID); err != nil {
		t.Fatal(err)
	}
	listRes := func() string {
		rr := httptest.NewRecorder()
		req := userRequest(http.MethodGet, "/x", "", "admin")
		req.SetPathValue("id", deviceID)
		a.listDHCPReservationChanges(rr, req)
		return rr.Body.String()
	}
	if !strings.Contains(listRes(), `"can_undo":true`) {
		t.Fatalf("reservation not undoable: %s", listRes())
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET reservation_change=jsonb_set(reservation_change,'{op}','"pool"') WHERE id=$1`, rec.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(listRes(), `"can_undo":true`) {
		t.Fatal("pool change must not be undoable")
	}
	// A later applied change on the same section supersedes the older one.
	if _, err := db.Exec(ctx, `UPDATE config_changes SET reservation_change=jsonb_set(reservation_change,'{op}','"add"') WHERE id=$1`, rec.ID); err != nil {
		t.Fatal(err)
	}
	later, err := a.storeReservationPreview(ctx, key, deviceID, userID, reservationDBPlan(false), "d", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET status='applied', finished_at=NOW() WHERE id=$1`, later.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Count(listRes(), `"can_undo":true`) != 1 {
		t.Fatalf("expected only the newest change undoable: %s", listRes())
	}
}

func TestUndoRefusedAfterChangeWasAlreadyUndone(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	key, _ := encryptionKey()
	ctx := context.Background()
	rec, err := a.storeReservationPreview(ctx, key, deviceID, userID, reservationDBPlan(false), "d", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET status='applied', finished_at=NOW() WHERE id=$1`, rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,created_by,undo_of,finished_at)
		VALUES($1,'dhcp.reservation','','','applied',$2,$3,NOW())`, deviceID, userID, rec.ID); err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	req := userRequest(http.MethodPost, "/x", `{}`, "admin")
	req.SetPathValue("id", deviceID)
	req.SetPathValue("change", fmt.Sprint(rec.ID))
	a.undoDHCPReservation(rr, req)
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "already undone") {
		t.Fatalf("code %d body %s", rr.Code, rr.Body.String())
	}
}

func TestPoolUndoRestoresOldValuesAndRefusesAfterHandEdit(t *testing.T) {
	pc := dhcpPoolChange{Section: "lan", Interface: "lan", CIDR: "192.168.2.0/24",
		Old: dhcpPoolValues{Start: 100, Limit: 150}, New: dhcpPoolValues{Start: 101, Limit: 149}}
	req, verify, why := reservationUndoRequestFor(reservationStored{Op: reservationOpPool, Section: "lan", Pool: &pc}, reservationSecret{})
	if why != "" || verify != nil {
		t.Fatalf("pool undo: why=%q", why)
	}
	if req.Op != reservationOpPool || req.Interface != "lan" || req.PoolStart != 100 || req.PoolLimit != 150 {
		t.Fatalf("undo request = %+v", req)
	}
	live := func(start, limit int) []dhcpPoolSection {
		return []dhcpPoolSection{{Section: "lan", Interface: "lan", dhcpPoolValues: dhcpPoolValues{Start: start, Limit: limit}}}
	}
	check := poolUndoVerify(pc)
	if got := check(live(101, 149)); got != "" {
		t.Fatalf("live pool equals the change, got %q", got)
	}
	if got := check(live(120, 100)); got == "" {
		t.Fatal("a hand-edited pool must refuse the undo")
	}
}
