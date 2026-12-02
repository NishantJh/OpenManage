package main

import (
	"testing"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

func TestHealthDetailAndScanRecords(t *testing.T) {
	t.Parallel()
	temp := 51.5
	recs := healthDetailRecords(&healthDetail{MemTotalKB: 100, MemUsedPct: 40, Load: []float64{0.5, 0.25}, TemperatureC: &temp,
		Overlay: &healthStorage{SizeKB: 10, UsedKB: 5, UsedPercent: 50}, Services: []healthService{{Name: "dnsmasq", Running: true}}})
	if len(recs) != 1 || recs[0].Fields["load"] != "0.50 0.25" || recs[0].Fields["overlay_used_percent"] != "50" ||
		recs[0].Fields["service_dnsmasq"] != "true" || recs[0].Fields["temperature_c"] != "51.5" {
		t.Fatalf("health detail record wrong: %+v", recs)
	}
	if healthDetailRecords(nil) != nil {
		t.Fatal("nil detail must store nothing")
	}
	scan := acScanData{
		Scan:   map[string][]autochannel.Neighbour{"wlan1": {{BSSID: "aa:bb:cc:dd:ee:ff", Channel: 36, Signal: -60, Width: 80}}},
		Survey: map[string]map[int]float64{"wlan1": {36: 12.5}},
	}
	got := scanRecords(scan)
	if len(got) != 2 || got[0].Entity != entityNeighbourAP || got[0].Key != "wlan1/aa:bb:cc:dd:ee:ff" ||
		got[1].Entity != entityChanSurvey || got[1].Fields["ch36"] != "12.5" {
		t.Fatalf("scan records wrong: %+v", got)
	}
}
