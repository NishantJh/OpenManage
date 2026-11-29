package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func deleteDeviceCall(a *app, id, role, body string) *httptest.ResponseRecorder {
	req := attentionTestRequest(http.MethodDelete, "/api/devices/"+id, testUserID, role, body)
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	a.deleteDevice(rec, req)
	return rec
}

func TestDeleteDeviceGuards(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	id := ids["AP1"]
	if _, err := a.db.Exec(ctx, `INSERT INTO users(id,username,password_hash,role) VALUES($1,'admin','x','admin')`, testUserID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO device_backups(id,device_id,digest,size_bytes,file_count,ciphertext,pinned)
		VALUES(gen_random_uuid(),$1,'d',1,0,'\x00',TRUE)`, id); err != nil {
		t.Fatal(err)
	}
	exists := func() bool {
		var n int
		_ = a.db.QueryRow(ctx, `SELECT count(*) FROM devices WHERE id=$1`, id).Scan(&n)
		return n == 1
	}
	ok := `{"confirm_name":"AP1"}`
	if rec := deleteDeviceCall(a, id, "operator", ok); rec.Code != http.StatusForbidden {
		t.Fatalf("operator: %d", rec.Code)
	}
	if rec := deleteDeviceCall(a, id, "admin", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("no name: %d", rec.Code)
	}
	if rec := deleteDeviceCall(a, id, "admin", `{"confirm_name":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong name: %d", rec.Code)
	}
	if rec := deleteDeviceCall(a, id, "admin", ok); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "1 backup") {
		t.Fatalf("backups without opt-in: %d %s", rec.Code, rec.Body)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO firmware_upgrades(device_id,version,status) VALUES($1,'1','flashing')`, id); err != nil {
		t.Fatal(err)
	}
	both := `{"confirm_name":"AP1","delete_backups":true}`
	if rec := deleteDeviceCall(a, id, "admin", both); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "firmware") {
		t.Fatalf("open firmware job: %d %s", rec.Code, rec.Body)
	}
	if !exists() {
		t.Fatal("device deleted by refused requests")
	}
	if _, err := a.db.Exec(ctx, `UPDATE firmware_upgrades SET status='done' WHERE device_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	a.ipamObs.set(id, ipamObservation{})
	a.leaseNames.set(id, map[string]string{"aa:bb:cc:dd:ee:ff": "laptop"})
	a.clientPolls.mark(id, time.Now())
	if rec := deleteDeviceCall(a, id, "admin", both); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if exists() {
		t.Fatal("device still present")
	}
	if len(a.ipamObs.others("")) != 0 {
		t.Fatal("deleted device still in the address observations")
	}
	if a.leaseNames.lookup("aa:bb:cc:dd:ee:ff") != "" {
		t.Fatal("deleted device's leases still name clients")
	}
	if !a.clientPolls.due(id, time.Now(), time.Hour) {
		t.Fatal("deleted device still has a poll record")
	}
	var details string
	if err := a.db.QueryRow(ctx, `SELECT details::text FROM audit_events WHERE action='device.delete'`).Scan(&details); err != nil || !strings.Contains(details, `"backups_deleted": 1`) {
		t.Fatalf("audit: %v %s", err, details)
	}
}
