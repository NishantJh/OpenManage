package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBuildRouterPrefill(t *testing.T) {
	t.Parallel()
	out := buildRouterPrefill(routerPrefillInput{
		LANSubnet:    "192.168.1.0/24",
		Gateway:      "192.168.1.1",
		Reservations: []routerPrefillReservation{{IP: "192.168.1.20", Name: "Printer"}},
		DeviceNames:  []string{"Hall AP"},
	}, time.Now())
	if len(out.Replace) != 4 {
		t.Fatalf("fields = %+v", out.Replace)
	}
	for _, f := range out.Replace {
		if f.Ticked {
			t.Fatalf("a prefill row was ticked: %+v", f)
		}
		if f.Source == "" {
			t.Fatalf("a prefill row has no source: %+v", f)
		}
	}
	if out.DoubleRouter != nil {
		t.Fatal("no WAN address must not raise the double-router card")
	}
	// AP LAN gateways are not WAN addresses: several APs listing the same home gateway is
	// normal and must not raise the card.
	if out := buildRouterPrefill(routerPrefillInput{Gateway: "192.168.1.1"}, time.Now()); out.DoubleRouter != nil {
		t.Fatal("an AP LAN gateway must not raise the double-router card")
	}
}

func TestBuildRouterPrefillDoubleRouter(t *testing.T) {
	t.Parallel()
	out := buildRouterPrefill(routerPrefillInput{
		WANAddresses: []string{"192.168.1.1", "100.64.0.1", "192.168.1.1"},
	}, time.Now())
	if out.DoubleRouter == nil {
		t.Fatal("a private or CGNAT WAN address must raise the card")
	}
	if len(out.DoubleRouter.Gateways) != 2 || out.DoubleRouter.Text == "" || len(out.DoubleRouter.Suggestions) == 0 {
		t.Fatalf("card = %+v", out.DoubleRouter)
	}
	if out := buildRouterPrefill(routerPrefillInput{WANAddresses: []string{"8.8.8.8"}}, time.Now()); out.DoubleRouter != nil {
		t.Fatal("a public WAN address must not raise the card")
	}
	if out := buildRouterPrefill(routerPrefillInput{}, time.Now()); out.DoubleRouter != nil {
		t.Fatal("no WAN address must not guess a double router")
	}
}

func TestBuildRouterPrefillSortsRows(t *testing.T) {
	t.Parallel()
	out := buildRouterPrefill(routerPrefillInput{
		Reservations: []routerPrefillReservation{
			{IP: "192.168.1.30", Name: "Zed"},
			{IP: "192.168.1.20", Name: "Printer"},
		},
		DeviceNames: []string{"Hall AP", "Attic AP"},
	}, time.Now())
	for i := 1; i < len(out.Replace); i++ {
		a, b := out.Replace[i-1], out.Replace[i]
		if a.Field > b.Field || (a.Field == b.Field && a.Value > b.Value) {
			t.Fatalf("rows are not sorted: %+v", out.Replace)
		}
	}
}

func TestGetRouterPrefill(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	rec := httptest.NewRecorder()
	a.getRouterPrefill(rec, attentionTestRequest("GET", "/api/router/prefill", "", "admin", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ticked":false`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestRouterPrefillRoutesAreDarkWhileLocked(t *testing.T) {
	t.Parallel()
	if apOnlyUnlocked {
		t.Skip("gate is unlocked; the route is expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	for _, p := range paths {
		if strings.Contains(p, "/api/router/prefill") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
}
