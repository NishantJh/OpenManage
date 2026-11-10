package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Typed non-UCI file operation psk_file.update (guest Wi-Fi step E3a, docs/guest-wifi-e3-design.md
// section 1). `uci apply` rollback does not cover files, so this has its own rollback.
//
//   - Not a generic file write. The path must sit under /etc/hostapd/ or /tmp/ with a
//     restricted name; the caller takes it from the device's UCI wpa_psk_file option, never
//     from a client. Every command is a fixed string; path, interface and numbers travel on
//     stdin, validated here, and are only ever used double-quoted.
//   - Steps: read and hash (refuse if changed since the preview), back up and arm a
//     device-side restore timer, write a temp file and mv it over the real one, ask hostapd
//     to re-read the file, verify over a fresh SSH connection. Any failure restores the
//     backup. If the link drops, the device-side timer restores the backup by itself.
//   - Keys are never logged, audited or returned; steps carry names and statuses only.
//
// The reload command (hostapd_cli reload_wpa_psk, with a ubus fallback when hostapd-utils
// is not installed) is NOT yet confirmed on a device. It is meant not to drop clients; the
// lab test before E3c decides (design section 1).

const (
	pskMaxEntries      = 64
	pskMaxFileBytes    = 16 * 1024
	pskMinKeyLen       = 8
	pskMaxKeyLen       = 63
	pskRollbackDefault = 60 * time.Second
	pskBackupSuffix    = ".om-bak"
	pskTempSuffix      = ".om-new"
	pskExpiresComment  = "# om-expires "
)

var (
	pskPathPattern  = regexp.MustCompile(`^/(etc/hostapd|tmp)/[A-Za-z0-9_.-]{1,40}$`)
	pskIfacePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,14}$`)
	pskMACPattern   = regexp.MustCompile(`^[0-9A-Fa-f]{2}(:[0-9A-Fa-f]{2}){5}$`)
)

func pskOperation(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationWrite, Roles: []string{"admin", "operator"},
		Timeout: changeStepTimeout, OutputLimit: pskMaxFileBytes, Audit: auditTransactional,
		command: command,
	}
}

// Parameters arrive on stdin: line 1 path, then (per step) interface and seconds; the write
// step takes the file content after the path line. restore snippet: put the backup back, or
// remove the file if there was none before. The file must stay readable by hostapd, which runs
// as the "network" user under ujail on 25.x, so both the restore and the write use mode 0644.
const pskRestoreShell = `if [ -f "$p` + pskBackupSuffix + `" ]; then mv "$p` + pskBackupSuffix + `" "$p"; chmod 644 "$p"; else rm -f "$p"; fi`

var (
	opPSKRead = pskOperation("psk_file_read", "Read guest key file",
		`read -r p && if [ -e "$p" ]; then cat "$p"; fi`)
	opPSKArm = pskOperation("psk_file_arm", "Back up guest key file and arm restore timer",
		"read -r p && read -r i && read -r n || exit 1\numask 077\nb=\"${p##*/}\"\nrm -f \"$p"+pskBackupSuffix+"\"\n"+
			`if [ -e "$p" ]; then cp "$p" "$p`+pskBackupSuffix+`" || exit 1; fi`+"\n"+
			`( sleep "$n"; `+pskRestoreShell+`; `+pskReloadCommand+` ) </dev/null >/dev/null 2>&1 &`+"\n"+
			`echo $! > "/tmp/om-psk-$b.pid"`)
	opPSKWrite = pskOperation("psk_file_write", "Write guest key file",
		`read -r p && umask 022 && case "$p" in /etc/hostapd/*) mkdir -p /etc/hostapd && chmod 755 /etc/hostapd;; esac && t="$p`+pskTempSuffix+`" && { cat > "$t" && chmod 644 "$t" && mv "$t" "$p"; } || { rm -f "$t"; exit 1; }`)
	opPSKKeep = pskOperation("psk_file_keep", "Keep guest key file across upgrades",
		`read -r p && { grep -qxF "$p" /etc/sysupgrade.conf 2>/dev/null || printf '%s\n' "$p" >> /etc/sysupgrade.conf; }`)
	opPSKReload = pskOperation("psk_file_reload", "Ask hostapd to re-read guest keys",
		`read -r p && read -r i && `+pskReloadCommand)
	opPSKRestore = pskOperation("psk_file_restore", "Restore guest key file",
		"read -r p && read -r i || exit 1\nb=\"${p##*/}\"\n"+pskDisarmShell+"\n"+pskRestoreShell+"\n"+pskReloadCommand)
	opPSKDisarm = pskOperation("psk_file_disarm", "Cancel restore timer and remove backup",
		"read -r p || exit 1\nb=\"${p##*/}\"\n"+pskDisarmShell+"\n"+`rm -f "$p`+pskBackupSuffix+`"`)
)

// pskReloadCommand re-reads the key file without restarting hostapd. hostapd_cli lives in
// hostapd-utils, which some images lack, so fall back to the ubus object hostapd.<iface>.
const pskReloadCommand = `if command -v hostapd_cli >/dev/null 2>&1; then hostapd_cli -i "$i" reload_wpa_psk; else ubus call "hostapd.$i" reload_wpa_psk; fi`

// pskDisarmShell stops the device-side timer started by the arm step. The pid file lives in
// /tmp so a reboot clears it; a non-numeric value is ignored.
const pskDisarmShell = `if [ -f "/tmp/om-psk-$b.pid" ]; then read -r k < "/tmp/om-psk-$b.pid"; case "$k" in ''|*[!0-9]*) ;; *) kill "$k" 2>/dev/null;; esac; rm -f "/tmp/om-psk-$b.pid"; fi`

var pskOperations = []operation{opPSKRead, opPSKArm, opPSKWrite, opPSKKeep, opPSKReload, opPSKRestore, opPSKDisarm}

// pskEntry is one per-key line: `[vlanid=N ]<mac> <key>`, with an optional expiry comment.
type pskEntry struct {
	Key     string
	MAC     string // 00:00:00:00:00:00 means any device
	VLANID  int    // 0 = none
	Expires time.Time
}

type pskUpdate struct {
	Path         string
	Iface        string // hostapd interface to signal, e.g. phy0-ap1
	ExpectedHash string // sha256 hex of the file as shown at preview
	Entries      []pskEntry
}

type pskDeps struct {
	open     func() (*deviceSession, error)
	rollback time.Duration // device-side timer; zero means 60 s
	// audit receives step name and status only, never content. Optional.
	audit func(step, status string)
}

const (
	pskApplied    = "applied"
	pskRefused    = "refused"     // nothing changed on the device
	pskRolledBack = "rolled_back" // change failed; backup restored and confirmed
	pskUnverified = "unverified"  // change failed and the restore could not be confirmed; the device timer restores
)

type pskResult struct {
	Status string
	Detail string
	Steps  []string // "step:status", for display
}

func pskHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func validatePSKTarget(path, iface string) error {
	name := path[strings.LastIndexByte(path, '/')+1:]
	if !pskPathPattern.MatchString(path) || strings.Trim(name, ".") == "" ||
		strings.HasSuffix(name, pskBackupSuffix) || strings.HasSuffix(name, pskTempSuffix) {
		return errors.New("guest key file path is not allowed")
	}
	if !pskIfacePattern.MatchString(iface) {
		return errors.New("interface name is not allowed")
	}
	return nil
}

func validatePSKEntries(entries []pskEntry) error {
	if len(entries) > pskMaxEntries {
		return fmt.Errorf("at most %d keys", pskMaxEntries)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if n := len(e.Key); n < pskMinKeyLen || n > pskMaxKeyLen {
			return errors.New("key must be 8 to 63 characters")
		}
		for i := 0; i < len(e.Key); i++ {
			if c := e.Key[i]; c < 0x21 || c > 0x7e {
				return errors.New("key may use printable ASCII without spaces")
			}
		}
		if !pskMACPattern.MatchString(e.MAC) {
			return errors.New("invalid MAC address")
		}
		if e.VLANID < 0 || e.VLANID > 4094 {
			return errors.New("invalid VLAN id")
		}
		id := strings.ToLower(e.MAC) + " " + e.Key
		if seen[id] {
			return errors.New("duplicate key entry")
		}
		seen[id] = true
	}
	return nil
}

// renderPSKFile builds the file the server wants on the device. The line format is
// hostapd's wpa_psk_file format; the design draft's "keymaterial=" form was wrong and is
// corrected in docs/guest-wifi-e3-design.md.
func renderPSKFile(entries []pskEntry) []byte {
	var b bytes.Buffer
	b.WriteString("# Managed by OpenManage guest pass keys. Edits are overwritten.\n")
	for _, e := range entries {
		if !e.Expires.IsZero() {
			b.WriteString(pskExpiresComment + e.Expires.UTC().Format(time.RFC3339) + "\n")
		}
		if e.VLANID > 0 {
			b.WriteString("vlanid=" + strconv.Itoa(e.VLANID) + " ")
		}
		b.WriteString(strings.ToLower(e.MAC) + " " + e.Key + "\n")
	}
	return b.Bytes()
}

// parsePSKFile reads a file back into entries so a caller can merge. Anything it does not
// understand (keyid=, wps=, odd lines) is an error: the caller must not overwrite content it
// cannot represent.
func parsePSKFile(data []byte) ([]pskEntry, error) {
	var out []pskEntry
	var pending time.Time
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, pskExpiresComment):
			t, err := time.Parse(time.RFC3339, strings.TrimSpace(strings.TrimPrefix(line, pskExpiresComment)))
			if err != nil {
				return nil, errors.New("unreadable expiry comment")
			}
			pending = t
		case strings.HasPrefix(line, "#"):
		default:
			e := pskEntry{Expires: pending}
			pending = time.Time{}
			if rest, ok := strings.CutPrefix(line, "vlanid="); ok {
				num, after, found := strings.Cut(rest, " ")
				id, err := strconv.Atoi(num)
				if !found || err != nil {
					return nil, errors.New("unsupported line in guest key file")
				}
				e.VLANID, line = id, strings.TrimSpace(after)
			}
			mac, key, found := strings.Cut(line, " ")
			if !found {
				return nil, errors.New("unsupported line in guest key file")
			}
			e.MAC, e.Key = strings.ToLower(mac), key
			out = append(out, e)
		}
	}
	if err := validatePSKEntries(out); err != nil {
		return nil, errors.New("unsupported content in guest key file")
	}
	return out, nil
}

func pskInput(lines ...string) []byte { return []byte(strings.Join(lines, "\n") + "\n") }

// keepPSKFile adds the guest key file to sysupgrade.conf so a flash does not drop guest
// passes. Idempotent; it does not remove the line when a guest pass expires.
func keepPSKFile(s *deviceSession, path string) error {
	res := s.execute(opPSKKeep, pskInput(path))
	if res.Status != "ok" {
		return errors.New(res.Error)
	}
	return nil
}

// readPSKFile returns the raw file bytes (empty if the file does not exist). Raw, so the hash
// matches byte for byte.
func readPSKFile(s *deviceSession, path string) ([]byte, error) {
	raw, res := s.executeRaw(opPSKRead, pskInput(path))
	if res.Status != "ok" {
		return nil, errors.New(res.Error)
	}
	return raw, nil
}

// updatePSKFile replaces the guest key file with exactly req.Entries. See the file comment.
func updatePSKFile(deps pskDeps, req pskUpdate) pskResult {
	res := pskResult{}
	note := func(step, status string) {
		res.Steps = append(res.Steps, step+":"+status)
		if deps.audit != nil {
			deps.audit(step, status)
		}
	}
	refuse := func(detail string) pskResult {
		res.Status, res.Detail = pskRefused, detail
		return res
	}
	if err := validatePSKTarget(req.Path, req.Iface); err != nil {
		return refuse(err.Error())
	}
	if err := validatePSKEntries(req.Entries); err != nil {
		return refuse(err.Error())
	}
	want := renderPSKFile(req.Entries)
	if len(want) > pskMaxFileBytes {
		return refuse("guest key file would be too large")
	}
	rollback := deps.rollback
	if rollback <= 0 {
		rollback = pskRollbackDefault
	}
	secs := strconv.Itoa(int(rollback / time.Second))

	session, err := deps.open()
	if err != nil {
		note("connect", "error")
		return refuse("could not connect to the device")
	}
	defer session.Close()

	current, err := readPSKFile(session, req.Path)
	if err != nil {
		note("read", "error")
		return refuse("could not read the guest key file")
	}
	note("read", "ok")
	if pskHash(current) != req.ExpectedHash {
		note("precondition", "changed")
		return refuse("the guest key file changed since the preview; review it again")
	}

	// From here on the device is touched: any failure goes through restore.
	fail := func(step, detail string) pskResult {
		note(step, "error")
		return pskRestore(deps, session, req, &res, note, detail)
	}
	if r := session.execute(opPSKArm, pskInput(req.Path, req.Iface, secs)); r.Status != "ok" {
		// Nothing was written. Do not restore here: without a backup, restore would delete
		// the original file. Only cancel a half-armed timer.
		note("arm", "error")
		_ = session.execute(opPSKDisarm, pskInput(req.Path))
		return refuse("could not back up the guest key file")
	}
	note("arm", "ok")
	if r := session.execute(opPSKWrite, append(pskInput(req.Path), want...)); r.Status != "ok" {
		return fail("write", "could not write the guest key file")
	}
	note("write", "ok")
	if r := session.execute(opPSKReload, pskInput(req.Path, req.Iface)); r.Status != "ok" {
		return fail("reload", "hostapd did not accept the reload")
	}
	note("reload", "ok")

	verify, err := deps.open()
	if err != nil {
		return fail("verify", "could not open a fresh connection to verify")
	}
	defer verify.Close()
	got, err := readPSKFile(verify, req.Path)
	if err != nil || !bytes.Equal(got, want) {
		return fail("verify", "read-back did not match")
	}
	note("verify", "ok")
	if r := verify.execute(opPSKDisarm, pskInput(req.Path)); r.Status != "ok" {
		// The change is verified. A lingering timer would undo it, so this must not be ignored.
		return fail("disarm", "could not cancel the restore timer")
	}
	note("disarm", "ok")
	res.Status = pskApplied
	return res
}

// pskRestore puts the backup back (retrying on a fresh connection if the first is broken).
// If that cannot be confirmed the result says so: the device-side timer will still restore.
func pskRestore(deps pskDeps, session *deviceSession, req pskUpdate, res *pskResult, note func(step, status string), detail string) pskResult {
	res.Detail = detail
	restored := session.execute(opPSKRestore, pskInput(req.Path, req.Iface)).Status == "ok"
	if !restored {
		// The first connection may be the broken one.
		if s2, err := deps.open(); err == nil {
			restored = s2.execute(opPSKRestore, pskInput(req.Path, req.Iface)).Status == "ok"
			s2.Close()
		}
	}
	if restored {
		note("restore", "ok")
		res.Status = pskRolledBack
	} else {
		note("restore", "error")
		res.Status = pskUnverified
		res.Detail += "; the device restores the previous keys by itself within " + strconv.Itoa(int(pskRollbackSeconds(deps))) + " seconds"
	}
	return *res
}

func pskRollbackSeconds(deps pskDeps) int {
	if deps.rollback <= 0 {
		return int(pskRollbackDefault / time.Second)
	}
	return int(deps.rollback / time.Second)
}
