package main

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"
)

// AO7 optional lease import (docs/ap-only-mode.md). The user pastes or uploads the main
// router's lease table once; OpenManage keeps the names and the masked MAC hints, never
// the full MAC, and labels the result "imported on". It is a name source only: no lease,
// no reservation and no fixed-IP flag is invented, and nothing is written to a device.

const (
	leaseImportMaxBytes = 4 << 20
	leaseImportMaxRows  = 5000
	leaseImportMaxLine  = 512
)

type importedLease struct {
	IP       string
	MAC      string
	Hostname string
}

func validImportedHostname(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// parseLeaseImport reads the common lease formats. It returns a user-safe message for an
// input that is too large or a format it does not know.
func parseLeaseImport(text, format string) ([]importedLease, int, string, string) {
	if len(text) > leaseImportMaxBytes {
		return nil, 0, "", "the lease file is larger than 4 MB"
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		if strings.Contains(text, "lease ") && strings.Contains(text, "{") {
			format = "isc"
		} else {
			format = "openwrt"
		}
	}
	if format != "openwrt" && format != "dnsmasq" && format != "isc" {
		return nil, 0, "", "format must be openwrt, dnsmasq or isc"
	}
	byIP := map[string]importedLease{}
	var order []string
	skipped := 0
	add := func(ip, mac, name string) {
		mac, ok := normalizeMAC(mac)
		if !ok || net.ParseIP(ip) == nil || net.ParseIP(ip).To4() == nil {
			skipped++
			return
		}
		if !validImportedHostname(name) {
			name = ""
		}
		ip = net.ParseIP(ip).To4().String()
		if _, seen := byIP[ip]; !seen {
			order = append(order, ip)
		}
		byIP[ip] = importedLease{IP: ip, MAC: mac, Hostname: name}
	}
	if format == "isc" {
		var curIP, curMAC, curName string
		inLease := false
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if len(line) > leaseImportMaxLine {
				skipped++
				continue
			}
			switch {
			case strings.HasPrefix(line, "lease ") && strings.HasSuffix(line, "{"):
				curIP = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, "lease "), "{"))
				curMAC, curName, inLease = "", "", true
			case inLease && strings.HasPrefix(line, "hardware ethernet "):
				curMAC = strings.TrimSuffix(strings.TrimPrefix(line, "hardware ethernet "), ";")
			case inLease && strings.HasPrefix(line, "client-hostname "):
				curName = strings.Trim(strings.TrimSuffix(strings.TrimPrefix(line, "client-hostname "), ";"), `"`)
			case inLease && line == "}":
				if curIP != "" && curMAC != "" {
					add(curIP, curMAC, curName)
				}
				inLease = false
			}
		}
	} else {
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if len(line) > leaseImportMaxLine {
				skipped++
				continue
			}
			f := strings.Fields(line)
			if len(f) < 4 {
				skipped++
				continue
			}
			name := f[3]
			if name == "*" {
				name = ""
			}
			add(f[2], f[1], name)
		}
	}
	if len(order) > leaseImportMaxRows {
		return nil, skipped, format, "the lease file has more than 5000 leases"
	}
	out := make([]importedLease, 0, len(order))
	for _, ip := range order {
		out = append(out, byIP[ip])
	}
	return out, skipped, format, ""
}

// importLeases replaces the previous import in one transaction. Only the keyed MAC hash
// and the masked hint are stored.
func (a *app) importLeases(ctx context.Context, text, format, userID string) (int, int, time.Time, string) {
	leases, skipped, detected, msg := parseLeaseImport(text, format)
	if msg != "" {
		return 0, skipped, time.Time{}, msg
	}
	if len(leases) == 0 {
		return 0, skipped, time.Time{}, "no leases were found in that file"
	}
	key, err := encryptionKey()
	if err != nil {
		return 0, skipped, time.Time{}, "server encryption key is not configured"
	}
	now := time.Now().UTC()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return 0, skipped, time.Time{}, "could not save the imported leases"
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM imported_leases`); err != nil {
		return 0, skipped, time.Time{}, "could not save the imported leases"
	}
	for _, l := range leases {
		if _, err := tx.Exec(ctx, `INSERT INTO imported_leases(ip,mac_key,mac_hint,hostname,source,imported_at,imported_by)
			VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid)`,
			l.IP, clientKey(key, l.MAC), maskMAC(l.MAC), l.Hostname, detected, now, userID); err != nil {
			return 0, skipped, time.Time{}, "could not save the imported leases"
		}
	}
	if err := insertAuditEvent(ctx, tx, userID, "ipam.leases.import", "ipam", "",
		map[string]any{"imported": len(leases), "skipped": skipped, "format": detected}); err != nil {
		return 0, skipped, time.Time{}, "could not save the imported leases"
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, skipped, time.Time{}, "could not save the imported leases"
	}
	return len(leases), skipped, now, ""
}

func (a *app) importLeasesHandler(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "import_leases") {
		return
	}
	var in struct {
		Format string `json:"format"`
		Text   string `json:"text"`
	}
	if err := decodeJSONBody(w, r, leaseImportMaxBytes+1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid lease import request")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	imported, skipped, at, msg := a.importLeases(r.Context(), in.Text, in.Format, user.ID)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": imported, "skipped": skipped, "imported_at": at})
}

func (a *app) getImportedLeases(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_imported_leases") {
		return
	}
	var count int
	var at *time.Time
	var source string
	if err := a.db.QueryRow(r.Context(), `SELECT count(*), max(imported_at), COALESCE(max(source),'') FROM imported_leases`).Scan(&count, &at, &source); err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the imported leases")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": count, "imported_at": at, "source": source})
}
