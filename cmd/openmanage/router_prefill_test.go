package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBuildRouterPrefill(t *testing.T) {
	out := buildRouterPrefill(routerPrefillInput{
		LANSubnet:    "192.168.1.0/24",
		Gateway:      "192.168.1.1",
		Reservations: []routerPrefillReservation{{IP: "192.168.1.20", Name: "Printer"}},
		DeviceNames:  []string{"Hall AP"},
		Gateways:     []string{"192.168.1.1"},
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
		t.Fatal("one gateway must not raise the double-router card")
	}
}

func TestBuildRouterPrefillDoubleRouter(t *testing.T) {
	out := buildRouterPrefill(routerPrefillInput{
		Gateways: []string{"192.168.1.1", "192.168.0.1", "192.168.1.1"},
	}, time.Now())
	if out.DoubleRouter == nil {
		t.Fatal("two gateways must raise the card")
	}
	if len(out.DoubleRouter.Gateways) != 2 || out.DoubleRouter.Text == "" || len(out.DoubleRouter.Suggestions) == 0 {
		t.Fatalf("card = %+v", out.DoubleRouter)
	}
	if out := buildRouterPrefill(routerPrefillInput{}, time.Now()); out.DoubleRouter != nil {
		t.Fatal("no gateway must not guess a double router")
	}
}

func TestGetRouterPrefill(t *testing.T) {
	a, _ := newWifiTestApp(t)
	rec := httptest.NewRecorder()
	a.getRouterPrefill(rec, attentionTestRequest("GET", "/api/router/prefill", "", "admin", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ticked":false`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestRouterPrefillRoutesAreDarkWhileLocked(t *testing.T) {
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
