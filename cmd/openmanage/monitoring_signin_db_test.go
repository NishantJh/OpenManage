package main

import (
	"context"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
)

func privateTestIP(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && isPrivateDeviceIP(n.IP.String()) {
			return n.IP.String()
		}
	}
	t.Skip("no private address to listen on")
	return ""
}

// A device that answers but refuses the stored key (reset, key removed) must stop
// showing as online. Needs OPENMANAGE_TEST_DATABASE_URL; skips otherwise.
func TestRefusedSignInIsNotOnline(t *testing.T) {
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
		return nil, errTargetNotEnrolled // refuse every key
	}}
	config.AddHostKey(hostSigner)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveExecConn(conn, config, nil)
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	old := sshPoolPort
	sshPoolPort = port
	t.Cleanup(func() { sshPoolPort = old })

	var id string
	if err := db.QueryRow(ctx, `INSERT INTO devices(name,address,status) VALUES('AP',$1,'online') RETURNING id::text`, ip).Scan(&id); err != nil {
		t.Fatal(err)
	}
	_, pem := generatedSigner(t)
	if _, err := db.Exec(ctx, `INSERT INTO device_credentials(device_id,username,private_key_ciphertext,host_key_fingerprint)
		VALUES($1,'root',$2,$3)`, id, sealFor(t, key, sshKeyAADFor(id), string(pem)), ssh.FingerprintSHA256(hostSigner.PublicKey())); err != nil {
		t.Fatal(err)
	}

	a.runPersistentCheck(ctx, id)

	var status, reason string
	if err := db.QueryRow(ctx, `SELECT d.status, c.reason FROM devices d JOIN monitoring_checks c ON c.device_id=d.id WHERE d.id=$1`, id).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "degraded" || reason != monitorSignInFailed {
		t.Fatalf("got status %q reason %q", status, reason)
	}
}
