package main

import (
	"context"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

// Channel congestion (Wi-Fi > Channels and the Air around you card). The view is built from the
// stored channel surveys and neighbour scans only: it never contacts a device. Measured busy
// time is shown where the driver reported it; other bars are estimated from the neighbour
// signals with the same interference weight the auto channel planner uses.

type channelCongestionBar struct {
	Channel    int     `json:"channel"`
	Busy       float64 `json:"busy"`
	Measured   bool    `json:"measured"`
	Neighbours int     `json:"neighbours,omitempty"`
	Current    bool    `json:"current,omitempty"`
}

type channelCongestionRadio struct {
	Band     string                 `json:"band"`
	Channel  int                    `json:"channel,omitempty"`
	Measured bool                   `json:"measured"`
	Channels []channelCongestionBar `json:"channels"`
}

type channelCongestionDevice struct {
	DeviceID   string                   `json:"device_id"`
	DeviceName string                   `json:"device_name"`
	ScannedAt  *time.Time               `json:"scanned_at,omitempty"`
	Radios     []channelCongestionRadio `json:"radios"`
}

type channelCongestionView struct {
	Devices []channelCongestionDevice `json:"devices"`
}

var channelBandOrder = []string{"2g", "5g", "6g"}

var channelBandChannels = map[string][]int{
	"2g": {1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14},
	"5g": {36, 40, 44, 48, 52, 56, 60, 64, 100, 104, 108, 112, 116, 120, 124, 128, 132, 136, 140, 144, 149, 153, 157, 161, 165, 169, 173, 177},
	"6g": sixGHzChannels(),
}

func sixGHzChannels() []int {
	out := make([]int, 0, 59)
	for ch := 1; ch <= 233; ch += 4 {
		out = append(out, ch)
	}
	return out
}

// inferChannelBand places one scanned interface on a band. OpenWrt's stored scan records hold
// the interface name and channels but not the radio name, so the band comes from the channels
// and the device's stored radio bands/configured channels. 5 GHz 20 MHz channels are 0 mod 4,
// 6 GHz channels are 1 mod 4; low channels 1-14 are 2.4 GHz unless a configured 6 GHz channel
// matches them.
func inferChannelBand(channels []int, radios []storedRadioConfig) string {
	if len(channels) == 0 {
		return ""
	}
	observed := map[int]bool{}
	var have2, have5, have6 bool
	for _, ch := range channels {
		if ch < 1 || ch > 233 {
			continue
		}
		observed[ch] = true
		switch {
		case ch <= 14:
			have2 = true
		case ch > 177:
			have6 = true
		case ch%4 == 0:
			have5 = true
		default:
			have6 = true
		}
	}
	configured := map[string]bool{}
	for _, r := range radios {
		if r.Band == "2g" || r.Band == "5g" || r.Band == "6g" {
			configured[r.Band] = true
		}
	}
	if len(configured) == 1 {
		for b := range configured {
			return b
		}
	}
	// A radio's configured channel is the strongest hint when both bands are present.
	matches := map[string]int{}
	for _, r := range radios {
		if r.Band == "" || r.Disabled || r.Channel <= 0 || !observed[r.Channel] {
			continue
		}
		matches[r.Band]++
	}
	bestBand, bestN := "", 0
	for _, b := range channelBandOrder {
		if n := matches[b]; n > bestN {
			bestBand, bestN = b, n
		} else if n > 0 && n == bestN {
			bestBand = ""
		}
	}
	if bestBand != "" {
		return bestBand
	}
	switch {
	case have2 && !have5 && !have6:
		return "2g"
	case have5 && !have2 && !have6:
		return "5g"
	case have6 && !have2 && !have5:
		return "6g"
	}
	if have5 && configured["5g"] && !configured["6g"] {
		return "5g"
	}
	if have6 && configured["6g"] && !configured["5g"] {
		return "6g"
	}
	if have2 && configured["2g"] && !configured["6g"] {
		return "2g"
	}
	if have5 {
		return "5g"
	}
	if have6 {
		return "6g"
	}
	if have2 {
		return "2g"
	}
	return ""
}

// neighbourCovers reports whether neighbour n uses any part of the 20 MHz channel ch.
func neighbourCovers(band string, ch int, n autochannel.Neighbour) bool {
	if ch < 1 || n.Channel < 1 {
		return false
	}
	width := n.Width
	if width <= 0 {
		width = 20
	}
	if band == "2g" {
		// 2.4 GHz channels are 5 MHz apart; count when the channels overlap within the width.
		diff := ch - n.Channel
		if diff < 0 {
			diff = -diff
		}
		return float64(diff)*5 < float64(width+20)/2
	}
	cov := autochannel.Covered(band, n.Channel, width)
	if cov == nil {
		return ch == n.Channel
	}
	for _, c := range cov {
		if c == ch {
			return true
		}
	}
	return false
}

func clampBusy(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		v = 100
	}
	return math.Round(v*10) / 10
}

func neighbourImpact(band string, ch int, neighbours []autochannel.Neighbour) (count int, score float64) {
	for _, n := range neighbours {
		if neighbourCovers(band, ch, n) {
			count++
			score += autochannel.SignalWeight(n.Signal)
		}
	}
	return count, score
}

func currentChannels(band string, radios []storedRadioConfig) map[int]bool {
	out := map[int]bool{}
	for _, r := range radios {
		if r.Band == band && !r.Disabled && r.Channel > 0 {
			out[r.Channel] = true
		}
	}
	return out
}

// buildChannelCongestion turns one device's stored scan into per-band channel bars.
func buildChannelCongestion(scan storedScan, deviceID, deviceName string) channelCongestionDevice {
	view := channelCongestionDevice{
		DeviceID: deviceID, DeviceName: deviceName,
		Radios: []channelCongestionRadio{},
	}
	if !scan.ReadAt.IsZero() {
		at := scan.ReadAt.UTC()
		view.ScannedAt = &at
	}
	type bandScan struct {
		survey map[int]float64
	}
	byBand := map[string]*bandScan{}
	ifaceSet := map[string]bool{}
	for iface := range scan.Survey {
		ifaceSet[iface] = true
	}
	for iface := range scan.Neighbours {
		ifaceSet[iface] = true
	}
	ifaces := make([]string, 0, len(ifaceSet))
	for iface := range ifaceSet {
		ifaces = append(ifaces, iface)
	}
	sort.Strings(ifaces)
	seenNeighbours := map[string][]autochannel.Neighbour{}
	for _, iface := range ifaces {
		channelSet := map[int]bool{}
		for ch := range scan.Survey[iface] {
			if ch > 0 {
				channelSet[ch] = true
			}
		}
		for _, n := range scan.Neighbours[iface] {
			if n.Channel > 0 {
				channelSet[n.Channel] = true
			}
		}
		channels := make([]int, 0, len(channelSet))
		for ch := range channelSet {
			channels = append(channels, ch)
		}
		if len(channels) == 0 {
			continue
		}
		sort.Ints(channels)
		band := inferChannelBand(channels, scan.Radios)
		if band == "" {
			continue
		}
		bs := byBand[band]
		if bs == nil {
			bs = &bandScan{survey: map[int]float64{}}
			byBand[band] = bs
		}
		for ch, busy := range scan.Survey[iface] {
			if ch < 1 {
				continue
			}
			if old, ok := bs.survey[ch]; !ok || busy > old {
				bs.survey[ch] = busy
			}
		}
		for _, n := range scan.Neighbours[iface] {
			if n.Channel < 1 {
				continue
			}
			key := strings.ToLower(n.BSSID)
			if key == "" {
				key = "channel:" + strconv.Itoa(n.Channel) + ":" + strconv.Itoa(int(n.Signal)) + ":" + strconv.Itoa(n.Width)
			}
			kept := seenNeighbours[band]
			dupe := false
			for i := range kept {
				if key != "" && key == strings.ToLower(kept[i].BSSID) {
					if n.Signal > kept[i].Signal {
						kept[i] = n
					}
					dupe = true
					break
				}
				if n.BSSID == "" && key == "channel:"+strconv.Itoa(kept[i].Channel)+":"+strconv.Itoa(int(kept[i].Signal))+":"+strconv.Itoa(kept[i].Width) {
					dupe = true
					break
				}
			}
			seenNeighbours[band] = kept
			if dupe {
				continue
			}
			seenNeighbours[band] = append(seenNeighbours[band], n)
		}
	}
	for _, band := range channelBandOrder {
		bs := byBand[band]
		if bs == nil {
			continue
		}
		neighbours := seenNeighbours[band]
		if len(bs.survey) == 0 && len(neighbours) == 0 {
			continue
		}
		cur := currentChannels(band, scan.Radios)
		chSet := map[int]bool{}
		for _, ch := range channelBandChannels[band] {
			chSet[ch] = true
		}
		for ch := range bs.survey {
			if ch > 0 {
				chSet[ch] = true
			}
		}
		for _, n := range neighbours {
			if n.Channel > 0 {
				chSet[n.Channel] = true
			}
		}
		for ch := range cur {
			chSet[ch] = true
		}
		channels := make([]int, 0, len(chSet))
		for ch := range chSet {
			channels = append(channels, ch)
		}
		sort.Ints(channels)
		bars := make([]channelCongestionBar, 0, len(channels))
		radioCurrent := 0
		measuredAny := false
		for _, ch := range channels {
			count, score := neighbourImpact(band, ch, neighbours)
			bar := channelCongestionBar{Channel: ch, Neighbours: count, Current: cur[ch]}
			if busy, ok := bs.survey[ch]; ok {
				bar.Busy = clampBusy(busy)
				bar.Measured = true
				measuredAny = true
			} else {
				bar.Busy = clampBusy(score * 10)
			}
			if cur[ch] && (radioCurrent == 0 || ch < radioCurrent) {
				radioCurrent = ch
			}
			bars = append(bars, bar)
		}
		view.Radios = append(view.Radios, channelCongestionRadio{
			Band: band, Channel: radioCurrent, Measured: measuredAny, Channels: bars,
		})
	}
	return view
}

// channelCongestion serves GET /api/wifi/channel-congestion from the store only.
func (a *app) channelCongestion(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "channel_congestion") {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name FROM devices d
		WHERE NOT d.wifi_absent AND EXISTS (
			SELECT 1 FROM device_records r WHERE r.device_id=d.id AND r.category='wifi' AND r.entity IN ('radio',$1,$2)
		)
		ORDER BY (d.role='router'), d.name, d.id`, entityNeighbourAP, entityChanSurvey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load Wi-Fi devices")
		return
	}
	type devRow struct{ id, name string }
	var devs []devRow
	for rows.Next() {
		var d devRow
		if err := rows.Scan(&d.id, &d.name); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not load Wi-Fi devices")
			return
		}
		devs = append(devs, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "could not load Wi-Fi devices")
		return
	}
	rows.Close()
	out := channelCongestionView{Devices: []channelCongestionDevice{}}
	for _, d := range devs {
		scan, err := a.loadStoredScan(ctx, d.id)
		if err != nil {
			log.Printf("channel congestion scan read: %v", err)
			continue
		}
		out.Devices = append(out.Devices, buildChannelCongestion(scan, d.id, d.name))
	}
	writeJSON(w, http.StatusOK, out)
}
