package main

import (
	"testing"
	"time"
)

func TestBuildClientSignalPoints(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	h1 := make([]int32, signalBins)
	h1[signalBin(-60)] = 4
	h2 := make([]int32, signalBins)
	h2[signalBin(-70)] = 6

	rate1, rate2 := 866, 434
	pkts1, ret1 := int64(1000), int64(50)
	pkts2, ret2 := int64(1000), int64(150)

	pts := buildClientSignalPoints([]rawSignalHourRow{
		{
			Hour: base, Samples: 4, MinDBM: -62, MaxDBM: -58, Hist: h1,
			LinkRateMbps: &rate1, TxPackets: &pkts1, TxRetries: &ret1,
		},
		{
			Hour: base, Samples: 6, MinDBM: -74, MaxDBM: -68, Hist: h2,
			LinkRateMbps: &rate2, TxPackets: &pkts2, TxRetries: &ret2,
		},
		{
			Hour: base.Add(time.Hour), Samples: 3, MinDBM: -65, MaxDBM: -63, Hist: h1,
		},
	})
	if len(pts) != 2 {
		t.Fatalf("expected 2 merged hourly points, got %d", len(pts))
	}
	if pts[0].Samples != 10 || pts[0].MinDBM == nil || *pts[0].MinDBM != -74 || pts[0].MaxDBM == nil || *pts[0].MaxDBM != -58 {
		t.Fatalf("unexpected merged min/max/samples: %+v", pts[0])
	}
	if pts[0].LinkRateMbps == nil || *pts[0].LinkRateMbps != 650 {
		t.Fatalf("expected averaged link rate 650, got %+v", pts[0].LinkRateMbps)
	}
	if pts[0].RetryPct == nil || *pts[0].RetryPct != 10.0 {
		t.Fatalf("expected retry pct 10.0, got %+v", pts[0].RetryPct)
	}
	if pts[1].LinkRateMbps != nil || pts[1].RetryPct != nil {
		t.Fatalf("missing link rate and retries must be nil: %+v", pts[1])
	}
}

func TestBuildClientSignalPointsCap168(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h := make([]int32, signalBins)
	h[signalBin(-65)] = 2
	rows := make([]rawSignalHourRow, 0, 200)
	for i := 0; i < 200; i++ {
		rows = append(rows, rawSignalHourRow{
			Hour: base.Add(time.Duration(i) * time.Hour), Samples: 2, MinDBM: -65, MaxDBM: -65, Hist: h,
		})
	}
	pts := buildClientSignalPoints(rows)
	if len(pts) != 168 {
		t.Fatalf("expected cap at 168 points, got %d", len(pts))
	}
}
