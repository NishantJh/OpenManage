package main

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Typed non-UCI file operation for the V9 mDNS reflector (docs/dev/design/vlans.md).
// OpenWrt's avahi-daemon package has no UCI config: it reads /etc/avahi/avahi-daemon.conf
// (INI) and is started by /etc/init.d/avahi-daemon. `uci apply` rollback does not cover
// files, so this has its own backup, device-side restore timer and read-back, modelled on
// psk_file.go.
//
//   - Fixed path, fixed commands. Nothing from the browser reaches a command; interface
//     names are validated here and only travel inside the file content on stdin.
//   - Steps: read and hash (refuse if changed since the preview), back up and arm a
//     device-side restore timer, write a temp file and mv it over the real one, enable and
//     restart (or disable and stop) the service, check it runs, verify over a fresh SSH
//     connection, disarm. Any failure restores the backup and the service state. If the
//     link drops, the device-side timer restores both by itself.
//   - Only the [server] allow-interfaces and [reflector] enable-reflector keys are touched.

const (
	avahiConfPath       = "/etc/avahi/avahi-daemon.conf"
	avahiInitPath       = "/etc/init.d/avahi-daemon"
	avahiRollbackSecs   = 60
	avahiMaxFileBytes   = 32 * 1024
	avahiStatusMissing  = "missing"
	avahiStatusEnabled  = "enabled"
	avahiStatusDisabled = "disabled"
)

var avahiIfacePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$`)

func avahiOperation(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationWrite, Roles: rolesOperate,
		Timeout: 20 * time.Second, OutputLimit: avahiMaxFileBytes, Audit: auditTransactional,
		command: command,
	}
}

const avahiVars = `C="` + avahiConfPath + `"; I="` + avahiInitPath + `"; `

// avahiRestoreShell puts the backup back and returns the service to its saved state.
const avahiRestoreShell = avahiVars + `if [ -f "$C.om-bak" ]; then mv "$C.om-bak" "$C"; chmod 644 "$C"; fi; ` +
	`s=disabled; if [ -f /tmp/om-avahi.state ]; then read -r s < /tmp/om-avahi.state; fi; ` +
	`if [ "$s" = enabled ]; then "$I" enable; "$I" restart; else "$I" disable; "$I" stop; fi`

const avahiDisarmShell = `if [ -f /tmp/om-avahi.pid ]; then read -r k < /tmp/om-avahi.pid; case "$k" in ''|*[!0-9]*) ;; *) kill "$k" 2>/dev/null;; esac; rm -f /tmp/om-avahi.pid; fi`

// avahiBusyShell refuses to arm while an earlier restore timer is still pending, so two
// runs never share one backup.
const avahiBusyShell = `if [ -f /tmp/om-avahi.pid ]; then read -r k < /tmp/om-avahi.pid; case "$k" in ''|*[!0-9]*) ;; *) kill -0 "$k" 2>/dev/null && exit 1;; esac; fi`

var (
	// Output: first line "missing", "enabled" or "disabled" (init script state), then the file.
	opAvahiRead = operation{
		Name: "avahi_conf_read", Label: "Read avahi-daemon settings", Class: operationRead, Roles: readOnlyRoles,
		Timeout: healthCheckTimeout, OutputLimit: avahiMaxFileBytes, Audit: auditBestEffort,
		command: avahiVars + `if [ ! -f "$C" ] || [ ! -x "$I" ]; then echo missing; exit 0; fi; ` +
			`if "$I" enabled; then echo enabled; else echo disabled; fi; cat "$C"`,
	}
	opAvahiArm = avahiOperation("avahi_conf_arm", "Back up avahi-daemon settings and arm restore timer",
		avahiVars+"read -r n || exit 1\n"+avahiBusyShell+"\numask 077\nrm -f \"$C.om-bak\"\ncp \"$C\" \"$C.om-bak\" || exit 1\n"+
			`if "$I" enabled; then echo enabled; else echo disabled; fi > /tmp/om-avahi.state`+"\n"+
			`( sleep "$n"; `+avahiRestoreShell+`; rm -f /tmp/om-avahi.pid ) </dev/null >/dev/null 2>&1 &`+"\necho $! > /tmp/om-avahi.pid")
	opAvahiWrite = avahiOperation("avahi_conf_write", "Write avahi-daemon settings",
		avahiVars+`umask 022; t="$C.om-new"; { cat > "$t" && chmod 644 "$t" && mv "$t" "$C"; } || { rm -f "$t"; exit 1; }`)
	opAvahiStart = avahiOperation("avahi_service_start", "Enable and restart avahi-daemon",
		avahiVars+`"$I" enable && "$I" restart`)
	opAvahiStop = avahiOperation("avahi_service_stop", "Disable and stop avahi-daemon",
		avahiVars+`"$I" disable; "$I" stop; sleep 1; if "$I" running; then exit 1; fi`)
	opAvahiRunning = avahiOperation("avahi_service_running", "Check avahi-daemon is running",
		avahiVars+`for i in 1 2 3 4 5 6; do "$I" running && exit 0; sleep 1; done; exit 1`)
	opAvahiRestore = avahiOperation("avahi_conf_restore", "Restore avahi-daemon settings",
		avahiDisarmShell+"\n"+avahiRestoreShell)
	opAvahiDisarm = avahiOperation("avahi_conf_disarm", "Cancel restore timer and remove backup",
		avahiDisarmShell+"\n"+avahiVars+`rm -f "$C.om-bak" /tmp/om-avahi.state`)
)

var avahiOperations = []operation{opAvahiRead, opAvahiArm, opAvahiWrite, opAvahiStart, opAvahiStop, opAvahiRunning, opAvahiRestore, opAvahiDisarm}

// avahiSpec is what a V9 preview records about the device's avahi-daemon so apply and undo
// can reproduce it without reading anything from the browser.
type avahiSpec struct {
	Interfaces        []string `json:"interfaces"`
	BeforeHash        string   `json:"before_hash"`
	WasEnabled        bool     `json:"was_enabled"`
	PriorReflector    string   `json:"prior_reflector,omitempty"`
	PriorReflectorSet bool     `json:"prior_reflector_set,omitempty"`
	PriorAllow        string   `json:"prior_allow,omitempty"`
	PriorAllowSet     bool     `json:"prior_allow_set,omitempty"`
}

// avahiState is one read of the device.
type avahiState struct {
	Status  string // missing, enabled, disabled
	Content string
}

func parseAvahiRead(raw []byte) avahiState {
	text := string(raw)
	first, rest, _ := strings.Cut(text, "\n")
	switch strings.TrimSpace(first) {
	case avahiStatusEnabled:
		return avahiState{Status: avahiStatusEnabled, Content: rest}
	case avahiStatusDisabled:
		return avahiState{Status: avahiStatusDisabled, Content: rest}
	}
	return avahiState{Status: avahiStatusMissing}
}

func readAvahi(s *deviceSession) (avahiState, error) {
	raw, res := s.executeRaw(opAvahiRead, nil)
	if res.Status != "ok" {
		return avahiState{}, errors.New("could not read the avahi-daemon settings")
	}
	return parseAvahiRead(raw), nil
}

func validAvahiInterfaces(ifaces []string) bool {
	if len(ifaces) == 0 || len(ifaces) > 8 {
		return false
	}
	for _, i := range ifaces {
		if !avahiIfacePattern.MatchString(i) {
			return false
		}
	}
	return true
}

// ---- minimal INI editing -------------------------------------------------------------

type iniLoc struct {
	keyLine  int // line of the key, or -1
	secFound bool
	lastLine int // last non-blank line of the section (insertion point is after it)
}

func iniLocate(lines []string, section, key string) iniLoc {
	loc := iniLoc{keyLine: -1, lastLine: -1}
	cur := ""
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			cur = line[1 : len(line)-1]
			if cur == section && !loc.secFound {
				loc.secFound, loc.lastLine = true, i
			}
			continue
		}
		if cur != section || line == "" {
			continue
		}
		loc.lastLine = i
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if k, _, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == key && loc.keyLine < 0 {
			loc.keyLine = i
		}
	}
	return loc
}

func iniGet(content, section, key string) (string, bool) {
	lines := strings.Split(content, "\n")
	loc := iniLocate(lines, section, key)
	if loc.keyLine < 0 {
		return "", false
	}
	_, v, _ := strings.Cut(strings.TrimSpace(lines[loc.keyLine]), "=")
	return strings.TrimSpace(v), true
}

func iniSet(content, section, key, value string) string {
	lines := strings.Split(content, "\n")
	loc := iniLocate(lines, section, key)
	entry := key + "=" + value
	switch {
	case loc.keyLine >= 0:
		lines[loc.keyLine] = entry
	case loc.secFound:
		lines = append(lines[:loc.lastLine+1], append([]string{entry}, lines[loc.lastLine+1:]...)...)
	default:
		out := strings.TrimRight(content, "\n")
		if out != "" {
			out += "\n\n"
		}
		return out + "[" + section + "]\n" + entry + "\n"
	}
	return strings.Join(lines, "\n")
}

func iniDelete(content, section, key string) string {
	lines := strings.Split(content, "\n")
	loc := iniLocate(lines, section, key)
	if loc.keyLine < 0 {
		return content
	}
	return strings.Join(append(lines[:loc.keyLine], lines[loc.keyLine+1:]...), "\n")
}

// avahiPlanFromState records the prior values and builds the spec for a preview.
func avahiPlanFromState(st avahiState, ifaces []string) avahiSpec {
	spec := avahiSpec{Interfaces: ifaces, BeforeHash: pskHash([]byte(st.Content)), WasEnabled: st.Status == avahiStatusEnabled}
	spec.PriorReflector, spec.PriorReflectorSet = iniGet(st.Content, "reflector", "enable-reflector")
	spec.PriorAllow, spec.PriorAllowSet = iniGet(st.Content, "server", "allow-interfaces")
	return spec
}

// avahiEnabledContent turns the reflector on for the spec's interfaces only.
func avahiEnabledContent(content string, spec avahiSpec) string {
	// Exactly the LAN and the chosen network, never any other interface already listed.
	content = iniSet(content, "server", "allow-interfaces", strings.Join(spec.Interfaces, ","))
	return iniSet(content, "reflector", "enable-reflector", "yes")
}

// avahiRevertedContent puts the two keys back to what the preview recorded.
func avahiRevertedContent(content string, spec avahiSpec) string {
	if spec.PriorAllowSet {
		content = iniSet(content, "server", "allow-interfaces", spec.PriorAllow)
	} else {
		content = iniDelete(content, "server", "allow-interfaces")
	}
	if spec.PriorReflectorSet {
		return iniSet(content, "reflector", "enable-reflector", spec.PriorReflector)
	}
	return iniDelete(content, "reflector", "enable-reflector")
}

// avahiAlreadyOn reports whether the reflector is already running for every interface.
func avahiAlreadyOn(st avahiState, spec avahiSpec) bool {
	return st.Status == avahiStatusEnabled && avahiEnabledContent(st.Content, spec) == st.Content
}

// ---- workflow ------------------------------------------------------------------------

const (
	avahiApplied    = "applied"
	avahiRefused    = "refused"
	avahiRolledBack = "rolled_back"
	avahiUnverified = "unverified"
)

type avahiResult struct {
	Status string
	Detail string
	Steps  []string
}

type avahiDeps struct {
	open     func() (*deviceSession, error)
	rollback time.Duration
}

// updateAvahiConf rewrites the file with transform(current). expectHash, when set, must
// match the file as read. enable chooses the service end state: on, or off (undo of a
// service that was off before).
func updateAvahiConf(deps avahiDeps, expectHash string, transform func(string) string, enable bool) avahiResult {
	res := avahiResult{}
	note := func(step, status string) { res.Steps = append(res.Steps, step+":"+status) }
	refuse := func(detail string) avahiResult {
		res.Status, res.Detail = avahiRefused, detail
		return res
	}
	secs := strconv.Itoa(avahiRollbackSecs)
	if deps.rollback > 0 {
		secs = strconv.Itoa(int(deps.rollback / time.Second))
	}
	session, err := deps.open()
	if err != nil {
		note("connect", "error")
		return refuse("could not connect to the device")
	}
	defer session.Close()
	cur, err := readAvahi(session)
	if err != nil {
		note("read", "error")
		return refuse(err.Error())
	}
	if cur.Status == avahiStatusMissing {
		note("read", "missing")
		return refuse("avahi is not installed on the router; install avahi-daemon or avahi-nodbus-daemon first (the VLAN plan page has an Install button)")
	}
	note("read", "ok")
	if expectHash != "" && pskHash([]byte(cur.Content)) != expectHash {
		note("precondition", "changed")
		return refuse("the avahi-daemon settings changed since the preview; preview again")
	}
	want := []byte(transform(cur.Content))
	if len(want) > avahiMaxFileBytes {
		return refuse("avahi-daemon settings would be too large")
	}
	fail := func(step, detail string) avahiResult {
		note(step, "error")
		res.Detail = detail
		restored := session.execute(opAvahiRestore, nil).Status == "ok"
		if !restored {
			if s2, err := deps.open(); err == nil {
				restored = s2.execute(opAvahiRestore, nil).Status == "ok"
				s2.Close()
			}
		}
		if restored {
			note("restore", "ok")
			res.Status = avahiRolledBack
		} else {
			note("restore", "error")
			res.Status = avahiUnverified
			res.Detail += "; the device restores the previous settings by itself within " + secs + " seconds"
		}
		return res
	}
	if r := session.execute(opAvahiArm, []byte(secs+"\n")); r.Status != "ok" {
		// Nothing was written; only cancel a half-armed timer.
		note("arm", "error")
		_ = session.execute(opAvahiDisarm, nil)
		return refuse("could not back up the avahi-daemon settings")
	}
	note("arm", "ok")
	if r := session.runWriteRaw(opAvahiWrite, want); r.Status != "ok" {
		return fail("write", "could not write the avahi-daemon settings")
	}
	note("write", "ok")
	svc := opAvahiStop
	if enable {
		svc = opAvahiStart
	}
	if r := session.execute(svc, nil); r.Status != "ok" {
		return fail("service", "avahi-daemon did not accept the change")
	}
	note("service", "ok")
	if enable {
		if r := session.execute(opAvahiRunning, nil); r.Status != "ok" {
			return fail("running", "avahi-daemon did not start with the new settings; if the D-Bus build is installed, check logread for D-Bus name errors, or swap to avahi-nodbus-daemon (they conflict)")
		}
		note("running", "ok")
	}
	verify, err := deps.open()
	if err != nil {
		return fail("verify", "could not open a fresh connection to verify")
	}
	defer verify.Close()
	got, err := readAvahi(verify)
	wantState := avahiStatusDisabled
	if enable {
		wantState = avahiStatusEnabled
	}
	if err != nil || !bytes.Equal([]byte(got.Content), want) || got.Status != wantState {
		return fail("verify", "read-back did not match")
	}
	note("verify", "ok")
	if r := verify.execute(opAvahiDisarm, nil); r.Status != "ok" {
		return fail("disarm", "could not cancel the restore timer")
	}
	note("disarm", "ok")
	res.Status = avahiApplied
	return res
}
