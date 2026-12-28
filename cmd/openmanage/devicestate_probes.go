package main

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
)

// Device-data slice S13 (docs/device-data.md 9.2 rule 1): readers that used to answer a page and
// drop the rest now end in the store. Health detail, the service list and channel scans each get
// an exact record. All are best effort and never touch a device.

const (
	entityHealthDetail = "health detail"
	entityServices     = "services"
	entityNeighbourAP  = "neighbour AP"
	entityChanSurvey   = "channel survey"
	entityRadarEvent   = "radar event"
	entityDFSChannel   = "DFS channel"
	maxScanRecords     = 200
	maxRadarEvents     = 200
)

func healthDetailRecords(d *healthDetail) []deviceRecord {
	if d == nil {
		return nil
	}
	f := map[string]string{
		"mem_total_kb": strconv.FormatInt(d.MemTotalKB, 10), "mem_available_kb": strconv.FormatInt(d.MemAvailKB, 10),
		"mem_used_percent": strconv.Itoa(d.MemUsedPct), "cpus": strconv.Itoa(d.CPUs),
	}
	if len(d.Load) > 0 {
		parts := make([]string, len(d.Load))
		for i, v := range d.Load {
			parts[i] = strconv.FormatFloat(v, 'f', 2, 64)
		}
		f["load"] = strings.Join(parts, " ")
	}
	if d.TemperatureC != nil {
		f["temperature_c"] = strconv.FormatFloat(*d.TemperatureC, 'f', 1, 64)
	}
	if d.TemperatureLimitC != nil {
		f["temperature_limit_c"] = strconv.FormatFloat(*d.TemperatureLimitC, 'f', 1, 64)
	}
	for name, s := range map[string]*healthStorage{"overlay": d.Overlay, "tmp": d.Tmp} {
		if s != nil {
			f[name+"_size_kb"] = strconv.FormatInt(s.SizeKB, 10)
			f[name+"_used_kb"] = strconv.FormatInt(s.UsedKB, 10)
			f[name+"_used_percent"] = strconv.Itoa(s.UsedPercent)
		}
	}
	for _, s := range d.Services {
		f["service_"+s.Name] = strconv.FormatBool(s.Running)
	}
	return []deviceRecord{{Category: "device", Entity: entityHealthDetail, Key: "detail", Fields: f}}
}

// ingestHealthDetail stores the detail a health check read (memory, load, temperature, storage,
// services). A nil detail (unsupported firmware) keeps what an earlier read stored.
func (a *app) ingestHealthDetail(ctx context.Context, source, deviceID string, d *healthDetail) {
	if d == nil {
		return
	}
	a.ingestFactRecord(ctx, source, deviceID, healthDetailRecords(d)[0], false)
}

// ingestServices stores which services a device's maintenance read found running.
func (a *app) ingestServices(ctx context.Context, source, deviceID string, services map[string]bool) {
	f := map[string]string{}
	for name, up := range services {
		f[name] = strconv.FormatBool(up)
	}
	a.ingestFactRecord(ctx, source, deviceID, deviceRecord{Category: "device", Entity: entityServices, Key: "services", Fields: f}, false)
}

func scanRecords(scan acScanData) []deviceRecord {
	var out []deviceRecord
	ifaces := make([]string, 0, len(scan.Scan))
	for iface := range scan.Scan {
		ifaces = append(ifaces, iface)
	}
	sort.Strings(ifaces)
	for _, iface := range ifaces {
		for _, n := range scan.Scan[iface] {
			if len(out) >= maxScanRecords {
				return out
			}
			out = append(out, deviceRecord{Category: "wifi", Entity: entityNeighbourAP, Key: iface + "/" + n.BSSID, Fields: map[string]string{
				"bssid": n.BSSID, "iface": iface, "channel": strconv.Itoa(n.Channel), "signal_dbm": fmt.Sprintf("%.0f", n.Signal),
				"width_mhz": strconv.Itoa(n.Width), "owner": n.Owner,
			}})
		}
	}
	ifaces = ifaces[:0]
	for iface := range scan.Survey {
		ifaces = append(ifaces, iface)
	}
	sort.Strings(ifaces)
	for _, iface := range ifaces {
		f := map[string]string{"iface": iface}
		for ch, busy := range scan.Survey[iface] {
			f["ch"+strconv.Itoa(ch)] = fmt.Sprintf("%.1f", busy)
		}
		out = append(out, deviceRecord{Category: "wifi", Entity: entityChanSurvey, Key: iface, Fields: f})
	}
	return out
}

// ingestChannelScan stores the neighbour networks and busy-time survey an auto channel read saw.
func (a *app) ingestChannelScan(ctx context.Context, source, deviceID string, scan acScanData) {
	recs := scanRecords(scan)
	if len(recs) == 0 {
		return
	}
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	// Stored neighbours are dropped only when every radio was really scanned: a failed or
	// skipped scan means unknown, not "no neighbours".
	complete := len(scan.Scan) > 0 && len(scan.ScanFailed) == 0
	for _, ifaces := range scan.RadioIfaces {
		if len(ifaces) == 0 {
			continue
		}
		_, ok := scan.Scan[ifaces[0]]
		complete = complete && ok
	}
	w := recordWrite{Records: recs, Replace: func(c, e string) bool {
		return c == "wifi" && ((e == entityNeighbourAP && complete) || e == entityChanSurvey)
	}}
	if err := a.ingestRecords(ictx, source, deviceID, w); err != nil {
		logStoreFail("channel scan", deviceID)
	}
}

func logStoreFail(what, deviceID string) {
	log.Printf("a %s could not be stored for device %s", what, deviceID)
}
