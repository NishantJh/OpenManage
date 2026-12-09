package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// MJ1: the read derives groups from the store and never writes. A roaming run and a stored
// wireless backhaul link are the two sources the handoff names.
func TestMeshGroupsDeriveFromRoamingRunWithoutWriting(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	entries, err := json.Marshal([]roamingEntry{
		{DeviceID: ids["AP1"], DeviceName: "AP1", Status: "applied"},
		{DeviceID: ids["AP2"], DeviceName: "AP2", Status: "applied"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO roaming_profile_runs(kind,ssid,status,entries)
		VALUES('apply','Home Wi-Fi','applied',$1)`, entries); err != nil {
		t.Fatal(err)
	}
	list, err := a.loadMeshGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Groups) != 1 || !list.Groups[0].Derived || len(list.Groups[0].Members) != 2 {
		t.Fatalf("derived groups = %+v", list.Groups)
	}
	if list.Groups[0].Name != "Home Wi-Fi" {
		t.Fatalf("derived name = %q", list.Groups[0].Name)
	}
	if !list.CanStartNew {
		t.Fatal("three APs must allow a new group")
	}
	var stored int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM mesh_groups`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("the read wrote %d groups", stored)
	}
}

func TestMeshGroupsDeriveFromBackhaulLinkWithoutWriting(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO network_links(child_kind,child_id,parent_kind,parent_id,medium,state)
		VALUES('device',$1,'device',$2,'wifi_backhaul','inferred')`, ids["AP2"], ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	list, err := a.loadMeshGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Groups) != 1 || !list.Groups[0].Derived || len(list.Groups[0].Members) != 2 {
		t.Fatalf("derived groups = %+v", list.Groups)
	}
	var wifi *meshGroupMemberView
	for i := range list.Groups[0].Members {
		if list.Groups[0].Members[i].DeviceID == ids["AP2"] {
			wifi = &list.Groups[0].Members[i]
		}
	}
	if wifi == nil || wifi.Backhaul != "wifi" || wifi.ParentDeviceID != ids["AP1"] {
		t.Fatalf("backhaul member = %+v", wifi)
	}
	var stored int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM mesh_groups`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("the read wrote %d groups", stored)
	}
}

// MJ1: the commit writes only the group rows and one audit event, and leaves the new member
// pending until the hand-off steps run.
func TestMeshGroupCommitWritesGroupAndAudit(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('mesh-admin','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	plan, err := a.meshGroupPlanFor(ctx, meshGroupPlanRequest{DeviceID: ids["AP1"], Mode: "new",
		PartnerDeviceID: ids["AP2"], Backhaul: "wired", Name: "Home Wi-Fi"})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Ready {
		t.Fatalf("plan blocked: %+v", plan)
	}
	out, err := a.saveMeshGroup(ctx, userID, plan)
	if err != nil {
		t.Fatal(err)
	}
	if out.GroupID == 0 || len(out.Members) != 2 || !out.Pending {
		t.Fatalf("commit = %+v", out)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM mesh_groups`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("groups = %d (%v)", n, err)
	}
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM mesh_group_members WHERE group_id=$1`, out.GroupID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("members = %d (%v)", n, err)
	}
	var details []byte
	if err := a.db.QueryRow(ctx, `SELECT details FROM audit_events WHERE action='mesh_group.change'
		ORDER BY id DESC LIMIT 1`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(details), "Home Wi-Fi") {
		t.Fatalf("audit details = %s", details)
	}
	for _, word := range []string{"passphrase", "secret", "private_key"} {
		if strings.Contains(strings.ToLower(string(details)), word) {
			t.Fatalf("audit details contain %q: %s", word, details)
		}
	}
}

func TestMeshMemberPromotedWhenLinkRead(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('mesh-admin2','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	plan, err := a.meshGroupPlanFor(ctx, meshGroupPlanRequest{DeviceID: ids["AP1"], Mode: "new",
		PartnerDeviceID: ids["AP2"], Backhaul: "wired", Name: "Home Wi-Fi"})
	if err != nil || !plan.Ready {
		t.Fatalf("plan = %+v (%v)", plan, err)
	}
	if _, err := a.saveMeshGroup(ctx, userID, plan); err != nil {
		t.Fatal(err)
	}
	// The wizard's wireless join leaves a pending Wi-Fi member; set that state directly.
	if _, err := a.db.Exec(ctx, `UPDATE mesh_group_members SET backhaul='wifi' WHERE device_id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	status := func() string {
		var s string
		if err := a.db.QueryRow(ctx, `SELECT status FROM mesh_group_members WHERE device_id=$1`, ids["AP1"]).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	a.promoteMeshMember(ctx, ids["AP1"], false, false)
	if status() != "pending" {
		t.Fatal("no link read must keep the member pending")
	}
	a.promoteMeshMember(ctx, ids["AP1"], false, true) // wired uplink does not prove a Wi-Fi link
	if status() != "pending" {
		t.Fatal("a wired uplink must not promote a Wi-Fi member")
	}
	a.promoteMeshMember(ctx, ids["AP1"], true, false)
	if status() != "ready" {
		t.Fatal("a mesh peer must promote the member")
	}
}

func TestDeleteMeshGroupRemovesRowsAndAudits(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('mesh-admin3','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	plan, err := a.meshGroupPlanFor(ctx, meshGroupPlanRequest{DeviceID: ids["AP1"], Mode: "new",
		PartnerDeviceID: ids["AP2"], Backhaul: "wired", Name: "Home Wi-Fi"})
	if err != nil || !plan.Ready {
		t.Fatalf("plan = %+v (%v)", plan, err)
	}
	out, err := a.saveMeshGroup(ctx, userID, plan)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("DELETE", "/api/network/mesh-groups/stored:"+strconv.FormatInt(out.GroupID, 10), nil)
	req.SetPathValue("group", "stored:"+strconv.FormatInt(out.GroupID, 10))
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
	rec := httptest.NewRecorder()
	a.deleteMeshGroup(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var n int
	_ = a.db.QueryRow(ctx, `SELECT COUNT(*) FROM mesh_groups`).Scan(&n)
	if n != 0 {
		t.Fatalf("groups left = %d", n)
	}
	_ = a.db.QueryRow(ctx, `SELECT COUNT(*) FROM mesh_group_members`).Scan(&n)
	if n != 0 {
		t.Fatalf("members left = %d", n)
	}
	_ = a.db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_events WHERE action='mesh_group.delete'`).Scan(&n)
	if n != 1 {
		t.Fatalf("audit = %d", n)
	}
}

// A router with a stored Wi-Fi radio is a mesh node; one without is not.
func TestMeshNodesIncludeRouterOnlyWithRadio(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	var withRadio, noRadio string
	for i, p := range []*string{&withRadio, &noRadio} {
		if err := a.db.QueryRow(ctx, `INSERT INTO devices(name,address,role) VALUES($1,$2,'router') RETURNING id::text`,
			"R"+strconv.Itoa(i), "10.9.9."+strconv.Itoa(i+1)).Scan(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
		VALUES($1,'wifi','radio','radio0','{}'::jsonb,'test',NOW())`, withRadio); err != nil {
		t.Fatal(err)
	}
	nodes, err := a.meshNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var gotWith, gotNo bool
	for _, n := range nodes {
		gotWith = gotWith || n.DeviceID == withRadio
		gotNo = gotNo || n.DeviceID == noRadio
	}
	if !gotWith || gotNo {
		t.Fatalf("router with radio listed=%v, without radio listed=%v", gotWith, gotNo)
	}
	if got := a.withoutRouters(ctx, []string{withRadio, noRadio}); len(got) != 1 || got[0] != withRadio {
		t.Fatalf("withoutRouters = %v", got)
	}
}
