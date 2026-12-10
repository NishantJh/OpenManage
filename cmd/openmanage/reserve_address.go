package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// One-click "Reserve this address" for an enrolled device that gets its address by DHCP
// (plan.md Section 11, docs/features/addresses.md). The device's MAC and current address come
// from the store (device_facts, devices.address), so the button works with client tracking off.
// The write is the normal reservation workflow (dhcp_reservation_changes.go) on the device
// marked as the DHCP host: preview, apply with the 60 second rollback, read-back, undo. This
// file only resolves who the server is and what to reserve.

var reserveNameClean = regexp.MustCompile(`[^a-z0-9-]+`)

// reserveHostName turns a device name into a plain hostname, or "" when nothing usable is left.
func reserveHostName(name string) string {
	n := strings.Trim(reserveNameClean.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-"), "-")
	if len(n) > 60 {
		n = strings.Trim(n[:60], "-")
	}
	if n == "" || !leaseNamePattern.MatchString(n) {
		return ""
	}
	return n
}

type reserveCandidate struct {
	ID, Role string
	subnets  []ipamSubnet
}

// pickDHCPServer chooses the DHCP host that serves ip: the one whose stored LAN subnet holds it;
// with a single candidate that one; otherwise the router. "" means no safe choice.
func pickDHCPServer(ip net.IP, cands []reserveCandidate) string {
	for _, c := range cands {
		for _, s := range c.subnets {
			if s.network != nil && s.network.Contains(ip) {
				return c.ID
			}
		}
	}
	if len(cands) == 1 {
		return cands[0].ID
	}
	routers := ""
	n := 0
	for _, c := range cands {
		if c.Role == "router" {
			routers, n = c.ID, n+1
		}
	}
	if n == 1 {
		return routers
	}
	return ""
}

// reserveTarget holds what a reservation for one device needs.
type reserveTarget struct {
	ServerID string
	Name     string
	IP       string
	MAC      string
}

func (a *app) resolveReserveTarget(ctx context.Context, deviceID string) (reserveTarget, int, string) {
	var t reserveTarget
	var name, address, mac string
	err := a.db.QueryRow(ctx, `SELECT d.name, d.address, COALESCE(df.mac,'') FROM devices d
		LEFT JOIN device_facts df ON df.device_id=d.id WHERE d.id=$1`, deviceID).Scan(&name, &address, &mac)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, http.StatusNotFound, "device not found"
	}
	if err != nil {
		return t, http.StatusInternalServerError, "could not load device"
	}
	ip, ok := strictIPv4(address)
	if !ok {
		return t, http.StatusUnprocessableEntity, "this device is not managed by an IPv4 address, so there is no address to reserve"
	}
	if mac == "" {
		// Fallback: another device's stored neighbour table already saw this address.
		_ = a.db.QueryRow(ctx, `SELECT lower(fields->>'mac') FROM device_records
			WHERE category='network' AND entity='arp' AND key=$1 AND fields->>'mac' ~ '^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$'
			ORDER BY read_at DESC LIMIT 1`, address).Scan(&mac)
	}
	if m, ok := normalizeMAC(mac); ok {
		mac = m
	} else {
		return t, http.StatusUnprocessableEntity, "OpenManage does not know this device's MAC yet. Refresh the device and try again."
	}
	rows, err := a.db.Query(ctx, `SELECT id::text, role FROM devices WHERE dhcp_host AND id<>$1`, deviceID)
	if err != nil {
		return t, http.StatusInternalServerError, "could not load devices"
	}
	var cands []reserveCandidate
	for rows.Next() {
		var c reserveCandidate
		if err := rows.Scan(&c.ID, &c.Role); err != nil {
			rows.Close()
			return t, http.StatusInternalServerError, "could not load devices"
		}
		cands = append(cands, c)
	}
	rows.Close()
	if len(cands) == 0 {
		return t, http.StatusUnprocessableEntity, "no device is marked as the DHCP server, so there is nowhere to keep a reservation. Mark your router as the DHCP host first."
	}
	ids := make([]string, len(cands))
	for i, c := range cands {
		ids[i] = c.ID
	}
	if cfgs, err := a.stateConfigs(ctx, ids); err == nil {
		for i := range cands {
			if sc, ok := cfgs[cands[i].ID]; ok {
				cands[i].subnets = ipamSubnets(sc.Cfg)
			}
		}
	}
	t.ServerID = pickDHCPServer(ip, cands)
	if t.ServerID == "" {
		return t, http.StatusUnprocessableEntity, "OpenManage cannot tell which DHCP server hands out this address. Add the reservation by hand on the Addresses page."
	}
	t.Name, t.IP, t.MAC = reserveHostName(name), ip.String(), mac
	return t, 0, ""
}

// reserveAddressRequest carries only the acknowledgements; everything else comes from the store.
type reserveAddressRequest struct {
	AcknowledgeClientImpact  bool `json:"acknowledge_client_impact"`
	AcknowledgeDuplicateName bool `json:"acknowledge_duplicate_name"`
}

func (a *app) previewReserveAddress(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireOperationRoles(w, r, changeOperations) {
		return
	}
	if !a.requireRouter(w, r, "preview_dhcp_reservation") {
		return
	}
	var in reserveAddressRequest
	if err := decodeJSONBody(w, r, reservationBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	t, status, msg := a.resolveReserveTarget(ctx, deviceID)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	req, msg := validateReservationRequest(dhcpReservationRequest{
		Op: reservationOpAdd, Name: t.Name, MACs: []string{t.MAC}, IP: t.IP,
		AcknowledgeClientImpact: in.AcknowledgeClientImpact, AcknowledgeDuplicateName: in.AcknowledgeDuplicateName,
	})
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	a.previewReservation(w, r, t.ServerID, req, nil)
}
