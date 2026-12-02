package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// India DFS (docs/dfs-india.md IN3): a DFS apply returns 202 at once and finishes on a
// detached context, so a closed browser tab does not abort it or leave a half applied change.
func TestDFSApplyReturns202AndFinishesDetached(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('dfs-admin','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	// A closed port fails the SSH read at once; the test is about the HTTP return and the
	// detached finish, not about a real device.
	if _, err := a.db.Exec(ctx, `UPDATE devices SET address='127.0.0.1' WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	items := []configBatchItem{{Setting: "wireless.radio1.channel", OldValue: "36", NewValue: "100"}}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	var changeID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,batch_changes,base_versions,disruption_acknowledged)
		VALUES($1,'wireless.radio1.channel','36','100','previewed',$2,'{}',true) RETURNING id`, ids["AP1"], raw).Scan(&changeID); err != nil {
		t.Fatal(err)
	}
	reqCtx, cancel := context.WithCancel(ctx)
	start := time.Now()
	batch, status, msg := a.executeConfigChangeBatchAsyncFor(reqCtx, ids["AP1"], changeID, userID, true)
	if status != http.StatusAccepted {
		t.Fatalf("status = %d %q, want 202", status, msg)
	}
	if batch.Status != "applying" {
		t.Fatalf("returned batch status = %q, want applying", batch.Status)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("the HTTP call waited %v for the radar check", elapsed)
	}
	// The browser goes away while the device is still being read.
	cancel()
	deadline := time.Now().Add(30 * time.Second)
	for {
		var st string
		if err := a.db.QueryRow(ctx, `SELECT status FROM config_changes WHERE id=$1`, changeID).Scan(&st); err != nil {
			t.Fatal(err)
		}
		if st != "applying" {
			if st != "failed" && st != "rolled_back" {
				t.Fatalf("final status = %q, want failed or rolled_back", st)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the detached apply never recorded a final state")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A non-DFS batch keeps the synchronous path: the caller gets the final record, not 202.
func TestNonDFSApplyStaysSynchronous(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('sync-admin','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE devices SET address='127.0.0.1' WHERE id=$1`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	items := []configBatchItem{{Setting: "wireless.radio1.channel", OldValue: "36", NewValue: "40"}}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	var changeID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,batch_changes,base_versions,disruption_acknowledged)
		VALUES($1,'wireless.radio1.channel','36','40','previewed',$2,'{}',true) RETURNING id`, ids["AP1"], raw).Scan(&changeID); err != nil {
		t.Fatal(err)
	}
	batch, status, msg := a.executeConfigChangeBatchAsyncFor(ctx, ids["AP1"], changeID, userID, true)
	if status != 0 {
		t.Fatalf("status = %d %q, want a synchronous outcome", status, msg)
	}
	if batch.Status == "applying" {
		t.Fatal("a non-DFS batch returned before it finished")
	}
}

// A panic in the detached apply marks the row failed, writes an audit row, and the shutdown
// wait group is released.
func TestDFSDetachedApplyPanicMarksFailed(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES('dfs-panic','x','admin') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	items := []configBatchItem{{Setting: "wireless.radio1.channel", OldValue: "36", NewValue: "100"}}
	raw, _ := json.Marshal(items)
	var changeID int64
	if err := a.db.QueryRow(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,batch_changes,base_versions,disruption_acknowledged)
		VALUES($1,'wireless.radio1.channel','36','100','previewed',$2,'{}',true) RETURNING id`, ids["AP1"], raw).Scan(&changeID); err != nil {
		t.Fatal(err)
	}
	detachedApplyHook = func(configChangeBatch) { panic("test panic") }
	t.Cleanup(func() { detachedApplyHook = nil })
	if _, status, msg := a.executeConfigChangeBatchAsyncFor(ctx, ids["AP1"], changeID, userID, true); status != http.StatusAccepted {
		t.Fatalf("status = %d %q, want 202", status, msg)
	}
	a.applyWG.Wait()
	var st string
	if err := a.db.QueryRow(ctx, `SELECT status FROM config_changes WHERE id=$1`, changeID).Scan(&st); err != nil {
		t.Fatal(err)
	}
	if st != "failed" {
		t.Fatalf("status after panic = %q, want failed", st)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='device.config_batch.failed' AND resource_id=$1`, ids["AP1"]).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("audit rows = %d, want 1", n)
	}
}
