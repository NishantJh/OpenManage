package main

import (
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
	"github.com/jackc/pgx/v5"
)

var hostnamePattern = settingscatalog.HostnamePattern

// Shared rpcd / UCI staged-write primitives and config_changes record helpers. All single
// and multi-setting device edits run through the batch engine (config_change_batch.go) or
// typed workflows (dhcp_reservation_changes.go, secret_change.go) on top of staged_apply.go.
//
// Values travel to the device as JSON on stdin, never inside command text.

const (
	changePreviewTTL = 10 * time.Minute
	changeBodyLimit  = 4 * 1024
	// changeRollbackSeconds is how long rpcd waits for confirm before reverting. It
	// is longer than an API request, so a request that dies mid-apply still reverts.
	changeRollbackSeconds = 60
	// dfsRollbackSeconds is the window for a radio-only DFS channel change: the radio is
	// off for the channel availability check (about a minute) before it can be confirmed.
	// One place only; the lab measures the real wait and this value is tuned there.
	dfsRollbackSeconds = 180
	// staleApplyAfter marks an "applying" row as interrupted (the server restarted mid
	// apply); by then rpcd has rolled the device back on its own.
	staleApplyAfter   = 5 * time.Minute
	changeStepTimeout = 10 * time.Second
)

func ubusWriteOperation(name, label, command string) operation {
	return operation{
		Name: name, Label: label, Class: operationWrite, Roles: rolesAdmin,
		Timeout: changeStepTimeout, OutputLimit: healthOutputLimit, Audit: auditTransactional,
		command: command,
	}
}

// The change steps. Each reads its parameters as one JSON line from stdin.
var (
	opSessionCreate = ubusWriteOperation("rpcd_session_create", "Open rpcd session",
		`read -r p && ubus call session create "$p"`)
	opSessionGrant = ubusWriteOperation("rpcd_session_grant", "Grant UCI access",
		`read -r p && ubus call session grant "$p"`)
	opUCISet = ubusWriteOperation("uci_set", "Stage change",
		`read -r p && ubus call uci set "$p"`)
	opUCIApply = ubusWriteOperation("uci_apply", "Apply with rollback",
		`read -r p && ubus call uci apply "$p"`)
	opUCIConfirm = ubusWriteOperation("uci_confirm", "Confirm",
		`read -r p && ubus call uci confirm "$p"`)
	opUCIRollback = ubusWriteOperation("uci_rollback", "Roll back",
		`read -r p && ubus call uci rollback "$p"`)
	opSessionDestroy = ubusWriteOperation("rpcd_session_destroy", "Close rpcd session",
		`read -r p && ubus call session destroy "$p"`)
	// opUCIGet reads one UCI value/section, taking its parameters as JSON on stdin.
	opUCIGet = ubusWriteOperation("uci_get", "Read value", `read -r p && ubus call uci get "$p"`)
	// The DHCP reservation and settings workflows (dhcp_reservations.go, settings_section_ops.go)
	// add, delete and reorder sections, and read scoped sections/hosts. Parameters come via stdin only.
	opUCIAdd    = ubusWriteOperation("uci_add", "Stage new section", `read -r p && ubus call uci add "$p"`)
	opUCIDelete = ubusWriteOperation("uci_delete", "Stage section removal", `read -r p && ubus call uci delete "$p"`)
	// opUCIRevert drops the changes a failed staging left in the config's delta file, so a later
	// change does not see a half-staged state (a section that "is not found" because an earlier
	// failed run staged its removal).
	opUCIRevert    = ubusWriteOperation("uci_revert", "Discard staged changes", `read -r p && ubus call uci revert "$p"`)
	opUCIOrder     = ubusWriteOperation("uci_order", "Reorder UCI sections", `read -r p && ubus call uci order "$p"`)
	opUCIGetConfig = func() operation {
		op := ubusWriteOperation("uci_get_config", "Read UCI package sections", `read -r p && ubus call uci get "$p"`)
		op.OutputLimit = dhcpHostsOutputLimit
		return op
	}()
	// opUCIEnsureConfig creates an empty /etc/config/<package> when it is missing, so the first
	// section of a package the device has never used (fstab without block-mount) can be added.
	// opUCIConfigExists tells a missing package file from a failed read. Both read the name from
	// the JSON line and accept only lower-case letters, digits, _ and -. Not in changeOperations:
	// they are not ubus calls.
	opUCIEnsureConfig = ubusWriteOperation("uci_ensure_config", "Create empty UCI package",
		`read -r p && c=$(printf '%s' "$p" | sed -n 's/.*"config":"\([a-z0-9_-]\{1,32\}\)".*/\1/p') && [ -n "$c" ] && { [ -e "/etc/config/$c" ] || : > "/etc/config/$c"; }`)
	opUCIConfigExists = readOperation("uci_config_exists", "Check UCI package file",
		`read -r p && c=$(printf '%s' "$p" | sed -n 's/.*"config":"\([a-z0-9_-]\{1,32\}\)".*/\1/p') && [ -n "$c" ] && { [ -e "/etc/config/$c" ] && echo present || echo missing; }`)
	opUCIGetInterfaces = func() operation {
		op := ubusWriteOperation("uci_get_interfaces", "Read network interfaces", `read -r p && ubus call uci get "$p"`)
		op.OutputLimit = dhcpHostsOutputLimit
		return op
	}()
	opUCIGetHosts = func() operation {
		op := ubusWriteOperation("uci_get_hosts", "Read DHCP reservations", `read -r p && ubus call uci get "$p"`)
		op.OutputLimit = dhcpHostsOutputLimit
		return op
	}()
)

// changeOperations lists every operation the workflow can run, for role checks.
var changeOperations = []operation{opSessionCreate, opSessionGrant, opUCISet, opUCIApply, opUCIConfirm, opUCIRollback, opSessionDestroy, opUCIGet, opUCIAdd, opUCIDelete, opUCIRevert, opUCIOrder, opUCIGetConfig, opUCIGetHosts, opUCIGetInterfaces}

type configChangeRecord struct {
	ID         int64      `json:"id"`
	DeviceID   string     `json:"device_id"`
	Setting    string     `json:"setting"`
	Label      string     `json:"label"`
	OldValue   string     `json:"old_value"`
	NewValue   string     `json:"new_value"`
	Status     string     `json:"status"`
	Detail     string     `json:"detail"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

const configChangeColumns = `id, device_id::text, setting, old_value, new_value, status, detail, created_at, finished_at`

func scanConfigChange(row pgx.Row, c *configChangeRecord) error {
	err := row.Scan(&c.ID, &c.DeviceID, &c.Setting, &c.OldValue, &c.NewValue, &c.Status, &c.Detail, &c.CreatedAt, &c.FinishedAt)
	if err == nil {
		c.Label = configChangeLabel(c.Setting)
		c.ExpiresAt = c.CreatedAt.Add(changePreviewTTL)
	}
	return err
}

// configChangeLabel is the plain name the history shows for a change row.
func configChangeLabel(setting string) string {
	switch setting {
	case configBatchSetting:
		return "Settings batch"
	case configNightBatchSetting:
		return "Smart queue test"
	case dhcpReservationSetting:
		return "DHCP reservation"
	default:
		return setting
	}
}
