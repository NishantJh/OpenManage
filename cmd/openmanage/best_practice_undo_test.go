package main

import (
	"context"
	"testing"
)

func TestUndoInputsRestoresOldValues(t *testing.T) {
	cfg := uciConfig{"system.ntp": "timeserver", "system.ntp.enabled": "1"}
	fix := []configBatchItem{{Setting: "system.ntp.enabled", OldValue: "0", NewValue: "1"}}
	in, disruptive, why := undoInputsWithSections(cfg, nil, fix)
	if why != "" || disruptive || len(in) != 1 || in[0].Value != "0" || in[0].Remove {
		t.Fatalf("got %+v %v %q", in, disruptive, why)
	}
}

func TestUndoInputsRefusesWhenChangedSince(t *testing.T) {
	cfg := uciConfig{"system.ntp": "timeserver", "system.ntp.enabled": "0"}
	fix := []configBatchItem{{Setting: "system.ntp.enabled", OldValue: "0", NewValue: "1"}}
	if _, _, why := undoInputsWithSections(cfg, nil, fix); why == "" {
		t.Fatal("expected refusal when the live value is not the fixed value")
	}
}

func TestUndoInputsRemovesUnsetOption(t *testing.T) {
	cfg := uciConfig{"system.ntp": "timeserver", "system.ntp.enabled": "1"}
	fix := []configBatchItem{{Setting: "system.ntp.enabled", OldValue: "", NewValue: "1"}}
	in, _, why := undoInputsWithSections(cfg, nil, fix)
	if why != "" || len(in) != 1 || !in[0].Remove {
		t.Fatalf("got %+v %q", in, why)
	}
}

func TestUndoInputsRemovesFixOptionsThatWereUnset(t *testing.T) {
	cases := map[string]uciConfig{
		"dhcp.lan.ignore":        {"dhcp.lan": "dhcp", "dhcp.lan.ignore": "1"},
		"wireless.w0.ieee80211w": {"wireless.w0": "wifi-iface", "wireless.w0.mode": "ap", "wireless.w0.ieee80211w": "1"},
		"wireless.w0.disabled":   {"wireless.w0": "wifi-iface", "wireless.w0.mode": "mesh", "wireless.w0.disabled": "1"},
	}
	for key, cfg := range cases {
		in, _, why := undoInputsWithSections(cfg, nil, []configBatchItem{{Setting: key, OldValue: "", NewValue: "1"}})
		if why != "" || len(in) != 1 || !in[0].Remove {
			t.Errorf("%s: got %+v %q", key, in, why)
		}
	}
}

func TestUndoInputsMissingSettingAndUnknownField(t *testing.T) {
	if _, _, why := undoInputsWithSections(uciConfig{}, nil, []configBatchItem{{Setting: "system.ntp.enabled", OldValue: "0", NewValue: "1"}}); why == "" {
		t.Fatal("expected refusal when the section is gone")
	}
	if _, _, why := undoInputsWithSections(uciConfig{}, nil, []configBatchItem{{Setting: "nope.x.y", NewValue: "1"}}); why == "" {
		t.Fatal("expected refusal for unknown setting")
	}
}

func TestLoadAppliedFixesHidesUndoneAndUndoRows(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	ctx := context.Background()
	items := `[{"setting":"system.ntp.enabled","label":"NTP enabled","old_value":"0","new_value":"1"}]`
	var fixID, undoID int64
	if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,fix_code,finished_at)
		VALUES($1,'batch','','','applied',$2,$3,'{}','ntp_off',NOW()) RETURNING id`, deviceID, userID, items).Scan(&fixID); err != nil {
		t.Fatal(err)
	}
	fixes, err := a.loadAppliedFixes(ctx)
	if err != nil || len(fixes) != 1 || fixes[0].ChangeID != fixID || fixes[0].Changes[0].OldValue != "0" {
		t.Fatalf("fixes = %+v %v", fixes, err)
	}
	// A failed or rolled-back undo does not hide the fix; an applied one does.
	if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,fix_code,undo_of,finished_at)
		VALUES($1,'batch','','','rolled_back',$2,$3,'{}','ntp_off',$4,NOW()) RETURNING id`, deviceID, userID, items, fixID).Scan(&undoID); err != nil {
		t.Fatal(err)
	}
	if fixes, _ = a.loadAppliedFixes(ctx); len(fixes) != 1 {
		t.Fatalf("rolled-back undo hid the fix: %+v", fixes)
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET status='applied' WHERE id=$1`, undoID); err != nil {
		t.Fatal(err)
	}
	if fixes, _ = a.loadAppliedFixes(ctx); len(fixes) != 0 {
		t.Fatalf("undone fix still listed: %+v", fixes)
	}
	// A newer fix that was undone must not let the older fix reappear.
	var newerID int64
	if err := db.QueryRow(ctx, `INSERT INTO config_changes (device_id,setting,old_value,new_value,status,created_by,batch_changes,base_versions,fix_code,finished_at)
		VALUES($1,'batch','','','applied',$2,$3,'{}','ntp_off',NOW()+interval '1 minute') RETURNING id`, deviceID, userID, items).Scan(&newerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE config_changes SET undo_of=$2 WHERE id=$1`, undoID, newerID); err != nil {
		t.Fatal(err)
	}
	if fixes, _ = a.loadAppliedFixes(ctx); len(fixes) != 0 {
		t.Fatalf("older fix reappeared: %+v", fixes)
	}
}
