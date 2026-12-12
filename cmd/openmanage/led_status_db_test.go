package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func ledReq(a *app, method, deviceID, body string, user authUser, h http.HandlerFunc) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/devices/"+deviceID+"/led-status", strings.NewReader(body))
	req.SetPathValue("id", deviceID)
	req = req.WithContext(context.WithValue(req.Context(), userContextKey, user))
	w := httptest.NewRecorder()
	h(w, req)
	return w
}

func TestLEDStatusSettingsRoundTrip(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	a := &app{db: db}
	admin := authUser{ID: userID, Role: "admin"}
	ctx := context.Background()

	// No LED stored yet: the page says why and the save is refused.
	w := ledReq(a, "GET", deviceID, "", admin, a.getLEDStatus)
	var v ledStatusView
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || w.Code != 200 || v.Available || v.Reason == "" {
		t.Fatalf("empty: %d %s", w.Code, w.Body.String())
	}
	if w = ledReq(a, "PUT", deviceID, `{"enabled":true,"group":"","judge":"internet"}`, admin, a.putLEDStatus); w.Code != 400 {
		t.Fatalf("no LED must refuse: %d", w.Code)
	}

	a.ingestBoardFacts(ctx, ingestSourcePoll, deviceID, parseBoardFacts("@@board\n{\"model\":{\"id\":\"x\"}}\n@@leds\n"+
		"green:status|[none] timer pattern|1|1|\nred:status|[none] timer|0|1|\n"))
	if w = ledReq(a, "PUT", deviceID, `{"enabled":true,"group":"nope","judge":"internet"}`, admin, a.putLEDStatus); w.Code != 400 {
		t.Fatalf("unknown group: %d", w.Code)
	}
	if w = ledReq(a, "PUT", deviceID, `{"enabled":true,"group":"status","judge":"bad"}`, admin, a.putLEDStatus); w.Code != 400 {
		t.Fatalf("bad judge: %d", w.Code)
	}
	if w = ledReq(a, "PUT", deviceID, `{"enabled":true,"group":"status","judge":"gateway","mapping":{"ok":{"color":"pink","pattern":"steady"}}}`, admin, a.putLEDStatus); w.Code != 400 {
		t.Fatalf("bad mapping: %d", w.Code)
	}
	if w = ledReq(a, "PUT", deviceID, `{"enabled":true,"group":"status","judge":"gateway"}`, admin, a.putLEDStatus); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body.String())
	}
	c, err := a.loadLEDConfig(ctx, deviceID)
	if err != nil || !c.Enabled || c.Judge != "gateway" || c.Mapping != nil || len(c.Originals) != 2 || c.Originals[0].LED != "green:status" || c.Originals[0].Trigger != "none" {
		t.Fatalf("saved %+v err %v", c, err)
	}
	a.ingestLightState(ctx, deviceID, ledNoInternet, ledProbe{GatewayOK: true})
	w = ledReq(a, "GET", deviceID, "", authUser{ID: userID, Role: "readonly"}, a.getLEDStatus)
	v = ledStatusView{}
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || !v.Available || !v.Enabled || v.CurrentState != ledNoInternet || len(v.States) != 5 || v.Group != "status" || v.Judge != "gateway" {
		t.Fatalf("view: %s", w.Body.String())
	}
	// A custom mapping is kept and reported.
	m := defaultLEDMapping(ledGroup{CanColor: true})
	m[ledOK] = ledStyle{"blue", "slow"}
	body, _ := json.Marshal(ledPutBody{Enabled: true, Group: "status", Judge: "internet", Mapping: &m})
	if w = ledReq(a, "PUT", deviceID, string(body), admin, a.putLEDStatus); w.Code != 200 {
		t.Fatalf("custom: %d %s", w.Code, w.Body.String())
	}
	if c, _ = a.loadLEDConfig(ctx, deviceID); c.Mapping[ledOK].Color != "blue" || len(c.Originals) != 2 {
		t.Fatalf("custom saved %+v", c)
	}
	// Try needs the light on and a listed state; a read-only user may not change anything.
	if w = ledReq(a, "PUT", deviceID, `{"enabled":false}`, authUser{ID: userID, Role: "readonly"}, a.putLEDStatus); w.Code != 403 {
		t.Fatalf("readonly put: %d", w.Code)
	}
	if w = ledReq(a, "POST", deviceID, `{"state":"purple"}`, admin, a.tryLEDStatus); w.Code != 400 {
		t.Fatalf("bad state: %d", w.Code)
	}
}
