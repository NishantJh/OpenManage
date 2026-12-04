package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Bundled mode (Windows zip): when DATABASE_URL is unset, openmanage.exe starts the
// PostgreSQL 17 it ships in .\pgsql on 127.0.0.1, and stops it on exit. See
// docs/dev/design/windows-app.md. Linux and Docker never enter this path.

const (
	bundledUser        = "openmanage"
	bundledDB          = "openmanage"
	bundledDefaultPort = 54317
	bundledPortTries   = 50
	bundledStartWait   = 30 // seconds, pg_ctl -t
)

// bundledEnabled reports whether bundled mode applies: Windows, no DATABASE_URL.
func bundledEnabled(goos string, getenv func(string) string) bool {
	return goos == "windows" && strings.TrimSpace(getenv("DATABASE_URL")) == ""
}

// bundledDataDir is OPENMANAGE_DATA_DIR, else .\data next to the exe.
func bundledDataDir(exeDir string, getenv func(string) string) string {
	if v := strings.TrimSpace(getenv("OPENMANAGE_DATA_DIR")); v != "" {
		return v
	}
	return filepath.Join(exeDir, "data")
}

// bundledDSN builds the local connection string. The password is hex, so it needs no escaping.
func bundledDSN(port int, password, database string) string {
	return fmt.Sprintf("postgres://%s:%s@127.0.0.1:%d/%s?sslmode=disable", bundledUser, password, port, database)
}

func initdbArgs(clusterDir, pwFile string) []string {
	return []string{"-D", clusterDir, "-U", bundledUser, "-A", "scram-sha-256", "--pwfile=" + pwFile, "-E", "UTF8"}
}

func pgStartArgs(clusterDir, logFile string, port int) []string {
	opts := fmt.Sprintf("-p %d -c listen_addresses=127.0.0.1", port)
	return []string{"start", "-D", clusterDir, "-l", logFile, "-w", "-t", strconv.Itoa(bundledStartWait), "-o", opts}
}

func pgStopArgs(clusterDir string) []string {
	return []string{"stop", "-D", clusterDir, "-m", "fast", "-w", "-t", strconv.Itoa(bundledStartWait)}
}

// pickPort returns the first port from start that nothing listens on at 127.0.0.1.
func pickPort(start, tries int) (int, error) {
	for p := start; p < start+tries; p++ {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		_ = l.Close()
		return p, nil
	}
	return 0, fmt.Errorf("no free port from %d to %d on 127.0.0.1", start, start+tries-1)
}

// bundledPassword reads the cluster password, or makes one and writes it owner-only.
// created is true when a new password file was made (a fresh cluster is needed).
func bundledPassword(pwFile string) (pw string, created bool, err error) {
	if raw, readErr := os.ReadFile(pwFile); readErr == nil { // #nosec G304 -- our own data folder
		if v := strings.TrimSpace(string(raw)); v != "" {
			return v, false, nil
		}
	}
	buf := make([]byte, 24)
	if _, err = rand.Read(buf); err != nil {
		return "", false, err
	}
	pw = hex.EncodeToString(buf)
	if err = os.WriteFile(pwFile, []byte(pw+"\n"), 0o600); err != nil {
		return "", false, err
	}
	hardenFile(pwFile)
	return pw, true, nil
}

// startBundledPostgres starts the bundled server and returns the DSN and a stop function.
func startBundledPostgres(ctx context.Context, exeDir, dataRoot string) (dsn string, stop func(), err error) {
	pgBin := filepath.Join(exeDir, "pgsql", "bin")
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	initdb := filepath.Join(pgBin, "initdb"+exe)
	pgCtl := filepath.Join(pgBin, "pg_ctl"+exe)
	for _, p := range []string{initdb, pgCtl} {
		if _, statErr := os.Stat(p); statErr != nil {
			return "", nil, fmt.Errorf("bundled PostgreSQL not found (%s). Unzip the whole OpenManage folder, or set DATABASE_URL to use your own PostgreSQL", p)
		}
	}
	// nosemgrep: rules.go.lang.correctness.permissions.incorrect-default-permission -- a folder needs the execute bit; 0700 is owner only
	if err = os.MkdirAll(dataRoot, 0o700); err != nil {
		return "", nil, fmt.Errorf("create data folder %s: %w (the folder must be writable, on an NTFS drive)", dataRoot, err)
	}
	clusterDir := filepath.Join(dataRoot, "pg")
	pwFile := filepath.Join(dataRoot, "pg.pw")
	logFile := filepath.Join(dataRoot, "pg.log")

	pw, created, err := bundledPassword(pwFile)
	if err != nil {
		return "", nil, fmt.Errorf("password file: %w", err)
	}
	if _, statErr := os.Stat(filepath.Join(clusterDir, "PG_VERSION")); statErr != nil {
		if !created {
			return "", nil, fmt.Errorf("%s exists but %s has no database; delete pg.pw and start again", pwFile, clusterDir)
		}
		log.Printf("first run: creating the local database in %s", clusterDir)
		// nosemgrep: rules.go.lang.security.audit.dangerous-exec-command -- fixed binary next to the exe
		if out, runErr := exec.CommandContext(ctx, initdb, initdbArgs(clusterDir, pwFile)...).CombinedOutput(); runErr != nil { // #nosec G204 -- fixed binary next to the exe, args built here
			return "", nil, fmt.Errorf("initdb: %w\n%s", runErr, out)
		}
	} else if created {
		return "", nil, fmt.Errorf("%s has a database but its password file was lost; restore pg.pw from a backup", clusterDir)
	}

	port, err := pickPort(bundledDefaultPort, bundledPortTries)
	if err != nil {
		return "", nil, err
	}
	// nosemgrep: rules.go.lang.security.audit.dangerous-exec-command -- fixed binary next to the exe
	if out, runErr := runToFile(exec.CommandContext(ctx, pgCtl, pgStartArgs(clusterDir, logFile, port)...), filepath.Join(dataRoot, "pg_ctl.out")); runErr != nil { // #nosec G204 -- fixed binary next to the exe, args built here
		return "", nil, fmt.Errorf("start PostgreSQL: %w\n%s\nSee %s", runErr, out, logFile)
	}
	stop = func() {
		// nosemgrep: rules.go.lang.security.audit.dangerous-exec-command -- fixed binary next to the exe
		out, stopErr := runToFile(exec.Command(pgCtl, pgStopArgs(clusterDir)...), filepath.Join(dataRoot, "pg_ctl.out")) // #nosec G204 -- fixed binary next to the exe
		if stopErr != nil {
			log.Printf("stop PostgreSQL: %v\n%s", stopErr, out)
			return
		}
		log.Printf("PostgreSQL stopped")
	}
	if err = ensureBundledDatabase(ctx, port, pw); err != nil {
		stop()
		return "", nil, err
	}
	return bundledDSN(port, pw, bundledDB), stop, nil
}

// ensureBundledDatabase creates the openmanage database on a fresh cluster.
func ensureBundledDatabase(ctx context.Context, port int, pw string) error {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(cctx, bundledDSN(port, pw, "postgres"))
	if err != nil {
		return fmt.Errorf("connect to bundled PostgreSQL: %w", err)
	}
	defer conn.Close(context.Background())
	var exists bool
	if err = conn.QueryRow(cctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", bundledDB).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	if _, err = conn.Exec(cctx, "CREATE DATABASE "+bundledDB); err != nil {
		return fmt.Errorf("create database: %w", err)
	}
	return nil
}

// setupBundledMode runs before the database connection. It returns the DSN ("" when not in
// bundled mode) and a stop function that is always safe to call.
func setupBundledMode(ctx context.Context) (string, func(), error) {
	noop := func() {}
	if !bundledEnabled(runtime.GOOS, os.Getenv) {
		return "", noop, nil
	}
	self, err := os.Executable()
	if err != nil {
		return "", noop, err
	}
	exeDir := filepath.Dir(self)
	dataRoot := bundledDataDir(exeDir, os.Getenv)
	// The encryption key and logs live in the same folder, as /data does in Docker.
	if os.Getenv("OPENMANAGE_DATA_DIR") == "" {
		_ = os.Setenv("OPENMANAGE_DATA_DIR", dataRoot)
	}
	// Local only by default: no Windows Firewall prompt. LISTEN_ADDR opts in to the LAN.
	if os.Getenv("LISTEN_ADDR") == "" {
		_ = os.Setenv("LISTEN_ADDR", "127.0.0.1:8080")
	}
	attachKillOnClose()
	dsn, stop, err := startBundledPostgres(ctx, exeDir, dataRoot)
	if err != nil {
		return "", noop, err
	}
	return dsn, stop, nil
}

// listenHint adds the LISTEN_ADDR advice to a listen failure.
func listenHint(err error) error {
	if err == nil {
		return nil
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return fmt.Errorf("%w. Another program may use this port. Set LISTEN_ADDR (for example 127.0.0.1:8081) and start again", err)
	}
	return err
}

// browserHost turns a listen address into one a browser can open.
func browserHost(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// runToFile runs cmd with its output in a file, not a pipe. With a pipe, CombinedOutput waits
// until every holder of the pipe closes it, and the PostgreSQL server that pg_ctl starts
// inherits it, so the call would never return.
func runToFile(cmd *exec.Cmd, path string) ([]byte, error) {
	f, err := os.Create(path) // #nosec G304 -- our own data folder
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cmd.Stdout, cmd.Stderr = f, f
	runErr := cmd.Run()
	out, _ := os.ReadFile(path) // #nosec G304 -- our own data folder
	return out, runErr
}
