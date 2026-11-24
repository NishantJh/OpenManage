package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Device HTTPS certificate (L11 / docs/settings-full.md §5.8): optional, off by default;
// devices keep their self-signed uhttpd certificate unless configured here. Custom keys are
// write-only (mode 0600 on device), never stored in snapshots, change logs, DB rows, or audit
// events. Pinned backup + 60 s device rollback protect uhttpd files; HTTPS-only redirect is
// refused until an HTTPS TLS probe against the device succeeds.

const (
	httpsCertMaxBody         = 64 << 10
	httpsCertMaxPEMBytes     = 32 * 1024
	httpsKeyMaxPEMBytes      = 16 * 1024
	httpsCertExpiryWarnDays  = 14
	httpsCertDefaultPath     = "/etc/uhttpd.crt"
	httpsKeyDefaultPath      = "/etc/uhttpd.key"
	httpsCertEntity          = "device certificate"
	httpsCertTimeout         = 6 * time.Second
	httpsCertRollbackSeconds = 60
)

type httpsCertStatus struct {
	DeviceID         string     `json:"device_id"`
	DeviceName       string     `json:"device_name"`
	Address          string     `json:"address"`
	Hostname         string     `json:"hostname,omitempty"`
	ACMEInstalled    bool       `json:"acme_installed"`
	ACMEEnabled      bool       `json:"acme_enabled"`
	ACMEDomain       string     `json:"acme_domain,omitempty"`
	ACMEMethod       string     `json:"acme_method,omitempty"`
	RedirectHTTPS    bool       `json:"redirect_https"`
	HTTPSVerified    bool       `json:"https_verified"`
	CertPath         string     `json:"cert_path"`
	KeyPath          string     `json:"key_path"`
	Source           string     `json:"source"` // self_signed, custom, acme, unknown
	Subject          string     `json:"subject,omitempty"`
	Issuer           string     `json:"issuer,omitempty"`
	NotAfter         *time.Time `json:"not_after,omitempty"`
	Fingerprint      string     `json:"fingerprint,omitempty"`
	ExpiringSoon     bool       `json:"expiring_soon"`
	Expired          bool       `json:"expired"`
	BusyReason       string     `json:"busy_reason,omitempty"`
	RedirectBlockMsg string     `json:"redirect_block_msg,omitempty"`
}

type httpsCertCustomRequest struct {
	CertPEM       string `json:"cert_pem"`
	KeyPEM        string `json:"key_pem"`
	ConfirmName   string `json:"confirm_name"`
	AdminPassword string `json:"admin_password"`
}

type httpsCertACMERequest struct {
	Enabled          bool   `json:"enabled"`
	Domain           string `json:"domain"`
	ValidationMethod string `json:"validation_method"` // webroot or dns
	ConfirmName      string `json:"confirm_name"`
	AdminPassword    string `json:"admin_password"`
}

type httpsRedirectRequest struct {
	RedirectHTTPS bool `json:"redirect_https"`
}

type validatedHTTPSCert struct {
	Subject     string
	Issuer      string
	NotBefore   time.Time
	NotAfter    time.Time
	Fingerprint string
	Normalized  string
}

func certOp(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationWrite, Roles: rolesAdmin,
		Timeout: changeStepTimeout, OutputLimit: httpsCertMaxPEMBytes, Audit: auditTransactional,
		command: command,
	}
}

const certRestoreShell = `if [ -f /etc/uhttpd.crt.om-bak ]; then mv /etc/uhttpd.crt.om-bak /etc/uhttpd.crt && chmod 644 /etc/uhttpd.crt; fi; ` +
	`if [ -f /etc/uhttpd.key.om-bak ]; then mv /etc/uhttpd.key.om-bak /etc/uhttpd.key && chmod 600 /etc/uhttpd.key; fi; ` +
	`/etc/init.d/uhttpd reload >/dev/null 2>&1 || /etc/init.d/uhttpd restart >/dev/null 2>&1 || true`

const certDisarmShell = `if [ -f /tmp/om-cert.pid ]; then read -r k < /tmp/om-cert.pid; case "$k" in ''|*[!0-9]*) ;; *) kill "$k" 2>/dev/null;; esac; rm -f /tmp/om-cert.pid; fi`

var (
	opCertArm = certOp("https_cert_arm", "Back up device HTTPS files and arm 60 s restore timer",
		"rm -f /etc/uhttpd.crt.om-bak /etc/uhttpd.key.om-bak\n"+
			"if [ -e /etc/uhttpd.crt ]; then cp /etc/uhttpd.crt /etc/uhttpd.crt.om-bak || exit 1; fi\n"+
			"if [ -e /etc/uhttpd.key ]; then cp /etc/uhttpd.key /etc/uhttpd.key.om-bak || exit 1; fi\n"+
			"( sleep "+fmt.Sprintf("%d", httpsCertRollbackSeconds)+"; "+certRestoreShell+" ) </dev/null >/dev/null 2>&1 &\n"+
			"echo $! > /tmp/om-cert.pid")
	opCertWriteCert = certOp("https_cert_write", "Write device HTTPS certificate",
		`umask 022 && t=/etc/uhttpd.crt.om-new && { cat > "$t" && chmod 644 "$t" && mv "$t" /etc/uhttpd.crt; } || { rm -f "$t"; exit 1; }`)
	opCertWriteKey = certOp("https_cert_write_key", "Write device HTTPS private key",
		`umask 077 && t=/etc/uhttpd.key.om-new && { cat > "$t" && chmod 600 "$t" && mv "$t" /etc/uhttpd.key; } || { rm -f "$t"; exit 1; }`)
	opCertReload  = certOp("https_cert_reload", "Reload device web server", `/etc/init.d/uhttpd reload || /etc/init.d/uhttpd restart`)
	opCertRestore = certOp("https_cert_restore", "Restore previous HTTPS certificate and key", certDisarmShell+"\n"+certRestoreShell)
	opCertDisarm  = certOp("https_cert_disarm", "Disarm HTTPS restore timer", certDisarmShell+"\nrm -f /etc/uhttpd.crt.om-bak /etc/uhttpd.key.om-bak")
)

func validateCustomHTTPSCert(certPEM, keyPEM, devAddress, devHostname string, now time.Time) (validatedHTTPSCert, string) {
	cTrim := strings.TrimSpace(certPEM)
	kTrim := strings.TrimSpace(keyPEM)
	if len(cTrim) == 0 || len(cTrim) > httpsCertMaxPEMBytes {
		return validatedHTTPSCert{}, "certificate PEM must not be empty or larger than 32 KiB"
	}
	if len(kTrim) == 0 || len(kTrim) > httpsKeyMaxPEMBytes {
		return validatedHTTPSCert{}, "private key PEM must not be empty or larger than 16 KiB"
	}
	pair, err := tls.X509KeyPair([]byte(cTrim), []byte(kTrim))
	if err != nil {
		return validatedHTTPSCert{}, "certificate and private key do not match or are not valid PEM"
	}
	if len(pair.Certificate) == 0 {
		return validatedHTTPSCert{}, "no X.509 certificate found in PEM"
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return validatedHTTPSCert{}, "could not parse X.509 certificate"
	}
	if now.After(leaf.NotAfter) {
		return validatedHTTPSCert{}, "the certificate is already expired"
	}
	if now.Before(leaf.NotBefore) {
		return validatedHTTPSCert{}, "the certificate is not valid yet"
	}
	if !certMatchesDeviceHost(leaf, devAddress, devHostname) {
		return validatedHTTPSCert{}, fmt.Sprintf("certificate name/SAN does not match device address %s or name %s", devAddress, devHostname)
	}
	sum := sha256.Sum256(leaf.Raw)
	var cleanPEM strings.Builder
	for _, der := range pair.Certificate {
		_ = pem.Encode(&cleanPEM, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	return validatedHTTPSCert{
		Subject:     leaf.Subject.CommonName,
		Issuer:      leaf.Issuer.CommonName,
		NotBefore:   leaf.NotBefore.UTC(),
		NotAfter:    leaf.NotAfter.UTC(),
		Fingerprint: hex.EncodeToString(sum[:]),
		Normalized:  cleanPEM.String(),
	}, ""
}

func certMatchesDeviceHost(leaf *x509.Certificate, devAddress, devHostname string) bool {
	candidates := []string{}
	if devAddress != "" {
		candidates = append(candidates, devAddress)
	}
	if devHostname != "" {
		candidates = append(candidates, devHostname)
		if !strings.Contains(devHostname, ".") {
			candidates = append(candidates, devHostname+".lan")
		}
	}
	for _, host := range candidates {
		if leaf.VerifyHostname(host) == nil {
			return true
		}
		// Allow legacy CN match only when no SAN entries exist.
		if len(leaf.DNSNames) == 0 && len(leaf.IPAddresses) == 0 && strings.EqualFold(strings.TrimSpace(leaf.Subject.CommonName), host) {
			return true
		}
	}
	return false
}

func validACMEDomain(raw string) bool {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || len(s) > 253 || strings.ContainsAny(s, "* \t\r\n") {
		return false
	}
	if net.ParseIP(s) != nil || !strings.Contains(s, ".") || strings.HasSuffix(s, ".lan") || strings.HasSuffix(s, ".local") {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if !hostnamePattern.MatchString(label) {
			return false
		}
	}
	return true
}

func probeDeviceHTTPS(ctx context.Context, devAddr, wantFingerprint string) string {
	dialer := &net.Dialer{Timeout: httpsCertTimeout}
	cfg := &tls.Config{
		InsecureSkipVerify: true, // #nosec G402 -- self-signed device cert is pinned: the leaf SHA-256 must equal the stored fingerprint (below)
		MinVersion:         tls.VersionTLS12,
	}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(devAddr, "443"), cfg)
	if err != nil {
		return "HTTPS connection on port 443 failed"
	}
	defer conn.Close()
	state := conn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return "device returned no TLS certificate on port 443"
	}
	if wantFingerprint == "" {
		return "no stored certificate fingerprint to check the device against"
	}
	sum := sha256.Sum256(state.PeerCertificates[0].Raw)
	if hex.EncodeToString(sum[:]) != wantFingerprint {
		return "device presented a different certificate on port 443"
	}
	_ = ctx
	return ""
}

func planACMEConfig(cfg uciConfig, installed bool, req httpsCertACMERequest) ([]vlanApplyOp, []vlanApplyOp, []configChange, string) {
	if !req.Enabled {
		secs := uciSections(cfg, "acme", "cert")
		if len(secs) == 0 {
			return nil, nil, nil, "ACME certificate is already off"
		}
		sec := secs[0]
		after := cloneUCI(cfg)
		after["acme."+sec+".enabled"] = "0"
		ops := []vlanApplyOp{{Kind: "set_option", Config: "acme", Section: sec, Option: "enabled", Value: "0"}}
		undo := []vlanApplyOp{{Kind: "set_option", Config: "acme", Section: sec, Option: "enabled", Value: cfg["acme."+sec+".enabled"]}}
		return ops, undo, diffUCI(cfg, after), ""
	}
	if !installed {
		return nil, nil, nil, "install the acme package on this device's Updates page before requesting a free certificate"
	}
	domain := strings.TrimSpace(strings.ToLower(req.Domain))
	if !validACMEDomain(domain) {
		return nil, nil, nil, "ACME requires a public DNS hostname (not a .lan name or IP address)"
	}
	method := strings.TrimSpace(req.ValidationMethod)
	if method != "webroot" && method != "dns" {
		return nil, nil, nil, "validation_method must be webroot or dns"
	}
	after := cloneUCI(cfg)
	sec := freeSectionName(after, "acme", "om_cert")
	existing := uciSections(after, "acme", "cert")
	var ops, undo []vlanApplyOp
	if len(existing) > 0 {
		sec = existing[0]
	} else {
		after["acme."+sec] = "cert"
		ops = append(ops, vlanApplyOp{Kind: "add_section", Config: "acme", Section: sec, Type: "cert"})
		undo = append(undo, vlanApplyOp{Kind: "delete_section", Config: "acme", Section: sec})
	}
	desired := map[string]string{
		"enabled":           "1",
		"domains":           domain,
		"validation_method": method,
	}
	for _, k := range []string{"enabled", "domains", "validation_method"} {
		v := desired[k]
		after["acme."+sec+"."+k] = v
		ops = append(ops, vlanApplyOp{Kind: "set_option", Config: "acme", Section: sec, Option: k, Value: v, List: k == "domains"})
		if len(existing) > 0 {
			if old, had := cfg["acme."+sec+"."+k]; had && old != "" {
				undo = append(undo, vlanApplyOp{Kind: "set_option", Config: "acme", Section: sec, Option: k, Value: old, List: k == "domains"})
			} else {
				undo = append(undo, vlanApplyOp{Kind: "delete_option", Config: "acme", Section: sec, Option: k})
			}
		}
	}
	changes := diffUCI(cfg, after)
	if len(changes) == 0 {
		return nil, nil, nil, "no ACME settings changed"
	}
	return ops, undo, changes, ""
}

func (a *app) loadHTTPSCertStatusFromStore(ctx context.Context, deviceID string, now time.Time) (httpsCertStatus, int, string) {
	var st httpsCertStatus
	err := a.db.QueryRow(ctx, `SELECT id::text, name, address FROM devices WHERE id=$1`, deviceID).
		Scan(&st.DeviceID, &st.DeviceName, &st.Address)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, http.StatusNotFound, "device not found"
	}
	if err != nil {
		return st, http.StatusInternalServerError, "could not load device"
	}
	st.CertPath = httpsCertDefaultPath
	st.KeyPath = httpsKeyDefaultPath
	st.Source = "self_signed"

	var rawManifest []byte
	if err := a.db.QueryRow(ctx, `SELECT manifest FROM firmware_inventories WHERE device_id=$1 ORDER BY captured_at DESC, id DESC LIMIT 1`, deviceID).Scan(&rawManifest); err == nil {
		var m firmwareManifest
		if json.Unmarshal(rawManifest, &m) == nil {
			for _, p := range m.Packages {
				if p.Name == "acme" {
					st.ACMEInstalled = true
					break
				}
			}
		}
	}

	if cfgs, err := a.stateConfigs(ctx, []string{deviceID}); err == nil {
		if sc, ok := cfgs[deviceID]; ok {
			st.Hostname = firstSystemHostname(sc.Cfg)
			if p := sc.Cfg["uhttpd.main.cert"]; p != "" {
				st.CertPath = p
			}
			if k := sc.Cfg["uhttpd.main.key"]; k != "" {
				st.KeyPath = k
			}
			st.RedirectHTTPS = sc.Cfg["uhttpd.main.redirect_https"] == "1"
			if secs := uciSections(sc.Cfg, "acme", "cert"); len(secs) > 0 {
				sec := secs[0]
				st.ACMEEnabled = sc.Cfg["acme."+sec+".enabled"] == "1"
				st.ACMEDomain = strings.TrimSpace(sc.Cfg["acme."+sec+".domains"])
				st.ACMEMethod = sc.Cfg["acme."+sec+".validation_method"]
			}
		}
	}

	var f map[string]string
	if err := a.db.QueryRow(ctx, `SELECT fields FROM device_records WHERE device_id=$1 AND category='system' AND entity=$2 LIMIT 1`, deviceID, httpsCertEntity).Scan(&f); err == nil {
		if f["source"] != "" {
			st.Source = f["source"]
		}
		st.Subject = f["subject"]
		st.Issuer = f["issuer"]
		st.Fingerprint = f["fingerprint"]
		st.HTTPSVerified = f["https_verified"] == "true"
		if t, parseErr := time.Parse(time.RFC3339, f["not_after"]); parseErr == nil {
			u := t.UTC()
			st.NotAfter = &u
			st.Expired = now.After(u)
			st.ExpiringSoon = !st.Expired && u.Before(now.Add(httpsCertExpiryWarnDays*24*time.Hour))
		}
	}
	if !st.HTTPSVerified {
		st.RedirectBlockMsg = "Verify HTTPS access first (install a trusted certificate or test port 443) before enabling HTTPS only."
	}

	if tx, bErr := a.db.Begin(ctx); bErr == nil {
		if msg, _ := deviceBusy(ctx, tx, deviceID); msg != "" {
			st.BusyReason = msg
		}
		_ = tx.Rollback(ctx)
	}
	return st, 0, ""
}

func firstSystemHostname(cfg uciConfig) string {
	for _, sec := range uciSections(cfg, "system", "system") {
		if h := strings.TrimSpace(cfg["system."+sec+".hostname"]); h != "" {
			return h
		}
	}
	return ""
}

func (a *app) saveDeviceCertRecord(ctx context.Context, deviceID string, fields map[string]string) {
	a.ingestFactRecord(ctx, ingestSourceApply, deviceID, deviceRecord{
		Category: "system",
		Entity:   httpsCertEntity,
		Key:      "uhttpd",
		Fields:   fields,
	}, false)
}

func (a *app) getDeviceHTTPSCert(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_device_https_cert") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	st, code, msg := a.loadHTTPSCertStatusFromStore(r.Context(), id, time.Now().UTC())
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *app) previewDeviceHTTPSCert(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "preview_device_https_cert") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req httpsCertCustomRequest
	if err := decodeJSONBody(w, r, httpsCertMaxBody, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid certificate preview request")
		return
	}
	st, code, msg := a.loadHTTPSCertStatusFromStore(r.Context(), id, time.Now().UTC())
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	parsed, vMsg := validateCustomHTTPSCert(req.CertPEM, req.KeyPEM, st.Address, st.Hostname, time.Now().UTC())
	if vMsg != "" {
		writeError(w, http.StatusBadRequest, vMsg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"subject":     parsed.Subject,
		"issuer":      parsed.Issuer,
		"not_before":  parsed.NotBefore,
		"not_after":   parsed.NotAfter,
		"fingerprint": parsed.Fingerprint,
		"cert_path":   httpsCertDefaultPath,
		"key_path":    httpsKeyDefaultPath,
		"summary":     fmt.Sprintf("Install trusted certificate for %s (expires %s) with pinned backup and 60 s rollback.", parsed.Subject, parsed.NotAfter.Format("2006-01-02")),
	})
}

func (a *app) applyDeviceHTTPSCert(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_device_https_cert") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req httpsCertCustomRequest
	if err := decodeJSONBody(w, r, httpsCertMaxBody, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid certificate install request")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if !a.verifyUserPassword(w, r, user.ID, req.AdminPassword, "your password is incorrect") {
		return
	}
	st, code, msg := a.loadHTTPSCertStatusFromStore(r.Context(), id, time.Now().UTC())
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	if strings.TrimSpace(req.ConfirmName) != st.DeviceName {
		writeError(w, http.StatusBadRequest, "type the exact device name to install the certificate")
		return
	}
	parsed, vMsg := validateCustomHTTPSCert(req.CertPEM, req.KeyPEM, st.Address, st.Hostname, time.Now().UTC())
	if vMsg != "" {
		writeError(w, http.StatusBadRequest, vMsg)
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not lock device")
		return
	}
	if busyMsg, bErr := claimDevice(r.Context(), tx, id, nil); bErr != nil {
		_ = tx.Rollback(r.Context())
		writeError(w, http.StatusInternalServerError, "could not lock device")
		return
	} else if busyMsg != "" {
		_ = tx.Rollback(r.Context())
		writeError(w, http.StatusConflict, busyMsg)
		return
	}
	_ = tx.Rollback(r.Context())

	if _, fail := a.captureBackup(r.Context(), id, user.ID); fail != nil {
		writeError(w, fail.status, "pinned backup failed before certificate change: "+fail.msg)
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load device credential")
		return
	}
	session, err := openDeviceSession(r.Context(), target, changeStepTimeout)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not open SSH session to install certificate")
		return
	}
	defer session.Close()

	if res := session.runWriteFixed(opCertArm); res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "could not arm 60 s certificate rollback timer")
		return
	}
	if res := session.runWriteRaw(opCertWriteCert, []byte(parsed.Normalized)); res.Status != "ok" {
		_ = session.runWriteFixed(opCertRestore)
		writeError(w, http.StatusBadGateway, "could not write certificate file; restored backup")
		return
	}
	if res := session.runWriteRaw(opCertWriteKey, []byte(strings.TrimSpace(req.KeyPEM)+"\n")); res.Status != "ok" {
		_ = session.runWriteFixed(opCertRestore)
		writeError(w, http.StatusBadGateway, "could not write private key file; restored backup")
		return
	}
	if res := session.runWriteFixed(opCertReload); res.Status != "ok" {
		_ = session.runWriteFixed(opCertRestore)
		writeError(w, http.StatusBadGateway, "uhttpd reload failed; restored previous certificate")
		return
	}
	if probeMsg := probeDeviceHTTPS(r.Context(), st.Address, parsed.Fingerprint); probeMsg != "" {
		_ = session.runWriteFixed(opCertRestore)
		writeError(w, http.StatusConflict, probeMsg+"; restored previous certificate")
		return
	}
	_ = session.runWriteFixed(opCertDisarm)

	a.saveDeviceCertRecord(r.Context(), id, map[string]string{
		"source":         "custom",
		"subject":        parsed.Subject,
		"issuer":         parsed.Issuer,
		"not_after":      parsed.NotAfter.Format(time.RFC3339),
		"fingerprint":    parsed.Fingerprint,
		"https_verified": "true",
	})
	if atx, aerr := a.db.Begin(r.Context()); aerr == nil {
		if err := insertAuditEvent(r.Context(), atx, user.ID, "device.https_cert", "device", id,
			map[string]any{"source": "custom", "fingerprint": parsed.Fingerprint, "not_after": parsed.NotAfter.Format(time.RFC3339)}); err == nil {
			_ = atx.Commit(r.Context())
		} else {
			_ = atx.Rollback(r.Context())
		}
	}
	updated, _, _ := a.loadHTTPSCertStatusFromStore(r.Context(), id, time.Now().UTC())
	writeJSON(w, http.StatusOK, map[string]any{"status": updated, "detail": "Certificate installed, verified over TLS on port 443, and confirmed."})
}

func (a *app) applyDeviceHTTPSACME(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_device_https_acme") || !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req httpsCertACMERequest
	if err := decodeJSONBody(w, r, httpsCertMaxBody, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid ACME request")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	if !a.verifyUserPassword(w, r, user.ID, req.AdminPassword, "your password is incorrect") {
		return
	}
	st, code, msg := a.loadHTTPSCertStatusFromStore(r.Context(), id, time.Now().UTC())
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	if strings.TrimSpace(req.ConfirmName) != st.DeviceName {
		writeError(w, http.StatusBadRequest, "type the exact device name to change ACME settings")
		return
	}
	cfg, rMsg := a.readVLANApplyConfig(r.Context(), id)
	if rMsg != "" {
		writeError(w, http.StatusConflict, rMsg)
		return
	}
	ops, undo, changes, pMsg := planACMEConfig(cfg, st.ACMEInstalled, req)
	if pMsg != "" {
		writeError(w, http.StatusBadRequest, pMsg)
		return
	}
	detail, digests := a.applyVLANOps(r.Context(), id, ops, user.ID, "")
	if digests == nil {
		writeError(w, http.StatusConflict, detail)
		return
	}
	if req.Enabled {
		a.saveDeviceCertRecord(r.Context(), id, map[string]string{
			"source":         "acme",
			"subject":        strings.TrimSpace(strings.ToLower(req.Domain)),
			"issuer":         "Let's Encrypt / ACME",
			"https_verified": "false",
		})
	}
	if atx, aerr := a.db.Begin(r.Context()); aerr == nil {
		if err := insertAuditEvent(r.Context(), atx, user.ID, "device.https_acme", "device", id,
			map[string]any{"enabled": req.Enabled, "domain": req.Domain, "changes": len(changes)}); err == nil {
			_ = atx.Commit(r.Context())
		} else {
			_ = atx.Rollback(r.Context())
		}
	}
	updated, _, _ := a.loadHTTPSCertStatusFromStore(r.Context(), id, time.Now().UTC())
	writeJSON(w, http.StatusOK, map[string]any{"status": updated, "detail": detail, "undo_ops": undo})
}

func (a *app) applyDeviceHTTPSRedirect(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "apply_device_https_redirect") || !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req httpsRedirectRequest
	if err := decodeJSONBody(w, r, 1024, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid HTTPS redirect request")
		return
	}
	st, code, msg := a.loadHTTPSCertStatusFromStore(r.Context(), id, time.Now().UTC())
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	if req.RedirectHTTPS {
		if pMsg := probeDeviceHTTPS(r.Context(), st.Address, st.Fingerprint); pMsg != "" {
			writeError(w, http.StatusConflict, "HTTPS only refused: "+pMsg)
			return
		}
	}
	val := "0"
	if req.RedirectHTTPS {
		val = "1"
	}
	ops := []vlanApplyOp{{Kind: "set_option", Config: "uhttpd", Section: "main", Option: "redirect_https", Value: val}}
	user := r.Context().Value(userContextKey).(authUser)
	detail, digests := a.applyVLANOps(r.Context(), id, ops, user.ID, "")
	if digests == nil {
		writeError(w, http.StatusConflict, detail)
		return
	}
	updated, _, _ := a.loadHTTPSCertStatusFromStore(r.Context(), id, time.Now().UTC())
	writeJSON(w, http.StatusOK, map[string]any{"status": updated, "detail": detail})
}

func httpsCertExpiryAttentionItem(deviceID, deviceName, subject string, notAfter, now time.Time) attentionItem {
	expired := now.After(notAfter)
	sev := "warning"
	title := fmt.Sprintf("Device HTTPS certificate expiring soon on %s", deviceName)
	detail := fmt.Sprintf("Certificate for %s expires %s (within 14 days). Upload a new certificate or verify ACME renewal.", subject, notAfter.UTC().Format("2006-01-02"))
	if expired {
		sev = "problem"
		title = fmt.Sprintf("Device HTTPS certificate expired on %s", deviceName)
		detail = fmt.Sprintf("Certificate for %s expired on %s.", subject, notAfter.UTC().Format("2006-01-02"))
	}
	return attentionItem{
		Key:         "https_cert:" + deviceID,
		Severity:    sev,
		Source:      "https_cert",
		Devices:     []attentionDevice{{ID: deviceID, Name: deviceName}},
		Title:       title,
		Detail:      detail,
		Action:      attentionAction{Kind: "navigate", Path: "/settings/" + deviceID + "?page=system", Label: "Open Access"},
		Since:       notAfter,
		Dismissible: false,
	}
}
