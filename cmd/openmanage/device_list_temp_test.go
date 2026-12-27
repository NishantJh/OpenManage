package main

import (
	"context"
	"testing"
)

func TestAddStoredTemperatures(t *testing.T) {
	t.Parallel()
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	add := func(address, status string) string {
		var id string
		if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,model,firmware,status,role) VALUES($1,$1,'','',$2,'access_point') RETURNING id::text`,
			address, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	online, offline, bare := add("192.0.2.1", "online"), add("192.0.2.2", "offline"), add("192.0.2.3", "online")
	d := parseHealthDetail("temp 61500\nlimit 105000\n")
	a.ingestHealthDetail(ctx, ingestSourcePoll, online, &d)
	a.ingestHealthDetail(ctx, ingestSourcePoll, offline, &d)
	none := parseHealthDetail("mem 100000 50000\n")
	a.ingestHealthDetail(ctx, ingestSourcePoll, bare, &none)

	src := []device{{ID: online, Status: "online"}}
	if got := a.withStoredTemperatures(ctx, "admin", src); got[0].TemperatureC == nil || src[0].TemperatureC != nil {
		t.Fatal("admin gets a temperature on a copy")
	}
	if got := a.withStoredTemperatures(ctx, "readonly", src); got[0].TemperatureC != nil {
		t.Fatal("viewers get none")
	}

	list := []device{{ID: online, Status: "online"}, {ID: offline, Status: "offline"}, {ID: bare, Status: "online"}}
	if err := a.addStoredTemperatures(ctx, list); err != nil {
		t.Fatal(err)
	}
	if list[0].TemperatureC == nil || *list[0].TemperatureC != 61.5 || list[0].TemperatureLimitC == nil {
		t.Fatalf("online: %#v", list[0])
	}
	if list[1].TemperatureC != nil || list[2].TemperatureC != nil {
		t.Fatalf("offline or no sensor must have none: %#v %#v", list[1], list[2])
	}
	if _, err := db.Exec(ctx, `UPDATE device_records SET last_seen=now()-interval '3 hours' WHERE device_id=$1`, online); err != nil {
		t.Fatal(err)
	}
	list = []device{{ID: online, Status: "online"}}
	if err := a.addStoredTemperatures(ctx, list); err != nil || list[0].TemperatureC != nil {
		t.Fatalf("old reading: %v %#v", err, list[0])
	}
}
