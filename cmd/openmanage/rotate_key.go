package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Encryption key rotation (S13, docs/key-rotation.md sections 4-5). One command opens every
// sealed row with the old key and its AAD, seals it with the new key and the same AAD, verifies
// every row with the new key only, and commits all of it in one transaction. Any failure rolls
// the whole thing back. Neither key and no plaintext is ever printed, logged or put in an error.
//
// Run it while the app is stopped: the transaction takes ACCESS EXCLUSIVE locks on every
// sealed table with NOWAIT, so a running app's write makes it refuse instead of waiting.

// sealedColumn is one AES-GCM column and how to find its row identity and AAD.
type sealedColumn struct {
	label      string // table.column, for the report only
	selectSQL  string // returns keys as text, then the ciphertext
	countSQL   string // counts sealed values; no key needed
	updateSQL  string // $1 = new ciphertext, then the first updateKeys keys
	keyCount   int
	updateKeys int
	// aad builds the AAD for writing (and verifying) the row. openAADs may accept older forms
	// for reading with the old key; nil means only aad.
	aad      func(keys []string) string
	openAADs func(keys []string) []string
	// write, when set, writes the re-sealed value and any companion column (the backup
	// digest). It receives the plaintext, the row keys, the new ciphertext and the new key.
	write func(plain []byte, keys []string, sealed, newKey []byte) (string, []any, error)
}

// rotateKeyRowHook runs after each rewritten row. Tests use it to force a failure midway; it is
// nil in production and never changes the rotation itself.
var rotateKeyRowHook func(done int) error

// sealedColumns is the complete list from docs/operations.md#protect-the-encryption-key. Add a
// column here in the same PR that starts sealing it.
var sealedColumns = []sealedColumn{
	{
		label: "device_backups.ciphertext",
		selectSQL: `SELECT id::text, device_id::text, ciphertext FROM device_backups
			WHERE ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM device_backups WHERE ciphertext IS NOT NULL`,
		updateSQL: `UPDATE device_backups SET ciphertext=$1 WHERE id::text=$2 AND device_id::text=$3`,
		keyCount:  2, updateKeys: 2,
		aad: func(k []string) string { return backupAAD(k[1], k[0]) },
		// The backup digest is keyed with the encryption key, so it must be recomputed
		// from the archive in the same write. Otherwise every old backup fails the
		// restore integrity check after a rotation.
		write: func(plain []byte, keys []string, sealed, newKey []byte) (string, []any, error) {
			info, err := inspectBackupArchive(plain)
			if err != nil {
				return "", nil, errors.New("device_backups.ciphertext: a stored backup could not be read")
			}
			return `UPDATE device_backups SET ciphertext=$1, digest=$2 WHERE id::text=$3 AND device_id::text=$4`,
				[]any{sealed, backupDigest(newKey, info.ContentDigest), keys[0], keys[1]}, nil
		},
	},
	{
		label: "config_snapshots.ciphertext",
		selectSQL: `SELECT id::text, device_id::text, ciphertext FROM config_snapshots
			WHERE ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM config_snapshots WHERE ciphertext IS NOT NULL`,
		updateSQL: `UPDATE config_snapshots SET ciphertext=$1 WHERE id::text=$2 AND device_id::text=$3`,
		keyCount:  2, updateKeys: 2,
		aad: func(k []string) string { return configSnapshotAAD(k[1]) },
	},
	{
		label: "device_credentials.private_key_ciphertext",
		selectSQL: `SELECT device_id::text, private_key_ciphertext FROM device_credentials
			WHERE private_key_ciphertext IS NOT NULL ORDER BY device_id`,
		countSQL:  `SELECT count(*) FROM device_credentials WHERE private_key_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE device_credentials SET private_key_ciphertext=$1 WHERE device_id::text=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string { return sshKeyAADFor(k[0]) },
		openAADs: func(k []string) []string {
			return []string{sshKeyAADFor(k[0]), sshKeyAAD}
		},
	},
	{
		label: "radius_certificate.ca_key_ciphertext",
		selectSQL: `SELECT '1', ca_key_ciphertext FROM radius_certificate
			WHERE ca_key_ciphertext IS NOT NULL`,
		countSQL:  `SELECT count(*) FROM radius_certificate WHERE ca_key_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE radius_certificate SET ca_key_ciphertext=$1 WHERE id=1`,
		keyCount:  1, updateKeys: 0,
		aad: func([]string) string { return radiusCAKeyAAD },
	},
	{
		label: "radius_certificate.server_key_ciphertext",
		selectSQL: `SELECT '1', server_key_ciphertext FROM radius_certificate
			WHERE server_key_ciphertext IS NOT NULL`,
		countSQL:  `SELECT count(*) FROM radius_certificate WHERE server_key_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE radius_certificate SET server_key_ciphertext=$1 WHERE id=1`,
		keyCount:  1, updateKeys: 0,
		aad: func([]string) string { return radiusServerKeyAAD },
	},
	{
		label: "radius_clients.secret_ciphertext",
		selectSQL: `SELECT device_id::text, secret_ciphertext FROM radius_clients
			WHERE secret_ciphertext IS NOT NULL ORDER BY device_id`,
		countSQL:  `SELECT count(*) FROM radius_clients WHERE secret_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE radius_clients SET secret_ciphertext=$1 WHERE device_id::text=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string { return radiusSecretAAD(k[0]) },
	},
	{
		label: "shared_wifi_secrets.ciphertext",
		selectSQL: `SELECT profile_key, ciphertext FROM shared_wifi_secrets
			WHERE ciphertext IS NOT NULL ORDER BY profile_key`,
		countSQL:  `SELECT count(*) FROM shared_wifi_secrets WHERE ciphertext IS NOT NULL`,
		updateSQL: `UPDATE shared_wifi_secrets SET ciphertext=$1 WHERE profile_key=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string {
			if strings.HasPrefix(k[0], guestNetworkSecretPrefix) {
				return guestNetworkAAD(k[0])
			}
			return sharedWifiAAD(k[0])
		},
	},
	{
		label: "wifi_secret_changes.new_ciphertext",
		selectSQL: `SELECT id::text, device_id::text, config, 'new', new_ciphertext
			FROM wifi_secret_changes WHERE new_ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM wifi_secret_changes WHERE new_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE wifi_secret_changes SET new_ciphertext=$1 WHERE id::text=$2`,
		keyCount:  4, updateKeys: 1,
		aad: func(k []string) string { return changeAAD(k[2], k[0], k[1], k[3]) },
	},
	{
		label: "wifi_secret_changes.old_ciphertext",
		selectSQL: `SELECT id::text, device_id::text, config, 'old', old_ciphertext
			FROM wifi_secret_changes WHERE old_ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM wifi_secret_changes WHERE old_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE wifi_secret_changes SET old_ciphertext=$1 WHERE id::text=$2`,
		keyCount:  4, updateKeys: 1,
		aad: func(k []string) string { return changeAAD(k[2], k[0], k[1], k[3]) },
	},
	{
		label: "vlan_ssid_runs.secret_ciphertext",
		selectSQL: `SELECT id::text, ap_device_id::text, secret_ciphertext FROM vlan_ssid_runs
			WHERE secret_ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM vlan_ssid_runs WHERE secret_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE vlan_ssid_runs SET secret_ciphertext=$1 WHERE id::text=$2 AND ap_device_id::text=$3`,
		keyCount:  2, updateKeys: 2,
		aad: func(k []string) string { return vlanSSIDAAD(atoi64(k[0]), k[1]) },
	},
	{
		label: "wifi_clients.mac_ciphertext",
		selectSQL: `SELECT encode(client_key,'hex'), mac_ciphertext FROM wifi_clients
			WHERE mac_ciphertext IS NOT NULL ORDER BY encode(client_key,'hex')`,
		countSQL:  `SELECT count(*) FROM wifi_clients WHERE mac_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE wifi_clients SET mac_ciphertext=$1 WHERE encode(client_key,'hex')=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string { return clientAAD(hexBytes(k[0])) },
	},
	{
		label: "chat_destinations.secret_ciphertext",
		selectSQL: `SELECT id::text, secret_ciphertext FROM chat_destinations
			WHERE secret_ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM chat_destinations WHERE secret_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE chat_destinations SET secret_ciphertext=$1 WHERE id::text=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string { return chatDestinationAAD(k[0]) },
	},
	{
		label: "bot_chat_roles.chat_id_ciphertext",
		selectSQL: `SELECT id::text, chat_id_ciphertext FROM bot_chat_roles
			WHERE chat_id_ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM bot_chat_roles WHERE chat_id_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE bot_chat_roles SET chat_id_ciphertext=$1 WHERE id::text=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string { return botChatAAD(k[0]) },
	},
	{
		label: "dns_server_settings.password_ciphertext",
		selectSQL: `SELECT 'true', password_ciphertext FROM dns_server_settings
			WHERE password_ciphertext IS NOT NULL`,
		countSQL:  `SELECT count(*) FROM dns_server_settings WHERE password_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE dns_server_settings SET password_ciphertext=$1 WHERE id`,
		keyCount:  1, updateKeys: 0,
		aad: func([]string) string { return dnsServerAAD },
	},
	{
		label: "guest_pass_keys.key_ciphertext",
		selectSQL: `SELECT id::text, key_ciphertext FROM guest_pass_keys
			WHERE key_ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM guest_pass_keys WHERE key_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE guest_pass_keys SET key_ciphertext=$1 WHERE id::text=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string { return guestPassKeyAAD(k[0]) },
	},
	{
		label: "home_assistant_settings.credentials_ciphertext",
		selectSQL: `SELECT 'true', credentials_ciphertext FROM home_assistant_settings
			WHERE credentials_ciphertext IS NOT NULL`,
		countSQL:  `SELECT count(*) FROM home_assistant_settings WHERE credentials_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE home_assistant_settings SET credentials_ciphertext=$1 WHERE id`,
		keyCount:  1, updateKeys: 0,
		aad: func([]string) string { return haCredentialsAAD },
	},
	{
		label: "ha_api_settings.token_ciphertext",
		selectSQL: `SELECT 'true', token_ciphertext FROM ha_api_settings
			WHERE token_ciphertext IS NOT NULL`,
		countSQL:  `SELECT count(*) FROM ha_api_settings WHERE token_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE ha_api_settings SET token_ciphertext=$1 WHERE id`,
		keyCount:  1, updateKeys: 0,
		aad: func([]string) string { return haAPITokenAAD },
	},
	{
		label: "user_totp.secret_ciphertext",
		selectSQL: `SELECT user_id::text, secret_ciphertext FROM user_totp
			WHERE secret_ciphertext IS NOT NULL ORDER BY user_id`,
		countSQL:  `SELECT count(*) FROM user_totp WHERE secret_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE user_totp SET secret_ciphertext=$1 WHERE user_id::text=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string { return totpAAD + ":" + k[0] },
	},
	{
		label: "vlan2_runs.secret_ciphertext",
		selectSQL: `SELECT id::text, device_id::text, secret_ciphertext FROM vlan2_runs
			WHERE secret_ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM vlan2_runs WHERE secret_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE vlan2_runs SET secret_ciphertext=$1 WHERE id::text=$2`,
		keyCount:  2, updateKeys: 1,
		aad: func(k []string) string { return vlan2AAD(atoi64(k[0]), k[1]) },
	},
	{
		label: "first_contact_runs.private_key_ciphertext",
		selectSQL: `SELECT id::text, private_key_ciphertext FROM first_contact_runs
			WHERE private_key_ciphertext IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM first_contact_runs WHERE private_key_ciphertext IS NOT NULL`,
		updateSQL: `UPDATE first_contact_runs SET private_key_ciphertext=$1 WHERE id::text=$2`,
		keyCount:  1, updateKeys: 1,
		aad: func(k []string) string { return firstContactRunAAD(k[0]) },
	},
	{
		label: "mesh_apply_undo.state",
		selectSQL: `SELECT id::text, device_id::text, state FROM mesh_apply_undo
			WHERE state IS NOT NULL ORDER BY id`,
		countSQL:  `SELECT count(*) FROM mesh_apply_undo WHERE state IS NOT NULL`,
		updateSQL: `UPDATE mesh_apply_undo SET state=$1 WHERE id::text=$2`,
		keyCount:  2, updateKeys: 1,
		aad: func(k []string) string { return meshUndoAAD(k[1]) },
	},
}

// sealedTables is every table locked during a rotation, in one deterministic order. devices is
// included so a running app cannot claim a device while the re-seal runs.
var sealedTables = []string{
	"bot_chat_roles", "chat_destinations", "config_changes", "config_snapshots", "device_backups",
	"device_credentials", "devices", "dns_server_settings", "first_contact_runs", "guest_pass_keys", "ha_api_settings",
	"home_assistant_settings", "mesh_apply_undo", "radius_certificate", "radius_clients",
	"shared_wifi_secrets", "user_totp", "vlan2_runs", "vlan_ssid_runs", "wifi_clients",
	"wifi_secret_changes",
}

// rotateResult is the report: one line per sealed column and the total values rewritten.
type rotateResult struct {
	Counts map[string]int
	Total  int
}

// changeAAD picks the AAD of a wifi_secret_changes row: the passphrase path and the general
// settings path use different names, and the row's config column says which one wrote it.
func changeAAD(config, id, deviceID, side string) string {
	if config == "wireless" || config == "" {
		return wifiSecretAAD(side, deviceID, atoi64(id))
	}
	return secretChangeAAD(config, side, deviceID, atoi64(id))
}

func atoi64(s string) int64 {
	var n int64
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0
		}
		n = n*10 + int64(s[i]-'0')
	}
	return n
}

func hexBytes(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}

// keyFromEnvName reads a base64 32-byte key from the named environment variable. The error
// names the variable only; it never prints the value.
func keyFromEnvName(name string) ([]byte, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("a key environment variable name is required")
	}
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil, fmt.Errorf("%s is not set", name)
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("%s must be base64 encoding of exactly 32 random bytes", name)
	}
	return key, nil
}

// runKeyRotationCommand handles the subcommand before the server starts. handled=false means the
// first argument was not "rotate-key".
func runKeyRotationCommand(args []string, stdout, stderr io.Writer) (handled bool, code int) {
	if len(args) == 0 || args[0] != "rotate-key" {
		return false, 0
	}
	fs := flag.NewFlagSet("rotate-key", flag.ContinueOnError)
	fs.SetOutput(stderr)
	oldEnv := fs.String("old-key-env", "OPENMANAGE_ENCRYPTION_KEY", "environment variable holding the current key")
	newEnv := fs.String("new-key-env", "", "environment variable holding the new key")
	dry := fs.Bool("dry-run", false, "report sealed row counts per table; change nothing")
	if err := fs.Parse(args[1:]); err != nil {
		return true, 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	db, err := rotateKeyPool(ctx)
	if err != nil {
		fmt.Fprintln(stderr, "could not connect to the database")
		return true, 1
	}
	defer db.Close()

	if *dry {
		counts, err := countSealedValues(ctx, db)
		if err != nil {
			fmt.Fprintln(stderr, "could not count the sealed rows")
			return true, 1
		}
		writeRotateReport(stdout, counts, true)
		return true, 0
	}
	oldKey, err := keyFromEnvName(*oldEnv)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return true, 1
	}
	newKey, err := keyFromEnvName(*newEnv)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return true, 1
	}
	if string(oldKey) == string(newKey) {
		fmt.Fprintln(stderr, "the new key is the same as the old key; nothing to rotate")
		return true, 1
	}
	res, err := rotateEncryptionKey(ctx, db, oldKey, newKey)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return true, 1
	}
	writeRotateReport(stdout, res.Counts, false)
	return true, 0
}

func rotateKeyPool(ctx context.Context) (*pgxpool.Pool, error) {
	dsn := env("DATABASE_URL", "postgres://openmanage:openmanage@localhost:5432/openmanage?sslmode=disable")
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 2
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// countSealedValues reports one count per sealed column. It needs no key and changes nothing.
func countSealedValues(ctx context.Context, db *pgxpool.Pool) (map[string]int, error) {
	out := map[string]int{}
	for _, c := range sealedColumns {
		var n int
		if err := db.QueryRow(ctx, c.countSQL).Scan(&n); err != nil {
			return nil, err
		}
		out[c.label] = n
	}
	// The backup digest is rewritten with the ciphertext, so the dry run lists it too.
	out["device_backups.digest"] = out["device_backups.ciphertext"]
	var reservations int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM config_changes WHERE COALESCE(reservation_change->>'sealed','') <> ''`).Scan(&reservations); err != nil {
		return nil, err
	}
	out["config_changes.reservation_change"] = reservations
	return out, nil
}

// checkSealedKey opens one sealed row with the configured key, so a wrong key is reported at
// startup instead of on the first read. It returns nil when no sealed rows exist yet.
func checkSealedKey(ctx context.Context, db *pgxpool.Pool, key []byte) error {
	for _, c := range sealedColumns {
		rows, err := db.Query(ctx, c.selectSQL+" LIMIT 1")
		if err != nil {
			continue
		}
		if !rows.Next() {
			rows.Close()
			continue
		}
		keys := make([]string, c.keyCount)
		dest := make([]any, 0, c.keyCount+1)
		for i := range keys {
			dest = append(dest, &keys[i])
		}
		var ct []byte
		dest = append(dest, &ct)
		if err := rows.Scan(dest...); err != nil {
			rows.Close()
			continue
		}
		rows.Close()
		aads := []string{c.aad(keys)}
		if c.openAADs != nil {
			aads = c.openAADs(keys)
		}
		for _, aad := range aads {
			if _, err := openSecret(key, ct, aad); err == nil {
				return nil
			}
		}
		return fmt.Errorf("%s: a stored value did not open with the configured key", c.label)
	}
	return nil
}

// rotateEncryptionKey re-seals every row in one transaction. It refuses while a device job is
// in flight and takes ACCESS EXCLUSIVE locks with NOWAIT, so a running app cannot change a row
// during the re-seal. The old key is only used to open; every write uses the new key.
func rotateEncryptionKey(ctx context.Context, db *pgxpool.Pool, oldKey, newKey []byte) (rotateResult, error) {
	res := rotateResult{Counts: map[string]int{}}
	tx, err := db.Begin(ctx)
	if err != nil {
		return res, errors.New("could not start the rotation transaction")
	}
	defer tx.Rollback(ctx)
	if err := lockSealedTables(ctx, tx); err != nil {
		return res, err
	}
	if err := refuseBusyDevices(ctx, tx); err != nil {
		return res, err
	}
	for _, c := range sealedColumns {
		n, err := rotateColumn(ctx, tx, c, oldKey, newKey)
		if err != nil {
			return res, err
		}
		res.Counts[c.label] = n
		res.Total += n
	}
	// The backup digest is rewritten with the ciphertext, so list it here too. The dry run
	// already does, and the two reports must name the same columns. It is a companion column,
	// not a separate sealed value, so it does not add to Total.
	res.Counts["device_backups.digest"] = res.Counts["device_backups.ciphertext"]
	for _, c := range sealedColumns {
		if err := verifyColumn(ctx, tx, c, newKey); err != nil {
			return res, err
		}
	}
	if err := verifyBackupDigests(ctx, tx, newKey); err != nil {
		return res, err
	}
	n, err := rotateReservationChanges(ctx, tx, oldKey, newKey)
	if err != nil {
		return res, err
	}
	res.Counts["config_changes.reservation_change"] = n
	res.Total += n
	if err := verifyReservationChanges(ctx, tx, newKey); err != nil {
		return res, err
	}
	if err := tx.Commit(ctx); err != nil {
		return res, errors.New("could not commit the rotation; the database is unchanged")
	}
	return res, nil
}

// lockSealedTables takes every lock with NOWAIT. If the app still runs, or any write is in
// flight, the rotation stops here and rolls back; it never waits behind the app.
func lockSealedTables(ctx context.Context, tx pgx.Tx) error {
	sql := "LOCK TABLE " + strings.Join(sealedTables, ", ") + " IN ACCESS EXCLUSIVE MODE NOWAIT"
	if _, err := tx.Exec(ctx, sql); err != nil {
		return errors.New("the tables are in use, or this database was not migrated by this app version. Stop the OpenManage app and check the schema, then run the rotation again")
	}
	return nil
}

// refuseBusyDevices keeps the section 5 rule: no rotation while a device change is in flight.
// The table lock already stops new claims; this catches a job that was already running.
func refuseBusyDevices(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, "SELECT id::text, name FROM devices ORDER BY name, id")
	if err != nil {
		return errors.New("could not read the devices")
	}
	type dev struct{ id, name string }
	var devices []dev
	for rows.Next() {
		var d dev
		if err := rows.Scan(&d.id, &d.name); err != nil {
			rows.Close()
			return errors.New("could not read the devices")
		}
		devices = append(devices, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return errors.New("could not read the devices")
	}
	for _, d := range devices {
		msg, err := deviceBusy(ctx, tx, d.id)
		if err != nil {
			return errors.New("could not check for a running device job")
		}
		if msg != "" {
			return fmt.Errorf("a device job is still in flight (%s): %s. Finish or stop it, then rotate", d.name, msg)
		}
	}
	return nil
}

// rotateColumn reads every sealed value, opens it with the old key and its AAD, seals it with
// the new key and the same AAD, and writes it back. Rows are read first because pgx cannot run
// an update on the same connection while a result set is open.
func rotateColumn(ctx context.Context, tx pgx.Tx, c sealedColumn, oldKey, newKey []byte) (int, error) {
	type item struct {
		keys []string
		ct   []byte
	}
	rows, err := tx.Query(ctx, c.selectSQL)
	if err != nil {
		return 0, fmt.Errorf("%s: could not be read", c.label)
	}
	var items []item
	for rows.Next() {
		keys := make([]string, c.keyCount)
		dest := make([]any, c.keyCount+1)
		for i := range keys {
			dest[i] = &keys[i]
		}
		var ct []byte
		dest[c.keyCount] = &ct
		if err := rows.Scan(dest...); err != nil {
			rows.Close()
			return 0, fmt.Errorf("%s: could not be read", c.label)
		}
		items = append(items, item{keys: keys, ct: ct})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("%s: could not be read", c.label)
	}
	for done, it := range items {
		aads := []string{c.aad(it.keys)}
		if c.openAADs != nil {
			aads = c.openAADs(it.keys)
		}
		var plain []byte
		var openErr error
		for _, aad := range aads {
			if plain, openErr = openSecret(oldKey, it.ct, aad); openErr == nil {
				break
			}
		}
		if openErr != nil {
			return 0, fmt.Errorf("%s: a stored value could not be opened with the old key", c.label)
		}
		sealed, err := sealSecret(newKey, plain, c.aad(it.keys))
		if err != nil {
			return 0, fmt.Errorf("%s: a stored value could not be sealed with the new key", c.label)
		}
		if c.write != nil {
			sql, args, werr := c.write(plain, it.keys, sealed, newKey)
			if werr != nil {
				return 0, werr
			}
			tag, err := tx.Exec(ctx, sql, args...)
			if err != nil || tag.RowsAffected() != 1 {
				return 0, fmt.Errorf("%s: a stored value could not be written back", c.label)
			}
		} else {
			args := []any{sealed}
			for i := 0; i < c.updateKeys; i++ {
				args = append(args, it.keys[i])
			}
			tag, err := tx.Exec(ctx, c.updateSQL, args...)
			if err != nil || tag.RowsAffected() != 1 {
				return 0, fmt.Errorf("%s: a stored value could not be written back", c.label)
			}
		}
		if rotateKeyRowHook != nil {
			if err := rotateKeyRowHook(done + 1); err != nil {
				return 0, err
			}
		}
	}
	return len(items), nil
}

// verifyColumn opens every sealed value with the new key only. A failure rolls the transaction
// back, so the caller never sees a half-rotated database.
func verifyColumn(ctx context.Context, tx pgx.Tx, c sealedColumn, newKey []byte) error {
	rows, err := tx.Query(ctx, c.selectSQL)
	if err != nil {
		return fmt.Errorf("%s: could not be verified", c.label)
	}
	defer rows.Close()
	for rows.Next() {
		keys := make([]string, c.keyCount)
		dest := make([]any, c.keyCount+1)
		for i := range keys {
			dest[i] = &keys[i]
		}
		var ct []byte
		dest[c.keyCount] = &ct
		if err := rows.Scan(dest...); err != nil {
			return fmt.Errorf("%s: could not be verified", c.label)
		}
		if _, err := openSecret(newKey, ct, c.aad(keys)); err != nil {
			return fmt.Errorf("%s: a stored value did not open with the new key; nothing was changed", c.label)
		}
	}
	return rows.Err()
}

// verifyBackupDigests re-opens every backup with the new key and checks the stored digest
// matches the archive content. The generic column check only proves the ciphertext opens.
func verifyBackupDigests(ctx context.Context, tx pgx.Tx, newKey []byte) error {
	rows, err := tx.Query(ctx, `SELECT id::text, device_id::text, digest, ciphertext FROM device_backups
		WHERE ciphertext IS NOT NULL ORDER BY id`)
	if err != nil {
		return errors.New("device_backups.digest: could not be verified")
	}
	defer rows.Close()
	for rows.Next() {
		var id, deviceID, digest string
		var ct []byte
		if err := rows.Scan(&id, &deviceID, &digest, &ct); err != nil {
			return errors.New("device_backups.digest: could not be verified")
		}
		plain, err := openSecret(newKey, ct, backupAAD(deviceID, id))
		if err != nil {
			return errors.New("device_backups.digest: a stored backup did not open with the new key; nothing was changed")
		}
		info, err := inspectBackupArchive(plain)
		if err != nil || backupDigest(newKey, info.ContentDigest) != digest {
			return errors.New("device_backups.digest: a stored backup digest did not match its archive; nothing was changed")
		}
	}
	return rows.Err()
}

// rotateReservationChanges handles the one sealed value inside JSONB: config_changes
// .reservation_change.sealed is base64 ciphertext bound to the device. Every other key in the
// JSON object is copied through untouched.
func rotateReservationChanges(ctx context.Context, tx pgx.Tx, oldKey, newKey []byte) (int, error) {
	type row struct {
		id, deviceID string
		doc          []byte
	}
	rows, err := tx.Query(ctx, `SELECT id::text, device_id::text, reservation_change
		FROM config_changes WHERE reservation_change IS NOT NULL ORDER BY id`)
	if err != nil {
		return 0, errors.New("config_changes.reservation_change: could not be read")
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.deviceID, &r.doc); err != nil {
			rows.Close()
			return 0, errors.New("config_changes.reservation_change: could not be read")
		}
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, errors.New("config_changes.reservation_change: could not be read")
	}
	rotated := 0
	for _, r := range all {
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(r.doc, &doc); err != nil {
			return 0, errors.New("config_changes.reservation_change: a row is not valid JSON")
		}
		var raw string
		_ = json.Unmarshal(doc["sealed"], &raw)
		if raw == "" {
			continue
		}
		rotated++
		ct, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return 0, errors.New("config_changes.reservation_change: a stored value is not valid base64")
		}
		plain, err := openSecret(oldKey, ct, reservationAAD(r.deviceID))
		if err != nil {
			return 0, errors.New("config_changes.reservation_change: a stored value could not be opened with the old key")
		}
		sealed, err := sealSecret(newKey, plain, reservationAAD(r.deviceID))
		if err != nil {
			return 0, errors.New("config_changes.reservation_change: a stored value could not be sealed with the new key")
		}
		encoded, err := json.Marshal(base64.StdEncoding.EncodeToString(sealed))
		if err != nil {
			return 0, errors.New("config_changes.reservation_change: a row could not be written back")
		}
		doc["sealed"] = encoded
		updated, err := json.Marshal(doc)
		if err != nil {
			return 0, errors.New("config_changes.reservation_change: a row could not be written back")
		}
		tag, err := tx.Exec(ctx, `UPDATE config_changes SET reservation_change=$1::jsonb WHERE id::text=$2`, updated, r.id)
		if err != nil || tag.RowsAffected() != 1 {
			return 0, errors.New("config_changes.reservation_change: a row could not be written back")
		}
	}
	return rotated, nil
}

func verifyReservationChanges(ctx context.Context, tx pgx.Tx, newKey []byte) error {
	rows, err := tx.Query(ctx, `SELECT device_id::text, reservation_change FROM config_changes
		WHERE reservation_change IS NOT NULL`)
	if err != nil {
		return errors.New("config_changes.reservation_change: could not be verified")
	}
	defer rows.Close()
	for rows.Next() {
		var deviceID string
		var doc []byte
		if err := rows.Scan(&deviceID, &doc); err != nil {
			return errors.New("config_changes.reservation_change: could not be verified")
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(doc, &m) != nil {
			return errors.New("config_changes.reservation_change: a row is not valid JSON")
		}
		var raw string
		_ = json.Unmarshal(m["sealed"], &raw)
		if raw == "" {
			continue
		}
		ct, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return errors.New("config_changes.reservation_change: a stored value is not valid base64")
		}
		if _, err := openSecret(newKey, ct, reservationAAD(deviceID)); err != nil {
			return errors.New("config_changes.reservation_change: a stored value did not open with the new key; nothing was changed")
		}
	}
	return rows.Err()
}

// writeRotateReport prints labels and counts only. It never prints a key or a value.
func writeRotateReport(w io.Writer, counts map[string]int, dry bool) {
	labels := make([]string, 0, len(counts))
	for label := range counts {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	total := 0
	for _, label := range labels {
		fmt.Fprintf(w, "%-52s %d\n", label, counts[label])
		// The digest is a companion column, not a separate sealed value.
		if label != "device_backups.digest" {
			total += counts[label]
		}
	}
	if dry {
		fmt.Fprintf(w, "Dry run: %d sealed values in %d columns; nothing was changed.\n", total, len(labels))
		return
	}
	fmt.Fprintf(w, "Rotated %d sealed values in %d columns.\n", total, len(labels))
	fmt.Fprintln(w, "The database now needs the new key; start the app only after OPENMANAGE_ENCRYPTION_KEY (or the key file) is updated.")
}
