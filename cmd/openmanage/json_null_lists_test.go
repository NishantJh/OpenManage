package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

// TestMainGETEndpointsHaveNoNullLists walks the main GET endpoints with an empty database
// and fails when any response value has a nil slice or map. A nil slice encodes as null and
// the web calls .length on it, which blanks the page.
func TestMainGETEndpointsHaveNoNullLists(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	var userID string
	if err := db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role)
		VALUES($1,'not-a-real-hash','admin') RETURNING id::text`,
		"null-list-"+time.Now().Format("150405.000000")).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	a := &app{db: db}
	user := authUser{ID: userID, Role: "admin"}

	endpoints := []struct {
		name string
		path string
		fn   func(http.ResponseWriter, *http.Request)
	}{
		{"devices", "/api/devices", a.listDevices},
		{"audit", "/api/audit", a.listAudit},
		{"maintenance-ops", "/api/maintenance-ops", a.listMaintenanceOps},
		{"package-sources", "/api/package-sources", a.listPackageSources},
		{"firmware-releases", "/api/firmware/releases", a.listFirmwareReleases},
		{"firmware-rollouts", "/api/firmware/rollouts", a.listFirmwareRollouts},
		{"firmware-qualifications", "/api/firmware/hardware-qualifications", a.listFirmwareHardwareQualifications},
		{"device-changes", "/api/device-changes", a.listDeviceChanges},
		{"attention", "/api/attention", a.listAttention},
		{"network-links", "/api/network/links", a.listNetworkLinks},
		{"connection-asks", "/api/connections/asks", a.listConnectionAsks},
		{"network-switches", "/api/network/switches", a.listNetworkSwitches},
		{"vlan-path-tests", "/api/network/vlan-path-tests", a.listVLANPathTests},
		{"vlan-applies", "/api/network/vlan-applies", a.listVLANApplies},
		{"chat-destinations", "/api/chat-destinations", a.listChatDestinations},
		{"users", "/api/users", a.listUsers},
		{"api-tokens", "/api/api-tokens", a.listAPITokens},
		{"wifi-schedules", "/api/wifi/schedules", a.getWifiSchedules},
		{"shared-settings", "/api/shared-settings", a.listSharedSettings},
		{"shared-wifi", "/api/shared-wifi", a.listSharedWifi},
		{"guest-wifi", "/api/guest-wifi", a.listGuestWifiGroups},
		{"roaming-runs", "/api/wifi/roaming-profile/runs", a.listRoamingRuns},
		{"roaming-excluded", "/api/wifi/roaming-excluded", a.getWifiRoamingExcluded},
		{"triage-runbooks", "/api/triage/runbooks", a.listTriageRunbooks},
		{"network-topology", "/api/network/topology", a.getNetworkTopology},
		{"network-state", "/api/network-state", a.getNetworkState},
		{"status-settings", "/api/status/settings", a.getStatusSettings},
		{"firmware-settings", "/api/firmware/settings", a.getFirmwareSettings},
		{"ui-prefs", "/api/preferences/ui", a.getUIPrefs},
		{"totp-status", "/api/auth/totp", a.totpStatus},
		{"guest-bot", "/api/guest-bot", a.getGuestBot},
	}

	covered := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		ep := ep
		t.Run(ep.name, func(t *testing.T) {
			writeJSONTestHook = func(v any) {
				if path := firstNilList(reflect.ValueOf(v), ""); path != "" {
					t.Errorf("%s %s: nil list/map at %s (encodes as null)", ep.name, ep.path, path)
				}
			}
			defer func() { writeJSONTestHook = nil }()
			req := httptest.NewRequest(http.MethodGet, ep.path, nil)
			req = req.WithContext(context.WithValue(req.Context(), userContextKey, user))
			rec := httptest.NewRecorder()
			ep.fn(rec, req)
			if rec.Code >= 500 {
				t.Fatalf("%s %s: status %d: %s", ep.name, ep.path, rec.Code, rec.Body.String())
			}
			if !json.Valid(rec.Body.Bytes()) {
				t.Fatalf("%s %s: invalid JSON: %s", ep.name, ep.path, rec.Body.String())
			}
		})
		covered = append(covered, ep.path)
	}
	t.Logf("covered %d endpoints: %v", len(covered), covered)
}

var jsonMarshaler = reflect.TypeOf((*json.Marshaler)(nil)).Elem()

// firstNilList returns the field path of the first nil slice or map, or "".
func firstNilList(v reflect.Value, path string) string {
	if !v.IsValid() {
		return ""
	}
	t := v.Type()
	if t.Implements(jsonMarshaler) || reflect.PointerTo(t).Implements(jsonMarshaler) {
		return ""
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return ""
		}
		return firstNilList(v.Elem(), path)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			f := t.Field(i)
			if f.PkgPath != "" {
				continue
			}
			name := f.Name
			if tag := f.Tag.Get("json"); tag != "" && tag != "-" {
				if comma := indexByte(tag, ','); comma >= 0 {
					tag = tag[:comma]
				}
				if tag != "" {
					name = tag
				}
			}
			if p := firstNilList(v.Field(i), path+"."+name); p != "" {
				return p
			}
		}
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return ""
		}
		if v.IsNil() {
			return path
		}
		for i := 0; i < v.Len(); i++ {
			if p := firstNilList(v.Index(i), path+"[]"); p != "" {
				return p
			}
		}
	case reflect.Map:
		if v.IsNil() {
			return path
		}
		iter := v.MapRange()
		for iter.Next() {
			if p := firstNilList(iter.Value(), path+"{}"); p != "" {
				return p
			}
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if p := firstNilList(v.Index(i), path+"[]"); p != "" {
				return p
			}
		}
	}
	return ""
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}
