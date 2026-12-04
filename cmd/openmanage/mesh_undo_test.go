package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMeshUndoStoredStateRoundTripsSealed(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()
	u := meshNodeUndo{DeviceID: deviceID, Name: "ap1", Radio: "radio1", OldChannel: "36", HadMesh: true,
		MeshSection: "m0", OldMesh: map[string]string{"key": "old-secret-key"}, STPChanged: true, STPSection: "cfg1", OldSTP: "0", HadSTP: true}
	if err := a.storeMeshUndo(ctx, userID, u); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := db.QueryRow(ctx, `SELECT state FROM mesh_apply_undo`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "old-secret-key") {
		t.Fatal("old mesh key stored in clear")
	}
	ids, err := a.undoableMeshDevices(ctx)
	if err != nil || len(ids) != 1 || ids[0] != deviceID {
		t.Fatalf("undoable %v %v", ids, err)
	}
	rows, err := a.loadMeshUndoRows(ctx, []string{deviceID})
	if err != nil || len(rows) != 1 || rows[0].Undo.OldMesh["key"] != "old-secret-key" || !rows[0].Undo.STPChanged {
		t.Fatalf("rows %+v %v", rows, err)
	}
	a.markMeshUndone(ctx, deviceID)
	if ids, _ := a.undoableMeshDevices(ctx); len(ids) != 0 {
		t.Fatalf("still undoable %v", ids)
	}
}

func TestMeshUndoRefusals(t *testing.T) {
	a := &app{}
	call := func(role, body string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		a.undoNetworkMesh(rr, userRequest(http.MethodPost, "/x", body, role))
		return rr
	}
	if rr := call("viewer", `{}`); rr.Code != http.StatusForbidden {
		t.Fatalf("viewer %d", rr.Code)
	}
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	id := "11111111-1111-1111-1111-111111111111"
	if rr := call("admin", `{"device_ids":["`+id+`"],"acknowledge_disconnect":true}`); rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "cables") {
		t.Fatalf("no cable %d %s", rr.Code, rr.Body.String())
	}
	if rr := call("admin", `{"device_ids":["`+id+`"],"cable_connected":true}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("no ack %d", rr.Code)
	}
	if rr := call("admin", `{"device_ids":[],"cable_connected":true,"acknowledge_disconnect":true}`); rr.Code != http.StatusBadRequest {
		t.Fatalf("no ids %d", rr.Code)
	}
}

func TestMeshUndoWithNothingSavedIsConflict(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	a := &app{db: db}
	rr := httptest.NewRecorder()
	a.undoNetworkMesh(rr, userRequest(http.MethodPost, "/x", `{"device_ids":["`+deviceID+`"],"cable_connected":true,"acknowledge_disconnect":true}`, "admin"))
	if rr.Code != http.StatusConflict {
		t.Fatalf("%d %s", rr.Code, rr.Body.String())
	}
}

// A setup batch (editor_batch) can be undone after a later roaming change was itself undone.
func TestSetupBatchUndoableAfterLaterChangeWasUndone(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	items := `[{"setting":"wireless.radio0.channel","label":"Channel","old_value":"1","new_value":"6"}]`
	ins := func(undoOf any, editor bool) int64 {
		var id int64
		if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,undo_of,finished_at,editor_batch)
			VALUES($1,'batch','','','applied',$2,$3,'{}',$4,NOW(),$5) RETURNING id`, deviceID, userID, items, undoOf, editor).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	canUndo := func(id int64) bool {
		var ok bool
		if err := db.QueryRow(ctx, `SELECT (`+batchUndoableSQL+`) FROM config_changes c WHERE c.id=$1`, id, practiceUndoWindow.Seconds()).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	setup := ins(nil, true)
	later := ins(nil, true)
	if canUndo(setup) {
		t.Fatal("setup batch undoable while a later change stands")
	}
	ins(later, false) // the later change is undone
	if !canUndo(setup) {
		t.Fatal("setup batch not undoable after the later change was undone")
	}
}
