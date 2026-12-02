package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func makeTestCertPair(t *testing.T, hosts []string, notBefore, notAfter time.Time) (certPEM, keyPEM string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var ips []net.IP
	var dns []string
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			ips = append(ips, ip)
		} else {
			dns = append(dns, h)
		}
	}
	cn := "openwrt"
	if len(hosts) > 0 {
		cn = hosts[0]
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(42),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  ips,
		DNSNames:     dns,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return certPEM, keyPEM
}

func TestValidateCustomHTTPSCert(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	certA, keyA := makeTestCertPair(t, []string{"192.168.1.1", "router.lan"}, now.Add(-time.Hour), now.Add(30*24*time.Hour))
	_, keyB := makeTestCertPair(t, []string{"192.168.1.1"}, now.Add(-time.Hour), now.Add(30*24*time.Hour))

	// Valid cert matching IP & hostname passes.
	parsed, msg := validateCustomHTTPSCert(certA, keyA, "192.168.1.1", "router", now)
	if msg != "" {
		t.Fatalf("expected valid cert to pass, got %q", msg)
	}
	if parsed.Fingerprint == "" || parsed.Subject != "192.168.1.1" {
		t.Fatalf("unexpected parsed metadata: %#v", parsed)
	}

	// Mismatched key refused.
	if _, msg := validateCustomHTTPSCert(certA, keyB, "192.168.1.1", "router", now); !strings.Contains(msg, "do not match") {
		t.Fatalf("mismatched key must be refused, got %q", msg)
	}

	// Expired cert refused.
	expCert, expKey := makeTestCertPair(t, []string{"192.168.1.1"}, now.Add(-48*time.Hour), now.Add(-time.Hour))
	if _, msg := validateCustomHTTPSCert(expCert, expKey, "192.168.1.1", "router", now); !strings.Contains(msg, "expired") {
		t.Fatalf("expired cert must be refused, got %q", msg)
	}

	// SAN/CN mismatch refused.
	if _, msg := validateCustomHTTPSCert(certA, keyA, "10.0.0.1", "other", now); !strings.Contains(msg, "does not match") {
		t.Fatalf("host mismatch must be refused, got %q", msg)
	}
}

func TestPlanACMEConfigAndValidation(t *testing.T) {
	t.Parallel()
	cfg := uciConfig{"uhttpd.main": "uhttpd"}
	// Missing acme package refused.
	if _, _, _, msg := planACMEConfig(cfg, false, httpsCertACMERequest{
		Enabled: true, Domain: "router.example.com", ValidationMethod: "webroot",
	}); !strings.Contains(msg, "acme package") {
		t.Fatalf("expected missing acme package refusal, got %q", msg)
	}

	// Local .lan domain or IP refused for ACME.
	for _, bad := range []string{"router.lan", "192.168.1.1", "*.example.com"} {
		if _, _, _, msg := planACMEConfig(cfg, true, httpsCertACMERequest{
			Enabled: true, Domain: bad, ValidationMethod: "webroot",
		}); msg == "" {
			t.Errorf("bad ACME domain %q must be refused", bad)
		}
	}

	ops, undo, changes, msg := planACMEConfig(cfg, true, httpsCertACMERequest{
		Enabled: true, Domain: "router.example.com", ValidationMethod: "dns",
	})
	if msg != "" || len(ops) == 0 || len(undo) == 0 || len(changes) == 0 {
		t.Fatalf("expected valid ACME plan, got msg=%q ops=%d undo=%d changes=%d", msg, len(ops), len(undo), len(changes))
	}
}

func TestHTTPSCertAdminOnlyAndExpiryAttention(t *testing.T) {
	t.Parallel()
	id := "00000000-0000-4000-8000-000000000003"
	for _, role := range []string{"operator", "readonly"} {
		for name, h := range map[string]http.HandlerFunc{
			"get":      (&app{}).getDeviceHTTPSCert,
			"preview":  (&app{}).previewDeviceHTTPSCert,
			"apply":    (&app{}).applyDeviceHTTPSCert,
			"acme":     (&app{}).applyDeviceHTTPSACME,
			"redirect": (&app{}).applyDeviceHTTPSRedirect,
		} {
			req := httptest.NewRequest("POST", "/api/devices/"+id+"/https-cert/preview", strings.NewReader(`{}`))
			req.SetPathValue("id", id)
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
			rec := httptest.NewRecorder()
			h(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s/%s: status %d", name, role, rec.Code)
			}
		}
	}

	now := time.Now().UTC()
	soon := httpsCertExpiryAttentionItem(id, "Router", "router.example.com", now.Add(7*24*time.Hour), now)
	if soon.Severity != "warning" || !strings.Contains(soon.Title, "expiring soon") {
		t.Fatalf("14-day expiry item unexpected: %#v", soon)
	}
	expired := httpsCertExpiryAttentionItem(id, "Router", "router.example.com", now.Add(-time.Hour), now)
	if expired.Severity != "problem" || !strings.Contains(expired.Title, "expired") {
		t.Fatalf("expired cert item unexpected: %#v", expired)
	}
}
