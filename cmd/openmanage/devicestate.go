package main

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// The one reader of stored device configuration (docs/device-data.md section 3.6). Features ask
// for a device's config here and never query config_snapshots or parse a stored export
// themselves. The newest snapshot is the current state: ingest keeps it up to date from every
// source (poll, backup, refresh, apply, outside change), so a reader sees what any page learned.

// stateConfig is one device's newest stored configuration plus where it came from.
type stateConfig struct {
	SnapshotID int64
	Cfg        uciConfig
	// CapturedAt is when this exact configuration was first seen. ReadAt is when a device last
	// returned it (an unchanged re-read moves ReadAt only). Source is who read it: poll, backup,
	// refresh, apply, outside_change and so on.
	CapturedAt time.Time
	ReadAt     time.Time
	Source     string
	// Err is errSnapshotParse when the stored text is not a UCI export; Cfg is then empty.
	Err error
}

// stateCache keeps the parsed configuration of each device, keyed by snapshot id and digest, so
// a request decrypts and parses a snapshot only when it changed. The zero value is ready.
type stateCache struct {
	mu      sync.Mutex
	entries map[string]stateCacheEntry
}

type stateCacheEntry struct {
	snapshotID int64
	digest     string
	cfg        uciConfig
}

const stateCacheMax = 512

func (c *stateCache) get(deviceID string, snapshotID int64, digest string) (uciConfig, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[deviceID]
	if !ok || e.snapshotID != snapshotID || e.digest != digest {
		return nil, false
	}
	return e.cfg, true
}

func (c *stateCache) put(deviceID string, snapshotID int64, digest string, cfg uciConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= stateCacheMax {
		c.entries = map[string]stateCacheEntry{}
	}
	c.entries[deviceID] = stateCacheEntry{snapshotID, digest, cfg}
}

// copyUCIConfig gives each caller its own map, so one reader editing its copy cannot change what
// the next reader sees.
func copyUCIConfig(cfg uciConfig) uciConfig {
	out := make(uciConfig, len(cfg))
	for k, v := range cfg {
		out[k] = v
	}
	return out
}

// stateConfigs returns the newest stored configuration of each listed device. A device with no
// snapshot is missing from the map. One query reads the snapshot headers; the encrypted text is
// fetched and parsed only for a snapshot that is not already cached. The errors are the guest
// lookup errors: errEncryptionKeyMissing, errSnapshotDecrypt, errSnapshotParse.
func (a *app) stateConfigs(ctx context.Context, deviceIDs []string) (map[string]stateConfig, error) {
	out := map[string]stateConfig{}
	if len(deviceIDs) == 0 {
		return out, nil
	}
	rows, err := a.db.Query(ctx, `SELECT DISTINCT ON (device_id) device_id::text, id, digest, captured_at, read_at, source
		FROM config_snapshots WHERE device_id = ANY($1::uuid[])
		ORDER BY device_id, captured_at DESC, id DESC`, deviceIDs)
	if err != nil {
		return nil, err
	}
	type head struct {
		id     string
		digest string
		sc     stateConfig
	}
	var heads []head
	for rows.Next() {
		var h head
		if err := rows.Scan(&h.id, &h.sc.SnapshotID, &h.digest, &h.sc.CapturedAt, &h.sc.ReadAt, &h.sc.Source); err != nil {
			rows.Close()
			return nil, err
		}
		heads = append(heads, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var key []byte
	for _, h := range heads {
		cfg, ok := a.stateCache.get(h.id, h.sc.SnapshotID, h.digest)
		if !ok {
			if key == nil {
				if key, err = encryptionKey(); err != nil {
					return nil, errEncryptionKeyMissing
				}
			}
			var ciphertext []byte
			if err := a.db.QueryRow(ctx, `SELECT ciphertext FROM config_snapshots WHERE id=$1 AND device_id=$2`,
				h.sc.SnapshotID, h.id).Scan(&ciphertext); err != nil {
				return nil, err
			}
			text, err := openSecret(key, ciphertext, configSnapshotAAD(h.id))
			if err != nil {
				return nil, errSnapshotDecrypt
			}
			if cfg, err = parseUCIExport(string(text)); err != nil {
				h.sc.Err = errSnapshotParse
				out[h.id] = h.sc
				continue
			}
			a.stateCache.put(h.id, h.sc.SnapshotID, h.digest, cfg)
		}
		h.sc.Cfg = copyUCIConfig(cfg)
		out[h.id] = h.sc
	}
	return out, nil
}

// stateConfigOf is stateConfigs for one device. found is false when it has no snapshot yet.
func (a *app) stateConfigOf(ctx context.Context, deviceID string) (stateConfig, bool, error) {
	m, err := a.stateConfigs(ctx, []string{deviceID})
	if err != nil {
		return stateConfig{}, false, err
	}
	sc, ok := m[deviceID]
	if ok && sc.Err != nil {
		return sc, true, sc.Err
	}
	return sc, ok, nil
}

// stateDevice is a device that has a stored configuration.
type stateDevice struct{ ID, Name string }

// stateDevicesWithConfig lists devices that have a stored configuration, by name.
func (a *app) stateDevicesWithConfig(ctx context.Context) ([]stateDevice, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name FROM devices d
		WHERE EXISTS (SELECT 1 FROM config_snapshots s WHERE s.device_id=d.id) ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []stateDevice
	for rows.Next() {
		var d stateDevice
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// loadStateConfigs is stateConfigs with the HTTP status and plain message the list loaders
// return. A device that cannot be decrypted fails the whole list, as before; one that cannot be
// parsed is left out, as before.
func (a *app) loadStateConfigs(ctx context.Context, ids []string) (map[string]stateConfig, int, string) {
	m, err := a.stateConfigs(ctx, ids)
	switch {
	case err == nil:
		for id, sc := range m {
			if sc.Err != nil {
				delete(m, id) // unreadable text: listed without a config, as before
			}
		}
		return m, 0, ""
	case errors.Is(err, errSnapshotDecrypt), errors.Is(err, errEncryptionKeyMissing):
		return nil, http.StatusInternalServerError, "a stored snapshot could not be decrypted; verify the configured encryption key"
	}
	return nil, http.StatusInternalServerError, "could not read stored configuration"
}

// newestStateRead says when and how the newest device read reached the store. A fresh install
// has read nothing yet: nil time, empty source.
func (a *app) newestStateRead(ctx context.Context) (*time.Time, string, error) {
	var readAt time.Time
	var source string
	err := a.db.QueryRow(ctx, `SELECT read_at, source FROM config_snapshots ORDER BY read_at DESC LIMIT 1`).Scan(&readAt, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	return &readAt, source, nil
}

// bumpStateVersion moves the one counter open pages poll (GET /api/network-state/version). Call
// it in the transaction that changes anything /api/network-state serves, then drop the cache
// with invalidateNetworkState after the commit.
func bumpStateVersion(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `UPDATE device_state_meta SET state_version = state_version + 1 WHERE id=1`)
	return err
}

// bumpIfStatusChanges moves the state version when the device's stored status is about to
// change to status (store review R3): a device going offline must reach open pages. Call it
// before the UPDATE, in the same transaction. It reports whether the status changes.
func bumpIfStatusChanges(ctx context.Context, tx pgx.Tx, deviceID, status string) (bool, error) {
	var changes bool
	err := tx.QueryRow(ctx, `SELECT status <> $2 FROM devices WHERE id=$1`, deviceID, status).Scan(&changes)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil || !changes {
		return false, err
	}
	return true, bumpStateVersion(ctx, tx)
}
