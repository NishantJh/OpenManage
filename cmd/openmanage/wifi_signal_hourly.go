package main

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

// Hourly signal summaries (plan.md Section 12, R5). Every placement/usteer poll adds one sample
// per tracked client and AP to that clock hour's row: sample count, exact min and max, and a
// fixed histogram the median is read from.
//
// Why a histogram: a median needs the samples, and storing them grows with the poll rate (a 60 s
// poll is 60 samples an hour per client and AP). A 61-bucket histogram of 2 dB buckets over
// -120..0 dBm is a constant-size row, exact to the bucket, and it merges across hours by adding
// counts, which the advisor needs for multi-hour figures. The median is the middle of its
// bucket (error at most 1 dB), clamped to the exact min and max. Rows hold no MAC and are
// purged after 30 days with the roaming history (pruneWifiClients).

const (
	signalBinWidthDB = 2
	signalBins       = 61 // -120..0 dBm in 2 dB buckets; bucket 60 holds only 0 dBm
)

// signalBin is the histogram bucket of a reading, clamped to -120..0 dBm.
func signalBin(dbm int) int {
	return (clampDBM(dbm) - signalFloorDBM) / signalBinWidthDB
}

func clampDBM(dbm int) int {
	if dbm < signalFloorDBM {
		return signalFloorDBM
	}
	if dbm > 0 {
		return 0
	}
	return dbm
}

// signalStats is the summary of any number of readings: one hour of one client on one AP, or
// several hours merged.
type signalStats struct {
	Samples   int
	Connected int // samples taken while the client was associated to this AP
	Min, Max  int
	Hist      [signalBins]int
}

func (s *signalStats) add(dbm int, connected bool) {
	dbm = clampDBM(dbm)
	if s.Samples == 0 || dbm < s.Min {
		s.Min = dbm
	}
	if s.Samples == 0 || dbm > s.Max {
		s.Max = dbm
	}
	s.Samples++
	if connected {
		s.Connected++
	}
	s.Hist[signalBin(dbm)]++
}

// merge adds another summary into s.
func (s *signalStats) merge(o signalStats) {
	if o.Samples == 0 {
		return
	}
	if s.Samples == 0 || o.Min < s.Min {
		s.Min = o.Min
	}
	if s.Samples == 0 || o.Max > s.Max {
		s.Max = o.Max
	}
	s.Samples += o.Samples
	s.Connected += o.Connected
	for i, n := range o.Hist {
		s.Hist[i] += n
	}
}

// median is the lower median read from the histogram: the middle of the bucket that holds the
// (n+1)/2-th reading, clamped to the exact min and max. 0 when there are no samples.
func (s signalStats) median() float64 {
	if s.Samples == 0 {
		return 0
	}
	rank := (s.Samples + 1) / 2
	seen := 0
	for i, n := range s.Hist {
		seen += n
		if seen >= rank {
			mid := float64(signalFloorDBM + i*signalBinWidthDB + signalBinWidthDB/2)
			return math.Min(math.Max(mid, float64(s.Min)), float64(s.Max))
		}
	}
	return float64(s.Max)
}

// recordSignalHour adds one sample to the client's row for the clock hour of now (UTC). It
// inserts nothing for a client that is not already tracked. Called inside applySignalPoll's
// transaction, so a failed poll leaves no half-counted hour.
func recordSignalHour(ctx context.Context, tx pgx.Tx, clientKey []byte, deviceID string, dbm int, connected bool, now time.Time) error {
	dbm = clampDBM(dbm)
	hist := make([]int32, signalBins)
	hist[signalBin(dbm)] = 1
	conn := 0
	if connected {
		conn = 1
	}
	_, err := tx.Exec(ctx, `INSERT INTO wifi_signal_hourly(client_key,device_id,hour,samples,connected_samples,min_dbm,max_dbm,histogram)
		SELECT $1,$2,$3,1,$4::int,$5::int,$5::int,$6::int4[] WHERE EXISTS (SELECT 1 FROM wifi_clients WHERE client_key=$1)
		ON CONFLICT (client_key, device_id, hour) DO UPDATE SET
			samples=wifi_signal_hourly.samples+1,
			connected_samples=wifi_signal_hourly.connected_samples+$4::int,
			min_dbm=LEAST(wifi_signal_hourly.min_dbm,$5::int),
			max_dbm=GREATEST(wifi_signal_hourly.max_dbm,$5::int),
			histogram[$7::int]=wifi_signal_hourly.histogram[$7::int]+1`,
		clientKey, deviceID, now.UTC().Truncate(time.Hour), conn, dbm, hist, signalBin(dbm)+1)
	return err
}
