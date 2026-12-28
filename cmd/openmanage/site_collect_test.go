package main

import (
	"testing"
	"time"
)

// Home-network destinations are not sites.
func TestSiteRowsFromFlows(t *testing.T) {
	rows := siteRows("c1", []usageFlowTop{
		{Dst: "203.0.113.5", DstName: "video.example.com", Down: 5},
		{Dst: "203.0.113.9", Owner: "Google server", Up: 2},
		{Dst: "192.168.1.20", DstName: "nas", Down: 9},
		{Dst: "224.0.0.251", Down: 1},
	})
	if len(rows) != 2 || rows[0].Site != "video.example.com" || rows[1].Site != "203.0.113.9" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestSiteCollectionDue(t *testing.T) {
	now := time.Now()
	var c siteCollector
	if !c.due(now) || c.due(now.Add(time.Minute)) || !c.due(now.Add(siteCollectEvery)) {
		t.Fatal("collection must run at most once per interval")
	}
}
