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

// The C5 ask cards and the C6 switch writer both go through setLink. These tests use a real
// database because the questions come from network_links and the answers must survive a
// restart (they are rows). They skip without OPENMANAGE_TEST_DATABASE_URL.

func newConnectionTestApp(t *testing.T) (*app, map[string]string) {
	t.Helper()
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	var router string
	if err := a.db.QueryRow(ctx, `INSERT INTO devices(name,address,role) VALUES('Main router','192.168.1.1','router') RETURNING id::text`).Scan(&router); err != nil {
		t.Fatal(err)
	}
	ids["router"] = router
	return a, ids
}

func connectionTestUser(t *testing.T, a *app, role string) string {
	t.Helper()
	var id string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO users(username,password_hash,role)
		VALUES($1,'not-a-real-hash',$2) RETURNING id::text`, "ask-"+role+"-"+time.Now().Format("150405.000000"), role).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func connectionAskList(t *testing.T, a *app, userID, role string) connectionAsksResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	a.listConnectionAsks(rec, attentionTestRequest(http.MethodGet, "/api/connections/asks", userID, role, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("list asks: %d %s", rec.Code, rec.Body)
	}
	var out connectionAsksResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func connectionAskAnswerAs(t *testing.T, a *app, userID, role, key, body string) int {
	t.Helper()
	req := attentionTestRequest(http.MethodPost, "/api/connections/asks/"+key+"/answer", userID, role, body)
	req.SetPathValue("key", key)
	rec := httptest.NewRecorder()
	a.answerConnectionAsk(rec, req)
	return rec.Code
}

func insertTestLink(t *testing.T, a *app, l networkLink) {
	t.Helper()
	tx, err := a.db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if err := setLink(context.Background(), tx, l, ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func linkFor(t *testing.T, a *app, kind, id string) (networkLink, bool) {
	t.Helper()
	links, err := loadLinks(context.Background(), a.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range links {
		if l.ChildKind == kind && l.ChildID == id {
			return l, true
		}
	}
	return networkLink{}, false
}

func TestConnectionAskDeviceWhere(t *testing.T) {
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	// The resolver could not place AP3: an unknown row with no usable parent.
	if _, err := a.db.Exec(context.Background(), `INSERT INTO network_links(child_kind,child_id,parent_kind,state,confidence,source)
		VALUES('device',$1,'internet','unknown',0,'resolver')`, ids["AP3"]); err != nil {
		t.Fatal(err)
	}
	asks := connectionAskList(t, a, user, "admin")
	if asks.Ask == nil || asks.Ask.Kind != askDeviceWhere || asks.Ask.Subject.ID != ids["AP3"] {
		t.Fatalf("ask = %+v", asks.Ask)
	}
	if asks.Ask.Recommended != "router" {
		t.Fatalf("recommended = %q, want router", asks.Ask.Recommended)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", asks.Ask.Key, `{"option":"router"}`); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	link, ok := linkFor(t, a, linkDevice, ids["AP3"])
	if !ok || link.State != linkConfirmed || link.ParentKind != linkDevice || link.ParentID != ids["router"] {
		t.Fatalf("link = %+v, ok %v", link, ok)
	}
	var audit int
	if err := a.db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_events
		WHERE action='connections.ask.answer' AND resource_id=$1`, asks.Ask.Key).Scan(&audit); err != nil || audit != 1 {
		t.Fatalf("audit rows = %d, err %v", audit, err)
	}
	if connectionAskList(t, a, user, "admin").Ask != nil {
		t.Fatal("answered question came back")
	}
}

func TestConnectionAskSharedSwitch(t *testing.T) {
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	for _, id := range []string{ids["AP1"], ids["AP2"]} {
		insertTestLink(t, a, networkLink{ChildKind: linkDevice, ChildID: id, ParentKind: linkDevice,
			ParentID: ids["router"], ParentPort: "eth1", Source: linkSourceWiring})
	}
	asks := connectionAskList(t, a, user, "admin")
	if asks.Ask == nil || asks.Ask.Kind != askSharedSwitch || asks.Ask.Recommended != "new_switch" {
		t.Fatalf("ask = %+v", asks.Ask)
	}
	if !strings.Contains(asks.Ask.Detail, "AP1") || !strings.Contains(asks.Ask.Detail, "eth1") {
		t.Fatalf("detail = %q", asks.Ask.Detail)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", asks.Ask.Key, `{"option":"new_switch"}`); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	var switchID string
	if err := a.db.QueryRow(context.Background(), `SELECT id::text FROM network_switches WHERE name=$1`,
		asks.Ask.Options[0].NewSwitch).Scan(&switchID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{ids["AP1"], ids["AP2"]} {
		link, ok := linkFor(t, a, linkDevice, id)
		if !ok || link.ParentKind != linkSwitch || link.ParentID != switchID {
			t.Fatalf("device %s link = %+v", id, link)
		}
	}
	sw, ok := linkFor(t, a, linkSwitch, switchID)
	if !ok || sw.ParentKind != linkDevice || sw.ParentID != ids["router"] || sw.ParentPort != "eth1" {
		t.Fatalf("switch link = %+v, ok %v", sw, ok)
	}
}

func TestConnectionAskSwitchPort(t *testing.T) {
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	var hall string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name,port_count) VALUES('Hall switch',8) RETURNING id::text`).Scan(&hall); err != nil {
		t.Fatal(err)
	}
	insertTestLink(t, a, networkLink{ChildKind: linkSwitch, ChildID: hall, ParentKind: linkDevice,
		ParentID: ids["router"], ParentPort: "eth1", Source: linkSourceWiring})
	insertTestLink(t, a, networkLink{ChildKind: linkDevice, ChildID: ids["AP1"], ParentKind: linkSwitch,
		ParentID: hall, Source: linkSourceWiring})
	asks := connectionAskList(t, a, user, "admin")
	if asks.Ask == nil || asks.Ask.Kind != askSwitchPort || asks.Ask.Recommended != "port" {
		t.Fatalf("ask = %+v", asks.Ask)
	}
	if asks.Ask.Options[0].Ports != 8 {
		t.Fatalf("ports = %d, want 8", asks.Ask.Options[0].Ports)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", asks.Ask.Key, `{"option":"port","port":"99"}`); code != http.StatusBadRequest {
		t.Fatalf("out-of-range port: %d, want 400", code)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", asks.Ask.Key, `{"option":"port","port":"4"}`); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	link, _ := linkFor(t, a, linkDevice, ids["AP1"])
	if link.ParentPort != "4" || link.ParentID != hall {
		t.Fatalf("link = %+v", link)
	}
}

func TestConnectionAskSwitchWhere(t *testing.T) {
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	var garage string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('Garage switch') RETURNING id::text`).Scan(&garage); err != nil {
		t.Fatal(err)
	}
	insertTestLink(t, a, networkLink{ChildKind: linkDevice, ChildID: ids["AP1"], ParentKind: linkSwitch,
		ParentID: garage, Source: linkSourceWiring})
	asks := connectionAskList(t, a, user, "admin")
	if asks.Ask == nil || asks.Ask.Kind != askSwitchWhere || asks.Ask.Subject.ID != garage {
		t.Fatalf("ask = %+v", asks.Ask)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", asks.Ask.Key, `{"option":"router"}`); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	link, ok := linkFor(t, a, linkSwitch, garage)
	if !ok || link.ParentKind != linkDevice || link.ParentID != ids["router"] {
		t.Fatalf("switch link = %+v, ok %v", link, ok)
	}
}

func TestConnectionAskMoved(t *testing.T) {
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	insertTestLink(t, a, networkLink{ChildKind: linkDevice, ChildID: ids["AP1"], ParentKind: linkDevice,
		ParentID: ids["router"], ParentPort: "eth1", Source: linkSourceWiring})
	if _, err := a.db.Exec(context.Background(), `INSERT INTO network_link_evidence
		(child_kind,child_id,parent_kind,parent_id,parent_port,source) VALUES('device',$1,'device',$2,'eth2','fdb')`,
		ids["AP1"], ids["router"]); err != nil {
		t.Fatal(err)
	}
	asks := connectionAskList(t, a, user, "admin")
	if asks.Ask == nil || asks.Ask.Kind != askMoved || asks.Ask.Recommended != "update" {
		t.Fatalf("ask = %+v", asks.Ask)
	}
	if !strings.Contains(asks.Ask.Detail, "eth2") {
		t.Fatalf("detail = %q", asks.Ask.Detail)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", asks.Ask.Key, `{"option":"update"}`); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	link, _ := linkFor(t, a, linkDevice, ids["AP1"])
	if link.ParentPort != "eth2" || link.State != linkConfirmed {
		t.Fatalf("link = %+v", link)
	}
}

func TestConnectionAskDontKnowSnoozesPerUser(t *testing.T) {
	a, ids := newConnectionTestApp(t)
	user1 := connectionTestUser(t, a, "admin")
	user2 := connectionTestUser(t, a, "operator")
	if _, err := a.db.Exec(context.Background(), `INSERT INTO network_links(child_kind,child_id,parent_kind,state,confidence,source)
		VALUES('device',$1,'internet','unknown',0,'resolver')`, ids["AP3"]); err != nil {
		t.Fatal(err)
	}
	ask := connectionAskList(t, a, user1, "admin").Ask
	if ask == nil {
		t.Fatal("no question to snooze")
	}
	if code := connectionAskAnswerAs(t, a, user1, "admin", ask.Key, `{"option":"dont_know"}`); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	if connectionAskList(t, a, user1, "admin").Ask != nil {
		t.Fatal("a snoozed question is still visible to its user")
	}
	if connectionAskList(t, a, user2, "admin").Ask == nil {
		t.Fatal("one user's snooze hid the question from another")
	}
	// The snooze is an ordinary dismissal row, so the feed lists it under Hidden with Restore.
	rec := httptest.NewRecorder()
	a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", user1, "admin", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("attention: %d %s", rec.Code, rec.Body)
	}
	var feed attentionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &feed); err != nil {
		t.Fatal(err)
	}
	if attentionHasKey(feed.Items, ask.Key) || !attentionHasDismissed(feed.Dismissed, ask.Key) {
		t.Fatalf("attention ask/dismissed = %+v / %+v", feed.Items, feed.Dismissed)
	}
	var until time.Time
	if err := a.db.QueryRow(context.Background(), `SELECT dismissed_until FROM attention_dismissals
		WHERE user_id=$1 AND item_key=$2`, user1, ask.Key).Scan(&until); err != nil {
		t.Fatal(err)
	}
	if time.Until(until) < 6*24*time.Hour {
		t.Fatalf("snooze ends too soon: %v", until)
	}
	if _, err := a.db.Exec(context.Background(), `UPDATE attention_dismissals SET dismissed_until=NOW()-INTERVAL '1 minute'
		WHERE user_id=$1 AND item_key=$2`, user1, ask.Key); err != nil {
		t.Fatal(err)
	}
	if connectionAskList(t, a, user1, "admin").Ask == nil {
		t.Fatal("snooze did not expire")
	}
	// Read-only and operator users may read; only admin may answer.
	if code := connectionAskAnswerAs(t, a, user2, "operator", ask.Key, `{"option":"router"}`); code != http.StatusForbidden {
		t.Fatalf("operator answer: %d, want 403", code)
	}
}
