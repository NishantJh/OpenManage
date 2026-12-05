package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strings"
)

// Windows service support (installer build). See docs/dev/design/windows-app.md.
// The commands exist on every OS so they can be tested; only Windows can run them.

const serviceName = "OpenManage"

// runningAsService is true while the Windows service control manager runs us.
var runningAsService bool

type serviceCommand struct {
	Action string // install, uninstall, run
	Listen string // optional LISTEN_ADDR baked into the service command line
}

// parseServiceArgs reads args after "service". ok is false when args are not a service command.
func parseServiceArgs(args []string) (cmd serviceCommand, ok bool, err error) {
	if len(args) == 0 || args[0] != "service" {
		return cmd, false, nil
	}
	if len(args) < 2 {
		return cmd, true, errors.New("usage: openmanage service install [--listen ADDR] | uninstall")
	}
	cmd.Action = args[1]
	switch cmd.Action {
	case "install", "uninstall", "run":
	default:
		return cmd, true, fmt.Errorf("unknown service command %q (use install, uninstall or run)", cmd.Action)
	}
	fs := flag.NewFlagSet("service "+cmd.Action, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cmd.Listen, "listen", "", "address to listen on, for example 0.0.0.0:8080")
	if err = fs.Parse(args[2:]); err != nil {
		return cmd, true, err
	}
	cmd.Listen = strings.TrimSpace(cmd.Listen)
	if cmd.Listen != "" {
		if _, _, splitErr := net.SplitHostPort(cmd.Listen); splitErr != nil {
			return cmd, true, fmt.Errorf("--listen %q: %w", cmd.Listen, splitErr)
		}
	}
	return cmd, true, nil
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
