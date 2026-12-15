package main

// L20 Scheduled tasks and Startup (LuCI System > Scheduled Tasks and System > Startup).
//
//   - Scheduled tasks edit /etc/crontabs/root. OpenManage builds each line itself from a schedule
//     and one of four kinds: a service action, a script it found on the device, a restart, or
//     (typed device name) a custom command. Lines it did not write stay as they are. The Wi-Fi
//     schedule block belongs to the Wi-Fi schedule feature and is shown read-only.
//   - Startup edits /etc/rc.local, a text file that runs once at the end of every boot. Init
//     script enable/disable stays in Status > Services (device_services.go).
//
// Every write: audit first, read the file live, refuse if it changed since the page read it,
// device-side backup (.om-bak), write a temp file and mv it over, read back and compare, and put
// the backup back when the read-back differs. Raw edits and custom commands need the device
// name typed, and a line that looks like it can lock the device out needs a second tick.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	entityCronJob       = "cron_job"
	entityCronService   = "cron_service"
	entityStartupScript = "startup_script"
	entityTaskScript    = "task_script"

	cronPath        = "/etc/crontabs/root"
	rcLocalPath     = "/etc/rc.local"
	tasksReadLimit  = 64 * 1024
	maxCronBytes    = 16 * 1024
	maxRCLocalBytes = 16 * 1024
	maxCronJobs     = 100
	maxTaskScripts  = 100
	tasksTimeout    = 30 * time.Second
	cronLabelPrefix = "# om-task: "
	cronCustomMax   = 400
)

func isTaskEntity(e string) bool {
	return e == entityCronJob || e == entityCronService || e == entityStartupScript || e == entityTaskScript
}

// taskScriptDirs are the only folders a scheduled script may live in. /etc/init.d scripts are
// service actions, not scripts.
var taskScriptDirs = []string{"/root/", "/usr/local/bin/", "/etc/scripts/", "/opt/"}

// ---- device operations --------------------------------------------------------------------

// tasksReadOperation prints five sections. Sizes and hashes stand in for rc.local, whose text
// can hold secrets and is read only by the editor.
var tasksReadOperation = operation{
	Name: "tasks_read", Label: "Read scheduled tasks and startup", Class: operationRead, Roles: rolesAdmin,
	Timeout: tasksTimeout, OutputLimit: tasksReadLimit, Audit: auditBestEffort,
	command: `echo @@CRON; cat ` + cronPath + ` 2>/dev/null; echo; echo @@CRONSVC; ` +
		`if [ -x /etc/init.d/cron ]; then ` +
		`if ls /etc/rc.d/S[0-9][0-9]cron >/dev/null 2>&1; then echo enabled; else echo disabled; fi; ` +
		`if /etc/init.d/cron running >/dev/null 2>&1; then echo running; else echo stopped; fi; else echo missing; fi; ` +
		`echo @@CLOCK; date '+%H:%M %Z'; ` +
		`echo @@RCLOCAL; if [ -f ` + rcLocalPath + ` ]; then wc -c < ` + rcLocalPath + `; sha256sum ` + rcLocalPath + ` | cut -d' ' -f1; else echo missing; fi; ` +
		`echo @@SCRIPTS; for d in /root /usr/local/bin /etc/scripts /opt; do for f in "$d"/*; do ` +
		`[ -f "$f" ] && [ -x "$f" ] && [ ! -L "$f" ] && echo "$f"; done; done; true`,
}

// tasksCheckOperation takes {"path"} on stdin and says ok when that file is an executable
// regular file in an allowed folder (or an rc.common init script).
var tasksCheckOperation = operation{
	Name: "tasks_check", Label: "Check a task target", Class: operationRead, Roles: rolesAdmin,
	Timeout: 10 * time.Second, OutputLimit: 64, Audit: auditBestEffort,
	command: `read -r p && f=$(printf '%s' "$p" | jsonfilter -e '@.path' 2>/dev/null) && ` +
		`case "$f" in *..*|"") exit 2 ;; /root/*|/usr/local/bin/*|/etc/scripts/*|/opt/*|/etc/init.d/*) ;; *) exit 2 ;; esac; ` +
		`[ -f "$f" ] && [ -x "$f" ] && [ ! -L "$f" ] || exit 3; ` +
		`case "$f" in /etc/init.d/*) head -n 1 "$f" 2>/dev/null | grep -q rc.common || exit 3 ;; esac; echo ok`,
}

// cronWriteOperation takes the whole new crontab on stdin. The old file is kept as .om-bak
// (empty when there was none). cron is enabled and restarted so the change takes effect.
var cronWriteOperation = operation{
	Name: "cron_write", Label: "Write scheduled tasks", Class: operationWrite, Roles: rolesAdmin,
	Timeout: tasksTimeout, OutputLimit: 1024, Audit: auditTransactional,
	command: `umask 077; mkdir -p /etc/crontabs || exit 1; t=` + cronPath + `.om-new; ` +
		`cat > "$t" || { rm -f "$t"; exit 1; }; ` +
		`if [ -f ` + cronPath + ` ]; then cp ` + cronPath + ` ` + cronPath + `.om-bak || { rm -f "$t"; exit 1; }; else : > ` + cronPath + `.om-bak; fi; ` +
		`mv "$t" ` + cronPath + ` || { rm -f "$t"; exit 1; }; ` +
		`if [ -x /etc/init.d/cron ]; then /etc/init.d/cron enable >/dev/null 2>&1; /etc/init.d/cron restart >/dev/null 2>&1; fi; exit 0`,
}

var cronRestoreOperation = operation{
	Name: "cron_restore", Label: "Restore scheduled tasks", Class: operationWrite, Roles: rolesAdmin,
	Timeout: tasksTimeout, OutputLimit: 1024, Audit: auditTransactional,
	command: `[ -f ` + cronPath + `.om-bak ] || exit 1; mv ` + cronPath + `.om-bak ` + cronPath + ` && chmod 600 ` + cronPath + `; ` +
		`if [ -x /etc/init.d/cron ]; then /etc/init.d/cron restart >/dev/null 2>&1; fi; exit 0`,
}

var cronReadOperation = operation{
	Name: "cron_read", Label: "Read scheduled tasks", Class: operationRead, Roles: rolesAdmin,
	Timeout: tasksTimeout, OutputLimit: maxCronBytes + 1024, Audit: auditBestEffort,
	command: `cat ` + cronPath + ` 2>/dev/null; true`,
}

var rcLocalReadOperation = operation{
	Name: "rc_local_read", Label: "Read the startup script", Class: operationRead, Roles: rolesAdmin,
	Timeout: tasksTimeout, OutputLimit: maxRCLocalBytes + 1024, Audit: auditBestEffort,
	command: `if [ -f ` + rcLocalPath + ` ]; then echo exists; cat ` + rcLocalPath + `; else echo missing; fi`,
}

// rcLocalWriteOperation takes the new text on stdin, checks the syntax with the device's own
// shell (`sh -n` runs nothing), keeps the old file as .om-bak and moves the new one in. It
// exits 0 and prints `ok` or `syntax: <message>` so the message reaches the page.
var rcLocalWriteOperation = operation{
	Name: "rc_local_write", Label: "Write the startup script", Class: operationWrite, Roles: rolesAdmin,
	Timeout: tasksTimeout, OutputLimit: 2048, Audit: auditTransactional,
	command: `umask 022; t=` + rcLocalPath + `.om-new; cat > "$t" || { rm -f "$t"; exit 1; }; ` +
		`e=$(sh -n "$t" 2>&1) || { rm -f "$t"; echo "syntax: $e" | head -c 400; exit 0; }; ` +
		`if [ -f ` + rcLocalPath + ` ]; then cp -p ` + rcLocalPath + ` ` + rcLocalPath + `.om-bak || { rm -f "$t"; exit 1; }; else : > ` + rcLocalPath + `.om-bak; fi; ` +
		`chmod 755 "$t"; mv "$t" ` + rcLocalPath + ` || { rm -f "$t"; exit 1; }; echo ok`,
}

var rcLocalRestoreOperation = operation{
	Name: "rc_local_restore", Label: "Restore the startup script", Class: operationWrite, Roles: rolesAdmin,
	Timeout: tasksTimeout, OutputLimit: 1024, Audit: auditTransactional,
	command: `[ -f ` + rcLocalPath + `.om-bak ] || exit 1; mv ` + rcLocalPath + `.om-bak ` + rcLocalPath + ` && chmod 755 ` + rcLocalPath,
}

// ---- schedule and command checks ----------------------------------------------------------

var (
	cronFieldPattern = regexp.MustCompile(`^(\*|[0-9]{1,2}(-[0-9]{1,2})?)(/[0-9]{1,2})?(,(\*|[0-9]{1,2}(-[0-9]{1,2})?)(/[0-9]{1,2})?)*$`)
	cronEnvPattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	cronLinePattern  = regexp.MustCompile(`^\s*(\S+)\s+(\S+)\s+(\S+)\s+(\S+)\s+(\S+)\s+(\S.*?)\s*$`)
	scriptPathRe     = regexp.MustCompile(`^/[A-Za-z0-9_./+-]{1,200}$`)
	labelCleanRe     = regexp.MustCompile(`[^A-Za-z0-9 .,:()+/_-]`)
	cronBounds       = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
)

// validCronSchedule accepts five numeric fields: *, a number, a range, steps and lists.
func validCronSchedule(s string) string {
	f := strings.Fields(s)
	if len(f) != 5 {
		return "a schedule has five parts: minute, hour, day, month and weekday"
	}
	for i, field := range f {
		if !cronFieldPattern.MatchString(field) {
			return "the schedule has a part the device cannot read"
		}
		for _, item := range strings.Split(field, ",") {
			base, step, hasStep := strings.Cut(item, "/")
			if hasStep {
				if n, _ := strconv.Atoi(step); n < 1 {
					return "a step must be at least 1"
				}
			}
			if base == "*" {
				continue
			}
			lo, hi, isRange := strings.Cut(base, "-")
			a, _ := strconv.Atoi(lo)
			b := a
			if isRange {
				b, _ = strconv.Atoi(hi)
			}
			if a < cronBounds[i][0] || b > cronBounds[i][1] || a > b {
				return "a number in the schedule is out of range"
			}
		}
	}
	return ""
}

func scriptPathAllowed(p string) bool {
	if !scriptPathRe.MatchString(p) || strings.Contains(p, "..") || strings.Contains(p, "//") || strings.HasSuffix(p, "/") {
		return false
	}
	for _, d := range taskScriptDirs {
		if strings.HasPrefix(p, d) {
			return true
		}
	}
	return false
}

func cleanTaskLabel(s string) string {
	s = strings.TrimSpace(labelCleanRe.ReplaceAllString(s, ""))
	if len(s) > 60 {
		s = strings.TrimSpace(s[:60])
	}
	return s
}

// cronSpec says what a task runs. Kind is service, script, reboot or custom.
type cronSpec struct {
	Kind, Name, Action, Path, Command string
}

var taskServiceActions = map[string]bool{"start": true, "stop": true, "restart": true, "reload": true}

// command turns a spec into the crontab command text, or says why it cannot.
func (c cronSpec) build() (string, string) {
	switch c.Kind {
	case "service":
		if !taskServiceActions[c.Action] {
			return "", "choose start, stop, restart or reload"
		}
		if msg := serviceActionRefusal(c.Name, c.Action); msg != "" {
			return "", msg
		}
		return "/etc/init.d/" + c.Name + " " + c.Action, ""
	case "script":
		if !scriptPathAllowed(c.Path) {
			return "", "pick a script from the list"
		}
		return c.Path, ""
	case "reboot":
		return "/sbin/reboot", ""
	case "custom":
		cmd := strings.TrimSpace(c.Command)
		if cmd == "" || len(cmd) > cronCustomMax {
			return "", "the command must be 1 to " + strconv.Itoa(cronCustomMax) + " characters"
		}
		if strings.ContainsAny(cmd, "\r\n\x00") {
			return "", "the command must be one line"
		}
		if strings.Contains(cmd, "#") {
			return "", "the device's scheduler treats # as the start of a comment, so the command cannot contain it"
		}
		return cmd, ""
	}
	return "", "choose what the task runs"
}

// ---- risk check ---------------------------------------------------------------------------

type riskRule struct {
	re  *regexp.Regexp
	say string
}

var riskRules = []riskRule{
	{regexp.MustCompile(`(^|[;&|(\s])(reboot|poweroff|halt)(\s|$|;)`), "restarts or powers off the device"},
	{regexp.MustCompile(`/etc/init\.d/(network|dropbear|firewall|uhttpd)\s+(stop|disable)`), "turns off the network, SSH, firewall or web service"},
	{regexp.MustCompile(`/etc/init\.d/(network|dropbear)\s+restart|\bifdown\b|\bip\s+link\s+set\s+\S+\s+down`), "restarts or takes down the network or SSH"},
	{regexp.MustCompile(`\b(firstboot|jffs2reset|sysupgrade)\b|\bmtd\b.*\b(erase|write)\b|\bdd\b.*\bof=/dev/`), "erases settings or writes firmware"},
	{regexp.MustCompile(`\brm\s+(-\S+\s+)*(/|/etc|/overlay|/bin|/sbin|/lib|/usr)(\s|/?\*|$)`), "deletes system files"},
	{regexp.MustCompile(`\biptables\s+(-t\s+\S+\s+)?-F\b|\bnft\s+flush\b`), "clears the firewall"},
	{regexp.MustCompile(`\bpasswd\b|\buci\s+(set|delete)\s+(dropbear|network)\.`), "changes the device password or its network"},
}

var blockingBootRe = regexp.MustCompile(`\bwhile\s+(true|:)\b|\bsleep\s+[0-9]{2,}\b|\btail\s+-f\b`)

// startupRisks lists plain-words reasons a block of commands could lock the device out or stop
// it booting. `boot` marks rc.local, where a command that never ends also blocks the boot.
func startupRisks(text string, boot bool) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, r := range riskRules {
			if r.re.MatchString(line) {
				add("A line " + r.say + ".")
			}
		}
		if boot && blockingBootRe.MatchString(line) && !strings.HasSuffix(line, "&") {
			add("A line may never finish, which stops the device finishing its start-up. Put it in the background with & at the end.")
		}
	}
	return out
}

// riskMessage is the one-string form of a risk list, because the page shows only the error text.
func riskMessage(lead string, risks []string) string {
	return lead + " " + strings.Join(risks, " ") + " Tick the box to go ahead."
}

// ---- crontab parsing and editing ----------------------------------------------------------

type cronEntry struct {
	ID        string `json:"id"`
	Schedule  string `json:"schedule"`
	Command   string `json:"command"`
	Label     string `json:"label"`
	Kind      string `json:"kind"` // service, script, reboot, custom
	Name      string `json:"name,omitempty"`
	Action    string `json:"action,omitempty"`
	Path      string `json:"path,omitempty"`
	ManagedBy string `json:"managed_by,omitempty"` // set for lines another OpenManage feature owns
	lineIdx   int
	labelIdx  int
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func classifyCron(command string) (kind, name, action, path string) {
	f := strings.Fields(command)
	switch {
	case len(f) == 1 && (f[0] == "/sbin/reboot" || f[0] == "reboot"):
		return "reboot", "", "", ""
	case len(f) == 2 && strings.HasPrefix(f[0], "/etc/init.d/") && taskServiceActions[f[1]]:
		n := strings.TrimPrefix(f[0], "/etc/init.d/")
		if serviceNamePattern.MatchString(n) {
			return "service", n, f[1], ""
		}
	case len(f) == 1 && scriptPathAllowed(f[0]):
		return "script", "", "", f[0]
	}
	return "custom", "", "", ""
}

// parseCrontab lists the jobs in a crontab. Lines inside the Wi-Fi schedule block are marked
// as managed. Ids hash the line (and which copy of it), so an edit for a line that has since
// changed is refused instead of landing on the wrong line.
func parseCrontab(text string) []cronEntry {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var out []cronEntry
	managed := ""
	label, labelIdx := "", -1
	copies := map[string]int{}
	for i, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		switch {
		case strings.HasPrefix(line, wifiScheduleTagPrefix):
			managed = "Wi-Fi schedule"
			label, labelIdx = "", -1
			continue
		case strings.HasPrefix(line, wifiScheduleTagEnd):
			managed = ""
			continue
		case strings.HasPrefix(line, cronLabelPrefix):
			label, labelIdx = strings.TrimSpace(strings.TrimPrefix(line, cronLabelPrefix)), i
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || cronEnvPattern.MatchString(trimmed) {
			label, labelIdx = "", -1
			continue
		}
		m := cronLinePattern.FindStringSubmatch(line)
		if m == nil || len(out) >= maxCronJobs {
			label, labelIdx = "", -1
			continue
		}
		e := cronEntry{Schedule: strings.Join(m[1:6], " "), Command: m[6], Label: label, ManagedBy: managed, lineIdx: i, labelIdx: labelIdx}
		e.Kind, e.Name, e.Action, e.Path = classifyCron(e.Command)
		copies[line]++
		e.ID = hashText(line + "\x00" + strconv.Itoa(copies[line]))[:12]
		out = append(out, e)
		label, labelIdx = "", -1
	}
	return out
}

func cronLine(schedule, command string) string {
	return strings.Join(strings.Fields(schedule), " ") + " " + command
}

// applyCronChange returns the new crontab text for one add, update or delete.
func applyCronChange(text, op, id, schedule, command, label string) (string, string) {
	lines := []string{}
	if strings.TrimSpace(text) != "" {
		lines = strings.Split(strings.TrimRight(text, "\n"), "\n")
	}
	newLines := func(sched, cmd, lbl string) []string {
		var n []string
		if lbl != "" {
			n = append(n, cronLabelPrefix+lbl)
		}
		return append(n, cronLine(sched, cmd))
	}
	switch op {
	case "add":
		jobs := parseCrontab(text)
		if len(jobs) >= maxCronJobs {
			return "", "there are already " + strconv.Itoa(maxCronJobs) + " tasks"
		}
		lines = append(lines, newLines(schedule, command, label)...)
	case "update", "delete":
		var target *cronEntry
		for _, j := range parseCrontab(text) {
			if j.ID == id {
				j := j
				target = &j
			}
		}
		if target == nil {
			return "", "that task changed on the device; read the device again"
		}
		if target.ManagedBy != "" {
			return "", "this task belongs to " + target.ManagedBy + "; change it there"
		}
		from, to := target.lineIdx, target.lineIdx
		if target.labelIdx >= 0 {
			from = target.labelIdx
		}
		var repl []string
		if op == "update" {
			repl = newLines(schedule, command, label)
		}
		lines = append(append(append([]string{}, lines[:from]...), repl...), lines[to+1:]...)
	default:
		return "", "unknown change"
	}
	out := strings.Join(lines, "\n")
	if out != "" {
		out += "\n"
	}
	if len(out) > maxCronBytes {
		return "", "the task list is too large"
	}
	return out, ""
}

func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

func validEditableText(s string, max int) string {
	if len(s) > max {
		return "the text is larger than " + strconv.Itoa(max/1024) + " KB"
	}
	if strings.ContainsRune(s, 0) {
		return "the text contains a null byte"
	}
	return ""
}

// ---- snapshot ------------------------------------------------------------------------------

type cronService struct {
	Present bool   `json:"present"`
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Clock   string `json:"clock"`
}

type startupScript struct {
	Exists bool   `json:"exists"`
	Size   int    `json:"size"`
	Hash   string `json:"hash"`
}

type tasksSnapshot struct {
	ReadAt  time.Time     `json:"read_at"`
	Cron    []cronEntry   `json:"cron"`
	Service cronService   `json:"cron_service"`
	Startup startupScript `json:"startup"`
	Scripts []string      `json:"scripts"`
	// CronRaw and CronHash are set only by a live read (never stored): the crontab text can hold
	// a token inside a command.
	CronRaw  string `json:"cron_raw,omitempty"`
	CronHash string `json:"cron_hash,omitempty"`
}

func splitSections(out string) map[string][]string {
	sections := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "@@") && sections[line] == nil && (line == "@@CRON" || line == "@@CRONSVC" || line == "@@CLOCK" || line == "@@RCLOCAL" || line == "@@SCRIPTS") {
			cur = line
			sections[cur] = []string{}
			continue
		}
		if cur != "" {
			sections[cur] = append(sections[cur], line)
		}
	}
	return sections
}

func parseTasksRead(out string) (tasksSnapshot, bool) {
	s := splitSections(out)
	snap := tasksSnapshot{Cron: []cronEntry{}, Scripts: []string{}}
	crontab, ok := s["@@CRON"]
	if !ok {
		return snap, false
	}
	// the command prints one extra newline after the file, so the last empty element is not text
	if n := len(crontab); n > 0 && crontab[n-1] == "" {
		crontab = crontab[:n-1]
	}
	snap.CronRaw = normalizeText(strings.Join(crontab, "\n"))
	snap.CronHash = hashText(snap.CronRaw)
	snap.Cron = parseCrontab(snap.CronRaw)
	if svc := s["@@CRONSVC"]; len(svc) > 0 && strings.TrimSpace(svc[0]) != "missing" {
		snap.Service.Present = true
		snap.Service.Enabled = strings.TrimSpace(svc[0]) == "enabled"
		snap.Service.Running = len(svc) > 1 && strings.TrimSpace(svc[1]) == "running"
	}
	if c := s["@@CLOCK"]; len(c) > 0 {
		snap.Service.Clock = strings.TrimSpace(c[0])
	}
	if rc := s["@@RCLOCAL"]; len(rc) >= 2 && strings.TrimSpace(rc[0]) != "missing" {
		snap.Startup.Exists = true
		snap.Startup.Size, _ = strconv.Atoi(strings.TrimSpace(rc[0]))
		snap.Startup.Hash = strings.TrimSpace(rc[1])
	}
	seen := map[string]bool{}
	for _, p := range s["@@SCRIPTS"] {
		p = strings.TrimSpace(p)
		if scriptPathAllowed(p) && !seen[p] && len(snap.Scripts) < maxTaskScripts {
			seen[p] = true
			snap.Scripts = append(snap.Scripts, p)
		}
	}
	sort.Strings(snap.Scripts)
	return snap, true
}

func tasksRecords(s tasksSnapshot) []deviceRecord {
	recs := []deviceRecord{
		{Category: "device", Entity: entityCronService, Key: "cron", Fields: map[string]string{
			"present": strconv.FormatBool(s.Service.Present), "enabled": strconv.FormatBool(s.Service.Enabled),
			"running": strconv.FormatBool(s.Service.Running), "clock": s.Service.Clock}},
		{Category: "device", Entity: entityStartupScript, Key: "rc.local", Fields: map[string]string{
			"exists": strconv.FormatBool(s.Startup.Exists), "size": strconv.Itoa(s.Startup.Size), "hash": s.Startup.Hash}},
	}
	for i, j := range s.Cron {
		// commands can carry a token or password; the stored copy is masked, the live read is not
		recs = append(recs, deviceRecord{Category: "device", Entity: entityCronJob, Key: fmt.Sprintf("%03d", i), Fields: map[string]string{
			"id": j.ID, "schedule": j.Schedule, "command": scrubStatusText(j.Command), "label": j.Label, "kind": j.Kind,
			"name": j.Name, "action": j.Action, "path": j.Path, "managed_by": j.ManagedBy}})
	}
	for _, p := range s.Scripts {
		recs = append(recs, deviceRecord{Category: "device", Entity: entityTaskScript, Key: p, Fields: map[string]string{"path": p}})
	}
	return recs
}

func (a *app) ingestTasks(ctx context.Context, deviceID string, s tasksSnapshot) error {
	return a.ingestRecords(ctx, ingestSourceManual, deviceID, recordWrite{
		Records: tasksRecords(s),
		Replace: func(c, e string) bool {
			return c == "device" && (e == entityCronJob || e == entityCronService || e == entityStartupScript || e == entityTaskScript)
		},
	})
}

func (a *app) loadTasksSnapshot(ctx context.Context, deviceID string) (tasksSnapshot, error) {
	snap := tasksSnapshot{Cron: []cronEntry{}, Scripts: []string{}}
	rows, err := a.db.Query(ctx, `SELECT entity,key,fields,last_seen FROM device_records
		WHERE device_id=$1 AND category='device' AND entity IN ($2,$3,$4,$5) ORDER BY entity,key`,
		deviceID, entityCronJob, entityCronService, entityStartupScript, entityTaskScript)
	if err != nil {
		return snap, err
	}
	defer rows.Close()
	for rows.Next() {
		var entity, key string
		var f map[string]string
		var seen time.Time
		if err := rows.Scan(&entity, &key, &f, &seen); err != nil {
			return snap, err
		}
		if seen.After(snap.ReadAt) {
			snap.ReadAt = seen
		}
		switch entity {
		case entityCronJob:
			snap.Cron = append(snap.Cron, cronEntry{ID: f["id"], Schedule: f["schedule"], Command: f["command"], Label: f["label"],
				Kind: f["kind"], Name: f["name"], Action: f["action"], Path: f["path"], ManagedBy: f["managed_by"]})
		case entityCronService:
			snap.Service = cronService{Present: f["present"] == "true", Enabled: f["enabled"] == "true", Running: f["running"] == "true", Clock: f["clock"]}
		case entityStartupScript:
			snap.Startup.Exists = f["exists"] == "true"
			snap.Startup.Size, _ = strconv.Atoi(f["size"])
			snap.Startup.Hash = f["hash"]
		case entityTaskScript:
			snap.Scripts = append(snap.Scripts, key)
		}
	}
	return snap, rows.Err()
}

// ---- handlers -------------------------------------------------------------------------------

// getDeviceTasks serves GET /api/devices/{id}/tasks: the stored summary, no device call.
func (a *app) getDeviceTasks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "read_device_tasks") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	snap, err := a.loadTasksSnapshot(r.Context(), deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load scheduled tasks")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

// readDeviceTasks serves POST /api/devices/{id}/tasks/read: a user-started read that refreshes
// the stored summary and returns the live crontab for the editor.
func (a *app) readDeviceTasks(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "change_device_tasks") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(r.Context(), target, tasksTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	snap, ok := a.readTasksLive(r.Context(), session, deviceID)
	if !ok {
		writeError(w, http.StatusBadGateway, "could not read scheduled tasks from the device")
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (a *app) readTasksLive(ctx context.Context, session *deviceSession, deviceID string) (tasksSnapshot, bool) {
	res := session.run(tasksReadOperation)
	if res.Status != "ok" {
		return tasksSnapshot{}, false
	}
	snap, ok := parseTasksRead(res.Output)
	if !ok {
		return snap, false
	}
	snap.ReadAt = time.Now().UTC()
	_ = a.ingestTasks(ctx, deviceID, snap)
	return snap, true
}

// beginTaskWrite is the shared start of a task write: permission, rate limit, device,
// busy check and the audit row. It returns a session, or writes the error and returns nil.
func (a *app) beginTaskWrite(w http.ResponseWriter, r *http.Request, deviceID, action, label string) (*deviceSession, *authUser, func()) {
	user := r.Context().Value(userContextKey).(authUser)
	if allowed, retryAfter := toolRuns.allow(user.ID, time.Now()); !allowed {
		secs := int(retryAfter.Seconds() + 0.5)
		if secs < 1 {
			secs = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeError(w, http.StatusTooManyRequests, "too many actions; wait a moment and try again")
		return nil, nil, nil
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return nil, nil, nil
	}
	releaseOp, busy, err := claimDirectOp(r.Context(), a.db, deviceID, "task_"+action)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check the device")
		return nil, nil, nil
	}
	if busy != "" {
		writeError(w, http.StatusConflict, "the device is busy ("+busy+"); try again when that finishes")
		return nil, nil, nil
	}
	if !a.recordToolRun(r.Context(), user.ID, deviceID, action, label, "started", "") {
		releaseOp()
		writeError(w, http.StatusInternalServerError, "could not record the action in the audit log; nothing was run")
		return nil, nil, nil
	}
	session, err := openDeviceSession(r.Context(), target, tasksTimeout)
	if err != nil {
		releaseOp()
		status, msg := targetError(err)
		writeError(w, status, msg)
		return nil, nil, nil
	}
	return session, &user, releaseOp
}

func (a *app) finishTaskWrite(ctx context.Context, user *authUser, deviceID, action, label, outcome, reason string) {
	_ = a.recordToolRun(ctx, user.ID, deviceID, action, label, outcome, reason)
}

type cronChangeInput struct {
	Op          string `json:"op"` // add, update, delete, raw
	ID          string `json:"id"`
	Schedule    string `json:"schedule"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Action      string `json:"action"`
	Path        string `json:"path"`
	Command     string `json:"command"`
	Label       string `json:"label"`
	Raw         string `json:"raw"`
	ExpectHash  string `json:"expect_hash"`
	ConfirmName string `json:"confirm_name"`
	AckRisks    bool   `json:"ack_risks"`
}

// taskLabel names a change for the Activity page. It never carries a custom command or raw
// text, which can hold a secret.
func taskLabel(in cronChangeInput) string {
	switch in.Op {
	case "raw":
		return "edited the scheduled task list as text"
	case "delete":
		return "removed a scheduled task"
	}
	what := map[string]string{"service": in.Action + " " + in.Name, "script": "run " + in.Path, "reboot": "restart the device", "custom": "a custom command"}[in.Kind]
	verb := map[string]string{"add": "added", "update": "changed"}[in.Op]
	return verb + " scheduled task: " + what + " (" + strings.Join(strings.Fields(in.Schedule), " ") + ")"
}

// changeDeviceCron serves POST /api/devices/{id}/tasks/cron. Admin only.
func (a *app) changeDeviceCron(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "change_device_tasks") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	var in cronChangeInput
	if err := decodeJSONBody(w, r, 2*maxCronBytes, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	needName := in.Op == "raw" || in.Kind == "custom"
	var command string
	var risks []string
	switch in.Op {
	case "add", "update":
		if msg := validCronSchedule(in.Schedule); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		cmd, msg := cronSpec{Kind: in.Kind, Name: in.Name, Action: in.Action, Path: in.Path, Command: in.Command}.build()
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		if in.Kind == "service" {
			if msg := a.serviceDeviceRefusal(r.Context(), deviceID, in.Name, in.Action); msg != "" {
				writeError(w, http.StatusConflict, msg)
				return
			}
		}
		command = cmd
		if in.Kind == "custom" {
			risks = startupRisks(cmd, false)
		}
	case "delete":
		if in.ID == "" {
			writeError(w, http.StatusBadRequest, "choose a task")
			return
		}
	case "raw":
		in.Raw = normalizeText(in.Raw)
		if msg := validEditableText(in.Raw, maxCronBytes); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		for _, line := range strings.Split(in.Raw, "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") || cronEnvPattern.MatchString(t) {
				continue
			}
			f := cronLinePattern.FindStringSubmatch(line)
			if f == nil || validCronSchedule(strings.Join(f[1:6], " ")) != "" {
				writeError(w, http.StatusBadRequest, "a line is not a valid task: "+scrubStatusText(truncate(t, 60)))
				return
			}
		}
		if in.ExpectHash == "" {
			writeError(w, http.StatusBadRequest, "read the device first")
			return
		}
		risks = startupRisks(in.Raw, false)
	default:
		writeError(w, http.StatusBadRequest, "unknown change")
		return
	}
	label := cleanTaskLabel(in.Label)
	// Typed name and risk acknowledgement are checked before anything touches the device.
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if needName && strings.TrimSpace(in.ConfirmName) != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm")
		return
	}
	if len(risks) > 0 && !in.AckRisks {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": riskMessage("This can lock you out of the device.", risks), "risks": risks})
		return
	}
	act := "tasks"
	desc := taskLabel(in)
	session, u, releaseOp := a.beginTaskWrite(w, r, deviceID, act, desc)
	if session == nil {
		return
	}
	defer releaseOp()
	defer session.Close()
	fail := func(status int, msg, reason string) {
		a.finishTaskWrite(r.Context(), u, deviceID, act, desc, "failed", reason)
		writeError(w, status, msg)
	}
	if in.Kind == "script" || (in.Kind == "service" && (in.Op == "add" || in.Op == "update")) {
		p := in.Path
		if in.Kind == "service" {
			p = "/etc/init.d/" + in.Name
		}
		if res := session.runReadInput(tasksCheckOperation, map[string]string{"path": p}); res.Status != "ok" || res.Output != "ok" {
			fail(http.StatusBadRequest, "that "+in.Kind+" is not on the device or cannot be run", "target missing")
			return
		}
	}
	rawOut, res := session.executeRaw(cronReadOperation, nil)
	if res.Status != "ok" {
		fail(http.StatusBadGateway, "could not read the device", res.Error)
		return
	}
	current := normalizeText(string(rawOut))
	var next string
	if in.Op == "raw" {
		if hashText(current) != in.ExpectHash {
			fail(http.StatusConflict, "the task list changed on the device; read it again before editing", "changed")
			return
		}
		next = in.Raw
	} else {
		var msg string
		next, msg = applyCronChange(current, in.Op, in.ID, in.Schedule, command, label)
		if msg != "" {
			fail(http.StatusConflict, msg, "stale")
			return
		}
	}
	// A failed write leaves the file as it was (the move is the last step), so only a bad
	// read-back restores the backup.
	if res := session.runWriteRaw(cronWriteOperation, []byte(next)); res.Status != "ok" {
		fail(http.StatusBadGateway, "the device could not save the change; nothing was changed", res.Error)
		return
	}
	back, res := session.executeRaw(cronReadOperation, nil)
	if res.Status != "ok" || normalizeText(string(back)) != next {
		_ = session.runWriteFixed(cronRestoreOperation)
		fail(http.StatusBadGateway, "the device did not keep the change; the old list was put back", "readback")
		return
	}
	a.finishTaskWrite(r.Context(), u, deviceID, act, desc, "success", "")
	snap, _ := a.readTasksLive(r.Context(), session, deviceID)
	writeJSON(w, http.StatusOK, snap)
}

type startupInput struct {
	Content     string `json:"content"`
	ExpectHash  string `json:"expect_hash"`
	ConfirmName string `json:"confirm_name"`
	AckRisks    bool   `json:"ack_risks"`
}

// readStartupScript serves POST /api/devices/{id}/tasks/startup/read: the text of rc.local for
// the editor. Admin only, never stored.
func (a *app) readStartupScript(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "change_device_tasks") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	session, err := openDeviceSession(r.Context(), target, tasksTimeout)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	defer session.Close()
	raw, res := session.executeRaw(rcLocalReadOperation, nil)
	if res.Status != "ok" {
		writeError(w, http.StatusBadGateway, "could not read the startup script from the device")
		return
	}
	first, rest, _ := strings.Cut(string(raw), "\n")
	exists := strings.TrimSpace(first) == "exists"
	if len(rest) > maxRCLocalBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "the startup script is larger than 16 KB; edit it on the device")
		return
	}
	if !exists {
		rest = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{"exists": exists, "content": rest, "hash": hashText(rest)})
}

// changeStartupScript serves POST /api/devices/{id}/tasks/startup. Admin only; the device name
// is typed and the old text is compared by hash.
func (a *app) changeStartupScript(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "change_device_tasks") {
		return
	}
	deviceID, ok := pathDeviceID(w, r)
	if !ok {
		return
	}
	var in startupInput
	if err := decodeJSONBody(w, r, 2*maxRCLocalBytes, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	in.Content = normalizeText(in.Content)
	if msg := validEditableText(in.Content, maxRCLocalBytes); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if in.ExpectHash == "" {
		writeError(w, http.StatusBadRequest, "read the device first")
		return
	}
	target, err := a.loadDeviceTarget(r.Context(), deviceID)
	if err != nil {
		status, msg := targetError(err)
		writeError(w, status, msg)
		return
	}
	if strings.TrimSpace(in.ConfirmName) != target.Name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm")
		return
	}
	if risks := startupRisks(in.Content, true); len(risks) > 0 && !in.AckRisks {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": riskMessage("This can stop the device starting or lock you out.", risks), "risks": risks})
		return
	}
	act, desc := "startup", "edited the startup script (rc.local), "+strconv.Itoa(len(strings.Split(strings.TrimRight(in.Content, "\n"), "\n")))+" lines"
	session, u, releaseOp := a.beginTaskWrite(w, r, deviceID, act, desc)
	if session == nil {
		return
	}
	defer releaseOp()
	defer session.Close()
	fail := func(status int, msg, reason string) {
		a.finishTaskWrite(r.Context(), u, deviceID, act, desc, "failed", reason)
		writeError(w, status, msg)
	}
	raw, res := session.executeRaw(rcLocalReadOperation, nil)
	if res.Status != "ok" {
		fail(http.StatusBadGateway, "could not read the device", res.Error)
		return
	}
	first, current, _ := strings.Cut(string(raw), "\n")
	if strings.TrimSpace(first) != "exists" {
		current = ""
	}
	if hashText(current) != in.ExpectHash {
		fail(http.StatusConflict, "the startup script changed on the device; read it again before editing", "changed")
		return
	}
	res = session.runWriteRaw(rcLocalWriteOperation, []byte(in.Content))
	if res.Status != "ok" {
		fail(http.StatusBadGateway, "the device could not save the script; nothing was changed", res.Error)
		return
	}
	if res.Output != "ok" {
		msg := strings.TrimPrefix(res.Output, "syntax: ")
		fail(http.StatusBadRequest, "the device's shell rejected the script, so it was not saved: "+scrubStatusText(truncate(msg, 200)), "syntax")
		return
	}
	back, res := session.executeRaw(rcLocalReadOperation, nil)
	_, now, _ := strings.Cut(string(back), "\n")
	if res.Status != "ok" || now != in.Content {
		_ = session.runWriteFixed(rcLocalRestoreOperation)
		fail(http.StatusBadGateway, "the device did not keep the change; the old script was put back", "readback")
		return
	}
	a.finishTaskWrite(r.Context(), u, deviceID, act, desc, "success", "")
	snap, _ := a.readTasksLive(r.Context(), session, deviceID)
	snap.CronRaw = ""
	writeJSON(w, http.StatusOK, map[string]any{"hash": hashText(in.Content), "tasks": snap})
}
