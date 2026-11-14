package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

// Pillar 11 S4a (docs/updateplan-build.md): one weekly digest on the server clock. It reuses
// the attention feed, the optimize-run history and automatic channel changes, and sends one
// plain-text message to the configured alert destination. Read-only; it never contacts a
// device and never carries a credential.

const (
	digestLookback = 7 * 24 * time.Hour
	digestMinGap   = 6 * 24 * time.Hour
	digestMaxItems = 5
)

// digestServerTime is the display string for the server clock, not the browser's.
func digestServerTime(t time.Time) string {
	return t.Format("Mon 2 Jan 15:04 MST")
}

func digestISODay(t time.Time) int {
	d := int(t.Weekday())
	if d == 0 {
		return 7
	}
	return d
}

func digestDue(now time.Time, weekday, hour int) bool {
	return digestISODay(now) == weekday && now.Hour() == hour
}

func digestCount(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

// digestText builds the plain-text message. Setup notes are excluded; they explain how to
// turn a feature on rather than something that needs attention.
func digestText(items []attentionItem, unavailable []string, optimizeRuns, channelChanges int, now time.Time) string {
	lines := []string{"OpenManage weekly digest - " + now.Format("Mon 2 Jan 2006")}
	shown := []attentionItem{}
	total := 0
	for _, item := range items {
		if item.Source == "setup" {
			continue
		}
		total++
		if len(shown) < digestMaxItems {
			shown = append(shown, item)
		}
	}
	if len(shown) == 0 {
		lines = append(lines, "Nothing needs attention this week.")
	} else {
		lines = append(lines, "Needs attention:")
		for _, item := range shown {
			lines = append(lines, "- "+item.Title)
		}
		if total > len(shown) {
			lines = append(lines, fmt.Sprintf("And %d more in OpenManage.", total-len(shown)))
		}
	}
	switch {
	case optimizeRuns > 0 && channelChanges > 0:
		lines = append(lines, "Wi-Fi changes this week: "+digestCount(optimizeRuns, "optimize run", "optimize runs")+
			" and "+digestCount(channelChanges, "automatic channel change", "automatic channel changes")+".")
	case optimizeRuns > 0:
		lines = append(lines, "Wi-Fi changes this week: "+digestCount(optimizeRuns, "optimize run", "optimize runs")+".")
	case channelChanges > 0:
		lines = append(lines, "Wi-Fi changes this week: "+digestCount(channelChanges, "automatic channel change", "automatic channel changes")+".")
	default:
		lines = append(lines, "No Wi-Fi changes were applied this week.")
	}
	if len(unavailable) > 0 {
		lines = append(lines, "Some checks could not run: "+strings.Join(unavailable, ", ")+".")
	}
	return strings.Join(lines, "\n")
}

// maybeSendDigest is called from the monitoring loop. It claims the slot in the database so
// two instances cannot both send, and it never retries within the same week.
func (a *app) maybeSendDigest(ctx context.Context) {
	var enabled bool
	var weekday, hour int
	if err := a.db.QueryRow(ctx, `SELECT digest_enabled, digest_weekday, digest_hour
		FROM monitoring_settings WHERE id=TRUE`).Scan(&enabled, &weekday, &hour); err != nil || !enabled {
		return
	}
	now := time.Now()
	if !digestDue(now, weekday, hour) {
		return
	}
	items, unavailable, _, err := a.cachedAttention(ctx)
	if err != nil {
		return
	}
	text := digestText(items, unavailable, a.digestOptimizeCount(ctx, now), a.digestChannelCount(ctx, now), now)

	var dest *string
	err = a.db.QueryRow(ctx, `UPDATE monitoring_settings SET digest_last_sent_at=NOW()
		WHERE id=TRUE AND digest_enabled AND alert_destination_id IS NOT NULL
		AND (digest_last_sent_at IS NULL OR digest_last_sent_at < NOW() - ($1 * INTERVAL '1 second'))
		RETURNING alert_destination_id::text`, int(digestMinGap.Seconds())).Scan(&dest)
	if err != nil || dest == nil {
		return
	}
	send := a.digestSend
	if send == nil {
		send = a.sendAlert
	}
	if err := send(ctx, *dest, "OpenManage weekly digest", text); err != nil {
		log.Printf("weekly digest not delivered")
	}
}

// digestOptimizeCount is 0 when the optimize tables are not present (an older database).
func (a *app) digestOptimizeCount(ctx context.Context, now time.Time) int {
	var exists bool
	if err := a.db.QueryRow(ctx, `SELECT to_regclass('wifi_optimize_runs') IS NOT NULL`).Scan(&exists); err != nil || !exists {
		return 0
	}
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_optimize_runs
		WHERE created_at >= $1 AND status IN ('applied','partially_applied')`, now.Add(-digestLookback)).Scan(&n); err != nil {
		return 0
	}
	return n
}

func (a *app) digestChannelCount(ctx context.Context, now time.Time) int {
	var n int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM wifi_channel_changes
		WHERE created_at >= $1 AND status='applied' AND kind='auto'`, now.Add(-digestLookback)).Scan(&n); err != nil {
		return 0
	}
	return n
}
