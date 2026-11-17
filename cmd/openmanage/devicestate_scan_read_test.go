package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

func TestScanRecordsRoundTrip(t *testing.T) {
	scan := acScanData{
		Scan:   map[string][]autochannel.Neighbour{"wlan1": {{BSSID: "aa:bb:cc:dd:ee:ff", Channel: 36, Signal: -60, Width: 80}}},
		Survey: map[string]map[int]float64{"wlan1": {36: 12.5}},
	}
	t.Run("scanRecords then scanFromRecords gives back an equal scan", func(t *testing.T) {
		got := scanFromRecords(scanRecords(scan))
		if !reflect.DeepEqual(got.Neighbours, scan.Scan) {
			t.Fatalf("neighbours = %+v, want %+v", got.Neighbours, scan.Scan)
		}
		if !reflect.DeepEqual(got.Survey, scan.Survey) {
			t.Fatalf("survey = %+v, want %+v", got.Survey, scan.Survey)
		}
	})
	t.Run("two interfaces keep their data apart", func(t *testing.T) {
		scan := acScanData{
			Scan: map[string][]autochannel.Neighbour{
				"wlan0": {{BSSID: "aa:aa:aa:aa:aa:aa", Channel: 1, Signal: -55, Width: 20, Owner: "hall-ap:radio0"}},
				"wlan1": {{BSSID: "bb:bb:bb:bb:bb:bb", Channel: 36, Signal: -72, Width: 80}},
			},
			Survey: map[string]map[int]float64{"wlan0": {1: 0}, "wlan1": {36: 90.5, 40: 3.5}},
		}
		got := scanFromRecords(scanRecords(scan))
		if !reflect.DeepEqual(got.Neighbours, scan.Scan) || !reflect.DeepEqual(got.Survey, scan.Survey) {
			t.Fatalf("round trip changed the scan: %+v %+v", got.Neighbours, got.Survey)
		}
	})
}

func TestScanFromRecordsSkipsBadRecords(t *testing.T) {
	t.Run("a record whose numbers do not parse is skipped", func(t *testing.T) {
		base := scanRecords(acScanData{
			Scan: map[string][]autochannel.Neighbour{
				"wlan1": {
					{BSSID: "aa:bb:cc:dd:ee:01", Channel: 36, Signal: -60, Width: 80},
					{BSSID: "aa:bb:cc:dd:ee:02", Channel: 40, Signal: -65, Width: 80},
					{BSSID: "aa:bb:cc:dd:ee:03", Channel: 44, Signal: -70, Width: 80},
				},
			},
			Survey: map[string]map[int]float64{"wlan1": {36: 12.5}},
		})
		base[0].Fields["channel"] = "not-a-number"
		base[1].Fields["signal_dbm"] = "not-a-number"
		base[2].Fields["width_mhz"] = "not-a-number"
		got := scanFromRecords(base)
		if len(got.Neighbours) != 0 {
			t.Fatalf("bad numbers still gave neighbours: %+v", got.Neighbours)
		}
		if len(got.Survey) != 1 || len(got.Survey["wlan1"]) != 1 || got.Survey["wlan1"][36] != 12.5 {
			t.Fatalf("the untouched survey record was changed: %+v", got.Survey)
		}
	})
	t.Run("non-wifi records are ignored", func(t *testing.T) {
		got := scanFromRecords([]deviceRecord{{Category: "device", Entity: entityDevice, Key: "device", Fields: map[string]string{"model": "AX23"}}})
		if len(got.Neighbours) != 0 || len(got.Survey) != 0 {
			t.Fatalf("non-wifi record produced scan data: %+v", got)
		}
	})
	t.Run("a record with an empty interface is skipped", func(t *testing.T) {
		recs := scanRecords(acScanData{Survey: map[string]map[int]float64{"wlan1": {36: 12.5}}})
		recs[0].Fields["iface"] = ""
		got := scanFromRecords(recs)
		if len(got.Survey) != 0 {
			t.Fatalf("empty iface still gave a survey: %+v", got.Survey)
		}
	})
	t.Run("missing fields do not panic", func(t *testing.T) {
		got := scanFromRecords([]deviceRecord{
			{Category: "wifi", Entity: entityNeighbourAP, Key: "wlan1/aa:bb:cc:dd:ee:ff", Fields: nil},
			{Category: "wifi", Entity: entityChanSurvey, Key: "wlan1", Fields: nil},
			{Category: "wifi", Entity: "radio", Key: "radio0", Fields: map[string]string{"band": "5g"}},
		})
		if len(got.Neighbours) != 0 || len(got.Survey) != 0 {
			t.Fatalf("records with no fields produced data: %+v %+v", got.Neighbours, got.Survey)
		}
	})
	t.Run("a survey with a junk key keeps only the channel", func(t *testing.T) {
		got := scanFromRecords([]deviceRecord{{Category: "wifi", Entity: entityChanSurvey, Key: "wlan1",
			Fields: map[string]string{"iface": "wlan1", "ch36": "12.5", "chx": "not a number", "note": "noise"}}})
		if !reflect.DeepEqual(got.Survey, map[string]map[int]float64{"wlan1": {36: 12.5}}) {
			t.Fatalf("survey = %+v, want only channel 36 at 12.5", got.Survey)
		}
	})
	t.Run("empty input gives empty non-nil maps", func(t *testing.T) {
		got := scanFromRecords(nil)
		if got.Neighbours == nil || got.Survey == nil || len(got.Neighbours) != 0 || len(got.Survey) != 0 {
			t.Fatalf("empty input gave %+v, want empty non-nil maps", got)
		}
	})
}

// TestLoadStoredScanRoundTrip stores a scan the way the poll does and reads it back through
// the typed reader. Needs OPENMANAGE_TEST_DATABASE_URL; skips otherwise.
func TestLoadStoredScanRoundTrip(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, _ := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	scan := acScanData{
		Scan: map[string][]autochannel.Neighbour{
			"wlan0": {{BSSID: "aa:aa:aa:aa:aa:aa", Channel: 1, Signal: -55, Width: 20, Owner: "hall-ap:radio0"}},
			"wlan1": {{BSSID: "bb:bb:bb:bb:bb:bb", Channel: 36, Signal: -72, Width: 80}},
		},
		Survey: map[string]map[int]float64{"wlan1": {36: 90.5, 40: 3.5}},
	}
	a.ingestChannelScan(ctx, ingestSourcePoll, deviceID, scan)
	got, err := a.loadStoredScan(ctx, deviceID)
	if err != nil {
		t.Fatalf("loadStoredScan failed: %v", err)
	}
	if !reflect.DeepEqual(got.Neighbours, scan.Scan) || !reflect.DeepEqual(got.Survey, scan.Survey) {
		t.Fatalf("store round trip changed the scan: neighbours %+v survey %+v", got.Neighbours, got.Survey)
	}
	fresh, err := a.loadStoredScan(ctx, "99999999-9999-9999-9999-999999999999")
	if err != nil {
		t.Fatalf("loadStoredScan for a device with no scan failed: %v", err)
	}
	if fresh.Neighbours == nil || fresh.Survey == nil || len(fresh.Neighbours) != 0 || len(fresh.Survey) != 0 {
		t.Fatalf("a device with no scan gave %+v, want empty non-nil maps", fresh)
	}
}
