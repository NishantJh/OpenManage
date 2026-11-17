package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func tidyKinds(its []tidyItem) string {
	var k []string
	for _, i := range its {
		k = append(k, i.Kind+":"+i.Key)
	}
	return strings.Join(k, ",")
}

func TestTidyItems(t *testing.T) {
	now := time.Now()
	f := tidyFacts{Now: now, ExistingDevice: map[string]string{"d1": "Hall"},
		ExcludedSSIDs: []string{"IoT", "Old"}, KnownSSIDs: map[string]bool{"IoT": true},
		Clients:       []tidyClient{{"k1", "TV", "aa:bb", now.AddDate(0, 0, -100)}, {"k2", "Phone", "cc:dd", now.AddDate(0, 0, -5)}, {"k3", "", "ee:ff", now.AddDate(0, 0, -200)}},
		PlacedDevices: []string{"d1", "gone"}}
	if got := tidyKinds(tidyItems(f)); got != "client_label:k1,placement:gone,roaming_skip:Old" {
		t.Fatalf("got %s", got)
	}
	f.KnownSSIDs = map[string]bool{} // no stored Wi-Fi config: nothing is known gone
	if strings.Contains(tidyKinds(tidyItems(f)), "roaming_skip") {
		t.Fatal("asked about SSIDs with no stored config")
	}
}

func TestTidyUpAnswers(t *testing.T) {
	db := newEnrollmentTestDB(t)
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	deviceID, userID := seedDeviceAndUser(t, db)
	ctx := context.Background()
	a := &app{db: db}
	if _, fail := a.ingestConfigExportAs(ctx, ingestSourcePoll, deviceID, "", false,
		uciCoreFixture+"package wireless\n\nconfig wifi-device 'radio0'\n\toption band '5g'\n\nconfig wifi-iface 'main'\n\toption device 'radio0'\n\toption ssid 'Home'\n"); fail != nil {
		t.Fatalf("ingest: %v", fail)
	}
	for _, s := range []string{"Home", "Gone"} {
		_, _ = db.Exec(ctx, `INSERT INTO wifi_roaming_excluded(ssid) VALUES($1) ON CONFLICT DO NOTHING`, s)
	}
	gone := "00000000-0000-4000-8000-000000000001"
	lay, _ := json.Marshal(floorLayout{Placements: []floorPlacement{{DeviceID: deviceID}, {DeviceID: gone}}})
	_, _ = db.Exec(ctx, `UPDATE floor_plan SET layout=$1 WHERE id=TRUE`, lay)
	_, _ = db.Exec(ctx, `INSERT INTO user_facts(kind,key) VALUES('wiring',$1)`, gone)
	items, err := a.openTidyItems(ctx)
	if err != nil || tidyKinds(items) != "placement:"+gone+",roaming_skip:Gone" {
		t.Fatalf("items: %s %v", tidyKinds(items), err)
	}
	var n int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM user_facts WHERE key=$1`, gone).Scan(&n)
	if n != 0 {
		t.Fatal("orphan ledger row kept")
	}
	answer := func(it tidyItem, choice string) int {
		body := `{"kind":"` + it.Kind + `","key":"` + it.Key + `","choice":"` + choice + `"}`
		rec := httptest.NewRecorder()
		a.answerTidyUp(rec, attentionTestRequest(http.MethodPost, "/api/tidy-up/answer", userID, "admin", body))
		return rec.Code
	}
	rec := httptest.NewRecorder()
	a.getTidyUp(rec, attentionTestRequest(http.MethodGet, "/api/tidy-up", userID, "admin", ""))
	if !strings.Contains(rec.Body.String(), `"count":2`) {
		t.Fatalf("get: %s", rec.Body.String())
	}
	// Keep: row stays, card goes quiet.
	if c := answer(items[0], "keep"); c != http.StatusNoContent {
		t.Fatalf("keep: %d", c)
	}
	var raw []byte
	_ = db.QueryRow(ctx, `SELECT layout FROM floor_plan WHERE id=TRUE`).Scan(&raw)
	if !strings.Contains(string(raw), gone) {
		t.Fatal("keep removed the placement")
	}
	if rest, _ := a.openTidyItems(ctx); tidyKinds(rest) != "roaming_skip:Gone" {
		t.Fatalf("after keep: %s", tidyKinds(rest))
	}
	// Remove: only that row goes. Stale card is refused.
	if c := answer(items[1], "remove"); c != http.StatusNoContent {
		t.Fatalf("remove: %d", c)
	}
	_ = db.QueryRow(ctx, `SELECT count(*) FROM wifi_roaming_excluded`).Scan(&n)
	if n != 1 {
		t.Fatalf("excluded left: %d", n)
	}
	if c := answer(items[1], "remove"); c != http.StatusConflict {
		t.Fatalf("stale: %d", c)
	}
	if c := answer(tidyItem{Kind: tidyRoamingSkip, Key: "Home"}, "remove"); c != http.StatusConflict {
		t.Fatalf("in-use SSID removable: %d", c)
	}
}
