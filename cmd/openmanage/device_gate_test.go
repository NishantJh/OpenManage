package main

import (
	"context"
	"strings"
	"testing"
)

// Every job type that can run on a device must make the gate answer "busy", so a start of
// any other job type gets a 409 (B1). Each case starts from an idle device.
func TestDeviceGateSeesEveryJobType(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	dev, other := ids["AP1"], ids["AP2"]
	cases := []struct {
		name, insert, want string
	}{
		{"restore", `WITH b AS (INSERT INTO device_backups(id,device_id,digest,size_bytes,file_count,board_name,target,release,hardware_id,hostkey_fingerprint,key_version,ciphertext)
			VALUES(gen_random_uuid(),$1,'d',1,1,'b','t','24.10.4','','fp',1,'\x00') RETURNING id)
			INSERT INTO device_restores(device_id,backup_id,status,step,release_mismatch_accepted) SELECT $1,id,'running','uploading',false FROM b`, "restore"},
		{"firmware", `INSERT INTO firmware_upgrades(device_id,version,status) VALUES($1,'25.12.2','flashing')`, "firmware"},
		{"package install", `INSERT INTO package_removals(device_id,name) VALUES($1,'x')`, "package"},
		{"package batch", `INSERT INTO package_reinstall_batches(device_id,source_ids) VALUES($1,'[1]')`, "package"},
		{"passphrase change", `INSERT INTO wifi_secret_changes(device_id,section,ssid,options,generated,status) VALUES($1,'default_radio0','Home',ARRAY['key']::text[],false,'applying')`, "Wi-Fi"},
		{"config change", `INSERT INTO config_changes(device_id,setting,old_value,new_value,status) VALUES($1,'s','a','b','applying')`, "configuration"},
		{"router VLAN", `INSERT INTO vlan_path_tests(vlan_id,router_device_id,ap_device_id,router_name,ap_name,status,expires_at,started_at)
			VALUES(20,$1,$2,'R','A','running',NOW()+INTERVAL '10 minutes',NOW())`, "tagged-path"},
		{"template copy", `INSERT INTO template_runs(source_id,target_id,status) VALUES($1,$1,'applying')`, "template"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tx, err := a.db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if msg, err := deviceBusy(ctx, tx, dev); err != nil || msg != "" {
				t.Fatalf("idle device busy: %q %v", msg, err)
			}
			args := []any{dev}
			if strings.Contains(c.insert, "$2") {
				args = append(args, other)
			}
			if _, err := tx.Exec(ctx, c.insert, args...); err != nil {
				t.Fatal(err)
			}
			msg, err := deviceBusy(ctx, tx, dev)
			if err != nil || !strings.Contains(msg, c.want) {
				t.Fatalf("busy message %q (%v), want it to mention %q", msg, err, c.want)
			}
			if msg, err := claimDevice(ctx, tx, dev, nil); err != nil || msg == "" {
				t.Fatalf("claimDevice: %q %v", msg, err)
			}
		})
	}
}

// A package-batch step and a firmware flash skip only their own kind.
func TestDeviceGateSkipsOwnKind(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO package_reinstall_batches(device_id,source_ids) VALUES($1,'[1]')`, ids["AP1"]); err != nil {
		t.Fatal(err)
	}
	if msg, _ := deviceBusy(ctx, tx, ids["AP1"], busyPackageBatch); msg != "" {
		t.Fatalf("a batch's own step must not be blocked by the batch: %q", msg)
	}
	if msg, _ := deviceBusy(ctx, tx, ids["AP1"], busyUpgrade); msg == "" {
		t.Fatal("skipping another kind must not hide the batch")
	}
}

// Settings safety L0a: "busy" and "stale" are judged from the claim time with one age limit.
func TestStuckApplyingRowsStopBlockingAfterFiveMinutes(t *testing.T) {
	t.Parallel()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	dev := ids["AP1"]
	busy := func() string {
		t.Helper()
		tx, err := a.db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		msg, err := deviceBusy(ctx, tx, dev)
		if err != nil {
			t.Fatal(err)
		}
		return msg
	}
	for _, c := range []struct{ table, insert string }{
		{"config_changes", `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,created_at,applied_at)
			VALUES($1,'s','a','b','applying',NOW()-INTERVAL '20 minutes',NOW()-make_interval(mins => $2))`},
		{"wifi_secret_changes", `INSERT INTO wifi_secret_changes(device_id,section,ssid,options,generated,status,created_at,applied_at)
			VALUES($1,'default_radio0','Home',ARRAY['key']::text[],false,'applying',NOW()-INTERVAL '20 minutes',NOW()-make_interval(mins => $2))`},
	} {
		for minutes, wantBusy := range map[int]bool{1: true, 6: false} {
			if _, err := a.db.Exec(ctx, c.insert, dev, minutes); err != nil {
				t.Fatal(err)
			}
			if got := busy() != ""; got != wantBusy {
				t.Errorf("%s claimed %d min ago: busy=%v, want %v", c.table, minutes, got, wantBusy)
			}
			if _, err := a.db.Exec(ctx, `DELETE FROM `+c.table+` WHERE device_id=$1`, dev); err != nil {
				t.Fatal(err)
			}
		}
	}
	// An old row with no claim time falls back to its preview time.
	if _, err := a.db.Exec(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,created_at) VALUES($1,'s','a','b','applying',NOW()-INTERVAL '6 minutes')`, dev); err != nil {
		t.Fatal(err)
	}
	if busy() != "" {
		t.Error("an old applying row with no claim time still blocks the device")
	}
	if _, err := a.db.Exec(ctx, `DELETE FROM config_changes WHERE device_id=$1`, dev); err != nil {
		t.Fatal(err)
	}

	// A change claimed from a nine-minute-old preview is not swept by a second claim.
	var first, second int64
	for _, id := range []*int64{&first, &second} {
		if err := a.db.QueryRow(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,created_at,batch_changes,base_versions)
			VALUES($1,'batch','','','previewed',NOW()-INTERVAL '9 minutes','[{"setting":"system.hostname","old_value":"a","new_value":"b"}]'::jsonb,'{"system":"v1"}'::jsonb) RETURNING id`, dev).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	var userID string
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('claimer','x','admin') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, _, status, msg := a.claimConfigChangeBatch(ctx, dev, first, userID); status != 0 {
		t.Fatalf("first claim: %d %s", status, msg)
	}
	if _, _, status, _ := a.claimConfigChangeBatch(ctx, dev, second, userID); status != 409 {
		t.Fatalf("second claim: status %d, want 409", status)
	}
	var st string
	var claimed bool
	if err := a.db.QueryRow(ctx, `SELECT status, applied_at IS NOT NULL FROM config_changes WHERE id=$1`, first).Scan(&st, &claimed); err != nil {
		t.Fatal(err)
	}
	if st != "applying" || !claimed {
		t.Errorf("first change: status=%s claim time set=%v, want applying with a claim time", st, claimed)
	}

	// A restart ends every applying row and wipes the sealed passphrases.
	if _, err := a.db.Exec(ctx, `INSERT INTO wifi_secret_changes(device_id,section,ssid,options,generated,status,applied_at,new_ciphertext,old_ciphertext)
		VALUES($1,'default_radio0','Home',ARRAY['key']::text[],false,'applying',NOW(),'\x01','\x02')`, ids["AP2"]); err != nil {
		t.Fatal(err)
	}
	a.recoverInterruptedRuns(ctx)
	var left, sealed int
	_ = a.db.QueryRow(ctx, `SELECT (SELECT count(*) FROM config_changes WHERE status='applying') + (SELECT count(*) FROM wifi_secret_changes WHERE status='applying')`).Scan(&left)
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_secret_changes WHERE new_ciphertext IS NOT NULL OR old_ciphertext IS NOT NULL`).Scan(&sealed)
	if left != 0 || sealed != 0 {
		t.Errorf("after recovery: applying rows=%d, sealed passphrases=%d", left, sealed)
	}
	if busy() != "" {
		t.Error("device still busy after recovery")
	}
}
