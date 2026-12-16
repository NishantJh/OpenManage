package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

// Typed reader for the stored channel-scan records (store review S13 "Left"; docs/device-data.md
// section 10.2). `scanRecords` in devicestate_probes.go writes what an auto channel read saw;
// this turns those rows back into the shapes the Wi-Fi channel congestion view works with, so
// the page reads the store instead of scanning on demand.

// storedRadioConfig is the stored band and channel of one radio from the latest snapshot.
type storedRadioConfig struct {
	Radio    string
	Band     string
	Channel  int
	Disabled bool
}

// storedScan mirrors acScanData's Scan and Survey: neighbours by interface, busy percentages
// by interface and channel. Radios are the stored radio settings; ReadAt is the newest scan
// record time.
type storedScan struct {
	Neighbours map[string][]autochannel.Neighbour
	Survey     map[string]map[int]float64
	Radios     []storedRadioConfig
	ReadAt     time.Time
}

// scanFromRecords rebuilds a scan from stored records. Pure: no database, no device. A record
// whose channel, signal or width does not parse is skipped whole, and so is one with no
// interface name; a survey keeps only its ch<N> fields that parse. It never panics on missing
// fields (they read as empty strings and fail the parse).
func scanFromRecords(recs []deviceRecord) storedScan {
	out := storedScan{
		Neighbours: map[string][]autochannel.Neighbour{}, Survey: map[string]map[int]float64{},
		Radios: []storedRadioConfig{},
	}
	for _, r := range recs {
		if r.Category != "wifi" {
			continue
		}
		switch r.Entity {
		case "radio":
			band := r.Fields["band"]
			if band != "2g" && band != "5g" && band != "6g" {
				continue
			}
			radio := r.Key
			if r.Fields["section"] != "" {
				radio = r.Fields["section"]
			}
			channel, _ := strconv.Atoi(r.Fields["channel"])
			if channel < 1 {
				channel = 0
			}
			out.Radios = append(out.Radios, storedRadioConfig{
				Radio: radio, Band: band, Channel: channel,
				Disabled: r.Fields["disabled"] == "1" || strings.EqualFold(r.Fields["disabled"], "true"),
			})
		case entityNeighbourAP:
			iface := r.Fields["iface"]
			if iface == "" {
				continue
			}
			channel, err := strconv.Atoi(r.Fields["channel"])
			if err != nil {
				continue
			}
			signal, err := strconv.ParseFloat(r.Fields["signal_dbm"], 64)
			if err != nil {
				continue
			}
			width, err := strconv.Atoi(r.Fields["width_mhz"])
			if err != nil {
				continue
			}
			out.Neighbours[iface] = append(out.Neighbours[iface], autochannel.Neighbour{
				BSSID: r.Fields["bssid"], Channel: channel, Signal: signal, Width: width, Owner: r.Fields["owner"],
			})
			if r.ReadAt.After(out.ReadAt) {
				out.ReadAt = r.ReadAt
			}
		case entityChanSurvey:
			iface := r.Fields["iface"]
			if iface == "" {
				continue
			}
			busy := map[int]float64{}
			for k, v := range r.Fields {
				if !strings.HasPrefix(k, "ch") {
					continue
				}
				n, err := strconv.Atoi(k[2:])
				if err != nil {
					continue // a junk key such as chx, not a channel number
				}
				if f, err := strconv.ParseFloat(v, 64); err == nil {
					busy[n] = f
				}
			}
			out.Survey[iface] = busy
			if r.ReadAt.After(out.ReadAt) {
				out.ReadAt = r.ReadAt
			}
		}
	}
	return out
}

// loadStoredScan reads one device's stored scan records through the one record reader. The
// transaction is read-only and rolled back; nothing is written.
func (a *app) loadStoredScan(ctx context.Context, deviceID string) (storedScan, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return storedScan{}, err
	}
	defer tx.Rollback(ctx)
	recs, err := loadDeviceRecords(ctx, tx, deviceID, func(c, e string) bool {
		return c == "wifi" && (e == "radio" || e == entityNeighbourAP || e == entityChanSurvey)
	})
	if err != nil {
		return storedScan{}, err
	}
	return scanFromRecords(recs), nil
}
