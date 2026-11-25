package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// AO2 "Check my router" (docs/ap-only-mode.md section 3). One click, read-only: a short
// HTTP GET of `/` and `/cgi-bin/luci/`, and the TCP 22 banner. It never sends a login, a
// cookie, a guessed password or a write, follows no redirect, and only contacts a private
// address. The result is stored as a probe fact and audited without credentials.

const (
	routerProbeTimeout   = 3 * time.Second
	routerProbeBodyCap   = 64 << 10
	routerProbeBannerCap = 256
)

type routerFingerprint struct {
	Kind      string    `json:"kind"` // openwrt, other, unknown
	Label     string    `json:"label,omitempty"`
	Address   string    `json:"address"`
	CheckedAt time.Time `json:"checked_at"`
	LuCI      bool      `json:"luci"`
	Dropbear  bool      `json:"dropbear"`
}

// routerProbeResult is what the two short reads saw. Tests replace app.routerProbe.
type routerProbeResult struct {
	HTTPStatus int
	HTTPBody   string
	Banner     string
}

// probeRouter performs the two HTTP reads and the SSH banner read. It is the only code
// that contacts the foreign router.
func probeRouter(ctx context.Context, address string) routerProbeResult {
	var out routerProbeResult
	client := &http.Client{
		Timeout: routerProbeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirect refused")
		},
	}
	for _, path := range []string{"/", "/cgi-bin/luci/"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+address+path, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "OpenManage router check")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, routerProbeBodyCap))
		resp.Body.Close()
		if out.HTTPStatus == 0 {
			out.HTTPStatus = resp.StatusCode
			out.HTTPBody = string(body)
		}
		if strings.Contains(strings.ToLower(string(body)), "luci") || strings.Contains(string(body), "/luci-static/") {
			out.HTTPStatus, out.HTTPBody = resp.StatusCode, string(body)
			break
		}
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(address, "22"), routerProbeTimeout)
	if err == nil {
		defer conn.Close()
		_ = conn.SetReadDeadline(time.Now().Add(routerProbeTimeout))
		buf := make([]byte, routerProbeBannerCap)
		n, _ := conn.Read(buf)
		out.Banner = string(buf[:n])
	}
	return out
}

// classifyRouter turns the probe result into a plain verdict. Dropbear alone is not proof
// of OpenWrt: many non-OpenWrt boxes run it too.
func classifyRouter(result routerProbeResult) routerFingerprint {
	fp := routerFingerprint{}
	body := strings.ToLower(result.HTTPBody)
	if strings.Contains(body, "luci") || strings.Contains(result.HTTPBody, "/luci-static/") {
		fp.Kind, fp.Label, fp.LuCI = "openwrt", "The web page looks like OpenWrt (LuCI).", true
	} else if result.HTTPStatus > 0 {
		fp.Kind, fp.Label = "other", "A web page answered, but it does not look like OpenWrt."
	} else if strings.Contains(strings.ToLower(result.Banner), "dropbear") {
		fp.Kind, fp.Label, fp.Dropbear = "unknown", "SSH answered (Dropbear). Many routers use it, so this is not proof.", true
	} else if strings.TrimSpace(result.Banner) != "" {
		fp.Kind, fp.Label = "other", "SSH answered, but not with Dropbear."
	} else {
		fp.Kind, fp.Label = "unknown", "Nothing answered. The router may be silent, or the address may be wrong."
	}
	return fp
}

// checkRouter serves POST /api/router/check. Admin only, click only, private addresses
// only, and never registered while AP-only mode is dark.
func (a *app) checkRouter(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "check_router") {
		return
	}
	var in struct {
		Address string `json:"address"`
	}
	if err := decodeJSONBody(w, r, 1024, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid router check request")
		return
	}
	address := strings.TrimSpace(in.Address)
	ip := net.ParseIP(address)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		writeError(w, http.StatusBadRequest, "the router address must be a private IPv4 address")
		return
	}
	address = ip.To4().String()
	ctx, cancel := context.WithTimeout(r.Context(), 2*routerProbeTimeout+time.Second)
	defer cancel()
	result := routerProbeResult{}
	if a.routerProbe != nil {
		result = a.routerProbe(ctx, address)
	} else {
		result = probeRouter(ctx, address)
	}
	fp := classifyRouter(result)
	fp.Address, fp.CheckedAt = address, time.Now().UTC()
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err == nil {
		defer tx.Rollback(r.Context())
		_, err = tx.Exec(r.Context(), `INSERT INTO router_settings(id,fingerprint_kind,fingerprint_label,fingerprint_address,fingerprint_at,updated_at)
			VALUES(TRUE,$1,$2,$3,$4,NOW()) ON CONFLICT (id) DO UPDATE SET
			fingerprint_kind=EXCLUDED.fingerprint_kind, fingerprint_label=EXCLUDED.fingerprint_label,
			fingerprint_address=EXCLUDED.fingerprint_address, fingerprint_at=EXCLUDED.fingerprint_at, updated_at=NOW()`,
			fp.Kind, fp.Label, fp.Address, fp.CheckedAt)
		if err == nil {
			err = insertAuditEvent(r.Context(), tx, user.ID, "router.fingerprint", "router", fp.Address,
				map[string]any{"kind": fp.Kind, "luci": fp.LuCI, "dropbear": fp.Dropbear})
		}
		if err == nil {
			err = tx.Commit(r.Context())
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the check finished but could not be stored")
		return
	}
	writeJSON(w, http.StatusOK, fp)
}
