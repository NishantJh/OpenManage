package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Enrolling a device, adding an access point and rebooting need the signed-in user's password again
// (security review S2 list). A missing or wrong password is 403 and nothing reaches the device.
func TestEnrollBootstrapRebootNeedAdminPassword(t *testing.T) {
	db := newEnrollmentTestDB(t)
	deviceID, userID := seedDeviceAndUser(t, db)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x37}, 32)))
	a := &app{db: db}

	call := func(h http.HandlerFunc, path, body string) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.SetPathValue("id", deviceID)
		req.RemoteAddr = "192.0.2.10:1234"
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: userID, Role: "admin"}))
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec.Code
	}
	cases := []struct {
		name string
		h    http.HandlerFunc
		path string
		body string
	}{
		{"enroll", a.enrollDevice, "/api/devices/x/enroll",
			`{"username":"root","private_key":"k","expected_fingerprint":"SHA256:x"%s}`},
		{"bootstrap", a.bootstrapDevice, "/api/device-bootstrap",
			`{"address":"192.168.1.9","password":"devpw","expected_fingerprint":"SHA256:x"%s}`},
		{"reboot", a.runMaintenanceOp, "/api/devices/x/maintenance",
			`{"op":"reboot","confirm_disruptive":true,"confirm_name":"test-router"%s}`},
	}
	for _, c := range cases {
		if got := call(c.h, c.path, strings.Replace(c.body, "%s", "", 1)); got != http.StatusForbidden {
			t.Errorf("%s without admin_password = %d, want 403", c.name, got)
		}
		if got := call(c.h, c.path, strings.Replace(c.body, "%s", `,"admin_password":"wrong"`, 1)); got != http.StatusForbidden {
			t.Errorf("%s with wrong admin_password = %d, want 403", c.name, got)
		}
	}
}
