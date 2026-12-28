package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Each source reads only stored data (database or the in-memory observations the last poll
// left), except the optional firmware check, which reads the public release list; no source
// opens an SSH session or changes a device. Text is plain-language and never includes a MAC,
// passphrase, key or raw UCI value.

const (
	// One day past the longest scheduled backup interval (30 days), so a device on that
	// schedule is not flagged just before its next backup.
	attentionStaleBackupAfter = 31 * 24 * time.Hour
	attentionBackupGrace      = 24 * time.Hour
	attentionIPAMConflictCap  = 12
	attentionFirmwareTimeout  = 8 * time.Second
	// A guest key still on a device this long after expiry is stuck (expiry runs every minute).
	attentionGuestKeyGrace = 15 * time.Minute
)

// attentionKeyPart makes a value safe for one URL path segment in an item key.
func attentionKeyPart(value string) string {
	value = strings.TrimSpace(value)
	value = strings.NewReplacer("/", "_", " ", "_", "\t", "_", "\n", "_").Replace(value)
	if value == "" {
		return "unknown"
	}
	return value
}

func (a *app) attentionDeviceItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	var monitoring bool
	if err := a.db.QueryRow(ctx, `SELECT enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&monitoring); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	rows, err := a.db.Query(ctx, `SELECT id::text, name, status, last_seen_at
		FROM devices ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	for rows.Next() {
		var id, name, status string
		var lastSeen time.Time
		if err := rows.Scan(&id, &name, &status, &lastSeen); err != nil {
			return nil, err
		}
		var title, detail, key string
		switch status {
		case "offline":
			key = "device_offline:" + id
			title = name + " is offline"
			detail = "OpenManage could not reach this device."
			if !lastSeen.IsZero() {
				detail = "It last answered on " + lastSeen.UTC().Format("2 Jan 2006 15:04 UTC") + ". Check its power and network cable."
			}
		case "degraded":
			key = "device_degraded:" + id
			title = name + " needs attention"
			detail = "The last health check returned a warning or a partial response. Open the device to see which check failed."
		case "unknown":
			// A device that has never answered is only meaningful once checks are on.
			if !monitoring || now.Sub(lastSeen) < 24*time.Hour {
				continue
			}
			key = "device_never:" + id
			title = name + " has not been reached yet"
			detail = "OpenManage has not reached this device since it was added. Check its address and credentials."
		default:
			continue
		}
		out = append(out, attentionItem{
			Key: key, Severity: "warning", Source: "devices", Title: title, Detail: detail,
			Devices:     []attentionDevice{{ID: id, Name: name}},
			Evidence:    attentionEvidence{From: attentionTime(lastSeen), To: attentionTime(now)},
			Action:      attentionAction{Kind: "navigate", Path: "/devices/" + id, Label: "Open device"},
			Since:       lastSeen,
			Dismissible: false,
		})
	}
	return out, rows.Err()
}

func (a *app) attentionDriftItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	rows, err := a.db.Query(ctx, `SELECT cs.device_id::text, d.name, MIN(cs.captured_at), MAX(cs.captured_at), COUNT(*)
		FROM config_snapshots cs JOIN devices d ON d.id=cs.device_id
		WHERE cs.drift AND cs.acknowledged_at IS NULL
		GROUP BY cs.device_id, d.name
		ORDER BY d.name, cs.device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	for rows.Next() {
		var id, name string
		var first, last time.Time
		var count int
		if err := rows.Scan(&id, &name, &first, &last, &count); err != nil {
			return nil, err
		}
		out = append(out, attentionItem{
			Key: "drift:" + id, Severity: "warning", Source: "drift",
			Title:   name + " was changed outside OpenManage",
			Detail:  fmt.Sprintf("%d saved snapshot%s differ%s from the previous baseline. If you did not make the change, review it before changing the device.", count, attentionPlural(count), attentionPluralVerb(count)),
			Devices: []attentionDevice{{ID: id, Name: name}},
			Evidence: attentionEvidence{From: attentionTime(first), To: attentionTime(last),
				Figures: []attentionFigure{{Label: "Unreviewed snapshots", Value: float64(count)}}},
			Action:      attentionAction{Kind: "navigate", Path: "/devices/" + id, Label: "Review changes"},
			Since:       first,
			Dismissible: false,
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		sums, noValues, err := a.outsideChangeSummaries(ctx, out[i].Devices[0].Name, out[i].Devices[0].ID)
		if err != nil {
			return nil, err
		}
		if len(sums) > 0 {
			out[i].detailNoValues = outsideChangeDetail(noValues) + " " + out[i].Detail
			out[i].Detail = outsideChangeDetail(sums) + " " + out[i].Detail
		}
	}
	return out, nil
}

const attentionChangeLines = 5

// outsideChangeSummaries lists the plain change lines for a device's unreviewed drift, newest
// first, twice: with setting values (Admin) and without (other roles). Only configuration
// changes count: facts (release, packages) and observations are not something a person edited
// outside OpenManage.
func (a *app) outsideChangeSummaries(ctx context.Context, devName, deviceID string) (withValues, noValues []string, err error) {
	rows, err := a.db.Query(ctx, `SELECT dc.category, dc.entity, dc.key, dc.field, dc.kind, dc.summary
		FROM device_changes dc JOIN config_snapshots cs ON cs.id=dc.snapshot_id
		WHERE dc.device_id=$1 AND NOT dc.own_change AND cs.drift AND cs.acknowledged_at IS NULL
		ORDER BY dc.created_at DESC, dc.id DESC LIMIT 200`, deviceID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var category, entity, key, field, kind, summary string
		if err := rows.Scan(&category, &entity, &key, &field, &kind, &summary); err != nil {
			return nil, nil, err
		}
		if isConfigRecord(category, entity) && !volatileRecord(category, entity) {
			withValues = append(withValues, summary)
			noValues = append(noValues, changeLineWithoutValues(devName, category, entity, key, field, kind, summary))
		}
	}
	return withValues, noValues, rows.Err()
}

func outsideChangeDetail(sums []string) string {
	shown := sums
	if len(shown) > attentionChangeLines {
		shown = shown[:attentionChangeLines]
	}
	d := "Changed: " + strings.Join(shown, "; ")
	if more := len(sums) - len(shown); more > 0 {
		d += fmt.Sprintf("; and %d more", more)
	}
	return d + "."
}

// attentionConfigCheckItems: one card per device whose outside-change check could not run on
// its last poll (store review R1). Without the check an outside change would go unseen.
func (a *app) attentionConfigCheckItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	problems, err := a.configCheckProblems(ctx, "")
	if err != nil {
		return nil, err
	}
	out := []attentionItem{}
	for _, p := range problems {
		out = append(out, attentionItem{
			Key: "config_check:" + p.DeviceID, Severity: "warning", Source: "devices",
			Title: "OpenManage cannot check " + p.DeviceName + " for outside changes", Detail: p.Detail,
			Devices:     []attentionDevice{{ID: p.DeviceID, Name: p.DeviceName}},
			Evidence:    attentionEvidence{From: attentionTime(p.At), To: attentionTime(now)},
			Action:      attentionAction{Kind: "navigate", Path: "/devices/" + p.DeviceID, Label: "Open device"},
			Since:       p.At,
			Dismissible: false,
		})
	}
	return out, nil
}

func (a *app) attentionBestPracticeItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	key, err := encryptionKey()
	if err != nil {
		// The setup source explains the missing key; without it snapshots cannot be read.
		return nil, nil
	}
	devices, status, msg := a.loadPracticeDevices(ctx, key)
	if status != 0 {
		return nil, errors.New(msg)
	}
	report := analyzePractice(devices)
	if report.Findings == nil {
		return nil, nil
	}
	rows, err := a.db.Query(ctx, `SELECT device_id::text, code FROM best_practice_dismissals`)
	if err != nil {
		return nil, err
	}
	dismissed := map[[2]string]bool{}
	for rows.Next() {
		var id, code string
		if err := rows.Scan(&id, &code); err != nil {
			rows.Close()
			return nil, err
		}
		dismissed[[2]string{id, code}] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	applyDismissals(&report, dismissed)
	captured := map[string]time.Time{}
	for _, d := range devices {
		captured[d.ID] = d.CapturedAt
	}
	out := make([]attentionItem, 0, len(report.Findings))
	for _, f := range report.Findings {
		since := captured[f.DeviceID]
		if since.IsZero() {
			since = now
		}
		out = append(out, attentionItem{
			Key: "best_practice:" + f.DeviceID + ":" + f.Code, Severity: f.Severity, Source: "best_practice",
			Title: f.Title, Detail: f.Reason,
			Devices:     []attentionDevice{{ID: f.DeviceID, Name: f.DeviceName}},
			Evidence:    attentionEvidence{From: attentionTime(since), To: attentionTime(now)},
			Action:      attentionAction{Kind: "navigate", Path: "/configuration", Label: "Review checks"},
			Since:       since,
			Dismissible: false,
		})
	}
	return out, nil
}

// attentionFirmwareItems compares each device with the newest stable release on its own
// branch. It reads the public build-server release list (not a device) with a short timeout;
// a disabled server is a silent skip, while a broken one is reported in `unavailable`.
func (a *app) attentionFirmwareItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	serverURL, err := a.firmwareBuildServer(ctx)
	if errors.Is(err, errBuildServerDisabled) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	fctx, cancel := context.WithTimeout(ctx, attentionFirmwareTimeout)
	defer cancel()
	ov, err := fetchOverview(fctx, serverURL)
	if err != nil {
		return nil, err
	}
	latestByBranch := map[string]string{}
	for _, rel := range overviewReleases(ov) {
		if rel.Snapshot || rel.RC {
			continue
		}
		branch := releaseBranch(rel.Version)
		if _, ok := latestByBranch[branch]; !ok {
			latestByBranch[branch] = rel.Version
		}
	}
	if len(latestByBranch) == 0 {
		return nil, nil
	}
	rows, err := a.db.Query(ctx, `SELECT id::text, name, firmware FROM devices
		WHERE firmware <> '' AND status <> 'offline' ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	for rows.Next() {
		var id, name, firmware string
		if err := rows.Scan(&id, &name, &firmware); err != nil {
			return nil, err
		}
		// devices.firmware holds the release description ("OpenWrt 25.12.5 r..."); compare
		// the bare version. Snapshot builds track upstream and never get a stable "update".
		firmware = installedReleaseVersion(firmware)
		if firmware == "" || strings.HasSuffix(firmware, "SNAPSHOT") {
			continue
		}
		latest := latestByBranch[releaseBranch(firmware)]
		if latest == "" || compareReleases(firmware, latest) >= 0 {
			continue
		}
		out = append(out, attentionItem{
			Key: "firmware:" + id, Severity: "note", Source: "firmware",
			Title:    "Firmware update available for " + name,
			Detail:   fmt.Sprintf("It runs %s; %s is available on the same release branch. Review the upgrade plan before flashing.", firmware, latest),
			Devices:  []attentionDevice{{ID: id, Name: name}},
			Evidence: attentionEvidence{From: attentionTime(now), To: attentionTime(now)},
			Action:   attentionAction{Kind: "navigate", Path: "/firmware", Label: "Open firmware updates"},
			Since:    now, Dismissible: true,
		})
	}
	return out, rows.Err()
}

// attentionAdvisorItems turns the Wi-Fi advisor's setting suggestions into attention items.
// It reads stored client history only; no device is contacted. Tracking off means there is
// nothing to advise on, and the setup source already explains how to turn it on.
func (a *app) attentionAdvisorItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	var tracking bool
	err := a.db.QueryRow(ctx, `SELECT client_tracking_enabled FROM monitoring_settings WHERE id=TRUE`).Scan(&tracking)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if !tracking {
		return nil, nil
	}
	in, err := a.loadAdvisorInput(ctx, now)
	if err != nil {
		return nil, err
	}
	return advisorAttentionItems(analyzeAdvisor(in, now), now), nil
}

// advisorAttentionItems is pure so the mapping and its stable keys can be tested without a
// database. Only setting suggestions are included; physical placement advice belongs to the
// coverage slice. Client labels and MAC hints from the advisor evidence are never copied.
func advisorAttentionItems(rep advisorReport, now time.Time) []attentionItem {
	out := []attentionItem{}
	for _, s := range rep.Suggestions {
		if s.Kind != "setting" {
			continue
		}
		switch s.Code {
		case "sticky_clients", "ap_overlap", "ping_pong", "channel_clash":
		default:
			continue
		}
		names := append([]string(nil), s.Devices...)
		sort.Strings(names)
		suffix := attentionKeyPart(strings.Join(names, ","))
		if len(suffix) > 150 {
			sum := sha256.Sum256([]byte(suffix))
			suffix = hex.EncodeToString(sum[:8])
		}
		// One AP pair can clash on both bands, so the device set alone is not unique.
		// A short title hash keeps the key stable and distinct per suggestion.
		titleHash := sha256.Sum256([]byte(s.Title))
		key := "advisor:" + s.Code + ":" + suffix + ":" + hex.EncodeToString(titleHash[:4])
		figures := make([]attentionFigure, 0, len(s.Evidence.Figures))
		for _, f := range s.Evidence.Figures {
			figures = append(figures, attentionFigure(f))
		}
		from, to := s.Evidence.From, s.Evidence.To
		if from.IsZero() {
			from = rep.From
		}
		if to.IsZero() {
			to = rep.To
		}
		if from.IsZero() {
			from = now
		}
		if to.IsZero() {
			to = now
		}
		devices := make([]attentionDevice, 0, len(names))
		for _, name := range names {
			devices = append(devices, attentionDevice{Name: name})
		}
		out = append(out, attentionItem{
			Key:      key,
			Severity: s.Severity, Source: "advisor", Title: s.Title, Detail: s.Detail,
			Devices:     devices,
			Evidence:    attentionEvidence{From: attentionTime(from), To: attentionTime(to), Figures: figures},
			Action:      attentionAction{Kind: "navigate", Path: "/configuration", Label: "Open Wi-Fi advice"},
			Since:       from,
			Dismissible: s.Severity == "note",
		})
	}
	return out
}

func (a *app) attentionIPAMItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	if _, err := encryptionKey(); err != nil {
		// The setup source explains the missing key; without it snapshots cannot be read.
		return nil, nil
	}
	in, status, _ := a.loadIPAMInputs(ctx)
	if status != 0 {
		return nil, errors.New("could not read the address data")
	}
	v := buildIPAMView(in)
	ipamSince := now
	for _, router := range v.Routers {
		t := router.SnapshotCapturedAt
		if t == nil {
			t = router.PolledAt
		}
		if t != nil && t.Before(ipamSince) {
			ipamSince = *t
		}
	}
	out := []attentionItem{}
	for i, c := range v.Conflicts {
		if i >= attentionIPAMConflictCap {
			out = append(out, attentionItem{
				Key: "ipam_conflict:more", Severity: "warning", Source: "ipam",
				Title:  "More address conflicts need review",
				Detail: fmt.Sprintf("%d more conflicts are listed on the Addresses page.", len(v.Conflicts)-attentionIPAMConflictCap),
				Action: attentionAction{Kind: "navigate", Path: "/addresses", Label: "Open addresses"},
				Since:  ipamSince, Dismissible: false,
			})
			break
		}
		where := c.Subnet
		if c.IP != "" {
			where = c.IP
		}
		title := "Address conflict on " + where
		if where == "" {
			title = "Address conflict"
		}
		if c.Kind == conflictOneDeviceTwoLinks {
			title = "One device on two connections: " + where
		}
		out = append(out, attentionItem{
			Key:      "ipam_conflict:" + attentionKeyPart(c.Kind) + ":" + attentionKeyPart(c.IP) + ":" + attentionKeyPart(c.Subnet),
			Severity: c.Severity, Source: "ipam", Title: title, Detail: c.Message,
			Evidence:    attentionEvidence{From: attentionTime(ipamSince), To: attentionTime(now)},
			Action:      attentionAction{Kind: "navigate", Path: "/addresses", Label: "Review addresses"},
			Since:       ipamSince,
			Dismissible: c.Severity == "note",
		})
	}
	for _, s := range v.Subnets {
		if !s.hasPool || s.network == nil || s.poolHi < s.poolLo {
			continue
		}
		size := int(s.poolHi-s.poolLo) + 1
		used := 0
		for _, addr := range v.Addresses {
			n, ok := ip4Uint(net.ParseIP(addr.IP))
			if ok && n >= s.poolLo && n <= s.poolHi {
				used++
			}
		}
		if used < size && used*100 < size*90 {
			continue
		}
		severity, title := "note", "DHCP pool is almost full on "+s.DeviceName
		if used >= size {
			severity, title = "warning", "DHCP pool is full on "+s.DeviceName
		}
		poolSince := ipamSince
		for _, router := range v.Routers {
			if router.DeviceID != s.DeviceID {
				continue
			}
			if router.SnapshotCapturedAt != nil {
				poolSince = *router.SnapshotCapturedAt
			} else if router.PolledAt != nil {
				poolSince = *router.PolledAt
			}
		}
		out = append(out, attentionItem{
			Key:      "ipam_pool:" + s.DeviceID + ":" + attentionKeyPart(s.CIDR),
			Severity: severity, Source: "ipam", Title: title,
			Detail:  fmt.Sprintf("%d of %d addresses in the pool (%s to %s) are in use. New devices may not get an address.", used, size, s.PoolStart, s.PoolEnd),
			Devices: []attentionDevice{{ID: s.DeviceID, Name: s.DeviceName}},
			Evidence: attentionEvidence{From: attentionTime(poolSince), To: attentionTime(now),
				Figures: []attentionFigure{{Label: "Addresses in use", Value: float64(used)}, {Label: "Pool size", Value: float64(size)}}},
			Action:      attentionAction{Kind: "navigate", Path: "/addresses", Label: "Review the pool"},
			Since:       poolSince,
			Dismissible: severity == "note",
		})
	}
	return out, nil
}

// backupOverdueAfter is how long a scheduled backup may go unverified: three intervals, never
// less than three days, so one missed night or a short outage does not raise it.
func backupOverdueAfter(intervalSeconds int) time.Duration {
	d := 3 * time.Duration(intervalSeconds) * time.Second
	if d < 72*time.Hour {
		d = 72 * time.Hour
	}
	return d
}

func (a *app) attentionBackupItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	var scheduled bool
	var interval int
	if err := a.db.QueryRow(ctx, `SELECT backups_enabled, backup_interval_seconds FROM monitoring_settings WHERE id=TRUE`).Scan(&scheduled, &interval); err != nil {
		scheduled = false
	}
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.created_at, MIN(dc.created_at), MAX(b.captured_at), MAX(b.last_verified_at)
		FROM devices d
		JOIN device_credentials dc ON dc.device_id=d.id
		LEFT JOIN device_backups b ON b.device_id=d.id
		GROUP BY d.id, d.name, d.created_at
		ORDER BY d.name, d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	for rows.Next() {
		var id, name string
		var created, enrolled time.Time
		var last, verified *time.Time
		if err := rows.Scan(&id, &name, &created, &enrolled, &last, &verified); err != nil {
			return nil, err
		}
		graceFrom := created
		if enrolled.After(graceFrom) {
			graceFrom = enrolled
		}
		if last == nil {
			if now.Sub(graceFrom) < attentionBackupGrace {
				continue
			}
			out = append(out, attentionItem{
				Key: "backup_missing:" + id, Severity: "warning", Source: "backups",
				Title:    "No configuration backup for " + name,
				Detail:   "OpenManage has no backup of this device. A backup lets you restore it if a change goes wrong.",
				Devices:  []attentionDevice{{ID: id, Name: name}},
				Evidence: attentionEvidence{From: attentionTime(graceFrom), To: attentionTime(now)},
				Action:   attentionAction{Kind: "navigate", Path: "/devices/" + id + "/backups", Label: "Create a backup"},
				Since:    graceFrom, Dismissible: false,
			})
			continue
		}
		age := now.Sub(*last)
		// The schedule re-verifies each backup every interval, so a verification this far past
		// due means the scheduled backup keeps failing (the failure itself is only in the log).
		if scheduled && verified != nil {
			overdue := backupOverdueAfter(interval)
			if vAge := now.Sub(*verified); vAge > overdue && age <= attentionStaleBackupAfter {
				days := int(vAge.Hours() / 24)
				out = append(out, attentionItem{
					Key: "backup_overdue:" + id, Severity: "warning", Source: "backups",
					Title:   "Scheduled backup of " + name + " is not working",
					Detail:  "The last good check was " + strconv.Itoa(days) + " days ago. Check that the device is reachable, then take a backup by hand.",
					Devices: []attentionDevice{{ID: id, Name: name}},
					Evidence: attentionEvidence{From: attentionTime(*verified), To: attentionTime(now),
						Figures: []attentionFigure{{Label: "Days since the last good check", Value: float64(days)}}},
					Action: attentionAction{Kind: "navigate", Path: "/devices/" + id + "/backups", Label: "Open backups"},
					Since:  *verified, Dismissible: false,
				})
				continue
			}
		}
		if age <= attentionStaleBackupAfter {
			continue
		}
		out = append(out, attentionItem{
			Key: "backup_stale:" + id, Severity: "note", Source: "backups",
			Title:   "Backup for " + name + " is older than a month",
			Detail:  "The last backup is from " + last.UTC().Format("2 Jan 2006") + ". Take a fresh one before the next change.",
			Devices: []attentionDevice{{ID: id, Name: name}},
			Evidence: attentionEvidence{From: attentionTime(*last), To: attentionTime(now),
				Figures: []attentionFigure{{Label: "Days since the last backup", Value: float64(int(age.Hours() / 24))}}},
			Action:      attentionAction{Kind: "navigate", Path: "/devices/" + id + "/backups", Label: "Open backups"},
			Since:       *last,
			Dismissible: true,
		})
	}
	return out, rows.Err()
}

// attentionGuestKeyItems lists guest keys still on a device well past their expiry. That
// happens when the device was offline for a long time or a stored key cannot be decrypted.
func (a *app) attentionGuestKeyItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, COUNT(*), MIN(k.expires_at)
		FROM guest_pass_keys k JOIN devices d ON d.id=k.device_id
		WHERE k.removed_at IS NULL AND k.expires_at < $1
		GROUP BY d.id, d.name ORDER BY d.name, d.id`, now.Add(-attentionGuestKeyGrace))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	for rows.Next() {
		var id, name string
		var n int
		var oldest time.Time
		if err := rows.Scan(&id, &name, &n, &oldest); err != nil {
			return nil, err
		}
		out = append(out, attentionItem{
			Key: "guest_keys_expired:" + id, Severity: "warning", Source: "guest_wifi",
			Title:    "Expired guest keys are still on " + name,
			Detail:   "OpenManage could not remove " + fmt.Sprintf("%d guest key%s", n, attentionPlural(n)) + " after the expiry time. The device may be offline, or a stored key cannot be read.",
			Devices:  []attentionDevice{{ID: id, Name: name}},
			Evidence: attentionEvidence{From: attentionTime(oldest), To: attentionTime(now), Figures: []attentionFigure{{Label: "Keys past expiry", Value: float64(n)}}},
			Action:   attentionAction{Kind: "navigate", Path: "/devices/" + id, Label: "Open device"},
			Since:    oldest, Dismissible: false,
		})
	}
	return out, rows.Err()
}

// encryptionKeyAttention explains a key problem. An unreadable key file is a warning that
// cannot be dismissed: every stored credential is unavailable until it is fixed.
func encryptionKeyAttention(err error, now time.Time) attentionItem {
	item := attentionItem{
		Key: "setup:encryption_key", Severity: "note", Source: "setup",
		Title:       "The server encryption key is not configured",
		Detail:      "OpenManage cannot manage devices or read stored data until OPENMANAGE_ENCRYPTION_KEY is set on the server. Use your saved key. On a new install, make one with: openssl rand -base64 32. Then restart.",
		Evidence:    attentionEvidence{To: attentionTime(now)},
		Action:      attentionAction{Kind: "navigate", Path: "/preferences", Label: "Open settings"},
		Since:       now,
		Dismissible: true,
	}
	switch {
	case errors.Is(err, errEncryptionKeyUnreadable):
		item.Severity, item.Dismissible = "warning", false
		item.Title = "The encryption key file cannot be read"
		item.Detail = "The key file exists, but OpenManage cannot open it, so stored device credentials, snapshots and backups are unavailable. This usually means the file owner changed, for example after a container update. Give the data folder back to the user OpenManage runs as, then restart."
	case !errors.Is(err, errEncryptionKeyMissing):
		item.Detail = "OPENMANAGE_ENCRYPTION_KEY is not valid. It must be base64 encoding of exactly 32 random bytes."
	}
	return item
}

func (a *app) attentionSetupItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	out := []attentionItem{}
	if _, err := encryptionKey(); err != nil {
		out = append(out, encryptionKeyAttention(err, now))
	}
	var routers int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM devices WHERE role='router'`).Scan(&routers); err != nil {
		return nil, err
	}
	if routers == 0 {
		out = append(out, attentionItem{
			Key: "setup:router_role", Severity: "note", Source: "setup",
			Title:       "No device is set as the router",
			Detail:      "Some network and address features need one device marked as the router. Open a device and set its role.",
			Evidence:    attentionEvidence{To: attentionTime(now)},
			Action:      attentionAction{Kind: "navigate", Path: "/devices", Label: "Open devices"},
			Since:       now,
			Dismissible: true,
		})
	}
	var monitoring, snapshots, tracking bool
	var updated time.Time
	err := a.db.QueryRow(ctx, `SELECT enabled, snapshots_enabled, client_tracking_enabled, updated_at
		FROM monitoring_settings WHERE id=TRUE`).Scan(&monitoring, &snapshots, &tracking, &updated)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	since := updated
	if since.IsZero() {
		since = now
	}
	if !monitoring {
		out = append(out, attentionItem{
			Key: "setup:monitoring", Severity: "note", Source: "setup",
			Title:       "Device checks are off",
			Detail:      "OpenManage will not notice a device going offline until regular checks are on.",
			Evidence:    attentionEvidence{From: attentionTime(since), To: attentionTime(now)},
			Action:      attentionAction{Kind: "navigate", Path: "/monitoring", Label: "Open checks"},
			Since:       since,
			Dismissible: true,
		})
	}
	if !snapshots {
		out = append(out, attentionItem{
			Key: "setup:snapshots", Severity: "note", Source: "setup",
			Title:       "Scheduled snapshots are off",
			Detail:      "Configuration drift and best-practice checks need saved snapshots; without them those checks have no fresh data.",
			Evidence:    attentionEvidence{From: attentionTime(since), To: attentionTime(now)},
			Action:      attentionAction{Kind: "navigate", Path: "/monitoring", Label: "Open checks"},
			Since:       since,
			Dismissible: true,
		})
	}
	if !tracking {
		out = append(out, attentionItem{
			Key: "setup:tracking", Severity: "note", Source: "setup",
			Title:       "Device tracking is off",
			Detail:      "Wi-Fi roaming and coverage advice need client tracking; without it the app cannot see where devices are.",
			Evidence:    attentionEvidence{From: attentionTime(since), To: attentionTime(now)},
			Action:      attentionAction{Kind: "navigate", Path: "/floor-plan", Label: "Open the map"},
			Since:       since,
			Dismissible: true,
		})
	}
	return out, nil
}

func (a *app) attentionIGMPItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	_, iptv, _, _ := a.loadIGMPContextFromStore(ctx)
	if len(iptv) == 0 {
		return nil, nil
	}
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices WHERE role='router' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if cfgs, err := a.stateConfigs(ctx, []string{id}); err == nil {
			if sc, ok := cfgs[id]; ok {
				enabled := false
				for _, b := range listBridgeStates(sc.Cfg) {
					if b.IGMPSnooping {
						enabled = true
						break
					}
				}
				if enabled {
					continue
				}
			}
		}
		out = append(out, igmpAttentionItem(id, name, fmt.Sprintf("Multicast/IPTV traffic detected (%s).", strings.Join(iptv, ", ")), now))
	}
	return out, rows.Err()
}

const watchcatRestartBreakerLimit = 3

func (a *app) attentionWatchcatItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	rows, err := a.db.Query(ctx, `SELECT dc.device_id::text, d.name, MAX(COALESCE(NULLIF(dc.new_value,'')::int, 1)), MAX(dc.created_at)
		FROM device_changes dc
		JOIN devices d ON d.id = dc.device_id
		WHERE dc.source = 'watchcat' AND dc.created_at >= $1
		GROUP BY dc.device_id, d.name
		ORDER BY d.name, dc.device_id`, now.Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	for rows.Next() {
		var id, name string
		var restarts int
		var last time.Time
		if err := rows.Scan(&id, &name, &restarts, &last); err != nil {
			return nil, err
		}
		if restarts <= 0 {
			continue
		}
		out = append(out, watchcatAttentionItem(id, name, restarts, last))
	}
	return out, rows.Err()
}

func watchcatAttentionItem(deviceID, deviceName string, restarts int, since time.Time) attentionItem {
	sev := "warning"
	title := fmt.Sprintf("%s restarted automatically after losing its connection", deviceName)
	detail := fmt.Sprintf("Watchcat recorded %d automatic restart%s in the last 24 hours.", restarts, attentionPlural(restarts))
	if restarts >= watchcatRestartBreakerLimit {
		sev = "problem"
		title = fmt.Sprintf("Watchcat paused on %s after %d restarts", deviceName, restarts)
		detail = "The 24-hour restart limit (3) stopped automatic restarts to prevent a reboot loop. Check the upstream connection before re-enabling."
	}
	return attentionItem{
		Key:         "watchcat:" + deviceID,
		Severity:    sev,
		Source:      "watchcat",
		Devices:     []attentionDevice{{ID: deviceID, Name: deviceName}},
		Title:       title,
		Detail:      detail,
		Action:      attentionAction{Kind: "navigate", Path: "/settings/" + deviceID + "?page=system", Label: "Open settings"},
		Since:       since,
		Dismissible: false,
	}
}

func (a *app) attentionHTTPSCertItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	rows, err := a.db.Query(ctx, `SELECT dr.device_id::text, d.name, dr.fields
		FROM device_records dr
		JOIN devices d ON d.id = dr.device_id
		WHERE dr.category='system' AND dr.entity=$1
		ORDER BY d.name, dr.device_id`, httpsCertEntity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	cutoff := now.Add(httpsCertExpiryWarnDays * 24 * time.Hour)
	for rows.Next() {
		var id, name string
		var fields map[string]string
		if err := rows.Scan(&id, &name, &fields); err != nil {
			return nil, err
		}
		notAfter, err := time.Parse(time.RFC3339, fields["not_after"])
		if err != nil {
			continue
		}
		if notAfter.Before(cutoff) {
			subj := fields["subject"]
			if subj == "" {
				subj = name
			}
			out = append(out, httpsCertExpiryAttentionItem(id, name, subj, notAfter, now))
		}
	}
	return out, rows.Err()
}

// attentionGuestBotItems raises a problem for each Telegram bot whose token Telegram
// rejected. A bad token cannot send a Telegram reply, so the app is the only place to say it.
func (a *app) attentionGuestBotItems(ctx context.Context, now time.Time) ([]attentionItem, error) {
	rows, err := a.db.Query(ctx, `SELECT id::text, label, token_rejected_at FROM chat_destinations
		WHERE kind='telegram' AND NOT disabled AND accept_commands AND token_rejected_at IS NOT NULL
		ORDER BY label, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []attentionItem{}
	for rows.Next() {
		var id, label string
		var at time.Time
		if err := rows.Scan(&id, &label, &at); err != nil {
			return nil, err
		}
		out = append(out, attentionItem{
			Key:      "guest_bot_token:" + id,
			Severity: "problem",
			Source:   "guest_bot",
			Title:    "Telegram rejected the bot token",
			Detail:   "The bot \"" + label + "\" cannot receive commands. Paste a new token from BotFather to turn it back on.",
			Since:    at,
			Action:   attentionAction{Kind: "navigate", Path: "/preferences", Label: "Open bot settings"},
		})
	}
	return out, rows.Err()
}
