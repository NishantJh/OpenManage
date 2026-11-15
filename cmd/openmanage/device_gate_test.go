package main

import (
	"context"
	"strings"
	"testing"
)

// Every job type that can run on a device must make the gate answer "busy", so a start of
// any other job type gets a 409 (B1). Each case starts from an idle device.
func TestDeviceGateSeesEveryJobType(t *testing.T) {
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
