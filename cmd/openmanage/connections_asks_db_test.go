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
	t.Parallel()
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
	t.Parallel()
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	// Two unrelated switches: the ask must not recommend the alphabetically first one.
	for _, name := range []string{"A switch", "B switch"} {
		if _, err := a.db.Exec(context.Background(), `INSERT INTO network_switches(name) VALUES($1)`, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{ids["AP1"], ids["AP2"]} {
		insertTestLink(t, a, networkLink{ChildKind: linkDevice, ChildID: id, ParentKind: linkDevice,
			ParentID: ids["router"], ParentPort: "eth1", Source: linkSourceWiring})
	}
	// A device on another router port is not part of the segment and keeps its user link.
	insertTestLink(t, a, networkLink{ChildKind: linkDevice, ChildID: ids["AP3"], ParentKind: linkDevice,
		ParentID: ids["router"], ParentPort: "eth9", Source: linkSourceWiring})
	asks := connectionAskList(t, a, user, "admin")
	if asks.Ask == nil || asks.Ask.Kind != askSharedSwitch || asks.Ask.Recommended != "new_switch" {
		t.Fatalf("ask = %+v", asks.Ask)
	}
	if !strings.Contains(asks.Ask.Detail, "AP1") || !strings.Contains(asks.Ask.Detail, "AP2") ||
		!strings.Contains(asks.Ask.Detail, "eth1") {
		t.Fatalf("detail = %q", asks.Ask.Detail)
	}
	var newSwitch connectionAskOption
	for _, o := range asks.Ask.Options {
		if o.ID == "new_switch" {
			newSwitch = o
		}
	}
	if newSwitch.NewSwitch == "" {
		t.Fatalf("no new-switch option: %+v", asks.Ask.Options)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", asks.Ask.Key, `{"option":"new_switch"}`); code != http.StatusOK {
		t.Fatalf("answer: %d", code)
	}
	var switchID string
	if err := a.db.QueryRow(context.Background(), `SELECT id::text FROM network_switches WHERE name=$1`,
		newSwitch.NewSwitch).Scan(&switchID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{ids["AP1"], ids["AP2"]} {
		link, ok := linkFor(t, a, linkDevice, id)
		if !ok || link.ParentKind != linkSwitch || link.ParentID != switchID {
			t.Fatalf("device %s link = %+v", id, link)
		}
	}
	if link, ok := linkFor(t, a, linkDevice, ids["AP3"]); !ok || link.ParentPort != "eth9" || link.ParentID != ids["router"] {
		t.Fatalf("unrelated user link changed: %+v", link)
	}
	sw, ok := linkFor(t, a, linkSwitch, switchID)
	if !ok || sw.ParentKind != linkDevice || sw.ParentID != ids["router"] || sw.ParentPort != "eth1" {
		t.Fatalf("switch link = %+v, ok %v", sw, ok)
	}
	var details string
	if err := a.db.QueryRow(context.Background(), `SELECT details::text FROM audit_events
		WHERE action='connections.ask.answer' AND resource_id=$1`, asks.Ask.Key).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(details, ids["AP1"]) || !strings.Contains(details, ids["AP2"]) ||
		!strings.Contains(details, `"affected_count": "2"`) {
		t.Fatalf("audit details = %s", details)
	}
}

func TestConnectionAskSwitchPort(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	// Read-only and operator users may read; only admin may answer. Exercise both.
	if code := connectionAskAnswerAs(t, a, user2, "operator", ask.Key, `{"option":"router"}`); code != http.StatusForbidden {
		t.Fatalf("operator answer: %d, want 403", code)
	}
	readonly := connectionTestUser(t, a, "readonly")
	if asks := connectionAskList(t, a, readonly, "readonly"); asks.Ask == nil {
		t.Fatal("read-only user cannot read the question")
	}
	if code := connectionAskAnswerAs(t, a, readonly, "readonly", ask.Key, `{"option":"router"}`); code != http.StatusForbidden {
		t.Fatalf("read-only answer: %d, want 403", code)
	}
}

// A port name with spaces and brackets must still produce an answerable, snoozable key.
func TestConnectionAskPortKeyIsSanitized(t *testing.T) {
	t.Parallel()
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	for _, id := range []string{ids["AP1"], ids["AP2"]} {
		insertTestLink(t, a, networkLink{ChildKind: linkDevice, ChildID: id, ParentKind: linkDevice,
			ParentID: ids["router"], ParentPort: "Port 4 (uplink)", Source: linkSourceWiring})
	}
	ask := connectionAskList(t, a, user, "admin").Ask
	if ask == nil || ask.Kind != askSharedSwitch {
		t.Fatalf("ask = %+v", ask)
	}
	if !attentionKeyRe.MatchString(ask.Key) {
		t.Fatalf("key %q does not match the attention key pattern", ask.Key)
	}
	if strings.ContainsAny(ask.Key, " ()") {
		t.Fatalf("key %q was not sanitized", ask.Key)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", ask.Key, `{"option":"dont_know"}`); code != http.StatusOK {
		t.Fatalf("snooze: %d", code)
	}
	if connectionAskList(t, a, user, "admin").Ask != nil {
		t.Fatal("snoozed port question came back")
	}
}

// Only the first question is returned, with the total waiting behind it.
func TestConnectionAskReturnsOneWithTotal(t *testing.T) {
	t.Parallel()
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	for _, id := range []string{ids["AP2"], ids["AP3"]} {
		if _, err := a.db.Exec(context.Background(), `INSERT INTO network_links(child_kind,child_id,parent_kind,state,confidence,source)
			VALUES('device',$1,'internet','unknown',0,'resolver')`, id); err != nil {
			t.Fatal(err)
		}
	}
	asks := connectionAskList(t, a, user, "admin")
	if asks.Ask == nil || asks.Total != 2 {
		t.Fatalf("ask = %+v, total = %d", asks.Ask, asks.Total)
	}
}

// "No, keep mine" must leave the user link exactly where it was.
func TestConnectionAskKeepMineLeavesLink(t *testing.T) {
	t.Parallel()
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	insertTestLink(t, a, networkLink{ChildKind: linkDevice, ChildID: ids["AP1"], ParentKind: linkDevice,
		ParentID: ids["router"], ParentPort: "eth1", Source: linkSourceWiring})
	if _, err := a.db.Exec(context.Background(), `INSERT INTO network_link_evidence
		(child_kind,child_id,parent_kind,parent_id,parent_port,source) VALUES('device',$1,'device',$2,'eth2','fdb')`,
		ids["AP1"], ids["router"]); err != nil {
		t.Fatal(err)
	}
	ask := connectionAskList(t, a, user, "admin").Ask
	if ask == nil || ask.Kind != askMoved {
		t.Fatalf("ask = %+v", ask)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", ask.Key, `{"option":"keep"}`); code != http.StatusOK {
		t.Fatalf("keep: %d", code)
	}
	link, _ := linkFor(t, a, linkDevice, ids["AP1"])
	if link.ParentPort != "eth1" || link.State != linkConfirmed {
		t.Fatalf("keep changed the link: %+v", link)
	}
	if connectionAskList(t, a, user, "admin").Ask != nil {
		t.Fatal("keep did not snooze the question")
	}
}

// An answer that would make a switch loop is refused through the answer route.
func TestConnectionAskAnswerRefusesLoop(t *testing.T) {
	t.Parallel()
	a, _ := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	var aSwitch, bSwitch string
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('A switch') RETURNING id::text`).Scan(&aSwitch); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(context.Background(), `INSERT INTO network_switches(name) VALUES('B switch') RETURNING id::text`).Scan(&bSwitch); err != nil {
		t.Fatal(err)
	}
	// A is already below B, so putting B below A closes a loop.
	insertTestLink(t, a, networkLink{ChildKind: linkSwitch, ChildID: aSwitch, ParentKind: linkSwitch,
		ParentID: bSwitch, Source: linkSourceWiring})
	ask := connectionAskList(t, a, user, "admin").Ask
	if ask == nil || ask.Kind != askSwitchWhere || ask.Subject.ID != bSwitch {
		t.Fatalf("ask = %+v", ask)
	}
	var loopOption string
	for _, o := range ask.Options {
		if o.ParentKind == linkSwitch && o.ParentID == aSwitch {
			loopOption = o.ID
		}
	}
	if loopOption == "" {
		t.Fatalf("no loop option: %+v", ask.Options)
	}
	if code := connectionAskAnswerAs(t, a, user, "admin", ask.Key, `{"option":"`+loopOption+`"}`); code != http.StatusBadRequest {
		t.Fatalf("loop answer: %d, want 400", code)
	}
	if _, ok := linkFor(t, a, linkSwitch, bSwitch); ok {
		t.Fatal("loop answer wrote a link")
	}
}

// The cached feed slice must not be written by a request that adds an ask.
func TestAttentionAskDoesNotMutateCachedSlice(t *testing.T) {
	t.Parallel()
	a, ids := newConnectionTestApp(t)
	user := connectionTestUser(t, a, "admin")
	if _, err := a.db.Exec(context.Background(), `INSERT INTO network_links(child_kind,child_id,parent_kind,state,confidence,source)
		VALUES('device',$1,'internet','unknown',0,'resolver')`, ids["AP3"]); err != nil {
		t.Fatal(err)
	}
	base := []attentionItem{
		{Key: "zzz_base", Severity: "note", Source: "test", Title: "base", Since: time.Now()},
		{Key: "sentinel", Severity: "note", Source: "test", Title: "sentinel", Since: time.Now()},
	}
	a.attention.at = time.Now()
	a.attention.items = base[:1] // spare capacity: a bad append writes into base[1]
	rec := httptest.NewRecorder()
	a.listAttention(rec, attentionTestRequest(http.MethodGet, "/api/attention", user, "admin", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("attention: %d %s", rec.Code, rec.Body)
	}
	if base[1].Key != "sentinel" {
		t.Fatalf("cached backing array was mutated: %+v", base[1])
	}
	if a.attention.items[0].Key != "zzz_base" {
		t.Fatalf("cached items were replaced: %+v", a.attention.items)
	}
}
