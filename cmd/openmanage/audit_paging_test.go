package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestAuditListPagingAndFilters(t *testing.T) {
	a, ids := newWifiTestApp(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		action := "device.create"
		if i%2 == 1 {
			action = "auth.login"
		}
		if _, err := a.db.Exec(ctx, `INSERT INTO audit_events(action,resource_type,resource_id,details,created_at)
			VALUES($1,'device',$2,'{}',NOW() - ($3 * INTERVAL '1 minute'))`, action, ids["AP1"], i); err != nil {
			t.Fatal(err)
		}
	}
	list := func(query string) ([]auditEvent, int) {
		req := attentionTestRequest(http.MethodGet, "/api/audit?"+query, testUserID, "admin", "")
		rec := httptest.NewRecorder()
		a.listAudit(rec, req)
		var out []auditEvent
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out, rec.Code
	}
	all, _ := list("")
	if len(all) != 5 {
		t.Fatalf("all = %d", len(all))
	}
	page, _ := list("limit=2&before=" + url.QueryEscape(all[1].CreatedAt.Format("2006-01-02T15:04:05.999999999Z07:00")))
	if len(page) != 2 || !page[0].CreatedAt.Before(all[1].CreatedAt) {
		t.Fatalf("page after the 2nd event: %d", len(page))
	}
	if got, _ := list("action=auth."); len(got) != 2 {
		t.Fatalf("action filter: %d", len(got))
	}
	if got, _ := list("device=" + ids["AP2"]); len(got) != 0 {
		t.Fatalf("device filter: %d", len(got))
	}
	if _, code := list("before=nonsense"); code != http.StatusBadRequest {
		t.Fatalf("bad cursor: %d", code)
	}
}

func TestPruneAuditEventsKeepsNinetyDays(t *testing.T) {
	db := newEnrollmentTestDB(t)
	ctx := context.Background()
	for _, age := range []string{"1 day", "89 days", "91 days", "400 days"} {
		if _, err := db.Exec(ctx, `INSERT INTO audit_events(action,resource_type,resource_id,created_at) VALUES('test.event','test','x', NOW() - $1::interval)`, age); err != nil {
			t.Fatal(err)
		}
	}
	a := &app{db: db}
	if n := a.pruneAuditEvents(ctx); n != 2 {
		t.Fatalf("pruned %d rows, want 2", n)
	}
	var left int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='test.event'`).Scan(&left); err != nil || left != 2 {
		t.Fatalf("left %d, %v", left, err)
	}
}
