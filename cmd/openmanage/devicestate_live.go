package main

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"
)

// Device-data slice S4 (docs/device-data.md): a live read of a device never ends in the page
// that asked. Every read ends in the store through one of the helpers below, so the Wi-Fi page,
// IPAM, advisors and the next reader see what the last read saw. All helpers are best effort: a
// store failure is logged without the device text and never fails the read that caused it.

const (
	entityMeshUplink = "mesh uplink"
	entityNeighSync  = "neighbour sync"
	liveIngestTTL    = 15 * time.Second
)

// liveIngestCtx outlives a request that was cancelled (the browser closed) so what the device
// answered is still kept, but is bounded.
func liveIngestCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), liveIngestTTL)
}

// ingestLiveExport stores a full `uci export` text read by a feature (settings editor, topology,
// VLAN plan, Wi-Fi password, ...). userID is the signed-in reader, or "" for a background read.
// ownChange must be true only for a read taken right after OpenManage's own change was
// confirmed (not drift).
func (a *app) ingestLiveExport(ctx context.Context, source, deviceID, userID string, ownChange bool, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	_, fail := a.ingestConfigExportAs(ictx, source, deviceID, userID, ownChange, text)
	if fail != nil {
		log.Printf("a live configuration read could not be stored for device %s", deviceID)
	}
	a.noteReadStored(ctx, deviceID, fail)
}

// ingestInventoryOutput stores the facts in a live firmware-inventory text (packages, release,
// free space). Text that does not parse is ignored.
func (a *app) ingestInventoryOutput(ctx context.Context, source, deviceID, output string) {
	m, err := parseFirmwareInventory(output)
	if err != nil {
		return
	}
	a.ingestManifest(ctx, source, deviceID, m)
}

// ingestManifest stores an inventory that was already parsed by the caller. Source apply marks
// the changes as OpenManage's own.
func (a *app) ingestManifest(ctx context.Context, source, deviceID string, m firmwareManifest) {
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	a.ingestInventoryFacts(ictx, source, deviceID, m)
}

// ingestManifestAndInventory stores a manifest read right after OpenManage changed a device's
// packages: the device-state facts and the firmware inventory row the Firmware page lists
// from. A store failure is logged; the change itself already happened.
func (a *app) ingestManifestAndInventory(ctx context.Context, source, deviceID string, m firmwareManifest) {
	a.ingestManifest(ctx, source, deviceID, m)
	sctx, cancel := liveIngestCtx(ctx)
	defer cancel()
	if _, fail := a.storeFirmwareInventory(sctx, deviceID, "", m); fail != nil {
		log.Printf("the firmware inventory could not be stored after a package change on device %s", deviceID)
	}
}

// ingestMeshUplink stores what the mesh probe saw: where the uplink leaves the device and how
// many mesh or WDS peers hang off it.
func (a *app) ingestMeshUplink(ctx context.Context, source, deviceID string, u meshUplink) {
	if !u.Known {
		return
	}
	f := map[string]string{
		"default_dev": u.DefaultDev, "default_kind": u.DefaultKind,
		"gateway_port": u.GatewayPort, "port_kind": u.PortKind,
	}
	if u.MeshSeen {
		f["mesh_peers"] = strconv.Itoa(u.MeshPeers)
	}
	if u.WDSSeen {
		f["wds_peers"] = strconv.Itoa(u.WDSPeers)
	}
	a.ingestFactRecord(ctx, source, deviceID, deviceRecord{Category: "wifi", Entity: entityMeshUplink, Key: "uplink", Fields: f}, false)
	a.promoteMeshMember(ctx, deviceID, u.MeshSeen && u.MeshPeers > 0, u.DefaultKind == "wired")
}

// promoteMeshMember marks a recorded mesh group member "ready" once a read proves its link:
// a Wi-Fi mesh member needs a mesh peer, a wired member needs a wired uplink. A member that
// has no row, or is already ready, is left alone. It writes nothing to any device.
func (a *app) promoteMeshMember(ctx context.Context, deviceID string, meshPeer, wiredUplink bool) {
	if !meshPeer && !wiredUplink {
		return
	}
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	_, err := a.db.Exec(ictx, `UPDATE mesh_group_members SET status='ready'
		WHERE device_id=$1 AND status='pending'
		  AND ((backhaul='wired' AND $3) OR (backhaul<>'wired' AND $2))`, deviceID, meshPeer, wiredUplink)
	if err != nil {
		log.Printf("mesh member status could not be updated for device %s", deviceID)
	}
}

// ingestMeshPeerProbe stores the mesh peer count from a peer-only probe. It merges, so the
// uplink fields an earlier full probe stored are kept.
func (a *app) ingestMeshPeerProbe(ctx context.Context, source, deviceID string, probe meshPeerProbe) {
	a.ingestFactRecord(ctx, source, deviceID, deviceRecord{Category: "wifi", Entity: entityMeshUplink, Key: "uplink",
		Fields: map[string]string{"mesh_peers": strconv.Itoa(probe.Peers)}}, true)
	a.promoteMeshMember(ctx, deviceID, probe.Peers > 0, false)
}

// ingestNeighSync stores whether the 802.11k neighbour report daemon runs and its neighbour
// counts per radio.
func (a *app) ingestNeighSync(ctx context.Context, source, deviceID string, running bool, neighbours map[string]int) {
	f := map[string]string{"running": strconv.FormatBool(running)}
	for iface, n := range neighbours {
		f["neighbours_"+iface] = strconv.Itoa(n)
	}
	// A status-only read (no counts) keeps the counts an earlier read stored.
	a.ingestFactRecord(ctx, source, deviceID, deviceRecord{Category: "wifi", Entity: entityNeighSync, Key: "nrsyncd", Fields: f}, neighbours == nil)
}

// ingestFactRecord stores one fact record. A probe's newest answer replaces the record, unless
// merge is set (the read only knows some of its fields).
// ingestFactKey stores one record and overwrites only that exact key. Use it where several keys
// share an entity (speedtest latest, before, history:*): ingestFactRecord replaces the whole entity.
func (a *app) ingestFactKey(ctx context.Context, source, deviceID string, rec deviceRecord) {
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	// No Replace: upsert overwrites this key's fields and leaves the entity's other keys alone.
	if err := a.ingestRecords(ictx, source, deviceID, recordWrite{Records: []deviceRecord{rec}}); err != nil {
		log.Printf("a device fact could not be stored for device %s", deviceID)
	}
}

func (a *app) ingestFactRecord(ctx context.Context, source, deviceID string, rec deviceRecord, merge bool) {
	ictx, cancel := liveIngestCtx(ctx)
	defer cancel()
	w := recordWrite{Records: []deviceRecord{rec}, Merge: merge}
	if !merge {
		w.Replace = func(c, e string) bool { return c == rec.Category && e == rec.Entity }
	}
	err := a.ingestRecords(ictx, source, deviceID, w)
	if err != nil {
		log.Printf("a device fact could not be stored for device %s", deviceID)
	}
}
