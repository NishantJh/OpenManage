package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const hostKeyTestID = "00000000-0000-4000-8000-000000000001"

func hostKeyCall(h func(http.ResponseWriter, *http.Request), role, id, body string) int {
	req := httptest.NewRequest(http.MethodPost, "/api/devices/"+id+"/host-key", strings.NewReader(body))
	req.SetPathValue("id", id)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: role}))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec.Code
}

func TestHostKeyRoutesAreAdminOnlyAndValidateInput(t *testing.T) {
	a := &app{}
	for name, h := range map[string]func(http.ResponseWriter, *http.Request){"check": a.checkDeviceHostKey, "accept": a.acceptDeviceHostKey} {
		if c := hostKeyCall(h, "operator", hostKeyTestID, "{}"); c != http.StatusForbidden {
			t.Errorf("%s: operator got %d", name, c)
		}
		if c := hostKeyCall(h, "admin", "nope", "{}"); c != http.StatusBadRequest {
			t.Errorf("%s: bad id got %d", name, c)
		}
	}
	if c := hostKeyCall(a.acceptDeviceHostKey, "admin", hostKeyTestID, `{"fingerprint":"x"}`); c != http.StatusBadRequest {
		t.Errorf("short fingerprint got %d", c)
	}
}

func TestHostKeyChangedMessageIsPlain(t *testing.T) {
	if hostKeyChangedCode != "host_key_changed" || strings.ContainsAny(hostKeyChangedText, "{}") {
		t.Fatal("unexpected host key changed answer")
	}
}
