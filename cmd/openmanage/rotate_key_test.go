package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// rotateFixture is the small, complete set of sealed rows the rotation tests use. Every value
// is a sentinel so the test can prove which plaintext came back.
type rotateFixture struct {
	device1, device2, user                                        string
	backupID, backupID2, guestKeyID, chatID, botRoleID, vlanRunID string
	changeWiFiID, changeGenericID                                 int64
	macKey                                                        []byte
}

func sealFor(t *testing.T, key []byte, aad, plain string) []byte {
	t.Helper()
	ct, err := sealSecret(key, []byte(plain), aad)
	if err != nil {
		t.Fatal(err)
	}
	return ct
}

func seedRotateFixture(t *testing.T, db *pgxpool.Pool, key []byte) rotateFixture {
	t.Helper()
	ctx := context.Background()
	var f rotateFixture
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES('rotate-router','192.168.1.1') RETURNING id::text`).Scan(&f.device1); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES('rotate-ap','192.168.1.2') RETURNING id::text`).Scan(&f.device2); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO users(username,password_hash,role) VALUES('rotate-admin','x','admin') RETURNING id::text`).Scan(&f.user); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&f.backupID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&f.backupID2); err != nil {
		t.Fatal(err)
	}
	// Two real archives so the rotation can recompute their keyed digests.
	for _, b := range []struct {
		id   string
		body string
	}{{f.backupID, "backup-one"}, {f.backupID2, "backup-two"}} {
		archive := buildArchive(t, tarEntry{name: "etc/config/system", body: b.body})
		info, err := inspectBackupArchive(archive)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO device_backups(id,device_id,digest,size_bytes,file_count,ciphertext)
			VALUES($1,$2,$3,$4,1,$5)`, b.id, f.device1, backupDigest(key, info.ContentDigest), len(archive),
			sealFor(t, key, backupAAD(f.device1, b.id), string(archive))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO config_snapshots(device_id,digest,size_bytes,option_count,ciphertext)
		VALUES($1,'d',10,1,$2)`, f.device1, sealFor(t, key, configSnapshotAAD(f.device1), "snapshot-sentinel")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint)
		VALUES($1,'root',$2,'SHA256:x')`, f.device1, sealFor(t, key, sshKeyAAD, "ssh-v1-sentinel")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint)
		VALUES($1,'root',$2,'SHA256:y')`, f.device2, sealFor(t, key, sshKeyAADFor(f.device2), "ssh-v2-sentinel")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO radius_certificate(id,ca_cert,ca_key_ciphertext,server_cert,server_key_ciphertext)
		VALUES(1,'ca',$1,'server',$2)`,
		sealFor(t, key, radiusCAKeyAAD, "radius-ca-sentinel"), sealFor(t, key, radiusServerKeyAAD, "radius-server-sentinel")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO radius_clients(device_id,secret_ciphertext) VALUES($1,$2)`,
		f.device1, sealFor(t, key, radiusSecretAAD(f.device1), "radius-client-sentinel")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO shared_wifi_secrets(profile_key,ciphertext) VALUES
		('wifi-network:test:2g',$1),('guest-network:7',$2)`,
		sealFor(t, key, sharedWifiAAD("wifi-network:test:2g"), "shared-sentinel"),
		sealFor(t, key, guestNetworkAAD("guest-network:7"), "guest-sentinel")); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes(device_id,section,ssid,options,status,new_ciphertext,old_ciphertext)
		VALUES($1,'s','SSID','{key}','previewed',$2,$3) RETURNING id`,
		f.device1, []byte("new"), []byte("old")).Scan(&f.changeWiFiID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE wifi_secret_changes SET new_ciphertext=$2,old_ciphertext=$3 WHERE id=$1`,
		f.changeWiFiID, sealFor(t, key, wifiSecretAAD("new", f.device1, f.changeWiFiID), "wifi-new-sentinel"),
		sealFor(t, key, wifiSecretAAD("old", f.device1, f.changeWiFiID), "wifi-old-sentinel")); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO wifi_secret_changes(device_id,config,section,ssid,options,option_name,status)
		VALUES($1,'network','wan','','{}','password','previewed') RETURNING id`, f.device1).Scan(&f.changeGenericID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE wifi_secret_changes SET new_ciphertext=$2,old_ciphertext=$3 WHERE id=$1`,
		f.changeGenericID, sealFor(t, key, secretChangeAAD("network", "new", f.device1, f.changeGenericID), "generic-new-sentinel"),
		sealFor(t, key, secretChangeAAD("network", "old", f.device1, f.changeGenericID), "generic-old-sentinel")); err != nil {
		t.Fatal(err)
	}
	var apRun int64
	if err := db.QueryRow(ctx, `INSERT INTO vlan_ap_apply_runs(vlan_id,ap_device_id,status,expires_at)
		VALUES(20,$1,'previewed',NOW()+interval '1 hour') RETURNING id`, f.device1).Scan(&apRun); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO vlan_ssid_runs(ap_apply_id,ap_device_id,vlan_id,ssid,secret_ciphertext,expires_at)
		VALUES($1,$2,20,'VLAN-SSID',$3,NOW()+interval '1 hour') RETURNING id::text`, apRun, f.device1, []byte("x")).Scan(&f.vlanRunID); err != nil {
		t.Fatal(err)
	}
	// The AAD needs the run id, so seal and set it in one more step.
	var vlanID int64
	if err := db.QueryRow(ctx, `SELECT id FROM vlan_ssid_runs WHERE ap_device_id=$1 ORDER BY id DESC LIMIT 1`, f.device1).Scan(&vlanID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE vlan_ssid_runs SET secret_ciphertext=$1 WHERE id=$2`,
		sealFor(t, key, vlanSSIDAAD(vlanID, f.device1), "vlan-sentinel"), vlanID); err != nil {
		t.Fatal(err)
	}
	sealedReservation := sealFor(t, key, reservationAAD(f.device1), `{"op":"add"}`)
	doc := `{"op":"add","sealed":"` + base64.StdEncoding.EncodeToString(sealedReservation) + `"}`
	if _, err := db.Exec(ctx, `INSERT INTO config_changes(device_id,setting,old_value,new_value,status,reservation_change)
		VALUES($1,'dhcp.reservation','','','previewed',$2::jsonb)`, f.device1, doc); err != nil {
		t.Fatal(err)
	}
	f.macKey = []byte("0123456789abcdef0123456789abcdef")
	if _, err := db.Exec(ctx, `INSERT INTO wifi_clients(client_key,mac_ciphertext,mac_hint) VALUES($1,$2,'…:ff')`,
		f.macKey, sealFor(t, key, clientAAD(f.macKey), "aa:bb:cc:dd:ee:ff")); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&f.chatID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO chat_destinations(id,kind,label,secret_ciphertext) VALUES($1,'telegram','Phone',$2)`,
		f.chatID, sealFor(t, key, chatDestinationAAD(f.chatID), `{"token":"chat-sentinel"}`)); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&f.botRoleID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO bot_chat_roles(id,destination_id,chat_id_ciphertext,role,label)
		VALUES($1,$2,$3,'qr_only','Me')`, f.botRoleID, f.chatID,
		sealFor(t, key, botChatAAD(f.botRoleID), "bot-chat-sentinel")); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&f.guestKeyID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO guest_pass_keys(id,device_id,section,network,path,iface,key_ciphertext,expires_at)
		VALUES($1,$2,'guest','wifi-guest','/tmp/x','phy0-ap0',$3,NOW()+interval '1 hour')`, f.guestKeyID, f.device1,
		sealFor(t, key, guestPassKeyAAD(f.guestKeyID), "guest-pass-sentinel")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE home_assistant_settings SET credentials_ciphertext=$1 WHERE id`,
		sealFor(t, key, haCredentialsAAD, "ha-credentials-sentinel")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE ha_api_settings SET token_ciphertext=$1 WHERE id`,
		sealFor(t, key, haAPITokenAAD, "ha-token-sentinel")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO user_totp(user_id,secret_ciphertext) VALUES($1,$2)`,
		f.user, sealFor(t, key, totpAAD+":"+f.user, "totp-sentinel")); err != nil {
		t.Fatal(err)
	}
	return f
}

// openValue reads one sealed column and opens it with the given key and AAD.
func openValue(t *testing.T, db *pgxpool.Pool, key []byte, query string, args []any, aad, want string) {
	t.Helper()
	openValueAADs(t, db, key, query, args, []string{aad}, want)
}

func openValueAADs(t *testing.T, db *pgxpool.Pool, key []byte, query string, args []any, aads []string, want string) {
	t.Helper()
	var ct []byte
	if err := db.QueryRow(context.Background(), query, args...).Scan(&ct); err != nil {
		t.Fatal(err)
	}
	var plain []byte
	var err error
	for _, aad := range aads {
		if plain, err = openSecret(key, ct, aad); err == nil {
			break
		}
	}
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if string(plain) != want {
		t.Fatalf("plaintext = %q, want %q", plain, want)
	}
}

func verifyFixture(t *testing.T, db *pgxpool.Pool, key []byte, f rotateFixture) {
	t.Helper()
	for _, id := range []string{f.backupID, f.backupID2} {
		var ct []byte
		var digest string
		if err := db.QueryRow(context.Background(), `SELECT ciphertext, digest FROM device_backups WHERE id=$1`, id).Scan(&ct, &digest); err != nil {
			t.Fatal(err)
		}
		plain, err := openSecret(key, ct, backupAAD(f.device1, id))
		if err != nil {
			t.Fatalf("backup %s open: %v", id, err)
		}
		info, err := inspectBackupArchive(plain)
		if err != nil {
			t.Fatalf("backup %s inspect: %v", id, err)
		}
		if backupDigest(key, info.ContentDigest) != digest {
			t.Fatalf("backup %s digest does not match its archive", id)
		}
	}
	openValue(t, db, key, `SELECT ciphertext FROM config_snapshots WHERE device_id=$1`, []any{f.device1}, configSnapshotAAD(f.device1), "snapshot-sentinel")
	openValueAADs(t, db, key, `SELECT private_key_ciphertext FROM device_credentials WHERE device_id=$1`, []any{f.device1},
		[]string{sshKeyAADFor(f.device1), sshKeyAAD}, "ssh-v1-sentinel")
	openValueAADs(t, db, key, `SELECT private_key_ciphertext FROM device_credentials WHERE device_id=$1`, []any{f.device2},
		[]string{sshKeyAADFor(f.device2), sshKeyAAD}, "ssh-v2-sentinel")
	openValue(t, db, key, `SELECT ca_key_ciphertext FROM radius_certificate WHERE id=1`, nil, radiusCAKeyAAD, "radius-ca-sentinel")
	openValue(t, db, key, `SELECT server_key_ciphertext FROM radius_certificate WHERE id=1`, nil, radiusServerKeyAAD, "radius-server-sentinel")
	openValue(t, db, key, `SELECT secret_ciphertext FROM radius_clients WHERE device_id=$1`, []any{f.device1}, radiusSecretAAD(f.device1), "radius-client-sentinel")
	openValue(t, db, key, `SELECT ciphertext FROM shared_wifi_secrets WHERE profile_key=$1`, []any{"wifi-network:test:2g"}, sharedWifiAAD("wifi-network:test:2g"), "shared-sentinel")
	openValue(t, db, key, `SELECT ciphertext FROM shared_wifi_secrets WHERE profile_key=$1`, []any{"guest-network:7"}, guestNetworkAAD("guest-network:7"), "guest-sentinel")
	openValue(t, db, key, `SELECT new_ciphertext FROM wifi_secret_changes WHERE id=$1`, []any{f.changeWiFiID}, wifiSecretAAD("new", f.device1, f.changeWiFiID), "wifi-new-sentinel")
	openValue(t, db, key, `SELECT old_ciphertext FROM wifi_secret_changes WHERE id=$1`, []any{f.changeWiFiID}, wifiSecretAAD("old", f.device1, f.changeWiFiID), "wifi-old-sentinel")
	openValue(t, db, key, `SELECT new_ciphertext FROM wifi_secret_changes WHERE id=$1`, []any{f.changeGenericID}, secretChangeAAD("network", "new", f.device1, f.changeGenericID), "generic-new-sentinel")
	openValue(t, db, key, `SELECT old_ciphertext FROM wifi_secret_changes WHERE id=$1`, []any{f.changeGenericID}, secretChangeAAD("network", "old", f.device1, f.changeGenericID), "generic-old-sentinel")
	openValue(t, db, key, `SELECT secret_ciphertext FROM vlan_ssid_runs WHERE ap_device_id=$1`, []any{f.device1}, vlanSSIDAAD(atoi64(f.vlanRunID), f.device1), "vlan-sentinel")
	openValue(t, db, key, `SELECT mac_ciphertext FROM wifi_clients WHERE client_key=$1`, []any{f.macKey}, clientAAD(f.macKey), "aa:bb:cc:dd:ee:ff")
	openValue(t, db, key, `SELECT secret_ciphertext FROM chat_destinations WHERE id=$1`, []any{f.chatID}, chatDestinationAAD(f.chatID), `{"token":"chat-sentinel"}`)
	openValue(t, db, key, `SELECT chat_id_ciphertext FROM bot_chat_roles WHERE id=$1`, []any{f.botRoleID}, botChatAAD(f.botRoleID), "bot-chat-sentinel")
	openValue(t, db, key, `SELECT key_ciphertext FROM guest_pass_keys WHERE id=$1`, []any{f.guestKeyID}, guestPassKeyAAD(f.guestKeyID), "guest-pass-sentinel")
	openValue(t, db, key, `SELECT credentials_ciphertext FROM home_assistant_settings WHERE id`, nil, haCredentialsAAD, "ha-credentials-sentinel")
	openValue(t, db, key, `SELECT token_ciphertext FROM ha_api_settings WHERE id`, nil, haAPITokenAAD, "ha-token-sentinel")
	openValue(t, db, key, `SELECT secret_ciphertext FROM user_totp WHERE user_id=$1`, []any{f.user}, totpAAD+":"+f.user, "totp-sentinel")
	var doc []byte
	if err := db.QueryRow(context.Background(), `SELECT reservation_change FROM config_changes
		WHERE device_id=$1 AND reservation_change IS NOT NULL`, f.device1).Scan(&doc); err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(doc, &m); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := json.Unmarshal(m["sealed"], &raw); err != nil {
		t.Fatal(err)
	}
	ct, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := openSecret(key, ct, reservationAAD(f.device1))
	if err != nil || string(plain) != `{"op":"add"}` {
		t.Fatalf("reservation = %q %v", plain, err)
	}
}

func TestRotateKeySeedsAndOpensEverySealedTable(t *testing.T) {
	db := newEnrollmentTestDB(t)
	oldKey := bytes.Repeat([]byte{1}, 32)
	newKey := bytes.Repeat([]byte{2}, 32)
	f := seedRotateFixture(t, db, oldKey)
	var logs bytes.Buffer
	savedLog := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(savedLog)
	res, err := rotateEncryptionKey(context.Background(), db, oldKey, newKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"sentinel", base64.StdEncoding.EncodeToString(oldKey), base64.StdEncoding.EncodeToString(newKey)} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("rotation logged a secret: %s", logs.String())
		}
	}
	if res.Total < 20 || res.Counts["device_credentials.private_key_ciphertext"] != 2 {
		t.Fatalf("result = %+v", res)
	}
	verifyFixture(t, db, newKey, f)
	// The old key no longer opens the rows: the rotation actually changed them.
	var ct []byte
	_ = db.QueryRow(context.Background(), `SELECT ciphertext FROM device_backups WHERE id=$1`, f.backupID).Scan(&ct)
	if _, err := openSecret(oldKey, ct, backupAAD(f.device1, f.backupID)); err == nil {
		t.Fatal("the old key still opens a rotated row")
	}
}

func TestRotateKeyFailureRollsBackEveryRow(t *testing.T) {
	db := newEnrollmentTestDB(t)
	oldKey := bytes.Repeat([]byte{3}, 32)
	newKey := bytes.Repeat([]byte{4}, 32)
	f := seedRotateFixture(t, db, oldKey)
	seen := 0
	rotateKeyRowHook = func(int) error {
		seen++
		if seen == 2 {
			return errors.New("forced failure")
		}
		return nil
	}
	t.Cleanup(func() { rotateKeyRowHook = nil })
	if _, err := rotateEncryptionKey(context.Background(), db, oldKey, newKey); err == nil {
		t.Fatal("rotation succeeded despite the forced failure")
	}
	verifyFixture(t, db, oldKey, f)
}

func TestRotateKeyRefusesBusyDevice(t *testing.T) {
	db := newEnrollmentTestDB(t)
	oldKey := bytes.Repeat([]byte{6}, 32)
	newKey := bytes.Repeat([]byte{7}, 32)
	f := seedRotateFixture(t, db, oldKey)
	if _, err := db.Exec(context.Background(), `INSERT INTO config_changes(device_id,setting,old_value,new_value,status)
		VALUES($1,'system.hostname','a','b','applying')`, f.device1); err != nil {
		t.Fatal(err)
	}
	_, err := rotateEncryptionKey(context.Background(), db, oldKey, newKey)
	if err == nil || !strings.Contains(err.Error(), "still in flight") {
		t.Fatalf("busy rotation = %v", err)
	}
	verifyFixture(t, db, oldKey, f)
}

func TestRotateKeyDryRunCountsAndChangesNothing(t *testing.T) {
	db := newEnrollmentTestDB(t)
	oldKey := bytes.Repeat([]byte{5}, 32)
	f := seedRotateFixture(t, db, oldKey)
	counts, err := countSealedValues(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if counts["device_backups.ciphertext"] != 2 || counts["device_backups.digest"] != 2 || counts["chat_destinations.secret_ciphertext"] != 1 || counts["config_changes.reservation_change"] != 1 {
		t.Fatalf("counts = %+v", counts)
	}
	var buf strings.Builder
	writeRotateReport(&buf, counts, true)
	if !strings.Contains(buf.String(), "Dry run") || strings.Contains(buf.String(), "Rotated") || !strings.Contains(buf.String(), "device_backups.digest") {
		t.Fatalf("report = %s", buf.String())
	}
	verifyFixture(t, db, oldKey, f)
}

func TestRotateKeyReportColumnCountsMatch(t *testing.T) {
	db := newEnrollmentTestDB(t)
	oldKey := bytes.Repeat([]byte{10}, 32)
	newKey := bytes.Repeat([]byte{11}, 32)
	seedRotateFixture(t, db, oldKey)
	counts, err := countSealedValues(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	res, err := rotateEncryptionKey(context.Background(), db, oldKey, newKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) != len(res.Counts) {
		t.Fatalf("dry run has %d columns, real run has %d", len(counts), len(res.Counts))
	}
	if res.Counts["device_backups.digest"] != res.Counts["device_backups.ciphertext"] {
		t.Fatalf("digest count = %d, ciphertext count = %d", res.Counts["device_backups.digest"], res.Counts["device_backups.ciphertext"])
	}
}

func TestCheckSealedKey(t *testing.T) {
	db := newEnrollmentTestDB(t)
	key := bytes.Repeat([]byte{12}, 32)
	seedRotateFixture(t, db, key)
	if err := checkSealedKey(context.Background(), db, key); err != nil {
		t.Fatalf("right key: %v", err)
	}
	if err := checkSealedKey(context.Background(), db, bytes.Repeat([]byte{13}, 32)); err == nil {
		t.Fatal("wrong key was accepted")
	}
}

func TestRotateKeyOutputCarriesNoKey(t *testing.T) {
	const sentinel = "ROTATE-SECRET-SENTINEL"
	t.Setenv("ROTATE_BAD_KEY", sentinel)
	if _, err := keyFromEnvName("ROTATE_BAD_KEY"); err == nil || strings.Contains(err.Error(), sentinel) {
		t.Fatalf("error leaked the value: %v", err)
	}
	var buf strings.Builder
	writeRotateReport(&buf, map[string]int{"device_backups.ciphertext": 2}, false)
	if strings.Contains(buf.String(), sentinel) || strings.Contains(buf.String(), "OPENMANAGE_ENCRYPTION_KEY=") {
		t.Fatalf("report leaked a secret: %s", buf.String())
	}
}

// The report must stay stable when a column is empty.
func TestRotateKeyCountsEmptyTables(t *testing.T) {
	db := newEnrollmentTestDB(t)
	counts, err := countSealedValues(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	for label, n := range counts {
		if n != 0 {
			t.Fatalf("%s = %d on a fresh schema", label, n)
		}
	}
}
