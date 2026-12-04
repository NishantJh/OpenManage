package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/connections"
)

// resolverTestApp gives a router and one AP with fresh stored observations, the shape the
// topology poll leaves behind.
func resolverTestApp(t *testing.T) (*app, string, string) {
	t.Helper()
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
	return a, routerID, apID
}

// C3 feed: the stored observations the topology poll already writes become evidence and links,
// GET /api/network/links serves them, /api/network-state carries them, and a restart (a new app
// on the same database) still sees them.
func TestNetworkLinksAPIAndRestart(t *testing.T) {
	t.Parallel()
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

// C8 writes child_kind='client' rows from the usage poll. The resolver never receives clients
// here, so its delete pass must stay inside child_kind='device' (B2).
func TestClientLinkSurvivesResolverPass(t *testing.T) {
	t.Parallel()
	a, routerID, _ := resolverTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO network_links
		(child_kind,child_id,parent_kind,parent_id,parent_port,medium,state,confidence,source)
		VALUES('client','client-hash','device',$1,'lan1','cable','inferred',55,'fdb')`, routerID); err != nil {
		t.Fatal(err)
	}
	a.refreshNetworkLinks(ctx)
	var state string
	if err := a.db.QueryRow(ctx, `SELECT state FROM network_links WHERE child_kind='client' AND child_id='client-hash'`).Scan(&state); err != nil {
		t.Fatalf("client row did not survive the resolver: %v", err)
	}
	if state != linkInferred {
		t.Fatalf("client state = %q, want inferred", state)
	}
}

// A confirmed row that no longer exists must not be re-inserted by a stale resolver output,
// and a cleared row must stay cleared (S1).
func TestResolverDoesNotResurrectConfirmedRows(t *testing.T) {
	t.Parallel()
	a, routerID, apID := resolverTestApp(t)
	ctx := context.Background()
	stale := []connections.Link{{
		ChildKind: connections.KindDevice, ChildID: apID, ChildPort: "lan1",
		ParentKind: connections.KindDevice, ParentID: routerID, ParentPort: "lan2",
		Medium: connections.MediumCable, State: connections.StateConfirmed, Confidence: 100, Source: linkSourceWiring,
	}}
	// The user set the link and then cleared it before the resolver finished its turn.
	tx, err := a.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: apID, ChildPort: "lan1",
		ParentKind: linkDevice, ParentID: routerID, ParentPort: "lan2", Medium: mediumCable, Source: linkSourceWiring}, ""); err != nil {
		t.Fatal(err)
	}
	if err := clearLink(ctx, tx, linkDevice, apID, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if changed, err := a.saveResolvedLinks(ctx, stale, true); err != nil || changed != 0 {
		t.Fatalf("stale confirmed output changed %d rows, err %v", changed, err)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM network_links WHERE child_id=$1`, apID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("cleared link was resurrected: %d rows, err %v", n, err)
	}
	// A confirmed row from nowhere is never inserted either.
	ghost := []connections.Link{{
		ChildKind: connections.KindDevice, ChildID: "00000000-0000-0000-0000-000000000000",
		ParentKind: connections.KindDevice, ParentID: routerID, ParentPort: "lan1",
		Medium: connections.MediumCable, State: connections.StateConfirmed, Confidence: 100,
	}}
	if changed, err := a.saveResolvedLinks(ctx, ghost, true); err != nil || changed != 0 {
		t.Fatalf("ghost confirmed row changed %d rows, err %v", changed, err)
	}
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM network_links WHERE child_id='00000000-0000-0000-0000-000000000000'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("ghost confirmed row inserted: %d, err %v", n, err)
	}
}

// clearLink must remove a conflict row too: it is still the user's answer (S2).
func TestClearLinkRemovesConflictRow(t *testing.T) {
	t.Parallel()
	a, _, apID := resolverTestApp(t)
	ctx := context.Background()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: apID, ParentKind: linkInternet,
		Medium: mediumCable, Source: linkSourceWiring}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE network_links SET state='conflict', confidence=25 WHERE child_id=$1`, apID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	tx, err = a.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := clearLink(ctx, tx, linkDevice, apID, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM network_links WHERE child_id=$1`, apID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("conflict row left after clear: %d, err %v", n, err)
	}
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM user_facts WHERE kind='wiring' AND key=$1`, "link:device:"+apID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("user fact left after clear: %d, err %v", n, err)
	}
}

// Evidence keeps the observation's read time and stale observations add no evidence (S4).
func TestEvidenceUsesObservationTimeAndSkipsStale(t *testing.T) {
	t.Parallel()
	a, routerID, apID := resolverTestApp(t)
	ctx := context.Background()
	readAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := a.db.Exec(ctx, `UPDATE device_records SET read_at=$1 WHERE category='network'`, readAt); err != nil {
		t.Fatal(err)
	}
	a.refreshNetworkLinks(ctx)
	var observed time.Time
	if err := a.db.QueryRow(ctx, `SELECT observed_at FROM network_link_evidence WHERE child_id=$1 AND parent_id=$2`, apID, routerID).Scan(&observed); err != nil {
		t.Fatal(err)
	}
	if !observed.UTC().Equal(readAt) {
		t.Fatalf("evidence observed_at = %v, want the read time %v", observed.UTC(), readAt)
	}
	// Everything older than the 7-day window: no fresh evidence may be added, and the existing
	// guessed link must survive because no fresh observation exists (S5).
	if _, err := a.db.Exec(ctx, `DELETE FROM network_link_evidence`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(ctx, `UPDATE device_records SET read_at=NOW() - INTERVAL '8 days' WHERE category='network'`); err != nil {
		t.Fatal(err)
	}
	a.refreshNetworkLinks(ctx)
	var evidence int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM network_link_evidence`).Scan(&evidence); err != nil || evidence != 0 {
		t.Fatalf("stale observations wrote %d evidence rows, err %v", evidence, err)
	}
	var state string
	if err := a.db.QueryRow(ctx, `SELECT state FROM network_links WHERE child_kind='device' AND child_id=$1`, apID).Scan(&state); err != nil {
		t.Fatalf("last-known inferred link was deleted: %v", err)
	}
	if state != linkInferred {
		t.Fatalf("stale pass changed the row to %q", state)
	}
}

// Two polls that finish together must not both pass the evidence NOT EXISTS check (the insert
// takes a transaction-scoped advisory lock per evidence key).
func TestEvidenceInsertIsRaceSafe(t *testing.T) {
	t.Parallel()
	a, routerID, apID := resolverTestApp(t)
	ctx := context.Background()
	_, evidence, err := a.linkNetworkInput(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var pair []linkEvidence
	for _, e := range evidence {
		if e.ChildID == apID && e.ParentID == routerID {
			pair = append(pair, e)
		}
	}
	if len(pair) != 1 {
		t.Fatalf("evidence pair = %+v", pair)
	}
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := a.recordLinkEvidence(ctx, pair)
			errs <- err
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT COUNT(*) FROM network_link_evidence WHERE child_id=$1 AND parent_id=$2`, apID, routerID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("evidence rows = %d, want 1 (err %v)", n, err)
	}
}

// Topology reads the same stored rows as /api/network/links and network state, so the three
// pages show one parent and port per device (T5).
func TestTopologyAgreesWithStoredLinks(t *testing.T) {
	t.Parallel()
	a, routerID, apID := resolverTestApp(t)
	ctx := context.Background()
	for _, id := range []string{routerID, apID} {
		if _, err := a.db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint) VALUES($1,'root','x','SHA256:x')`, id); err != nil {
			t.Fatal(err)
		}
	}
	a.refreshNetworkLinks(ctx)
	rec := httptest.NewRecorder()
	a.getNetworkTopology(rec, attentionTestRequest(http.MethodGet, "/api/network/topology", "u1", "admin", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("topology: %d %s", rec.Code, rec.Body)
	}
	var top vlanTopology
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatal(err)
	}
	links, err := loadLinks(ctx, a.db)
	if err != nil || len(links) != 1 {
		t.Fatalf("stored links = %+v, err %v", links, err)
	}
	state, err := a.loadNetworkState(ctx)
	if err != nil || len(state.Links) != 1 {
		t.Fatalf("state links = %+v, err %v", state.Links, err)
	}
	if len(top.Links) != 1 {
		t.Fatalf("topology links = %+v", top.Links)
	}
	l := top.Links[0]
	if l.DeviceID != apID || l.BehindDeviceID != routerID || l.Port != links[0].ParentPort || l.Port != state.Links[0].ParentPort {
		t.Fatalf("topology %+v disagrees with stored %+v", l, links[0])
	}
}
