package main

import (
	"context"
	"errors"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Device-data slice S2 (docs/device-data.md sections 3 and 10): facts (what a device is) and
// observations (what it saw) are typed records in device_records, next to the config records
// ingestConfigExportAs writes. Each domain owns its own rows: a config read never deletes a fact
// and a facts read never deletes config.
//
//	device / device     (key "device")     model, board, release, ... merged from several sources
//	device / package    (key = name)       version, user_installed, hold
//	device / light state (key "state")     the status light's judged state (ok, attention, tether,
//	                                       no_internet, link_down) with gateway and internet reach; volatile
//	device / resources  (key "resources")  free space and memory; volatile, never a change
//	wifi   / radio state (key = radio)     up, ssids; volatile, never a change
//	wifi   / mesh uplink (key "uplink")    gateway port, mesh/WDS peer counts (S4)
//	wifi   / neighbour sync (key "nrsyncd") running, neighbour counts (S4)
//	addresses / lease     (key = MAC)      ip, hostname
//	addresses / neighbour (key = MAC)      ip
const (
	entityDevice      = "device"
	entityPackage     = "package"
	entityResources   = "resources"
	entityLightState  = "light state"
	entityOffload     = "offload"
	entityRadioUp     = "radio state"
	entityUsteerSetup = "usteer setup"
	entityLease       = "lease"
	entityNeigh       = "neighbour"
)

// recordDomain says which writer owns a record: "facts", "observations" or "config".
func recordDomain(category, entity string) string {
	switch {
	case category == "device",
		category == "system" && entity == entityOffload,
		category == "services" && entity == entityUsteerSetup,
		category == "probe",
		category == "wifi" && (entity == entityRadioUp || entity == entityOnAir || entity == entityMeshUplink || entity == entityNeighSync ||
			entity == entityNeighbourAP || entity == entityChanSurvey || entity == entityRadarEvent || entity == entityDFSChannel ||
			entity == entityOwnBSSID || entity == entityAPReading || entity == entityHeardBy):
		return "facts"
	case category == "addresses" && (entity == entityLease || entity == entityNeigh), isPortObservation(category, entity):
		return "observations"
	case category == "network" && (entity == entityStatusRoute || entity == entityStatusConnCount || entity == entityStatusCounter),
		category == "device" && (entity == entityStatusProcessSum || entity == entityStatusService || isTaskEntity(entity)),
		category == "network" && (entity == entityWGTool || entity == entityWGTunnel || entity == entityWGPeerStatus || entity == entityWanLink):
		return "facts"
	}
	return "config"
}

func isConfigRecord(category, entity string) bool { return recordDomain(category, entity) == "config" }

// volatileRecord marks records that change on every read (free space, link up). They are stored
// but never produce a change row or move the state version.
func volatileRecord(category, entity string) bool {
	return entity == entityLED || entity == entityLightState || entity == entityResources || entity == entityRadioUp || entity == entityOnAir || entity == entityHealthDetail || entity == entityUsteerSetup ||
		entity == entityNeighbourAP || entity == entityChanSurvey || entity == entityRadarEvent || entity == entityDFSChannel ||
		entity == entityOwnBSSID || entity == entityAPReading || entity == entityHeardBy || entity == entityNetHealth ||
		entity == entityStatusRoute || entity == entityStatusConnCount || entity == entityStatusCounter || entity == entityStatusProcessSum || entity == entityStatusService || isTaskEntity(entity) ||
		entity == entityWGTool || entity == entityWGTunnel || entity == entityWGPeerStatus || entity == entityWanLink ||
		(isPortObservation(category, entity) && entity != entityLiveRoute && entity != entityPortSum)
}

// quietRecord marks records that are stored and change-tracked but whose coming and going does
// not move the state version: ARP entries appear and expire as clients idle, so counting them
// made every open page re-read the whole snapshot most minutes (store review R16). Lease changes
// still move it.
func quietRecord(category, entity string) bool {
	return category == "addresses" && entity == entityNeigh
}

// recordWrite describes one non-config write into device_records.
type recordWrite struct {
	Records []deviceRecord
	// Replace says which stored records this write owns completely: rows it owns that are not in
	// Records are deleted. Nil means upsert only.
	Replace func(category, entity string) bool
	// Merge keeps fields stored by another source and only overwrites the ones named here.
	Merge bool
	// Changes writes a plain change row per difference (facts). Observations churn too much.
	Changes bool
	// OwnChange marks the changes as OpenManage's own doing.
	OwnChange bool
}

// ingestRecords stores facts or observations in one transaction: upsert, delete what the write
// owns and the device no longer reports, add change rows, bump the state version when something
// real moved, and drop the network-state cache. It never touches a device.
func (a *app) ingestRecords(ctx context.Context, source, deviceID string, w recordWrite) error {
	if len(w.Records) == 0 && w.Replace == nil {
		return nil
	}
	cleanRecords(w.Records)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Read-merge-write under the per-device ingest lock, so two writers cannot both merge into
	// the same old fields and the slower one put an old value back (store review R6).
	if _, err := tx.Exec(ctx, deviceIngestLockSQL, deviceID); err != nil {
		return err
	}
	old, err := loadDeviceRecords(ctx, tx, deviceID, func(c, e string) bool { return !isConfigRecord(c, e) })
	if err != nil {
		return err
	}
	oldByID := map[string]deviceRecord{}
	hadGroup := map[string]bool{}
	for _, r := range old {
		oldByID[r.id()] = r
		hadGroup[r.Category+"/"+r.Entity] = true
	}
	next := make([]deviceRecord, 0, len(w.Records))
	for _, r := range w.Records {
		if w.Merge {
			if o, ok := oldByID[r.id()]; ok {
				merged := map[string]string{}
				for k, v := range o.Fields {
					merged[k] = v
				}
				for k, v := range r.Fields {
					merged[k] = v
				}
				r.Fields = merged
			}
		}
		next = append(next, r)
	}

	dirty := false
	nextIDs := map[string]bool{}
	for _, r := range next {
		nextIDs[r.id()] = true
		if volatileRecord(r.Category, r.Entity) || quietRecord(r.Category, r.Entity) {
			continue
		}
		if o, ok := oldByID[r.id()]; !ok || len(changedFields(o.Fields, r.Fields)) > 0 {
			dirty = true
		}
	}
	var before []deviceRecord
	for _, o := range old {
		if volatileRecord(o.Category, o.Entity) {
			continue
		}
		gone := w.Replace != nil && w.Replace(o.Category, o.Entity) && !nextIDs[o.id()]
		if gone && !quietRecord(o.Category, o.Entity) {
			dirty = true
		}
		if nextIDs[o.id()] || gone {
			before = append(before, o)
		}
	}
	var changes []deviceChange
	if w.Changes {
		var devName string
		_ = tx.QueryRow(ctx, `SELECT name FROM devices WHERE id=$1`, deviceID).Scan(&devName)
		var after []deviceRecord
		for _, r := range next {
			if !volatileRecord(r.Category, r.Entity) && hadGroup[r.Category+"/"+r.Entity] {
				after = append(after, r)
			}
		}
		// A group seen for the first time (packages after the first inventory) is not a change.
		for _, c := range diffDeviceRecords(devName, before, after) {
			if c.Kind == "changed" && oldByID[recordID(c.Category, c.Entity, c.Key)].Fields[c.Field] == "" {
				continue // a field learned for the first time, not a change
			}
			changes = append(changes, c)
		}
	}
	if err := upsertDeviceRecords(ctx, tx, deviceID, source, next, w.Merge); err != nil {
		return err
	}
	if w.Replace != nil {
		if err := deleteMissingRecords(ctx, tx, deviceID, next, w.Replace); err != nil {
			return err
		}
	}
	if len(changes) > 0 {
		if err := writeDeviceChanges(ctx, tx, deviceID, 0, source, w.OwnChange, changes); err != nil {
			return err
		}
	}
	listChanged, err := syncDeviceFacts(ctx, tx, deviceID)
	if err != nil {
		return err
	}
	if dirty || len(changes) > 0 || listChanged {
		if err := bumpStateVersion(ctx, tx); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if dirty || len(changes) > 0 {
		a.invalidateNetworkState()
	}
	if listChanged {
		// The "update available" notice is cached; drop it so it follows the new release.
		a.attention.invalidate()
	}
	return nil
}

func recordID(category, entity, key string) string {
	return deviceRecord{Category: category, Entity: entity, Key: key}.id()
}

// loadDeviceRecords reads a device's stored records that pass keep.
func loadDeviceRecords(ctx context.Context, tx pgx.Tx, deviceID string, keep func(category, entity string) bool) ([]deviceRecord, error) {
	rows, err := tx.Query(ctx, `SELECT category,entity,key,fields,read_at FROM device_records WHERE device_id=$1 ORDER BY category,entity,key`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []deviceRecord
	for rows.Next() {
		var r deviceRecord
		if err := rows.Scan(&r.Category, &r.Entity, &r.Key, &r.Fields, &r.ReadAt); err != nil {
			return nil, err
		}
		if keep(r.Category, r.Entity) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// syncDeviceFacts keeps devices.model and devices.firmware (what the device list shows) equal to
// the stored facts, so the device list and the Firmware page can never disagree (M7).
func syncDeviceFacts(ctx context.Context, tx pgx.Tx, deviceID string) (bool, error) {
	var f map[string]string
	err := tx.QueryRow(ctx, `SELECT fields FROM device_records WHERE device_id=$1 AND category='device' AND entity='device' AND key='device'`, deviceID).Scan(&f)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	model, firmware := f["model"], f["release_description"]
	// A description that does not name the stored release is from before an upgrade.
	if f["release"] != "" && !strings.Contains(firmware, f["release"]) {
		firmware = cleanInventoryField("OpenWrt " + f["release"])
	}
	if model == "" && firmware == "" {
		return false, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE devices SET model=COALESCE(NULLIF($2,''),model), firmware=COALESCE(NULLIF($3,''),firmware)
		WHERE id=$1 AND (model IS DISTINCT FROM COALESCE(NULLIF($2,''),model) OR firmware IS DISTINCT FROM COALESCE(NULLIF($3,''),firmware))`,
		deviceID, model, firmware)
	return tag.RowsAffected() > 0, err
}

// ingestFactsAs stores what the status poll or health check learned about a device. Upsert and
// merge only: a poll does not know packages, so it must not delete them.
func (a *app) ingestFactsAs(ctx context.Context, source, deviceID string, inv deviceInventory) {
	if inv.Layout != nil {
		a.ingestBoardFacts(ctx, source, deviceID, *inv.Layout)
	}
	if inv.MAC != "" {
		a.ingestDeviceMAC(ctx, source, deviceID, inv.MAC)
	}
	if inv.Offload != nil {
		a.ingestOffloadFacts(ctx, source, deviceID, *inv.Offload)
		a.usageOffload.set(deviceID, inv.Offload.FlowOffloading, inv.Offload.FlowOffloadingHW)
	}
	recs := factsFromInventory(inv)
	if len(recs) == 0 {
		return
	}
	if err := a.ingestRecords(ctx, source, deviceID, recordWrite{Records: recs, Merge: true, Changes: true}); err != nil {
		log.Printf("device facts could not be stored for device %s: %s", deviceID, storeErrClass(err))
	}
}

// factsFromInventory turns what `ubus call system board` reported into the device record.
func factsFromInventory(inv deviceInventory) []deviceRecord {
	f := map[string]string{}
	put(f, "model", inv.Model)
	put(f, "board", inv.Board)
	put(f, "release", inv.Version)
	put(f, "release_description", inv.Firmware)
	put(f, "distribution", inv.Distribution)
	if len(f) == 0 {
		return nil
	}
	return []deviceRecord{{Category: "device", Entity: entityDevice, Key: "device", Fields: f}}
}

func put(m map[string]string, k, v string) {
	if v = strings.TrimSpace(v); v != "" {
		m[k] = v
	}
}

// ingestInventoryFacts stores a firmware inventory as facts: device details, every package, the
// radios' up state, and free space. Packages and radio state are replaced as a set.
func (a *app) ingestInventoryFacts(ctx context.Context, source, deviceID string, m firmwareManifest) {
	recs := factsFromManifest(m)
	if len(recs) == 0 {
		return
	}
	w := recordWrite{Records: recs, Merge: true, Changes: true, OwnChange: source == ingestSourceApply}
	if !m.Truncated {
		// A truncated inventory is a partial list: never delete packages because of it.
		w.Replace = func(c, e string) bool {
			return c == "device" && e == entityPackage || c == "wifi" && e == entityRadioUp
		}
	}
	if err := a.ingestRecords(ctx, source, deviceID, w); err != nil {
		log.Printf("firmware inventory facts could not be stored for device %s", deviceID)
	}
}

// ingestPackageFacts stores the installed package list a Refresh read. Packages are
// replaced as a set, so a removed package disappears; a failed read never calls this.
func (a *app) ingestPackageFacts(ctx context.Context, source, deviceID string, pkgs []firmwarePackage) {
	recs := make([]deviceRecord, 0, len(pkgs))
	seen := map[string]bool{}
	for _, p := range pkgs {
		if p.Name == "" || seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		f := map[string]string{"version": p.Version, "user_installed": strconv.FormatBool(p.UserInstalled)}
		if p.Hold {
			f["hold"] = "true"
		}
		recs = append(recs, deviceRecord{Category: "device", Entity: entityPackage, Key: p.Name, Fields: f})
	}
	if len(recs) == 0 {
		return
	}
	w := recordWrite{
		Records: recs, Merge: true, Changes: true,
		Replace: func(c, e string) bool { return c == "device" && e == entityPackage },
	}
	if err := a.ingestRecords(ctx, source, deviceID, w); err != nil {
		log.Printf("installed packages could not be stored for device %s", deviceID)
	}
}

func factsFromManifest(m firmwareManifest) []deviceRecord {
	var out []deviceRecord
	d := map[string]string{}
	put(d, "model", m.Model)
	put(d, "board", m.BoardName)
	put(d, "release", m.Release)
	put(d, "revision", m.Revision)
	// Without this, the description from before an upgrade stays and keeps naming the old
	// version on the device list and in update notices.
	put(d, "release_description", m.Description)
	put(d, "target", m.Target)
	put(d, "arch", m.Arch)
	put(d, "package_manager", m.PackageManager)
	d["extroot"] = strconv.FormatBool(m.Extroot)
	if len(d) > 0 {
		out = append(out, deviceRecord{Category: "device", Entity: entityDevice, Key: "device", Fields: d})
	}
	res := map[string]string{
		"overlay_total_kb": strconv.FormatInt(m.OverlayTotalKB, 10), "overlay_free_kb": strconv.FormatInt(m.OverlayFreeKB, 10),
		"mem_total_kb": strconv.FormatInt(m.MemTotalKB, 10), "mem_available_kb": strconv.FormatInt(m.MemAvailableKB, 10),
	}
	out = append(out, deviceRecord{Category: "device", Entity: entityResources, Key: "resources", Fields: res})
	seen := map[string]bool{}
	for _, p := range m.Packages {
		if p.Name == "" || seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		f := map[string]string{"version": p.Version, "user_installed": strconv.FormatBool(p.UserInstalled)}
		if p.Hold {
			f["hold"] = "true"
		}
		out = append(out, deviceRecord{Category: "device", Entity: entityPackage, Key: p.Name, Fields: f})
	}
	for _, r := range m.Wireless {
		if r.Name == "" || seen["radio:"+r.Name] {
			continue
		}
		seen["radio:"+r.Name] = true
		out = append(out, deviceRecord{Category: "wifi", Entity: entityRadioUp, Key: r.Name,
			Fields: map[string]string{"up": strconv.FormatBool(r.Up), "ssids": strings.Join(r.SSIDs, "\n")}})
	}
	return out
}

// ingestObservationsAs stores one client poll's leases and neighbours. The newest poll replaces
// the device's earlier ones; a restart loads them back (loadObservationsAtStartup).
func (a *app) ingestObservationsAs(ctx context.Context, source, deviceID string, obs ipamObservation) {
	w := recordWrite{
		Records: observationRecords(obs),
		Replace: func(c, e string) bool { return c == "addresses" && recordDomain(c, e) == "observations" },
	}
	if err := a.ingestRecords(ctx, source, deviceID, w); err != nil {
		log.Printf("address observations could not be stored for device %s", deviceID)
	}
}

func neighbourFields(n ipamNeighbour) map[string]string {
	f := map[string]string{"ip": n.IP}
	if n.Stale {
		f["stale"] = "true"
	}
	return f
}

func observationRecords(obs ipamObservation) []deviceRecord {
	out := make([]deviceRecord, 0, len(obs.Leases)+len(obs.Neigh))
	seen := map[string]bool{}
	for _, l := range obs.Leases {
		if l.MAC == "" || seen["l"+l.MAC] {
			continue
		}
		seen["l"+l.MAC] = true
		f := map[string]string{"ip": l.IP}
		put(f, "hostname", l.Hostname)
		out = append(out, deviceRecord{Category: "addresses", Entity: entityLease, Key: l.MAC, Fields: f})
	}
	for _, n := range obs.Neigh {
		if n.MAC == "" || seen["n"+n.MAC] {
			continue
		}
		seen["n"+n.MAC] = true
		out = append(out, deviceRecord{Category: "addresses", Entity: entityNeigh, Key: n.MAC, Fields: neighbourFields(n)})
	}
	return out
}

// loadObservationsAtStartup refills the in-memory address observations from the store, so IPAM
// shows addresses straight after a restart (M5). ObservedAt is the stored read time, so an old
// observation still counts as stale until the next poll.
func (a *app) loadObservationsAtStartup(ctx context.Context) {
	rows, err := a.db.Query(ctx, `SELECT device_id::text, entity, key, fields->>'ip', COALESCE(fields->>'hostname',''), COALESCE(fields->>'stale','')='true', read_at
		FROM device_records WHERE category='addresses' AND entity IN ('lease','neighbour') ORDER BY device_id, entity, key`)
	if err != nil {
		log.Printf("stored address observations could not be loaded")
		return
	}
	defer rows.Close()
	byDev := map[string]*ipamObservation{}
	for rows.Next() {
		var id, entity, key, ip, host string
		var at time.Time
		var stale bool
		if err := rows.Scan(&id, &entity, &key, &ip, &host, &stale, &at); err != nil {
			log.Printf("stored address observations could not be read")
			return
		}
		o := byDev[id]
		if o == nil {
			o = &ipamObservation{}
			byDev[id] = o
		}
		if at.After(o.ObservedAt) {
			o.ObservedAt = at
		}
		if entity == entityLease {
			o.Leases = append(o.Leases, ipamLease{MAC: key, IP: ip, Hostname: host})
		} else {
			o.Neigh = append(o.Neigh, ipamNeighbour{MAC: key, IP: ip, Stale: stale})
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("device facts: %v", err)
	}
	ids := make([]string, 0, len(byDev))
	for id := range byDev {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		a.ipamObs.set(id, *byDev[id])
	}
	if len(ids) > 0 {
		log.Printf("loaded stored address observations for %d device(s)", len(ids))
	}
}
