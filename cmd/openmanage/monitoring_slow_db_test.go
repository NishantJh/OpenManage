package main

import (
	"context"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// A check that uses up its whole time limit must still be recorded. If it is not, the device
// keeps its old "online" and last seen time, and is checked again on every tick.
// Needs OPENMANAGE_TEST_DATABASE_URL; skips otherwise.
func TestSlowCheckIsStillRecorded(t *testing.T) {
	db := newEnrollmentTestDB(t)
	a := &app{db: db}
	ctx := context.Background()
	t.Setenv("OPENMANAGE_ENCRYPTION_KEY", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	key, err := encryptionKey()
	if err != nil {
		t.Fatal(err)
	}

	ip := privateTestIP(t)
	ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	hostSigner, _ := generatedSigner(t)
	config := &ssh.ServerConfig{PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
		return nil, nil
	}}
	config.AddHostKey(hostSigner)
	commands := map[string]fakeCommand{healthOperations[0].command: {delay: 5 * time.Second}}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveExecConn(conn, config, commands)
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	oldPort, oldTimeout := sshPoolPort, monitorJobTimeout
	sshPoolPort, monitorJobTimeout = port, 2*time.Second
	t.Cleanup(func() { sshPoolPort, monitorJobTimeout = oldPort, oldTimeout })

	before := time.Now().Add(-time.Hour)
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,status,last_seen_at) VALUES('AP',$1,'online',$2) RETURNING id::text`, ip, before).Scan(&id); err != nil {
		t.Fatal(err)
	}
	_, pem := generatedSigner(t)
	if _, err := db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint)
		VALUES($1,'root',$2,$3)`, id, sealFor(t, key, sshKeyAADFor(id), string(pem)), ssh.FingerprintSHA256(hostSigner.PublicKey())); err != nil {
		t.Fatal(err)
	}

	a.runPersistentCheck(ctx, id)

	var status, reason string
	var seen time.Time
	if err := db.QueryRow(ctx, `SELECT d.status, c.reason, d.last_seen_at FROM devices d JOIN monitoring_checks c ON c.device_id=d.id WHERE d.id=$1`, id).Scan(&status, &reason, &seen); err != nil {
		t.Fatalf("slow check left no record: %v", err)
	}
	if status != "degraded" || reason != "health check timed out" || !seen.After(before.Add(time.Minute)) {
		t.Fatalf("got status %q reason %q last seen %v", status, reason, seen)
	}
}
