package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestCreateDeviceSameAddressConcurrently(t *testing.T) {
	t.Parallel()
	a, _ := newWifiTestApp(t)
	ctx := context.Background()
	if _, err := a.db.Exec(ctx, `INSERT INTO users(id,username,password_hash,role) VALUES($1,'admin','x','admin')`, testUserID); err != nil {
		t.Fatal(err)
	}
	codes := make([]int, 6)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := attentionTestRequest(http.MethodPost, "/api/devices", testUserID, "admin", `{"name":"new","address":"192.168.1.77","role":"access_point"}`)
			rec := httptest.NewRecorder()
			a.createDevice(rec, req)
			codes[i] = rec.Code
		}()
	}
	wg.Wait()
	created, conflicts := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflicts++
		}
	}
	var n int
	_ = a.db.QueryRow(ctx, `SELECT count(*) FROM devices WHERE address='192.168.1.77'`).Scan(&n)
	if created != 1 || conflicts != len(codes)-1 || n != 1 {
		t.Fatalf("created %d, conflicts %d, rows %d, codes %v", created, conflicts, n, codes)
	}
}
