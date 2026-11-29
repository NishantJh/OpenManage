package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClassifyRouter(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   routerProbeResult
		want string
	}{
		{"openwrt page", routerProbeResult{HTTPStatus: 200, HTTPBody: `<title>LuCI - OpenWrt</title>`}, "openwrt"},
		{"luci static path", routerProbeResult{HTTPStatus: 200, HTTPBody: `<link href="/luci-static/x.css">`}, "openwrt"},
		{"isp box", routerProbeResult{HTTPStatus: 200, HTTPBody: `<title>Welcome to your router</title>`}, "other"},
		{"dropbear only", routerProbeResult{Banner: "SSH-2.0-dropbear_2022.83\r\n"}, "unknown"},
		{"openssh only", routerProbeResult{Banner: "SSH-2.0-OpenSSH_9.6\r\n"}, "other"},
		{"silent", routerProbeResult{}, "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fp := classifyRouter(c.in)
			if fp.Kind != c.want {
				t.Fatalf("kind = %q, want %q (%s)", fp.Kind, c.want, fp.Label)
			}
			if fp.Label == "" {
				t.Fatal("every verdict needs a plain label")
			}
		})
	}
}

func TestCheckRouterRefusesPublicAddress(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	called := false
	a.routerProbe = func(context.Context, string) routerProbeResult {
		called = true
		return routerProbeResult{}
	}
	rec := httptest.NewRecorder()
	a.checkRouter(rec, attentionTestRequest("POST", "/api/router/check", "", "admin", `{"address":"8.8.8.8"}`))
	if rec.Code != http.StatusBadRequest || called {
		t.Fatalf("public address: %d called=%v %s", rec.Code, called, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	a.checkRouter(rec, attentionTestRequest("POST", "/api/router/check", "", "admin", `{"address":"not-an-ip"}`))
	if rec.Code != http.StatusBadRequest || called {
		t.Fatalf("bad address: %d called=%v", rec.Code, called)
	}
}

func TestCheckRouterStoresVerdict(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	a.routerProbe = func(context.Context, string) routerProbeResult {
		return routerProbeResult{HTTPStatus: 200, HTTPBody: `<title>LuCI</title>`}
	}
	rec := httptest.NewRecorder()
	a.checkRouter(rec, attentionTestRequest("POST", "/api/router/check", "", "admin", `{"address":"192.168.1.1"}`))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"openwrt"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var kind, address string
	if err := a.db.QueryRow(context.Background(), `SELECT fingerprint_kind, fingerprint_address FROM router_settings WHERE id=TRUE`).Scan(&kind, &address); err != nil {
		t.Fatal(err)
	}
	if kind != "openwrt" || address != "192.168.1.1" {
		t.Fatalf("stored kind=%q address=%q", kind, address)
	}
}

func TestProbeRouterSendsNoCredentials(t *testing.T) {
	t.Parallel()
	var method, auth, cookie, userAgent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, auth, cookie, userAgent = r.Method, r.Header.Get("Authorization"), r.Header.Get("Cookie"), r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`<title>LuCI</title>`))
	}))
	defer srv.Close()
	address := strings.TrimPrefix(srv.URL, "http://")
	_ = probeRouter(context.Background(), address)
	if method != http.MethodGet {
		t.Fatalf("method = %q", method)
	}
	if auth != "" || cookie != "" {
		t.Fatalf("credentials sent: auth=%q cookie=%q", auth, cookie)
	}
	if userAgent == "" {
		t.Fatal("the check should identify itself")
	}
}
