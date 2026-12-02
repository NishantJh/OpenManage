package main

import (
	"net/http/httptest"
	"testing"
)

// While apOnlyUnlocked is false requireRouter must return true before it touches the database,
// so no shipped route changes behaviour (docs/ap-only-mode.md).
func TestRequireRouterIsOpenWhileLocked(t *testing.T) {
	t.Parallel()
	if apOnlyUnlocked {
		t.Skip("gate open")
	}
	a := &app{}
	r := httptest.NewRequest("POST", "/api/ipam/reservations", nil)
	w := httptest.NewRecorder()
	if !a.requireRouter(w, r, "dhcp_reservation") {
		t.Fatal("requireRouter must not refuse while AP-only mode is locked")
	}
	if w.Code != 200 {
		t.Fatalf("locked requireRouter wrote a response: %d", w.Code)
	}
}
