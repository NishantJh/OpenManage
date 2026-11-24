package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNetworkLinkValidate(t *testing.T) {
	ok := networkLink{ChildKind: linkDevice, ChildID: "a", ParentKind: linkDevice, ParentID: "b", Medium: mediumCable, State: linkConfirmed}
	if err := ok.validate(); err != nil {
		t.Fatalf("valid link refused: %v", err)
	}
	bad := map[string]func(l *networkLink){
		"child kind":      func(l *networkLink) { l.ChildKind = "router" },
		"parent kind":     func(l *networkLink) { l.ParentKind = "wan" },
		"medium":          func(l *networkLink) { l.Medium = "powerline" },
		"state":           func(l *networkLink) { l.State = "maybe" },
		"empty child":     func(l *networkLink) { l.ChildID = "" },
		"confidence":      func(l *networkLink) { l.Confidence = 101 },
		"self parent":     func(l *networkLink) { l.ParentID = "a" },
		"internet id":     func(l *networkLink) { l.ParentKind = linkInternet },
		"parent id empty": func(l *networkLink) { l.ParentID = "" },
		"control char":    func(l *networkLink) { l.ChildPort = "lan\n1" },
		"long port":       func(l *networkLink) { l.ParentPort = strings.Repeat("x", 65) },
	}
	for name, mutate := range bad {
		l := ok
		mutate(&l)
		if l.validate() == nil {
			t.Errorf("%s: invalid link accepted", name)
		}
	}
	top := networkLink{ChildKind: linkDevice, ChildID: "a", ParentKind: linkInternet, Medium: mediumCable, State: linkInferred}
	if err := top.validate(); err != nil {
		t.Fatalf("internet parent refused: %v", err)
	}
}

func linkCount(t *testing.T, db *pgxpool.Pool, where string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM network_links WHERE `+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBackfillFromDeviceUplinks(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	mig, err := os.ReadFile("migrations/098_network_links.sql")
	if err != nil {
		t.Fatal(err)
	}
	var router, apRouter, apSwitch, apTypo, apAuto string
	ins := func(name, role string) string {
		var id string
		if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,role) VALUES($1,'192.168.1.'||floor(random()*200+10)::int,$2) RETURNING id::text`, name, role).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	router, apRouter, apSwitch, apTypo, apAuto = ins("r", "router"), ins("ap1", "access_point"), ins("ap2", "access_point"), ins("ap3", "access_point"), ins("ap4", "access_point")
	for _, q := range []string{
		`INSERT INTO network_switches(name) VALUES('Hall switch')`,
		`INSERT INTO device_uplinks(device_id,kind,port,local_port) VALUES('` + apRouter + `','router','eth1','lan')`,
		`INSERT INTO device_uplinks(device_id,kind,name,port,local_port) VALUES('` + apSwitch + `','switch','hall SWITCH','port 4','lan1')`,
		`INSERT INTO device_uplinks(device_id,kind,name) VALUES('` + apTypo + `','switch','Gargae')`,
		`INSERT INTO device_uplinks(device_id,kind,local_port) VALUES('` + apAuto + `','auto','lan2')`,
		`INSERT INTO device_uplinks(device_id,kind) VALUES('` + router + `','router')`,
	} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	// The migration already ran on an empty database; run it again over the seeded rows. It must
	// also be safe to run twice.
	for i := 0; i < 2; i++ {
		if _, err := db.Exec(ctx, string(mig)); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	var pk, pid, pport, cport, state, source string
	var conf int
	if err := db.QueryRow(ctx, `SELECT parent_kind,parent_id,parent_port,child_port,state,source,confidence FROM network_links WHERE child_kind='device' AND child_id=$1`, apRouter).
		Scan(&pk, &pid, &pport, &cport, &state, &source, &conf); err != nil {
		t.Fatal(err)
	}
	if pk != "device" || pid != router || pport != "eth1" || cport != "lan" || state != "confirmed" || source != "wiring" || conf != 100 {
		t.Fatalf("router link = %s %s %s %s %s %s %d", pk, pid, pport, cport, state, source, conf)
	}
	var hall string
	if err := db.QueryRow(ctx, `SELECT id::text FROM network_switches WHERE name='Hall switch'`).Scan(&hall); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT parent_kind,parent_id,parent_port FROM network_links WHERE child_id=$1`, apSwitch).Scan(&pk, &pid, &pport); err != nil {
		t.Fatal(err)
	}
	if pk != "switch" || pid != hall || pport != "port 4" {
		t.Fatalf("switch link = %s %s %s (want switch %s port 4)", pk, pid, pport, hall)
	}
	// A name with no inventory row gets one, so the link has a real parent.
	var n int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM network_switches WHERE name='Gargae'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("created switch rows = %d, err %v", n, err)
	}
	if linkCount(t, db, `child_id=$1`, apTypo) != 1 {
		t.Fatal("typo switch wiring has no link")
	}
	if linkCount(t, db, `child_id=ANY($1)`, []string{apAuto, router}) != 0 {
		t.Fatal("auto uplink or the router itself got a link")
	}
	if got := linkCount(t, db, `TRUE`); got != 3 {
		t.Fatalf("links = %d, want 3", got)
	}
}

func TestSetLinkAndWiringSync(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", dbTestKey)
	_, userID := seedDeviceAndUser(t, db)
	var router, ap, hall string
	for q, dst := range map[string]*string{
		`INSERT INTO devices(name,address,role) VALUES('r2','10.0.0.1','router') RETURNING id::text`:       &router,
		`INSERT INTO devices(name,address,role) VALUES('ap','10.0.0.2','access_point') RETURNING id::text`: &ap,
		`INSERT INTO network_switches(name) VALUES('Hall') RETURNING id::text`:                             &hall,
	} {
		if err := db.QueryRow(ctx, q).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	save := func(kind, name, port, local string) error {
		tx, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if err := syncWiringLink(ctx, tx, ap, "access_point", kind, name, port, local, userID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := save("switch", "hall", "3", "lan1"); err != nil {
		t.Fatal(err)
	}
	links, err := loadLinks(ctx, db)
	if err != nil || len(links) != 1 || links[0].ParentKind != linkSwitch || links[0].ParentID != hall || links[0].ParentPort != "3" ||
		links[0].ChildPort != "lan1" || links[0].State != linkConfirmed || links[0].UpdatedBy != userID {
		t.Fatalf("links = %+v, err %v", links, err)
	}
	var facts int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM user_facts WHERE kind='wiring' AND key=$1`, "link:device:"+ap).Scan(&facts); err != nil || facts != 1 {
		t.Fatalf("user fact rows = %d, err %v", facts, err)
	}
	// Move to the router: the same row changes parent.
	if err := save("router", "", "eth2", "lan"); err != nil {
		t.Fatal(err)
	}
	if links, _ = loadLinks(ctx, db); len(links) != 1 || links[0].ParentKind != linkDevice || links[0].ParentID != router {
		t.Fatalf("after move: %+v", links)
	}
	// A typo names no switch: no link is kept and no phantom switch is made.
	if err := save("switch", "Hll", "", ""); err != nil {
		t.Fatal(err)
	}
	if links, _ = loadLinks(ctx, db); len(links) != 0 {
		t.Fatalf("typo kept a link: %+v", links)
	}
	var sw int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM network_switches`).Scan(&sw); err != nil || sw != 1 {
		t.Fatalf("switch rows = %d, err %v", sw, err)
	}
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM user_facts WHERE kind='wiring' AND key=$1`, "link:device:"+ap).Scan(&facts); err != nil || facts != 0 {
		t.Fatalf("user fact after clear = %d, err %v", facts, err)
	}
}

func TestSetLinkRefusesCycleAndKeepsSwitchChains(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	var a, b string
	if err := db.QueryRow(ctx, `INSERT INTO network_switches(name) VALUES('A') RETURNING id::text`).Scan(&a); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO network_switches(name) VALUES('B') RETURNING id::text`).Scan(&b); err != nil {
		t.Fatal(err)
	}
	set := func(child, parent string) error {
		tx, _ := db.Begin(ctx)
		defer tx.Rollback(ctx)
		if err := setLink(ctx, tx, networkLink{ChildKind: linkSwitch, ChildID: child, ParentKind: linkSwitch, ParentID: parent, ParentPort: "4"}, ""); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	// Switch B on switch A port 4: a switch can have an uplink (R4).
	if err := set(b, a); err != nil {
		t.Fatal(err)
	}
	if err := set(a, b); err == nil {
		t.Fatal("cycle A under B under A accepted")
	}
	if err := set(a, a); err == nil {
		t.Fatal("switch under itself accepted")
	}
	if linkCount(t, db, `child_kind='switch'`) != 1 {
		t.Fatal("failed set left a row")
	}
}

func TestLinksFollowDeletesAndEvidencePrune(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	a := &app{db: db}
	var sw, ap string
	if err := db.QueryRow(ctx, `INSERT INTO network_switches(name) VALUES('S') RETURNING id::text`).Scan(&sw); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES('ap','10.0.0.9') RETURNING id::text`).Scan(&ap); err != nil {
		t.Fatal(err)
	}
	tx, _ := db.Begin(ctx)
	if err := setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: ap, ParentKind: linkSwitch, ParentID: sw}, ""); err != nil {
		t.Fatal(err)
	}
	if err := addLinkEvidence(ctx, tx, linkEvidence{ChildKind: linkDevice, ChildID: ap, ParentKind: linkSwitch, ParentID: sw, Source: "fdb"}); err != nil {
		t.Fatal(err)
	}
	if err := addLinkEvidence(ctx, tx, linkEvidence{ChildKind: linkDevice, ChildID: ap, ParentKind: "bogus", Source: "fdb"}); err == nil {
		t.Fatal("bad evidence accepted")
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// A failed evidence insert inside the closed tx aside, age one row and prune.
	if _, err := db.Exec(ctx, `INSERT INTO network_link_evidence(child_kind,child_id,parent_kind,parent_id,source,observed_at)
		VALUES('device',$1,'switch',$2,'old',$3)`, ap, sw, time.Now().Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := a.pruneLinkEvidence(ctx); n != 1 {
		t.Fatalf("pruned %d, want 1", n)
	}
	var ev int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM network_link_evidence`).Scan(&ev); err != nil || ev != 1 {
		t.Fatalf("evidence left = %d, err %v", ev, err)
	}
	// Deleting the switch removes the link and its evidence; the device row stays.
	if _, err := db.Exec(ctx, `DELETE FROM network_switches WHERE id=$1`, sw); err != nil {
		t.Fatal(err)
	}
	if linkCount(t, db, `TRUE`) != 0 {
		t.Fatal("link outlived its switch")
	}
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM network_link_evidence`).Scan(&ev); err != nil || ev != 0 {
		t.Fatalf("evidence outlived switch = %d, err %v", ev, err)
	}
	tx, _ = db.Begin(ctx)
	if err := setLink(ctx, tx, networkLink{ChildKind: linkDevice, ChildID: ap, ParentKind: linkInternet}, ""); err != nil {
		t.Fatal(err)
	}
	_ = tx.Commit(ctx)
	if _, err := db.Exec(ctx, `DELETE FROM devices WHERE id=$1`, ap); err != nil {
		t.Fatal(err)
	}
	if linkCount(t, db, `TRUE`) != 0 {
		t.Fatal("link outlived its device")
	}
}
