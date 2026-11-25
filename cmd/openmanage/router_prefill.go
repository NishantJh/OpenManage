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
	// WANAddresses are the managed router's WAN address or gateway. A private or CGNAT
	// value suggests the router sits behind another router (double NAT). AP LAN gateways
	// are not used here: several APs listing the same home gateway is normal.
	WANAddresses []string
}

type routerPrefillReservation struct {
	IP   string
	Name string
}

var cgnatRange = func() *net.IPNet {
	_, n, _ := net.ParseCIDR("100.64.0.0/10")
	return n
}()

func privateOrCGNAT(raw string) bool {
	raw = strings.TrimSpace(raw)
	if i := strings.IndexByte(raw, '/'); i >= 0 {
		raw = raw[:i]
	}
	ip := net.ParseIP(raw)
	if ip == nil || ip.To4() == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || cgnatRange.Contains(ip)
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
	sort.SliceStable(out.Replace, func(i, j int) bool {
		if out.Replace[i].Field != out.Replace[j].Field {
			return out.Replace[i].Field < out.Replace[j].Field
		}
		return out.Replace[i].Value < out.Replace[j].Value
	})
	seen := map[string]bool{}
	var wan []string
	for _, g := range in.WANAddresses {
		g = strings.TrimSpace(g)
		if g == "" || seen[g] || !privateOrCGNAT(g) {
			continue
		}
		seen[g] = true
		wan = append(wan, g)
	}
	sort.Strings(wan)
	if len(wan) > 0 {
		out.DoubleRouter = &doubleRouterCard{
			Gateways: wan,
			Text:     "Your router's Internet address is private. That usually means it sits behind another router (double NAT): devices may not find each other, and port forwarding has to be set on both.",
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
		if gw := strings.TrimSpace(cfg["network.lan.gateway"]); gw != "" && in.Gateway == "" {
			in.Gateway = gw
		}
		if cfg["network.wan"] == "interface" {
			for _, key := range []string{"network.wan.gateway", "network.wan.ipaddr"} {
				if v := strings.TrimSpace(cfg[key]); v != "" {
					in.WANAddresses = append(in.WANAddresses, v)
				}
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
