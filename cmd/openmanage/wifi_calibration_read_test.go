package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// calOutput is one access point's answer: assoc != 0 means the phone is connected there, heard != 0
// that usteer only hears it.
func calOutput(mac string, assoc, heard int) string {
	usteer, clients := `{}`, `{}`
	if heard != 0 {
		usteer = fmt.Sprintf(`{"%s":{"hostapd.phy0-ap0":{"connected":false,"signal":%d}}}`, mac, heard)
	}
	if assoc != 0 {
		clients = fmt.Sprintf(`{"%s":{"signal":%d,"assoc":true,"authorized":true}}`, mac, assoc)
	}
	return "##stations\n##usteer\n" + usteer + "\n@@ hostapd.phy0-ap0\n{\"freq\":2412,\"clients\":" + clients + "}\n@@ wifi\n{}\n"
}

// Every outcome of a capture is named: heard by one (kept for the coverage map, not for telling
// rooms apart), by none, an access point that cannot be read and one without usteer.
func TestCalibrationCaptureSaysWhatEachAccessPointHeard(t *testing.T) {
	a, ids := newWifiTestApp(t)
	putTestLayout(t, a, ids)
	ctx := context.Background()
	if err := a.db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('admin','not-a-real-hash','admin') RETURNING id::text`).Scan(&calUserID); err != nil {
		t.Fatal(err)
	}
	p := phone(9)
	if err := a.applyClientPoll(ctx, ids["AP1"], []polledClient{{MAC: p.MAC, Interface: "phy0-ap0", Signal: intp(-50)}}); err != nil {
		t.Fatal(err)
	}
	_, got := rawClientList(t, a)
	answers := map[string]string{}
	a.calRead = func(_ context.Context, id string) (string, error) {
		if out, ok := answers[id]; ok {
			return out, nil
		}
		return "", errors.New("offline")
	}
	capture := func() (saved bool, status map[string]string) {
		t.Helper()
		rec := httptest.NewRecorder()
		a.addCalibration(rec, calReq("POST", "/api/wifi/calibration", map[string]string{"client": got[0].ID, "room_id": "hall"}, "operator"))
		var body struct {
			Saved bool                 `json:"saved"`
			APs   []calibrationHearing `json:"access_points"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
			t.Fatalf("capture: %d %s", rec.Code, rec.Body)
		}
		status = map[string]string{}
		for _, h := range body.APs {
			status[h.Name] = h.Status
		}
		return body.Saved, status
	}

	answers[ids["AP1"]] = calOutput(p.MAC, 0, 0)
	if saved, st := capture(); saved || st["AP1"] != calNotHeard || st["AP2"] != calFailed {
		t.Fatalf("heard by none: saved=%v %v", saved, st)
	}
	answers[ids["AP1"]] = calOutput(p.MAC, -50, 0)
	answers[ids["AP2"]] = "##stations\n##usteer\n@@ hostapd.phy0-ap0\n{\"freq\":2412,\"clients\":{}}\n"
	if saved, st := capture(); !saved || st["AP1"] != calHeard || st["AP2"] != calNoUsteer {
		t.Fatalf("heard by one: saved=%v %v", saved, st)
	}
	rec := httptest.NewRecorder()
	a.listCalibration(rec, calReq("GET", "/api/wifi/calibration", nil, "readonly"))
	var cal []calibrationRoom
	if json.Unmarshal(rec.Body.Bytes(), &cal) != nil || cal[0].Samples != 0 || cal[0].Weak != 1 || cal[0].Ready {
		t.Fatalf("one access point must not make a room ready: %s", rec.Body)
	}
}
