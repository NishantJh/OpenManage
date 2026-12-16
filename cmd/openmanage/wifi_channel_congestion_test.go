package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

func TestBuildChannelCongestion(t *testing.T) {
	t.Parallel()
	readAt := time.Date(2026, 12, 16, 10, 30, 0, 0, time.UTC)
	scan := storedScan{
		Radios: []storedRadioConfig{
			{Radio: "radio0", Band: "2g", Channel: 6},
			{Radio: "radio1", Band: "5g", Channel: 36},
		},
		Survey: map[string]map[int]float64{
			"phy0-ap0": {6: 72.54},
			"phy1-ap0": {36: 50.04, 40: 12.5},
		},
		Neighbours: map[string][]autochannel.Neighbour{
			"phy0-ap0": {
				{BSSID: "aa:bb:cc:dd:ee:01", Channel: 6, Signal: -55, Width: 20},
				{BSSID: "aa:bb:cc:dd:ee:02", Channel: 11, Signal: -80, Width: 20},
			},
			"phy1-ap0": {
				{BSSID: "bb:bb:cc:dd:ee:01", Channel: 44, Signal: -45, Width: 80},
				{BSSID: "bb:bb:cc:dd:ee:02", Channel: 100, Signal: -70, Width: 40},
			},
		},
		ReadAt: readAt,
	}
	view := buildChannelCongestion(scan, "dev-1", "Living room AP")
	if view.DeviceID != "dev-1" || view.DeviceName != "Living room AP" || view.ScannedAt == nil || !view.ScannedAt.Equal(readAt) {
		t.Fatalf("device view %+v", view)
	}
	if len(view.Radios) != 2 || view.Radios[0].Band != "2g" || view.Radios[1].Band != "5g" {
		t.Fatalf("radios %+v", view.Radios)
	}
	find := func(radio channelCongestionRadio, ch int) channelCongestionBar {
		t.Helper()
		for _, b := range radio.Channels {
			if b.Channel == ch {
				return b
			}
		}
		t.Fatalf("channel %d missing from %+v", ch, radio.Channels)
		return channelCongestionBar{}
	}
	old2g := view.Radios[0]
	if old2g.Channel != 6 || !old2g.Measured || len(old2g.Channels) != 14 {
		t.Fatalf("2.4 GHz radio %+v", old2g)
	}
	if b := find(old2g, 6); b.Busy != 72.5 || !b.Measured || !b.Current || b.Neighbours != 1 {
		t.Fatalf("2.4 GHz channel 6 = %+v", b)
	}
	if b := find(old2g, 11); b.Busy != 9 || b.Measured || b.Current || b.Neighbours != 1 {
		t.Fatalf("2.4 GHz channel 11 = %+v", b)
	}
	new5g := view.Radios[1]
	if new5g.Channel != 36 || !new5g.Measured {
		t.Fatalf("5 GHz radio %+v", new5g)
	}
	if b := find(new5g, 36); b.Busy != 50 || !b.Measured || !b.Current || b.Neighbours != 1 {
		t.Fatalf("5 GHz channel 36 = %+v", b)
	}
	if b := find(new5g, 44); b.Busy != 100 || b.Measured || b.Current || b.Neighbours != 1 {
		t.Fatalf("5 GHz channel 44 = %+v", b)
	}
	if b := find(new5g, 48); b.Busy != 100 || b.Measured || b.Neighbours != 1 {
		t.Fatalf("5 GHz channel 48 = %+v", b)
	}
	if b := find(new5g, 100); b.Busy != 25 || b.Measured || b.Neighbours != 1 {
		t.Fatalf("5 GHz channel 100 = %+v", b)
	}
	if b := find(new5g, 149); b.Busy != 0 || b.Measured || b.Neighbours != 0 {
		t.Fatalf("5 GHz channel 149 = %+v", b)
	}
}

func TestInferChannelBand(t *testing.T) {
	t.Parallel()
	twoAndFive := []storedRadioConfig{{Band: "2g", Channel: 6}, {Band: "5g", Channel: 36}}
	if got := inferChannelBand([]int{1, 6, 11}, twoAndFive); got != "2g" {
		t.Fatalf("2.4 GHz channels gave %q", got)
	}
	if got := inferChannelBand([]int{36, 40, 44}, twoAndFive); got != "5g" {
		t.Fatalf("5 GHz channels gave %q", got)
	}
	twoAndSix := []storedRadioConfig{{Band: "2g", Channel: 6}, {Band: "6g", Channel: 5}}
	if got := inferChannelBand([]int{5, 9}, twoAndSix); got != "6g" {
		t.Fatalf("6 GHz low channels gave %q", got)
	}
	if got := inferChannelBand([]int{197, 201}, twoAndSix); got != "6g" {
		t.Fatalf("6 GHz high channels gave %q", got)
	}
	if got := inferChannelBand(nil, twoAndFive); got != "" {
		t.Fatalf("no channels gave %q", got)
	}
}

func TestChannelCongestionEndpointReadsStore(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, err := db.Exec(ctx, `INSERT INTO device_records(device_id,category,entity,key,fields,source,read_at)
		VALUES($1,'wifi','radio','radio0','{"band":"2g","channel":"6","section":"radio0"}','test',NOW()),
		      ($1,'wifi','radio','radio1','{"band":"5g","channel":"36","section":"radio1"}','test',NOW())`, deviceID); err != nil {
		t.Fatal(err)
	}
	a.ingestChannelScan(ctx, ingestSourcePoll, deviceID, acScanData{
		Scan:   map[string][]autochannel.Neighbour{"phy1-ap0": {{BSSID: "aa:bb:cc:dd:ee:01", Channel: 44, Signal: -50, Width: 80}}},
		Survey: map[string]map[int]float64{"phy0-ap0": {6: 20}, "phy1-ap0": {36: 55}},
	})
	w := acRequest(a, "GET", "/api/wifi/channel-congestion", "", authUser{ID: userID, Role: "readonly"}, a.channelCongestion)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var out channelCongestionView
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Devices) != 1 || out.Devices[0].DeviceID != deviceID || len(out.Devices[0].Radios) != 2 {
		t.Fatalf("response %+v", out)
	}
	if out.Devices[0].ScannedAt == nil {
		t.Fatal("stored scan time missing")
	}
	if _, err := db.Exec(ctx, `UPDATE devices SET wifi_absent=TRUE WHERE id=$1`, deviceID); err != nil {
		t.Fatal(err)
	}
	w = acRequest(a, "GET", "/api/wifi/channel-congestion", "", authUser{ID: userID, Role: "readonly"}, a.channelCongestion)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Devices) != 0 {
		t.Fatalf("wifi_absent device still listed: %+v", out.Devices)
	}
}
