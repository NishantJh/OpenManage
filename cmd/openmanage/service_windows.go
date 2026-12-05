//go:build windows

package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "OpenManage"
const serviceDisplayName = "OpenManage"
const serviceDescription = "Self-hosted control plane for OpenWrt devices (web UI on port 8080)."

// runServiceCommand handles "openmanage.exe service install|uninstall|run". It returns handled=false
// for any other command line. Started by the service control manager with no args, it is
// not handled here: the SCM always starts us with "service run".
func runServiceCommand(args []string, stdout, stderr io.Writer) (bool, int) {
	cmd, ok, err := parseServiceArgs(args)
	if !ok {
		return false, 0
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return true, 2
	}
	switch cmd.Action {
	case "install":
		err = installService(cmd.Listen)
	case "uninstall":
		err = uninstallService()
	case "run":
		err = runService(cmd.Listen)
	}
	if err != nil {
		fmt.Fprintln(stderr, "service "+cmd.Action+":", err)
		return true, 1
	}
	if cmd.Action != "run" {
		fmt.Fprintln(stdout, "service "+cmd.Action+": done")
	}
	return true, 0
}

func installService(listen string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to the service manager (run as administrator): %w", err)
	}
	defer m.Disconnect()
	if s, openErr := m.OpenService(serviceName); openErr == nil {
		s.Close()
		return fmt.Errorf("service %s already exists; uninstall it first", serviceName)
	}
	// NetworkService: not an administrator account (PostgreSQL refuses to run as one), and the
	// installer grants it the data folder.
	s, err := m.CreateService(serviceName, exe, mgr.Config{
		DisplayName:      serviceDisplayName,
		Description:      serviceDescription,
		StartType:        mgr.StartAutomatic,
		DelayedAutoStart: true,
		ServiceStartName: `NT AUTHORITY\NetworkService`,
	}, serviceArgs(listen)...)
	if err != nil {
		return err
	}
	defer s.Close()
	// Restart after a crash, never loop fast.
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
		{Type: mgr.NoAction},
	}, 86400)
	return nil
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to the service manager (run as administrator): %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return nil // already gone
	}
	defer s.Close()
	if st, qErr := s.Query(); qErr == nil && st.State != svc.Stopped {
		_, _ = s.Control(svc.Stop)
		for i := 0; i < 60; i++ {
			if st, qErr = s.Query(); qErr != nil || st.State == svc.Stopped {
				break
			}
			time.Sleep(time.Second)
		}
	}
	return s.Delete()
}

// runService hands control to the service control manager. Called as "service run".
func runService(listen string) error {
	runningAsService = true
	if os.Getenv("OPENMANAGE_DATA_DIR") == "" {
		_ = os.Setenv("OPENMANAGE_DATA_DIR", serviceDataDir(os.Getenv))
	}
	dataRoot := os.Getenv("OPENMANAGE_DATA_DIR")
	// The service has no console: send the log to a file in the data folder.
	if err := os.MkdirAll(dataRoot, 0o700); err == nil { // nosemgrep: rules.go.lang.correctness.permissions.incorrect-default-permission -- folder needs the execute bit
		if f, openErr := os.OpenFile(filepath.Join(dataRoot, "app.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); openErr == nil { // #nosec G304 -- our own data folder
			log.SetOutput(f)
		}
	}
	if listen != "" {
		_ = os.Setenv("LISTEN_ADDR", listen)
	}
	return svc.Run(serviceName, &serviceHandler{})
}

type serviceHandler struct{}

// Execute runs the app and reports state to the service control manager.
func (h *serviceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runApp(ctx)
	}()
	status <- svc.Status{State: svc.Running, Accepts: accepted}
	for {
		select {
		case <-done:
			// The app ended on its own (a fatal error exits the process; this is a clean return).
			return false, 0
		case req := <-requests:
			switch req.Cmd {
			case svc.Interrogate:
				status <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: 45000}
				cancel()
				select {
				case <-done:
				case <-time.After(40 * time.Second):
				}
				return false, 0
			}
		}
	}
}

// serviceDataDir is the data folder for the service: OPENMANAGE_DATA_DIR, else ProgramData\OpenManage.
func serviceDataDir(getenv func(string) string) string {
	if v := strings.TrimSpace(getenv("OPENMANAGE_DATA_DIR")); v != "" {
		return v
	}
	pd := strings.TrimSpace(getenv("ProgramData"))
	if pd == "" {
		pd = `C:\ProgramData`
	}
	return strings.TrimRight(pd, `\/`) + `\OpenManage`
}

// serviceArgs is the command line that follows the exe path in the service entry.
func serviceArgs(listen string) []string {
	a := []string{"service", "run"}
	if listen != "" {
		a = append(a, "--listen", listen)
	}
	return a
}
