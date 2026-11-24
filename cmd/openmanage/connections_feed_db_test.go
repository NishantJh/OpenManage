package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// C3 feed: the stored observations the topology poll already writes become evidence and links,
// GET /api/network/links serves them, /api/network-state carries them, and a restart (a new app
// on the same database) still sees them.
func TestNetworkLinksAPIAndRestart(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	var routerID, apID string
	for _, q := range []struct {
		sql  string
		dest *string
	}{
		{`INSERT INTO devices(name,address,role) VALUES('Router','192.168.1.1','router') RETURNING id::text`, &routerID},
		{`INSERT INTO devices(name,address,role) VALUES('Hall AP','192.168.1.2','access_point') RETURNING id::text`, &apID},
	} {
		if err := db.QueryRow(ctx, q.sql).Scan(q.dest); err != nil {
			t.Fatal(err)
		}
	}
	arp := map[string]string{"192.168.1.1": macR, "192.168.1.2": macA1}
	routerObs := topoDev(routerID, "192.168.1.1", "router", []string{"lan1"}, arp, map[string]string{macA1: "lan1"})
	apObs := topoDev(apID, "192.168.1.2", "access_point", []string{"lan1"}, arp, map[string]string{macR: "lan1"})
	a := &app{db: db}
	a.ingestPortObservation(ctx, ingestSourceRefresh, routerID, routerObs.Obs)
	a.ingestPortObservation(ctx, ingestSourceRefresh, apID, apObs.Obs)
	a.refreshNetworkLinks(ctx)

	links, err := loadLinks(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 {
		t.Fatalf("links = %+v, want one AP uplink", links)
	}
	l := links[0]
	if l.ChildKind != linkDevice || l.ChildID != apID || l.ParentKind != linkDevice || l.ParentID != routerID ||
		l.ParentPort != "lan1" || l.ChildPort != "lan1" || l.State != linkInferred || l.Source != linkSourceFDB {
		t.Fatalf("link = %+v", l)
	}
	var evidence int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM network_link_evidence WHERE child_id=$1 AND parent_id=$2`, apID, routerID).Scan(&evidence); err != nil || evidence == 0 {
		t.Fatalf("evidence rows = %d, err %v", evidence, err)
	}
	// A second poll of the same tables does not duplicate the evidence.
	a.refreshNetworkLinks(ctx)
	var evidenceAgain int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM network_link_evidence WHERE child_id=$1 AND parent_id=$2`, apID, routerID).Scan(&evidenceAgain); err != nil || evidenceAgain != evidence {
		t.Fatalf("evidence after a repeat poll = %d, want %d (err %v)", evidenceAgain, evidence, err)
	}

	// GET /api/network/links: any signed-in role may read it; anonymous is refused.
	rec := httptest.NewRecorder()
	a.listNetworkLinks(rec, attentionTestRequest(http.MethodGet, "/api/network/links", "u1", "readonly", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("links API: %d %s", rec.Code, rec.Body)
	}
	var apiLinks []networkLink
	if err := json.Unmarshal(rec.Body.Bytes(), &apiLinks); err != nil || len(apiLinks) != 1 || apiLinks[0].ChildID != apID {
		t.Fatalf("links API body = %s (err %v)", rec.Body, err)
	}
	rec = httptest.NewRecorder()
	a.listNetworkLinks(rec, httptest.NewRequest(http.MethodGet, "/api/network/links", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous links API: %d", rec.Code)
	}

	// The snapshot carries the same links. A new app on the same database is the restart:
	// nothing is held in memory, so the rows must still be there.
	restarted := &app{db: db}
	state, err := restarted.loadNetworkState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Links) != 1 || state.Links[0].ChildID != apID || state.Links[0].State != linkInferred {
		t.Fatalf("snapshot links after restart = %+v", state.Links)
	}

	// A user-set link always wins. Evidence now sees the AP on router lan1, the user said lan2:
	// the row becomes conflict, keeps the user's port and survives another restart.
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: apID, ChildPort: "lan1",
		ParentKind: linkDevice, ParentID: routerID, ParentPort: "lan2", Medium: mediumCable, Source: linkSourceWiring}, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	a.refreshNetworkLinks(ctx)
	links, err = loadLinks(ctx, db)
	if err != nil || len(links) != 1 {
		t.Fatalf("after confirmed link: %+v, err %v", links, err)
	}
	if links[0].State != linkConflict || links[0].ParentPort != "lan2" || links[0].Source != linkSourceWiring {
		t.Fatalf("conflict row lost the user's answer: %+v", links[0])
	}
	restarted = &app{db: db}
	state, err = restarted.loadNetworkState(ctx)
	if err != nil || len(state.Links) != 1 || state.Links[0].State != linkConflict {
		t.Fatalf("conflict after restart = %+v, err %v", state.Links, err)
	}
}
