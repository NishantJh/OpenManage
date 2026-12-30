package main

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Device-data slice S6 (docs/device-data.md 3.4): every Refresh button means "read the devices
// now". The server reads each device's configuration and facts over one verified SSH session,
// stores both, and answers with the new state version. The page then re-reads the store.

const (
	refreshDeviceTimeout = 40 * time.Second
	refreshFleetTimeout  = 40 * time.Second
	refreshFleetWorkers  = 3
)

// refreshRead is what one live read of a device returned. Empty fields were not read.
type refreshRead struct {
	ConfigText string
	// ReadAt is when the configuration read began (zero: just now).
	ReadAt    time.Time
	Inventory deviceInventory
	// Mesh is the read-only mesh uplink probe (peer count and uplink kind). Nil when the
	// probe could not run; the stored value is kept then.
	Mesh *meshUplink
	// Packages is the installed package list. Nil when the read failed; the stored list
	// is kept then.
	Packages []firmwarePackage
	// Obs is the read-only port/neighbour observation. Nil when the read failed; the stored
	// observation is kept then.
	Obs *vlanObservation
	// Usteer is what usteer and nrsyncd look like now. Nil when not read (or no radios); the
	// stored state is kept then.
	Usteer *usteerDeviceSetup
}

// deviceRefreshResult is one device's outcome. Error is plain words, never device output.
type deviceRefreshResult struct {
	DeviceID string     `json:"device_id"`
	Name     string     `json:"name,omitempty"`
	OK       bool       `json:"ok"`
	Error    string     `json:"error,omitempty"`
	ReadAt   *time.Time `json:"read_at,omitempty"`
}

type refreshResponse struct {
	StateVersion int64                 `json:"state_version"`
	Devices      []deviceRefreshResult `json:"devices"`
}

// readDeviceNow reads the configuration and system board of one device over a single session.
func (a *app) readDeviceNow(ctx context.Context, deviceID string) (refreshRead, error) {
	target, err := a.loadDeviceTarget(ctx, deviceID)
	if err != nil {
		_, msg := targetError(err)
		return refreshRead{}, errors.New(msg)
	}
	session, err := openPooledDeviceSession(ctx, target, healthCheckTimeout)
	if err != nil {
		return refreshRead{}, errors.New("could not open a verified SSH session")
	}
	defer session.Close()
	var out refreshRead
	out.ReadAt = time.Now()
	cfg := session.run(configExportOperation)
	if cfg.Status != "ok" {
		return refreshRead{}, errors.New("could not read the configuration")
	}
	out.ConfigText = cfg.Output
	// Packages come second, before the optional probes: a slow device used to run out of time
	// before the last read, and setup then failed with "Wi-Fi package not read".
	// The installed package list fills the same device/package bucket the SQM offer and the
	// mesh wpad check read. A failed read keeps the stored list.
	if res := session.run(refreshPackagesOperation); res.Status == "ok" {
		out.Packages = parseInstalledPackages(res.Output)
	}
	// Facts are best effort: a device that answered the export is still refreshed.
	board := session.run(healthOperations[0])
	mac := session.run(bridgeMACOperation)
	out.Inventory = inventoryFromResults([]operationResult{board, mac})
	if res := session.run(boardFactsOperation); res.Status == "ok" {
		l := parseBoardFacts(res.Output)
		out.Inventory.Layout = &l
	}
	if res := session.run(offloadDetectOperation); res.Status == "ok" {
		if off := parseOffloadDetect(res.Output); off.Known {
			out.Inventory.Offload = &off
		}
	}
	// The mesh probe rides the same session. A device without a mesh still answers with a
	// zero peer count, so the link-health card can say "no Wi-Fi link" instead of "unknown".
	if res := session.run(meshProbeOperation); res.Status == "ok" {
		u := parseMeshUplink(splitInventorySections(res.Output)["uplink"])
		out.Mesh = &u
	}
	if res := session.run(vlanObservationOperation); res.Status == "ok" {
		obs := parseVLANObservation(res.Output)
		out.Obs = &obs
	}
	if res := session.run(usteerStateOperation); res.Status == "ok" {
		if got, ok := parseUsteerState(res.Output); ok {
			out.Usteer = &got
		}
	}
	return out, nil
}

// refreshDeviceWith stores what read returned. A failed read keeps the last stored state.
func (a *app) refreshDeviceWith(ctx context.Context, deviceID string, read func(context.Context, string) (refreshRead, error)) deviceRefreshResult {
	res := deviceRefreshResult{DeviceID: deviceID}
	rctx, cancel := context.WithTimeout(ctx, refreshDeviceTimeout)
	defer cancel()
	got, err := read(rctx, deviceID)
	if err != nil {
		res.Error = err.Error()
		// AE3: a follow-mode AP may have moved. Launch one bounded re-find per device in the
		// background with a full 90 s window so refreshDeviceWith returns immediately.
		a.startFollowDeviceAddress(deviceID)
		a.noteUsteerUnread(context.WithoutCancel(ctx), deviceID)
		return res
	}
	_, fail := a.ingestConfigRead(context.WithoutCancel(ctx), configRead{Source: ingestSourceRefresh, DeviceID: deviceID, Text: got.ConfigText, StartedAt: got.ReadAt})
	a.noteReadStored(ctx, deviceID, fail)
	if fail != nil {
		res.Error = "the configuration was read but could not be stored"
		return res
	}
	a.ingestFactsAs(context.WithoutCancel(ctx), ingestSourceRefresh, deviceID, got.Inventory)
	if got.Mesh != nil {
		a.ingestMeshUplink(context.WithoutCancel(ctx), ingestSourceRefresh, deviceID, *got.Mesh)
	}
	if got.Packages != nil {
		a.ingestPackageFacts(context.WithoutCancel(ctx), ingestSourceRefresh, deviceID, got.Packages)
	}
	if got.Obs != nil {
		a.ingestPortObservation(context.WithoutCancel(ctx), ingestSourceRefresh, deviceID, *got.Obs)
	}
	if got.Usteer != nil {
		a.ingestUsteerState(context.WithoutCancel(ctx), ingestSourceRefresh, deviceID, *got.Usteer)
	}
	a.clearFollowMisses(context.WithoutCancel(ctx), deviceID)
	now := time.Now().UTC()
	res.OK, res.ReadAt = true, &now
	return res
}

// refreshFleetWith refreshes ids, three at a time. Results come back in id order.
func (a *app) refreshFleetWith(ctx context.Context, ids []string, read func(context.Context, string) (refreshRead, error)) []deviceRefreshResult {
	results := make([]deviceRefreshResult, len(ids))
	sem := make(chan struct{}, refreshFleetWorkers)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = deviceRefreshResult{DeviceID: id, Error: "the refresh ran out of time"}
				return
			}
			defer func() { <-sem }()
			results[i] = a.refreshDeviceWith(ctx, id, read)
		}()
	}
	wg.Wait()
	return results
}

func (a *app) stateVersion(ctx context.Context) int64 {
	var v int64
	_ = a.db.QueryRow(ctx, `SELECT COALESCE((SELECT state_version FROM device_state_meta WHERE id=1), 0)`).Scan(&v)
	return v
}

// refreshDeviceHandler serves POST /api/devices/{id}/refresh. Admin only (reads the full
// configuration).
func (a *app) refreshDeviceHandler(w http.ResponseWriter, r *http.Request) {
	a.serveRefresh(w, r, []string{r.PathValue("id")}, true)
}

// refreshNetworkHandler serves POST /api/network-state/refresh: every enrolled device.
func (a *app) refreshNetworkHandler(w http.ResponseWriter, r *http.Request) {
	if !requireOperationRoles(w, r, []operation{configExportOperation}) {
		return
	}
	rows, err := a.db.Query(r.Context(), `SELECT d.id::text FROM devices d
		JOIN device_credentials c ON c.device_id=d.id ORDER BY d.name, d.id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "could not read devices")
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read devices")
		return
	}
	a.serveRefresh(w, r, ids, false)
}

func (a *app) serveRefresh(w http.ResponseWriter, r *http.Request, ids []string, single bool) {
	if single && !requireOperationRoles(w, r, []operation{configExportOperation}) {
		return
	}
	if _, err := encryptionKey(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	if single {
		var n int
		if err := a.db.QueryRow(r.Context(), `SELECT count(*) FROM devices WHERE id::text=$1`, ids[0]).Scan(&n); err != nil || n == 0 {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), refreshFleetTimeout+5*time.Second)
	defer cancel()
	fctx, fcancel := context.WithTimeout(ctx, refreshFleetTimeout)
	defer fcancel()
	results := a.refreshFleetWith(fctx, ids, a.readDeviceNow)
	names := a.deviceNames(ctx, ids)
	for i := range results {
		results[i].Name = names[results[i].DeviceID]
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Name < results[j].Name })
	a.netState.mu.Lock()
	a.netState.at = time.Time{} // the next read of the snapshot rebuilds
	a.netState.mu.Unlock()
	writeJSON(w, http.StatusOK, refreshResponse{StateVersion: a.stateVersion(ctx), Devices: results})
}

func (a *app) deviceNames(ctx context.Context, ids []string) map[string]string {
	out := map[string]string{}
	rows, err := a.db.Query(ctx, `SELECT id::text, name FROM devices WHERE id::text = ANY($1)`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if rows.Scan(&id, &name) == nil {
			out[id] = name
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

// getNetworkStateVersion serves GET /api/network-state/version: one small number pages poll to
// learn that stored device state changed.
func (a *app) getNetworkStateVersion(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_network_state") {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]int64{"state_version": a.stateVersion(r.Context())})
}
