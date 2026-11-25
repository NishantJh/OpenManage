package main

import (
	"context"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

// AO6 replace and double-router flows (docs/ap-only-mode.md section 7). The prefill is a
// read-only list of values the store already knows; every row starts unticked, and the
// actual apply belongs to OB3 (DeepSeek C). Nothing here writes a device. A double-router
// card explains the trade-off in plain words and suggests a fix; it never changes one.

type routerPrefillField struct {
	Field  string `json:"field"` // lan_subnet, gateway, reservation, device_name
	Value  string `json:"value"`
	Source string `json:"source"`
	// Ticked is always false: the UI must tick each row before OB3 may use it.
	Ticked bool `json:"ticked"`
}

type doubleRouterCard struct {
	Gateways    []string `json:"gateways"`
	Text        string   `json:"text"`
	Suggestions []string `json:"suggestions"`
}

type routerPrefill struct {
	Replace      []routerPrefillField `json:"replace"`
	DoubleRouter *doubleRouterCard    `json:"double_router,omitempty"`
	CheckedAt    time.Time            `json:"checked_at"`
}

type routerPrefillInput struct {
	LANSubnet    string
	Gateway      string
	Reservations []routerPrefillReservation
	DeviceNames  []string
	Gateways     []string
}

type routerPrefillReservation struct {
	IP   string
	Name string
}

// buildRouterPrefill is pure. It never applies a value: every field is unticked, and the
// double-router card is only a question with suggestions.
func buildRouterPrefill(in routerPrefillInput, now time.Time) routerPrefill {
	out := routerPrefill{Replace: []routerPrefillField{}, CheckedAt: now}
	add := func(field, value, source string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		out.Replace = append(out.Replace, routerPrefillField{Field: field, Value: value, Source: source})
	}
	add("lan_subnet", in.LANSubnet, "Seen on your access points")
	add("gateway", in.Gateway, "The address your access points use to reach the internet")
	for _, r := range in.Reservations {
		add("reservation", r.IP+" "+r.Name, "Your address notes")
	}
	for _, name := range in.DeviceNames {
		add("device_name", name, "A device you named")
	}
	seen := map[string]bool{}
	var gateways []string
	for _, g := range in.Gateways {
		g = strings.TrimSpace(g)
		if g == "" || seen[g] {
			continue
		}
		seen[g] = true
		gateways = append(gateways, g)
	}
	sort.Strings(gateways)
	if len(gateways) > 1 {
		out.DoubleRouter = &doubleRouterCard{
			Gateways: gateways,
			Text:     "Your access points see more than one router address. That usually means two routers in a row (double NAT): devices may not find each other, and port forwarding has to be set on both.",
			Suggestions: []string{
				"Use the old box as an access point, so only one router hands out addresses.",
				"Bridge the old box if your provider allows it.",
				"Keep both and accept double NAT; nothing is changed automatically.",
			},
		}
	}
	return out
}

// loadRouterPrefill reads what the store already knows. It never contacts a device.
func (a *app) loadRouterPrefill(ctx context.Context) (routerPrefill, error) {
	var in routerPrefillInput
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices ORDER BY name, id`)
	if err != nil {
		return routerPrefill{}, err
	}
	var ids []string
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return routerPrefill{}, err
		}
		ids = append(ids, id)
		in.DeviceNames = append(in.DeviceNames, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return routerPrefill{}, err
	}
	for _, id := range ids {
		cfg, _, found, err := a.latestSnapshotConfig(ctx, id)
		if err != nil || !found {
			continue
		}
		ip := net.ParseIP(cfg["network.lan.ipaddr"])
		mask := net.ParseIP(cfg["network.lan.netmask"])
		if in.LANSubnet == "" && ip != nil && ip.To4() != nil && mask != nil && mask.To4() != nil {
			m := net.IPMask(mask.To4())
			in.LANSubnet = (&net.IPNet{IP: ip.To4().Mask(m), Mask: m}).String()
		}
		if gw := strings.TrimSpace(cfg["network.lan.gateway"]); gw != "" {
			in.Gateways = append(in.Gateways, gw)
			if in.Gateway == "" {
				in.Gateway = gw
			}
		}
	}
	notes, err := a.loadIPAMNotes(ctx)
	if err == nil {
		for ip, n := range notes {
			in.Reservations = append(in.Reservations, routerPrefillReservation{IP: ip, Name: n.Label})
		}
	}
	return buildRouterPrefill(in, time.Now().UTC()), nil
}

// getRouterPrefill serves GET /api/router/prefill. Admin only, read-only, dark behind
// apOnlyUnlocked. Every row is unticked; OB3 applies nothing without a tick.
func (a *app) getRouterPrefill(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_router_prefill") {
		return
	}
	out, err := a.loadRouterPrefill(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the router prefill")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
