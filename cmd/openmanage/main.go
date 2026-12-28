package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// loginFailureSleep is the delay after a failed login attempt. Injectable for tests.
var loginFailureSleep = 300 * time.Millisecond

//go:embed all:web/dist
var webFS embed.FS

type app struct {
	// longRoute, when set, hears the time limit of every slow route (tests only).
	longRoute    func(pattern string, timeout time.Duration)
	db           *pgxpool.Pool
	secureCookie bool
	// keyErr is set at startup when the configured encryption key cannot open a sealed row.
	// The health endpoint reports degraded so a wrong key is not mistaken for a healthy app.
	keyErr error
	// installStep runs one recorded package install; tests replace it. Nil means the real one.
	installStep func(id int64)
	// snapshotRetry holds back scheduled snapshots of devices that just failed.
	snapshotRetry retryTracker
	// backupRetry does the same for scheduled configuration backups.
	backupRetry retryTracker
	// clientPolls remembers when each AP was last asked for its Wi-Fi clients.
	clientPolls pollTracker
	// steerSlow spaces out the 5 GHz steering reads of slow or offline APs.
	steerSlow steerBackoff
	// calRead reads one access point for a calibration capture; tests replace it. Nil means SSH.
	calRead func(ctx context.Context, deviceID string) (string, error)
	// usagePolls remembers when each device's interface counters were last read.
	usagePolls pollTracker
	// usageOffload holds each device's flow offload flags (in memory only).
	usageOffload usageOffloadCache
	// usageNlbw remembers which routers have nlbwmon (memory only).
	usageNlbw usageNlbwCache
	// flowsCache holds the last live-connections answer for ten seconds (B3a, memory only).
	flowsCache  usageFlowsCache
	siteCollect siteCollector
	siteNames   siteNamesStatus
	// usageFlowsRead replaces the router read in tests; nil means a real SSH session.
	usageFlowsRead func(ctx context.Context, deviceID string) (string, string)
	// geoBlockOpenSession replaces the router session opener in tests; nil means a real SSH session.
	geoBlockOpenSession func(ctx context.Context, deviceID string) (*deviceSession, error)
	// routerProbe replaces the read-only router fingerprint in tests; nil means the real one.
	routerProbe func(ctx context.Context, address string) routerProbeResult
	// leaseNames holds DHCP hostnames per device so any router's leases can name a client.
	leaseNames leaseCache
	// wifiLabels names each AP's wireless interfaces from its last client poll.
	wifiLabels ifaceLabels
	// clientIPs holds MAC -> IP from each device's leases and neighbour table, so a client on
	// an AP can be looked up in DNS even though that AP never saw its address.
	clientIPs leaseCache
	// ipamObs holds each device's latest lease and neighbour observations for the address
	// list. In memory only: empty after a restart until the next client poll.
	ipamObs ipamObservations
	// attention caches the computed attention feed for 30 seconds. Dismissals are per user
	// and applied after this cache.
	attention attentionCache
	// netState caches the unified network snapshot for a few seconds so pages mounting at the
	// same time share one build (Section 18).
	netState networkStateCache
	// stateCache holds each device's parsed stored configuration (devicestate.go).
	stateCache stateCache
	// rdns names clients by reverse DNS of their IP when no DHCP host reports them.
	rdns reverseDNS
	// reservationDeps replaces the device-side effects of a reservation or pool change; tests
	// set it. Nil means a real SSH session and real snapshots.
	reservationDeps func(ctx context.Context, deviceID string) reservationDeps
	// autoRuns keeps one automatic-rule evaluation per router in flight (phase I3b).
	autoRuns autoRunTracker
	// autoNotes holds the rule's latest plain-words status per router (ipam_auto_status.go).
	autoNotes autoNoteStore
	// staleRuns does the same for the stale-reservation rule.
	staleRuns autoRunTracker
	// planAutoRuns keeps one address-plan Auto evaluation per router in flight (phase I5).
	planAutoRuns autoRunTracker
	// guestPassLocks serialises guest key file changes per device (phase E3c).
	guestPassLocks keyedMutex
	// guestKeyUndecryptable remembers keys already logged as unreadable (log once per key).
	guestKeyUndecryptable sync.Map
	// guestExpiryBackoff holds per-device failed-expiry state (one retry, then stop).
	guestExpiryBackoff sync.Map
	// vlanPathLocks serialises tagged-path tests per router (V3).
	vlanPathLocks keyedMutex
	// vlanApplyLocks serialises router applies and undos per router (V4).
	vlanApplyLocks keyedMutex
	// vlanAPApplyLocks serialises access-point applies and undos (V5).
	vlanAPApplyLocks keyedMutex
	// offloadLocks serialises faster-routing offload changes per device (NO3).
	offloadLocks keyedMutex
	// triageRuns keeps runbook progress in memory only (S7c); a run expires after ten minutes.
	triageRuns triageRegistry
	// triageLocks allows one runbook per device at a time.
	triageLocks keyedMutex
	// triageReach reaches a device from the server; tests replace it. Nil means a real TCP dial.
	triageReach func(ctx context.Context, address string) error
	// vlanPathDeps replaces the device-side tagged-path test; tests set it.
	vlanPathDeps func(ctx context.Context, plan vlanPathPlan, userID string) (status, detail, cleanup string)
	// guestPassDeps replaces the device-side effects of a guest pass change; tests set it.
	guestPassDeps func(ctx context.Context, deviceID string) (pskDeps, string)
	// guestNetworkDeps replaces the device-side effects of a shared guest network run; tests set it.
	repair           repairTries
	repairPollEvery  time.Duration
	guestNetworkDeps func(ctx context.Context, deviceID string) guestNetworkDeps
	// digestSend replaces alert delivery in tests; nil means sendAlert.
	digestTries digestAttempts
	digestSend  func(ctx context.Context, destinationID, title, text string) error
	// guestBot owns the inbound /guestqr bot pollers (E3d); nil disables the supervisor.
	guestBot *guestBotManager
	// mqtt sends room counts to Home Assistant; tests replace it. Nil means the real client.
	mqtt mqttPublisher
	// ha remembers what was last published to Home Assistant, in memory only.
	ha homeAssistantState
	// haAPI reads Home Assistant areas and devices (R7); tests replace it. Nil means the real client.
	haAPI haRegistryFetcher
	// haState remembers when the registries were last read, in memory only.
	haState haAPIState
	// radius is nil while Wi-Fi sign-in is off (radius_switch.go).
	radius    atomic.Pointer[radiusServer]
	radiusCtl radiusControl
	// probeDeps replaces the device-side port probe; tests set it.
	probeDeps *portProbeDeps
	// probeMu and probeLast keep the port probe to one run per five minutes.
	probeMu   sync.Mutex
	probeLast time.Time
	// firstContactScans holds async AE2 discovery progress and tried-host sets per run.
	firstContactScans firstContactScanManager
	// firstContactDeps replaces DB/network hooks in non-DB tests; nil in production.
	firstContactDeps *firstContactDeps
	// followMu and followInFlight enforce at most one background AE3 re-find per device.
	followMu       sync.Mutex
	followInFlight map[string]bool
	followWG       sync.WaitGroup
	applyWG        sync.WaitGroup // detached DFS-window config applies
	bgWG           sync.WaitGroup // background maintenance/bot loops
}

type contextKey string

const (
	userContextKey      contextKey = "openmanage-user"
	tokenAuthContextKey contextKey = "openmanage-token-auth"
)

type authUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type device struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Address    string    `json:"address"`
	Model      string    `json:"model"`
	Firmware   string    `json:"firmware"`
	Status     string    `json:"status"`
	LastSeenAt time.Time `json:"last_seen_at"`
	CreatedAt  time.Time `json:"created_at"`
	// Enrollable reports whether the address meets enrollment rules (a private IP literal).
	Enrollable bool `json:"enrollable"`
	// ConfigDrift is true while the device has configuration drift nobody has acknowledged.
	ConfigDrift bool `json:"config_drift"`
	// Role says what the device is for ("access_point" or "router", a router also being the
	// gateway) and DHCPHost marks the device whose lease file names Wi-Fi clients.
	Role     string `json:"role"`
	DHCPHost bool   `json:"dhcp_host"`
	// HasKey is true once OpenManage holds an SSH credential for the device.
	HasKey bool `json:"has_key"`
	// WifiAbsent is true when an administrator acknowledged that the device has no Wi-Fi radios.
	WifiAbsent bool `json:"wifi_absent"`
	// TemperatureC and TemperatureLimitC come from the stored health detail; only the device
	// list sets them (see addStoredTemperatures).
	TemperatureC      *float64 `json:"temperature_c,omitempty"`
	TemperatureLimitC *float64 `json:"temperature_limit_c,omitempty"`
}

const deviceColumns = `id::text,name,address,model,firmware,status,last_seen_at,created_at,
	EXISTS (SELECT 1 FROM config_snapshots cs WHERE cs.device_id=devices.id AND cs.drift AND cs.acknowledged_at IS NULL),
	role,dhcp_host,
	EXISTS (SELECT 1 FROM device_credentials dc WHERE dc.device_id=devices.id),wifi_absent`

type auditEvent struct {
	ID           int64           `json:"id"`
	Username     string          `json:"username"`
	Action       string          `json:"action"`
	ResourceType string          `json:"resource_type"`
	ResourceID   string          `json:"resource_id"`
	Details      json.RawMessage `json:"details"`
	CreatedAt    time.Time       `json:"created_at"`
}

// migrationLockKey is the advisory lock that serialises migrations between app instances.
const migrationLockKey int64 = 0x4f4d4d4947 // "OMMIG"

// applyMigrations applies each embedded migration once, in name order, and records it in
// schema_migrations. A database that predates the table (every file has been re-run on
// every start until now) gets one more full run, which is safe because those files are
// re-runnable, and is then recorded. Startup fails if the database lists a migration this
// binary does not have (an older app against a newer schema).
func applyMigrations(ctx context.Context, db *pgxpool.Pool) error {
	files, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)
	conn, err := db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return fmt.Errorf("migration lock: %w", err)
	}
	defer func() { _, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockKey) }()
	if _, err = conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`); err != nil {
		return fmt.Errorf("migration table: %w", err)
	}
	rows, err := conn.Query(ctx, "SELECT name FROM schema_migrations")
	if err != nil {
		return err
	}
	applied := map[string]bool{}
	for rows.Next() {
		var n string
		if err = rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		applied[n] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, f := range files {
		known[strings.TrimPrefix(f, "migrations/")] = true
	}
	for n := range applied {
		if !known[n] {
			return fmt.Errorf("the database was migrated by a newer OpenManage (%s is unknown to this version); start the newer image or restore a database backup", n)
		}
	}
	for _, f := range files {
		name := strings.TrimPrefix(f, "migrations/")
		if applied[name] {
			continue
		}
		sql, err := migrationFS.ReadFile(f)
		if err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, string(sql)); err == nil {
			_, err = tx.Exec(ctx, "INSERT INTO schema_migrations(name) VALUES($1)", name)
		}
		if err == nil {
			err = tx.Commit(ctx)
		} else {
			_ = tx.Rollback(ctx)
		}
		if err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

// registerRoutes lists every API route once. main passes the real mux; tests pass a recorder
// to check each write route refuses a read-only user (security review C1).
func registerRoutes(a *app, register func(pattern string, h func(http.ResponseWriter, *http.Request))) {
	handle := func(pattern string, h func(http.ResponseWriter, *http.Request)) {
		register(pattern, withDeadline(apiRequestTimeout, h))
	}
	// handleLong is the only way a route may outlast apiRequestTimeout. It sets the request
	// context deadline and the response write deadline together, so neither half can be forgotten.
	handleLong := func(pattern string, timeout time.Duration, h func(http.ResponseWriter, *http.Request)) {
		if a.longRoute != nil {
			a.longRoute(pattern, timeout)
		}
		register(pattern, withDeadline(timeout, h))
	}
	handle("GET /api/healthz", a.health)
	handle("GET /api/long-jobs", a.getLongJob)
	handle("GET /api/update", a.getUpdate)
	handleLong("POST /api/update/prepare", updateFetchTO, a.prepareUpdate)
	handleLong("GET /api/update/installer", updateFetchTO, a.downloadUpdate)
	handle("POST /api/auth/login", a.login)
	handle("GET /api/setup/status", a.setupStatus)
	handle("POST /api/setup", a.setupFirstRun)
	handle("GET /api/auth/me", a.me)
	handle("POST /api/auth/logout", a.logout)
	handle("GET /api/auth/totp", a.totpStatus)
	handle("POST /api/auth/totp/setup", a.startTOTP)
	handle("POST /api/auth/totp/enable", a.enableTOTP)
	handle("POST /api/auth/totp/disable", a.disableTOTP)
	handle("GET /api/api-tokens", a.listAPITokens)
	handle("POST /api/api-tokens", a.createAPIToken)
	handle("DELETE /api/api-tokens/{id}", a.revokeAPIToken)
	handle("GET /api/preferences/ui", a.getUIPrefs)
	handle("PUT /api/preferences/ui", a.putUIPrefs)
	handle("GET /api/audit", a.listAudit)
	handle("GET /api/devices", a.listDevices)
	handle("POST /api/devices", a.createDevice)
	handle("GET /api/devices/{id}", a.getDevice)
	handle("DELETE /api/devices/{id}", a.deleteDevice)
	handle("PATCH /api/devices/{id}", a.updateDeviceRole)
	handle("PUT /api/devices/{id}/wifi-absent", a.setWifiAbsent)
	handle("GET /api/devices/{id}/wiring", a.getDeviceWiring)
	handle("PUT /api/devices/{id}/wiring", a.putDeviceWiring)
	handle("PATCH /api/devices/{id}/wiring/ports", a.patchDevicePortLabel)
	handle("POST /api/devices/{id}/enroll", a.enrollDevice)
	handle("POST /api/devices/{id}/host-key", a.checkDeviceHostKey)
	handle("POST /api/devices/{id}/host-key/accept", a.acceptDeviceHostKey)
	handle("POST /api/device-bootstrap/probe", a.bootstrapProbe)
	handle("POST /api/device-bootstrap", a.bootstrapDevice)
	handleLong("POST /api/devices/{id}/health-check", healthCheckTimeout+healthListenLimit+20*time.Second, a.runDeviceHealthCheck)
	handleLong("POST /api/devices/{id}/network-check", netCheckTimeout+5*time.Second, a.runDeviceNetworkCheck)
	handle("GET /api/devices/{id}/network-check", a.getDeviceNetworkCheck)
	handle("GET /api/devices/{id}/activity", a.deviceActivity)
	handle("GET /api/maintenance-ops", a.listMaintenanceOps)
	handle("GET /api/devices/{id}/maintenance-ops", a.listDeviceMaintenanceOps)
	handleLong("POST /api/devices/{id}/maintenance", 60*time.Second, a.runMaintenanceOp)
	handle("POST /api/devices/{id}/config-snapshots", a.captureConfigSnapshot)
	handle("GET /api/devices/{id}/config-snapshots", a.listConfigSnapshots)
	handle("GET /api/devices/{id}/config-snapshots/{snapshot}/changes", a.configSnapshotChanges)
	handle("POST /api/devices/{id}/config-snapshots/{snapshot}/acknowledge", a.acknowledgeConfigDrift)
	handleLong("POST /api/devices/{id}/backups", backupJobTimeout, a.createDeviceBackup)
	handle("GET /api/devices/{id}/backups", a.listDeviceBackups)
	handle("POST /api/devices/{id}/backups/{backup}/download", a.downloadDeviceBackup)
	handle("DELETE /api/devices/{id}/backups/{backup}", a.deleteDeviceBackup)
	handle("POST /api/devices/{id}/backups/{backup}/restore", a.restoreDeviceBackup)
	handle("GET /api/devices/{id}/backups/{backup}/restore-preview", a.restorePreview)
	handle("GET /api/devices/{id}/restores", a.listDeviceRestores)
	handle("POST /api/devices/{id}/firmware-inventory", a.captureFirmwareInventory)
	handle("GET /api/devices/{id}/firmware-inventory", a.getFirmwareInventory)
	handleLong("GET /api/devices/{id}/firmware-plan", 2*buildServerTimeout, a.getFirmwarePlan)
	handleLong("GET /api/devices/{id}/firmware-stock-diff", 2*buildServerTimeout, a.getFirmwareStockDiff)
	handle("GET /api/package-sources", a.listPackageSources)
	handleLong("POST /api/package-sources", packageRequestTimeout, a.createPackageSource)
	handle("POST /api/package-sources/{id}/confirm", a.confirmPackageSource)
	handle("POST /api/package-sources/{id}/check-update", a.checkPackageSourceUpdate)
	handle("DELETE /api/package-sources/{id}", a.deletePackageSource)
	handle("GET /api/devices/{id}/firmware-upgrades", a.listFirmwareUpgrades)
	handle("POST /api/devices/{id}/firmware-upgrades", a.startFirmwareUpgrade)
	handle("POST /api/devices/{id}/firmware-upgrades/{job}/cancel", a.cancelFirmwareUpgrade)
	handle("POST /api/devices/{id}/firmware-upgrades/{job}/flash", a.flashFirmwareUpgrade)
	handle("POST /api/devices/{id}/firmware-upgrades/{job}/acknowledge", a.acknowledgeFirmwareUpgrade)
	handle("GET /api/devices/{id}/package-set", a.getDevicePackageSet)
	handle("PUT /api/devices/{id}/package-set", a.putDevicePackageSet)
	handle("POST /api/devices/{id}/package-set/revisions/{revision}/restore", a.restoreDevicePackageSetRevision)
	handle("GET /api/devices/{id}/package-installs", a.listPackageInstalls)
	handle("POST /api/devices/{id}/package-installs", a.installPackageSource)
	handle("GET /api/devices/{id}/package-removals", a.listPackageRemovals)
	handle("POST /api/devices/{id}/package-removals", a.removeDevicePackage)
	handleLong("GET /api/devices/{id}/wifi-package", 45*time.Second, a.getWifiPackagePreview)
	handle("GET /api/devices/{id}/wifi-package-upgrades", a.listWifiPackageUpgrades)
	handle("POST /api/devices/{id}/wifi-package-upgrades", a.startWifiPackageUpgrade)
	handle("POST /api/devices/{id}/wifi-package-upgrades/{upgrade_id}/cancel", a.cancelWifiPackageUpgrade)
	handle("GET /api/devices/{id}/package-reinstalls", a.getPackageReinstalls)
	handle("GET /api/devices/{id}/package-reinstall-batches", a.listPackageReinstallBatches)
	handle("POST /api/devices/{id}/package-reinstall-batches", a.startPackageReinstallBatch)
	handle("GET /api/firmware/settings", a.getFirmwareSettings)
	handle("PUT /api/firmware/settings", a.updateFirmwareSettings)
	handleLong("GET /api/firmware/releases", 2*buildServerTimeout, a.listFirmwareReleases)
	handle("GET /api/firmware/rollouts", a.listFirmwareRollouts)
	handle("POST /api/firmware/rollouts", a.createFirmwareRollout)
	handle("GET /api/firmware/rollouts/{rollout}", a.getFirmwareRollout)
	handleLong("POST /api/firmware/rollouts/{rollout}/preview", 2*buildServerTimeout, a.previewFirmwareRollout)
	handle("GET /api/firmware/rollouts/{rollout}/qualification-status", a.getFirmwareRolloutQualificationStatus)
	handle("POST /api/firmware/rollouts/{rollout}/start", a.startFirmwareRollout)
	handle("POST /api/firmware/rollouts/{rollout}/devices/{device}/prepare", a.prepareFirmwareRolloutDevice)
	handle("POST /api/firmware/rollouts/{rollout}/advance", a.advanceFirmwareRollout)
	handle("POST /api/firmware/rollouts/{rollout}/pause", a.pauseFirmwareRollout)
	handle("POST /api/firmware/rollouts/{rollout}/resume", a.resumeFirmwareRollout)
	handle("POST /api/firmware/rollouts/{rollout}/cancel", a.cancelFirmwareRollout)
	handle("GET /api/firmware/hardware-qualifications", a.listFirmwareHardwareQualifications)
	handle("POST /api/firmware/hardware-qualifications", a.createFirmwareHardwareQualification)
	handle("GET /api/config-schema", a.getConfigSchema)
	handle("GET /api/devices/{id}/nrsyncd", a.nrsyncdStatusHandler)
	handle("GET /api/network/mesh", a.getNetworkMesh)
	// The apply ships on main and the Link by Wi-Fi card uses it; only the new pre-check
	// and preview routes are dark until the two-device lab run.
	handleLong("POST /api/network/mesh/apply", meshApplyBudget(meshMaxNodes), a.applyNetworkMesh)
	handleLong("POST /api/network/mesh/undo", meshUndoBudget(meshMaxNodes), a.undoNetworkMesh)
	if wifiLinkUnlocked {
		handle("POST /api/network/mesh/precheck", a.precheckNetworkMesh)
		handle("POST /api/network/mesh/preview", a.previewNetworkMesh)
	}
	if meshJoinUnlocked {
		handle("GET /api/network/mesh-groups", a.listMeshGroups)
		handle("POST /api/network/mesh-groups/plan", a.planMeshGroup)
		handle("POST /api/network/mesh-groups/commit", a.commitMeshGroup)
		handle("DELETE /api/network/mesh-groups/{group}/members/{device}", a.leaveMeshGroup)
		handle("DELETE /api/network/mesh-groups/{group}", a.deleteMeshGroup)
	}
	handle("GET /api/devices/{id}/health-detail", a.getStoredHealthDetail)
	handle("GET /api/devices/{id}/status", a.getDeviceStatus)
	handle("POST /api/devices/{id}/status/read", a.readDeviceStatus)
	handle("GET /api/devices/{id}/mwan3-status", a.getMwan3Status)
	handle("POST /api/devices/{id}/mwan3-status/check", a.checkMwan3Status)
	handle("POST /api/devices/{id}/status/logs", a.readDeviceLogs)
	handle("GET /api/status/settings", a.getStatusSettings)
	handle("PUT /api/status/settings", a.updateStatusSettings)
	handle("GET /api/devices/{id}/capabilities", a.deviceCapabilitiesHandler)
	handleLong("POST /api/devices/{id}/tools", 45*time.Second, a.runDeviceTool)
	handleLong("POST /api/devices/{id}/path-test", 60*time.Second, a.runPathTest)
	handleLong("POST /api/devices/{id}/port-check", 45*time.Second, a.runPortCheck)
	handleLong("POST /api/devices/{id}/mtu-test", 90*time.Second, a.runMTUTest)
	handle("GET /api/dns-tools", a.getDNSTools)
	handle("PUT /api/dns-tools/servers", a.putDNSServers)
	handleLong("POST /api/dns-tools/speed", 60*time.Second, a.runDNSSpeed)
	handleLong("POST /api/dns-tools/check", 45*time.Second, a.runDNSCheck)
	handleLong("POST /api/devices/{id}/services", 45*time.Second, a.changeDeviceService)
	handle("GET /api/devices/{id}/tasks", a.getDeviceTasks)
	handleLong("POST /api/devices/{id}/tasks/read", 45*time.Second, a.readDeviceTasks)
	handleLong("POST /api/devices/{id}/tasks/cron", 60*time.Second, a.changeDeviceCron)
	handleLong("POST /api/devices/{id}/tasks/startup/read", 45*time.Second, a.readStartupScript)
	handleLong("POST /api/devices/{id}/tasks/startup", 60*time.Second, a.changeStartupScript)
	handleLong("POST /api/devices/{id}/locate", 45*time.Second, a.locateDevice)
	handle("GET /api/wifi/roaming-check", a.roamingCheck)
	handle("POST /api/wifi/roaming-check/refresh", a.refreshRoamingCheck)
	handle("GET /api/settings/best-practice", a.practiceCheck)
	handle("POST /api/settings/best-practice/dismissals", a.practiceDismiss)
	handle("DELETE /api/settings/best-practice/dismissals", a.practiceDismiss)
	handle("POST /api/settings/best-practice/fix", a.practiceFixPreview)
	handle("POST /api/settings/best-practice/undo", a.practiceUndoPreview)
	handle("GET /api/wifi/advisor", a.wifiAdvisor)
	handle("GET /api/wifi/coverage", a.wifiCoverage)
	handle("GET /api/wifi/score", a.wifiScore)
	handle("GET /api/wifi/advisor/radio-plan", a.wifiAdvisorRadioPlan)
	handle("POST /api/wifi/optimize/preview", a.previewWifiOptimize)
	handle("GET /api/wifi/optimize", a.listWifiOptimize)
	handle("GET /api/wifi/optimize/{id}", a.getWifiOptimize)
	handleLong("POST /api/wifi/optimize/{id}/apply", optimizePreflightTimeout+30*time.Second, a.applyWifiOptimize)
	handle("POST /api/wifi/optimize/{id}/undo", a.undoWifiOptimize)
	handle("GET /api/attention", a.listAttention)
	handle("POST /api/attention/{key}/dismiss", a.dismissAttention)
	handle("DELETE /api/attention/{key}", a.restoreAttention)
	handle("GET /api/device-changes", a.listDeviceChanges)
	handle("POST /api/devices/{id}/changes/keep", a.keepOutsideChanges)
	handle("GET /api/claim-checks", a.getClaimChecks)
	handle("POST /api/claim-checks/answer", a.answerClaimCheck)
	handle("GET /api/tidy-up", a.getTidyUp)
	handle("POST /api/tidy-up/answer", a.answerTidyUp)
	handle("GET /api/network-state", a.getNetworkState)
	handle("GET /api/network-state/version", a.getNetworkStateVersion)
	if apOnlyUnlocked {
		handle("POST /api/router/check", a.checkRouter)
		handle("GET /api/router/prefill", a.getRouterPrefill)
	}
	handleLong("POST /api/network-state/refresh", refreshFleetTimeout+10*time.Second, a.refreshNetworkHandler)
	handleLong("POST /api/devices/{id}/refresh", refreshFleetTimeout+10*time.Second, a.refreshDeviceHandler)
	handle("GET /api/triage/runbooks", a.listTriageRunbooks)
	handle("POST /api/triage/runbooks/{id}/run", a.startTriageRun)
	handle("GET /api/triage/runs/{id}", a.getTriageRun)
	handle("GET /api/wifi/roaming-excluded", a.getWifiRoamingExcluded)
	handle("PUT /api/wifi/roaming-excluded", a.setWifiRoamingExcluded)
	handle("GET /api/wifi/roaming-learned", a.wifiRoamingLearned)
	handle("GET /api/wifi/usteer", a.getWifiUsteer)
	handle("PUT /api/wifi/usteer", a.putWifiUsteer)
	handleLong("POST /api/wifi/usteer/setup", 5*time.Minute, a.setupWifiUsteer)
	handleLong("POST /api/wifi/usteer/tune/apply", 5*time.Minute, a.applyWifiUsteerTune)
	handleLong("POST /api/wifi/usteer/tune/{id}/undo", 5*time.Minute, a.undoWifiUsteerTune)
	handle("GET /api/wifi/schedules", a.getWifiSchedules)
	handle("PUT /api/wifi/schedules/{ssid}", a.putWifiSchedule)
	handleLong("DELETE /api/wifi/schedules/{ssid}", 5*time.Minute, a.deleteWifiSchedule)
	handleLong("POST /api/wifi/schedules/{ssid}/apply", 5*time.Minute, a.applyWifiSchedule)
	handleLong("POST /api/wifi/schedules/{ssid}/pause", 5*time.Minute, a.pauseWifiSchedule)
	handleLong("POST /api/wifi/schedules/{ssid}/resume", 5*time.Minute, a.resumeWifiSchedule)
	handle("POST /api/wifi/smart-home/preview", a.previewWifiSmartHome)
	handleLong("POST /api/wifi/smart-home/apply", 5*time.Minute, a.applyWifiSmartHome)
	handle("GET /api/shared-settings", a.listSharedSettings)
	handle("GET /api/shared-settings/drift", a.sharedSettingsDrift)
	handle("GET /api/shared-wifi", a.listSharedWifi)
	handle("PUT /api/shared-wifi", a.putSharedWifi)
	handle("DELETE /api/shared-wifi", a.deleteSharedWifi)
	handle("POST /api/shared-wifi/preview", a.previewSharedWifi)
	handle("GET /api/shared-wifi/runs", a.listSharedWifiRuns)
	handle("POST /api/shared-wifi/runs/{run}/apply", a.applySharedWifi)
	handle("GET /api/shared-wifi/drift", a.sharedWifiDrift)
	handle("GET /api/shared-settings/wifi", a.listWifiSharedSettings)
	handle("POST /api/shared-settings/adopt", a.adoptSharedSetting)
	handle("PUT /api/shared-settings", a.putSharedSetting)
	handle("DELETE /api/shared-settings", a.deleteSharedSetting)
	handle("POST /api/shared-settings/preview", a.previewSharedSettings)
	handle("GET /api/shared-settings/runs", a.listSharedRuns)
	handle("POST /api/shared-settings/runs/{run}/apply", a.applySharedSettings)
	handle("POST /api/shared-settings/runs/{run}/undo", a.undoSharedSettings)
	handle("GET /api/wifi/channel-congestion", a.channelCongestion)
	handle("GET /api/wifi/auto-channel", a.autoChannelStatus)
	handle("PUT /api/wifi/auto-channel", a.updateAutoChannel)
	handle("POST /api/wifi/auto-channel/preview", a.previewAutoChannel)
	handleLong("GET /api/devices/{id}/wifi/dfs-rules", 40*time.Second, a.deviceDFSRulesStatus)
	handleLong("POST /api/devices/{id}/wifi/dfs-rules", 3*time.Minute, a.deviceDFSRulesApply)
	handle("GET /api/wifi/auto-channel/preview/{id}", a.getAutoChannelPreview)
	handleLong("POST /api/wifi/auto-channel/changes/{id}/revert", acRequestTimeout, a.revertAutoChannel)
	handle("POST /api/wifi/roaming-profile/preview", a.previewRoamingProfile)
	handle("GET /api/wifi/roaming-profile/runs", a.listRoamingRuns)
	handle("POST /api/wifi/roaming-profile/{run}/apply", a.applyRoamingProfile)
	handle("POST /api/wifi/roaming-profile/{run}/undo", a.undoRoamingProfile)
	handle("GET /api/guest-wifi", a.listGuestWifiGroups)
	handle("GET /api/wifi-repair/settings", a.getWifiRepairSettings)
	handle("PUT /api/wifi-repair/settings", a.putWifiRepairSettings)
	handle("GET /api/wifi-listen/settings", a.getWifiListenSettings)
	handle("PUT /api/wifi-listen/settings", a.putWifiListenSettings)
	handle("GET /api/devices/{id}/wifi-repair", a.previewWifiRepair)
	handleLong("POST /api/devices/{id}/wifi-repair", 2*repairVerifyFor+time.Minute, a.postWifiRepair)
	handle("POST /api/guest-wifi/shared", a.previewGuestNetwork)
	handle("GET /api/guest-wifi/shared/runs", a.listGuestNetworkRuns)
	handleLong("POST /api/guest-wifi/shared/{run}/apply", guestNetworkApplyTimeout, a.applyGuestNetwork)
	handleLong("POST /api/guest-wifi/shared/{run}/undo", guestNetworkApplyTimeout, a.undoGuestNetwork)
	handle("POST /api/devices/{id}/wifi-secret", a.previewWifiSecret)
	handle("GET /api/devices/{id}/wifi-secret", a.listWifiSecrets)
	handle("POST /api/devices/{id}/wifi-secret/{change}/apply", a.applyWifiSecret)
	handle("POST /api/devices/{id}/secrets", a.previewSecretChange)
	handle("GET /api/devices/{id}/secrets", a.listSecretChanges)
	handle("POST /api/devices/{id}/secrets/{change}/apply", a.applySecretChange)
	handle("POST /api/devices/{id}/wireguard/key", a.makeWireGuardKey)
	handleLong("POST /api/devices/{id}/wireguard/install", packageJobTimeout, a.installWireGuard)
	handleLong("POST /api/devices/{id}/settings-packages/install", packageJobTimeout, a.installSettingsPackage)
	handleLong("POST /api/devices/{id}/feed-packages/install", packageJobTimeout, a.installFeedPackages)
	handle("POST /api/devices/{id}/template/preview", a.previewDeviceTemplate)
	handle("POST /api/devices/{id}/setup-plan", a.previewSetupPlan)
	handle("POST /api/devices/{id}/setup-apply", a.startSetupApply)
	handle("GET /api/devices/{id}/setup-runs", a.listSetupRuns)
	if routerSetupUnlocked {
		handle("POST /api/devices/{id}/router-setup-probe", a.routerSetupProbeHandler)
	}
	if ledStatusUnlocked {
		handle("GET /api/devices/{id}/led-status", a.getLEDStatus)
		handle("PUT /api/devices/{id}/led-status", a.putLEDStatus)
		handleLong("POST /api/devices/{id}/led-status/try", 45*time.Second, a.tryLEDStatus)
	}
	if apSpeedUnlocked {
		handle("GET /api/devices/{id}/ap-speed", a.getAPSpeed)
		handleLong("POST /api/devices/{id}/ap-speed/install", packageJobTimeout, a.installAPSpeed)
		handleLong("POST /api/devices/{id}/ap-speed/run", apSpeedRunTimeout, a.runAPSpeed)
	}
	if sqmUnlocked {
		handle("GET /api/devices/{id}/sqm", a.getSQM)
		handleLong("POST /api/devices/{id}/sqm/check", refreshFleetTimeout+10*time.Second, a.checkSQM)
		handleLong("POST /api/devices/{id}/sqm/speedtest", 90*time.Second, a.runSQMSpeedTest)
		handle("POST /api/devices/{id}/sqm/not-now", a.notNowSQM)
		handle("POST /api/devices/{id}/sqm/preview", a.previewSQM)
		handle("POST /api/devices/{id}/sqm/apply", a.applySQM)
		handle("GET /api/devices/{id}/sqm/tuner", a.getSQMTuner)
		handle("PUT /api/devices/{id}/sqm/tuner", a.putSQMTuner)
		handleLong("POST /api/devices/{id}/sqm/tuner/run", refreshFleetTimeout+110*time.Second, a.runSQMTuner)
		handle("POST /api/devices/{id}/sqm/tuner/apply", a.applySQMTuner)
		handle("GET /api/devices/{id}/sqm/night", a.getSQMNight)
		handle("PUT /api/devices/{id}/sqm/night", a.putSQMNight)
		handleLong("POST /api/devices/{id}/sqm/night/run", refreshFleetTimeout+10*time.Second, a.runSQMNightNow)
		handleLong("POST /api/devices/{id}/sqm/night/apply", refreshFleetTimeout+10*time.Second, a.applySQMNightSuggestion)
	}
	handle("POST /api/first-contact/plan", a.firstContactPlanHandler)
	handle("POST /api/first-contact/check", a.firstContactCheckHandler)
	if apOnlyUnlocked {
		handle("POST /api/first-contact/find", a.firstContactFindHandler)
		handle("POST /api/first-contact/adopt", a.firstContactAdoptHandler)
		handle("POST /api/first-contact/root-password", a.firstContactRootPasswordHandler)
	}
	handle("POST /api/devices/{id}/template", a.applyDeviceTemplate)
	handle("GET /api/devices/{id}/template/runs", a.listDeviceTemplateRuns)
	handle("POST /api/devices/{id}/template/runs/{run}/release-backup", a.releaseTemplateBackup)
	handle("GET /api/devices/{id}/guest-wifi", a.listGuestWifi)
	handle("GET /api/devices/{id}/guest-pass", a.guestPassPreviewHandler)
	handle("POST /api/devices/{id}/guest-pass/enable", a.enableGuestPassHandler)
	handle("POST /api/devices/{id}/guest-pass/install-utils", a.installGuestHostapdUtils)
	handle("GET /api/devices/{id}/guest-pass-keys", a.listGuestPassKeys)
	handle("POST /api/devices/{id}/guest-pass-keys", a.createGuestPassKey)
	handle("GET /api/devices/{id}/guest-pass-keys/{key}", a.getGuestPassKey)
	handle("DELETE /api/devices/{id}/guest-pass-keys/{key}", a.removeGuestPassKey)
	handle("GET /api/devices/{id}/guest-pass-keys/{key}/qr.svg", a.guestPassQR)
	handle("POST /api/devices/{id}/guest-pass-keys/{key}/send", a.sendGuestPassQR)
	handle("POST /api/devices/{id}/wifi/{section}/reveal", a.revealWifiKey)
	handle("GET /api/devices/{id}/guest-wifi/{section}/qr.svg", a.guestWifiQR)
	handle("POST /api/devices/{id}/guest-wifi/{section}/send", a.sendGuestWifiQR)
	handle("GET /api/chat-destinations", a.listChatDestinations)
	handle("POST /api/chat-destinations", a.createChatDestination)
	handle("PATCH /api/chat-destinations/{id}", a.updateChatDestination)
	handle("DELETE /api/chat-destinations/{id}", a.deleteChatDestination)
	handle("POST /api/chat-destinations/telegram/find-chats", a.findTelegramChats)
	handle("GET /api/bot-chats/{destination}", a.listBotChatRoles)
	handle("POST /api/bot-chats/{destination}", a.createBotChatRole)
	handle("DELETE /api/bot-chats/{destination}/{chat}", a.deleteBotChatRole)
	handle("GET /api/guest-bot", a.getGuestBot)
	// The kill switch removes live guest networks over SSH before it answers, which takes far
	// longer than apiRequestTimeout, so it gets its own budget (the sweep is capped below it).
	handleLong("PUT /api/guest-bot", 90*time.Second, a.putGuestBot)
	if guestBotCreateUnlocked {
		handle("GET /api/guest-bot/devices", a.listGuestBotDevices)
		handle("PUT /api/guest-bot/devices", a.putGuestBotDevice)
		handle("GET /api/guest-bot/networks", a.listGuestBotNetworks)
		handleLong("DELETE /api/guest-bot/networks/{id}", 90*time.Second, a.deleteGuestBotNetwork)
	}
	handle("GET /api/network/topology", a.getNetworkTopology)
	handle("POST /api/network/topology/refresh", a.refreshNetworkTopology)
	handle("GET /api/network/link-events", a.listLinkEvents)
	handleLong("POST /api/network/probe", 2*time.Minute, a.runPortProbe)
	handle("GET /api/network/links", a.listNetworkLinks)
	handle("GET /api/connections/asks", a.listConnectionAsks)
	handle("POST /api/connections/asks/{key}/answer", a.answerConnectionAsk)
	handle("PUT /api/network/links", a.putNetworkLink)
	handle("DELETE /api/network/links/{kind}/{id}", a.deleteNetworkLink)
	handle("GET /api/network/switches", a.listNetworkSwitches)
	handle("POST /api/network/switches", a.createNetworkSwitch)
	handle("PATCH /api/network/switches/{id}", a.updateNetworkSwitch)
	handle("DELETE /api/network/switches/{id}", a.deleteNetworkSwitch)
	handle("POST /api/network/vlan-plan", a.postVLANPlan)
	handle("POST /api/guest-network/preview", a.postGuestWizardPreview)
	handle("POST /api/network/vlan-path-tests/preview", a.previewVLANPathTest)
	handle("POST /api/network/vlan-path-tests/{id}/run", a.runVLANPathTest)
	handle("GET /api/network/vlan-path-tests", a.listVLANPathTests)
	handle("POST /api/network/vlan-applies/preview", a.previewVLANApply)
	handle("POST /api/network/vlan-applies/{id}/apply", a.applyVLANApply)
	handle("POST /api/network/vlan-applies/{id}/undo", a.undoVLANApply)
	handle("GET /api/network/vlan-applies", a.listVLANApplies)
	handle("POST /api/network/vlan-ap-applies/preview", a.previewVLANAPApply)
	handle("POST /api/network/vlan-ap-applies/{id}/apply", a.applyVLANAPApply)
	handle("POST /api/network/vlan-ap-applies/{id}/undo", a.undoVLANAPApply)
	handle("GET /api/network/vlan-ap-applies", a.listVLANAPApplies)
	handle("POST /api/network/vlan-ssid-applies/preview", a.previewVLANSSID)
	handle("POST /api/network/vlan-ssid-applies/{id}/apply", a.applyVLANSSID)
	handle("POST /api/network/vlan-ssid-applies/{id}/undo", a.undoVLANSSID)
	handle("GET /api/network/vlan-ssid-applies", a.listVLANSSID)
	handle("GET /api/feature-gates", a.getFeatureGates)
	if geoBlockUnlocked {
		handle("GET /api/geo/countries", a.getGeoCountries)
		handle("GET /api/geo/blocks", a.getGeoBlocks)
		handle("POST /api/geo/blocks/preview", a.previewGeoBlock)
		handleLong("POST /api/geo/blocks/apply", geoBlockRouteTimeout, a.applyGeoBlock)
		handleLong("POST /api/geo/blocks/reapply", geoBlockRouteTimeout, a.reapplyGeoBlocks)
	}
	if vlan2Unlocked {
		handle("POST /api/network/vlan2/mdns/preview", a.previewVLAN2MDNS)
		handle("POST /api/network/vlan2/ap-guest/preview", a.previewVLAN2APGuest)
		handle("POST /api/network/vlan2/runs/{id}/apply", a.applyVLAN2)
		handle("POST /api/network/vlan2/runs/{id}/undo", a.undoVLAN2)
		handle("GET /api/network/vlan2/runs", a.listVLAN2)
		handleLong("POST /api/network/vlan2/mdns/install-avahi", packageJobTimeout, a.installVLAN2Avahi)
	}
	handle("GET /api/ipam", a.listIPAM)
	if wolUnlocked {
		handle("POST /api/ipam/wake", a.wakeIPAMDevice)
		handleLong("POST /api/ipam/wake/install", packageInstallTTL+30*time.Second, a.installWoLPackage)
	}
	if apOnlyUnlocked {
		handleLong("POST /api/ipam/sweep", 35*time.Second, a.runIPAMSweep)
		handle("POST /api/ipam/leases/import", a.importLeasesHandler)
		handle("GET /api/ipam/leases/import", a.getImportedLeases)
	}
	handle("GET /api/ipam/free", a.ipamFreeAddressHandler)
	handle("GET /api/ipam/pool-suggestions", a.listPoolSuggestions)
	handle("GET /api/ipam/queue", a.listIPAMQueue)
	handle("POST /api/ipam/queue/dismiss", a.dismissIPAMQueueItem)
	handle("POST /api/ipam/queue/restore", a.restoreIPAMQueueItem)
	handle("PUT /api/ipam/notes/{ip}", a.putIPAMNote)
	handle("POST /api/devices/{id}/dhcp-reservations/preview", a.previewDHCPReservation)
	handle("POST /api/devices/{id}/reserve-address/preview", a.previewReserveAddress)
	handle("GET /api/devices/{id}/dhcp-reservation-changes", a.listDHCPReservationChanges)
	handle("POST /api/dhcp-reservation-changes/{change}/apply", a.applyDHCPReservation)
	handle("POST /api/devices/{id}/dhcp-reservation-changes/{change}/undo", a.undoDHCPReservation)
	handle("GET /api/ipam/plan", a.getIPAMPlan)
	handle("GET /api/devices/{id}/dhcp-check", a.getDHCPCheck)
	handle("PUT /api/devices/{id}/ipam-plan/roles/{name}", a.putPlanRole)
	handle("DELETE /api/devices/{id}/ipam-plan/roles/{name}", a.deletePlanRole)
	handle("PUT /api/devices/{id}/ipam-plan/tags", a.putPlanTag)
	handle("GET /api/ipam/plan/auto", a.listPlanAuto)
	handle("PUT /api/devices/{id}/ipam-plan/auto", a.putPlanAuto)
	handle("DELETE /api/ipam/plan/auto-changes/{id}", a.forgetPlanAutoChange)
	handle("GET /api/ipam/auto", a.listAutoIPAM)
	handle("PUT /api/devices/{id}/ipam-auto-rule", a.putAutoRule)
	handle("GET /api/ipam/stale-rules", a.listStaleRules)
	handle("PUT /api/devices/{id}/ipam-stale-rule", a.putStaleRule)
	handle("POST /api/ipam/auto-changes/{id}/undo", a.undoAutoChange)
	handle("POST /api/ipam/auto-changes/{id}/rearm", a.rearmAutoChange)
	handle("GET /api/devices/{id}/settings", a.getDeviceSettings)
	handle("GET /api/devices/{id}/watchcat", a.getDeviceWatchcat)
	handle("POST /api/devices/{id}/watchcat/preview", a.previewDeviceWatchcat)
	handleLong("POST /api/devices/{id}/watchcat/apply", configBatchApplyTimeout, a.applyDeviceWatchcat)
	handleLong("POST /api/devices/{id}/watchcat/undo", configBatchApplyTimeout, a.undoDeviceWatchcat)
	handle("GET /api/devices/{id}/igmp-snooping", a.getDeviceIGMPSnooping)
	handle("POST /api/devices/{id}/igmp-snooping/preview", a.previewDeviceIGMPSnooping)
	handleLong("POST /api/devices/{id}/igmp-snooping/apply", configBatchApplyTimeout, a.applyDeviceIGMPSnooping)
	handleLong("POST /api/devices/{id}/igmp-snooping/undo", configBatchApplyTimeout, a.undoDeviceIGMPSnooping)
	handle("GET /api/devices/{id}/access", a.getDeviceAccess)
	handleLong("POST /api/devices/{id}/access/refresh", configBatchApplyTimeout, a.refreshDeviceAccess)
	handleLong("POST /api/devices/{id}/ssh-keys", configBatchApplyTimeout, a.addDeviceSSHKey)
	handleLong("POST /api/devices/{id}/ssh-keys/remove", configBatchApplyTimeout, a.removeDeviceSSHKey)
	handleLong("POST /api/devices/{id}/device-password", configBatchApplyTimeout, a.changeDevicePassword)
	handle("GET /api/devices/{id}/https-cert", a.getDeviceHTTPSCert)
	handle("POST /api/devices/{id}/https-cert/preview", a.previewDeviceHTTPSCert)
	handleLong("POST /api/devices/{id}/https-cert/apply", configBatchApplyTimeout, a.applyDeviceHTTPSCert)
	handleLong("POST /api/devices/{id}/https-cert/acme", configBatchApplyTimeout, a.applyDeviceHTTPSACME)
	handleLong("POST /api/devices/{id}/https-cert/redirect", configBatchApplyTimeout, a.applyDeviceHTTPSRedirect)
	handle("GET /api/devices/{id}/config-change-batches", a.listConfigChangeBatches)
	handle("POST /api/devices/{id}/config-change-batches", a.previewConfigChangeBatch)
	handleLong("POST /api/devices/{id}/config-change-batches/{change}/apply", configBatchApplyTimeout, a.applyConfigChangeBatch)
	handle("POST /api/devices/{id}/config-change-batches/{change}/undo", a.undoBatchPreview)
	handle("GET /api/devices/{id}/offload", a.getDeviceOffload)
	handleLong("POST /api/devices/{id}/offload", configBatchApplyTimeout, a.applyDeviceOffload)
	handle("POST /api/auth/password", a.changeOwnPassword)
	handle("GET /api/users", a.listUsers)
	handle("POST /api/users", a.createUser)
	handle("PATCH /api/users/{id}", a.updateUser)
	handle("POST /api/users/{id}/password", a.resetUserPassword)
	handle("GET /api/network-users", a.listNetworkUsers)
	handle("POST /api/network-users", a.createNetworkUser)
	handle("PATCH /api/network-users/{id}", a.updateNetworkUser)
	handle("POST /api/network-users/{id}/password", a.resetNetworkUserPassword)
	handle("GET /api/radius", a.getRADIUSStatus)
	handle("PUT /api/radius/enabled", a.setRADIUSEnabled)
	handle("PUT /api/radius/settings", a.updateRADIUSSettings)
	handle("GET /api/radius/ca.pem", a.downloadRADIUSCA)
	handle("GET /api/radius/apple-profile", a.downloadAppleWiFiProfile)
	handle("POST /api/devices/{id}/radius-secret", a.rotateRADIUSSecret)
	handle("DELETE /api/devices/{id}/radius-secret", a.deleteRADIUSSecret)
	handle("GET /api/floor-plan", a.getFloorPlan)
	handle("PUT /api/floor-plan", a.putFloorPlan)
	handle("GET /api/floor-plan/reach", a.floorPlanReach)
	handleLong("POST /api/floor-plan/reach/readings", apReadMaxAPs*apReadPerAP+10*time.Second, a.floorPlanReadAPSignals)
	handle("GET /api/floor-plan/image", a.getFloorPlanImage)
	handle("PUT /api/floor-plan/image", a.putFloorPlanImage)
	handle("DELETE /api/floor-plan/image", a.deleteFloorPlanImage)
	handle("GET /api/wifi-clients", a.listWifiClients)
	handle("GET /api/wifi-clients/{id}/diagnosis", a.diagnoseWifiClient)
	handle("GET /api/wifi-clients/{id}/signal", a.wifiClientSignal)
	handle("GET /api/wifi-clients/{id}/roams", a.wifiClientRoams)
	handle("GET /api/wifi-clients/{id}/steering", a.wifiClientSteering)
	handle("GET /api/wifi-clients/{id}/usage", a.wifiClientUsageDaily)
	handle("GET /api/wifi-clients/{id}/sites", a.wifiClientSites)
	handle("PUT /api/wifi-clients/{id}/sites/exclude", a.updateClientSiteExclude)
	handle("GET /api/wifi-clients/status", a.wifiPollStatus)
	handle("PATCH /api/wifi-clients/{id}", a.updateWifiClient)
	handle("POST /api/wifi-clients/{id}/kick", a.kickWifiClient)
	handle("DELETE /api/wifi-clients", a.clearWifiClients)
	handle("GET /api/wifi-client-events", a.listWifiClientEvents)
	handle("GET /api/wifi/room-stays", a.wifiRoomStays)
	handle("GET /api/wifi/calibration", a.listCalibration)
	handleLong("POST /api/wifi/calibration", time.Minute, a.addCalibration)
	handle("DELETE /api/wifi/calibration", a.resetCalibration)
	handle("GET /api/home-assistant", a.getHomeAssistant)
	handle("PUT /api/home-assistant", a.putHomeAssistant)
	handle("POST /api/home-assistant/test", a.testHomeAssistant)
	handle("GET /api/home-assistant/api", a.getHAAPI)
	handle("PUT /api/home-assistant/api", a.putHAAPI)
	handle("POST /api/home-assistant/api/sync", a.syncHAAPI)
	handle("PUT /api/home-assistant/api/areas/{id}", a.putHAAPIArea)
	handle("PUT /api/home-assistant/api/anchors/{id}", a.putHAAPIAnchor)
	handle("GET /api/dns-server", a.getDNSServer)
	handle("PUT /api/dns-server", a.putDNSServer)
	handle("GET /api/monitoring/settings", a.getMonitoringSettings)
	handle("PUT /api/monitoring/settings", a.updateMonitoringSettings)
	handle("GET /api/monitoring/history", a.listMonitoringHistory)
	handle("GET /api/usage", a.getUsage)
	handle("GET /api/internet-health", a.getInternetHealth)
	handle("PUT /api/internet-health", a.putInternetHealth)
	handle("GET /api/usage/clients", a.getClientUsage)
	handle("GET /api/usage/devices", a.getDeviceUsage)
	if liveFlowsUnlocked {
		handle("GET /api/usage/flows", a.getUsageFlows)
	}
	handle("DELETE /api/usage", a.clearUsage)
	handle("DELETE /api/usage/sites", a.clearSiteHistory)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}
	if handled, code := runKeyRotationCommand(os.Args[1:], os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	// Windows service commands (service install|uninstall|run); a no-op elsewhere.
	if handled, code := runServiceCommand(os.Args[1:], os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runApp(ctx)
}

func runHealthcheck() int {
	addr := env("LISTEN_ADDR", ":8080")
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "8080"
	}
	c := &http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/api/healthz")
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// validateDatabasePassword refuses empty or well-known placeholder database passwords at
// startup so a misconfigured .env never runs with a default credential (AUD-030).
func validateDatabasePassword(pw string) error {
	trimmed := strings.TrimSpace(pw)
	lower := strings.ToLower(trimmed)
	if trimmed == "" {
		return errors.New("database password is empty; set a unique random POSTGRES_PASSWORD in .env")
	}
	switch lower {
	case "changeme", "change_me", "change-me", "password", "postgres", "secret", "example":
		return errors.New("database password is a known placeholder; set a unique random POSTGRES_PASSWORD in .env")
	}
	if strings.HasPrefix(lower, "replace-with-") || strings.HasPrefix(lower, "your-") {
		return errors.New("database password is a placeholder; set a unique random POSTGRES_PASSWORD in .env")
	}
	return nil
}

// runApp runs the whole app until ctx is cancelled. The Windows service calls it too.
func runApp(ctx context.Context) {
	dsn := env("DATABASE_URL", "postgres://openmanage:openmanage@localhost:5432/openmanage?sslmode=disable")
	// Windows zip: start the bundled PostgreSQL when DATABASE_URL is unset (bundled.go).
	bundledConn, rawStopBundled, bundledErr := setupBundledMode(ctx)
	if bundledErr != nil {
		log.Fatalf("bundled database: %v", bundledErr)
	}
	var stopBundledOnce sync.Once
	stopBundled := func() { stopBundledOnce.Do(rawStopBundled) }
	defer stopBundled() // registered before pool.Close, so it runs after it
	if bundledConn != "" {
		dsn = bundledConn
	}
	if bundledConn == "" {
		if cfg, cfgErr := pgxpool.ParseConfig(dsn); cfgErr == nil {
			if pwErr := validateDatabasePassword(cfg.ConnConfig.Password); pwErr != nil {
				log.Fatalf("database configuration: %v", pwErr)
			}
		}
		if envPW, ok := os.LookupEnv("POSTGRES_PASSWORD"); ok {
			if pwErr := validateDatabasePassword(envPW); pwErr != nil {
				log.Fatalf("database configuration: %v", pwErr)
			}
		}
	}
	var pool *pgxpool.Pool
	var err error
	for i := 1; i <= 30; i++ {
		poolConfig, configErr := pgxpool.ParseConfig(dsn)
		if configErr != nil {
			log.Fatalf("parse database configuration: %v", configErr)
		}
		// Leave capacity for HTTP requests while the monitoring lock and bounded
		// SSH workers are active. This remains modest for the single-container MVP.
		poolConfig.MaxConns = 10
		poolConfig.MinConns = 2
		poolConfig.MaxConnLifetime = 30 * time.Minute
		poolConfig.MaxConnIdleTime = 5 * time.Minute
		poolConfig.HealthCheckPeriod = 30 * time.Second

		pool, err = pgxpool.NewWithConfig(ctx, poolConfig)
		if err == nil {
			err = pool.Ping(ctx)
			if err == nil {
				break
			}
			pool.Close()
		}
		log.Printf("database not ready (%d/30): %v", i, err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
	if err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	var closePoolOnce sync.Once
	defer func() { closePoolOnce.Do(pool.Close) }()

	if err = applyMigrations(ctx, pool); err != nil {
		log.Fatalf("database migration: %v", err)
	}
	if err = bootstrapAdmin(ctx, pool); err != nil {
		log.Fatalf("admin bootstrap: %v", err)
	}
	if err = announceFirstRunSetup(ctx, pool); err != nil {
		log.Fatalf("first-run setup: %v", err)
	}

	trustedProxies = parseTrustedProxies(env("OPENMANAGE_TRUSTED_PROXY", ""))
	a := &app{db: pool, secureCookie: strings.EqualFold(env("OPENMANAGE_COOKIE_SECURE", "false"), "true"), guestBot: newGuestBotManager()}
	// A wrong key must not look healthy until the first read fails. Open one sealed row now
	// and report the problem in the log and on the health endpoint. The log names the key
	// source, so a key file is not mistaken for a missing key.
	if key, keyErr := encryptionKey(); keyErr != nil {
		if errors.Is(keyErr, errEncryptionKeyMissing) {
			// First-run setup only creates the key file when no user exists yet. Say which
			// case this is, so an operator does not wait for a setup flow that cannot run.
			if readErr := keyFileReadError(); readErr != nil {
				// Every sealed secret is unavailable, so report degraded instead of healthy.
				a.keyErr = keyErr
				log.Printf("encryption key: cannot read %s: %v; check the file owner and permissions", keyFilePath(), readErr)
			} else if users, err := hasUsers(ctx, pool); err == nil && !users {
				log.Printf("encryption key: not configured yet; first-run setup will create %s, or set OPENMANAGE_ENCRYPTION_KEY", keyFilePath())
			} else {
				log.Printf("encryption key: not configured; set OPENMANAGE_ENCRYPTION_KEY (first-run setup has already run, so it will not create %s)", keyFilePath())
			}
		} else {
			log.Printf("encryption key: %v; sealed data is unavailable", keyErr)
		}
	} else {
		log.Printf("encryption key: loaded from %s", encryptionKeySource())
		if err := checkSealedKey(ctx, pool, key); err != nil {
			a.keyErr = err
			log.Printf("encryption key: %v; sealed data cannot be read with this key", err)
		}
	}
	mux := http.NewServeMux()
	registerRoutes(a, mux.HandleFunc)
	a.startSavedRADIUS(ctx)
	// Before any handler or background job runs: a row a restart left "applying" must never
	// block the first request (settings safety L0a). Bounded by its own 30 s timeout.
	a.recoverInterruptedRuns(ctx)
	a.recoverLongJobs(ctx)
	if err := backfillGuestPassChatIDHashes(ctx, a.db); err != nil {
		log.Printf("guest pass chat_id backfill: %v", err)
	}
	a.rebuildStaleRecords(ctx)
	a.loadObservationsAtStartup(ctx)
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		a.monitorLoop(ctx)
	}()
	startBG := func(fn func(context.Context)) {
		a.bgWG.Add(1)
		go func() {
			defer a.bgWG.Done()
			fn(ctx)
		}()
	}
	startBG(a.recoverFirmwareUpgradesAtStartup)
	startBG(a.recoverPackageInstallsAtStartup)
	startBG(a.recoverPackageRemovalsAtStartup)
	startBG(a.recoverWifiPackageUpgradesAtStartup)
	startBG(a.recoverPackageReinstallBatchesAtStartup)
	startBG(a.previewCleanupLoop)
	startBG(a.reconcileAddressMovesAtStartup)
	// Guest pass expiry and the guest bot supervisor are no-ops when not configured.
	startBG(a.guestPassExpiryLoop)
	startBG(a.guestBotLoop)
	startBG(a.wifiListenLoop)

	handler := securityHeadersWith(frontendFallback(a.authMiddleware(mux)), a.secureCookie)
	srv := &http.Server{
		Addr:              env("LISTEN_ADDR", ":8080"),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      serverWriteTimeout,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		log.Printf("OpenManage listening on %s", srv.Addr)
		if bundledConn != "" && !runningAsService {
			go openBrowserOnce(dataDir(), "http://"+browserHost(srv.Addr))
		}
		if e := srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			log.Printf("HTTP server: %v", listenHint(e))
			stopBundled()
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Printf("shutdown: %v", err)
	}
	monitorWait, cancelMonitor := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelMonitor()
	select {
	case <-monitorDone:
	case <-monitorWait.Done():
		log.Printf("monitoring scheduler did not stop before timeout")
	}
	a.stopRADIUS()
	scanWait, cancelScan := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelScan()
	if !waitGroupDone(&a.firstContactScans.wg, scanWait) {
		log.Printf("first-contact scans did not stop before timeout")
	}
	if !waitGroupDone(&a.applyWG, scanWait) {
		log.Printf("detached config applies did not stop before timeout; the device rolls back alone")
	}
	if !waitGroupDone(&a.followWG, scanWait) {
		log.Printf("follow scans did not stop before timeout")
	}
	if !waitGroupDone(&a.bgWG, scanWait) {
		log.Printf("background loops did not stop before timeout")
	}
}

// waitGroupDone waits for wg until ctx ends. The scans use their own 90 s context, so a
// shutdown must not block on them forever.
func waitGroupDone(wg *sync.WaitGroup, ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

func bootstrapAdmin(ctx context.Context, db *pgxpool.Pool) error {
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	username := strings.TrimSpace(os.Getenv("OPENMANAGE_ADMIN_USERNAME"))
	password := os.Getenv("OPENMANAGE_ADMIN_PASSWORD")
	if username == "" && password == "" {
		return nil // first-run setup in the browser creates the administrator (first_run_setup.go)
	}
	if username == "" || len(password) < 12 || strings.Contains(strings.ToLower(password), "replace-with") {
		return errors.New("OPENMANAGE_ADMIN_USERNAME and OPENMANAGE_ADMIN_PASSWORD (at least 12 characters) must both be valid, or both left empty to use first-run setup in the browser")
	}
	if len(password) > 72 {
		return errors.New("OPENMANAGE_ADMIN_PASSWORD must be no more than 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "INSERT INTO users(username,password_hash,role,ui_prefs) VALUES($1,$2,'admin','{\"simple_mode\":true}'::jsonb) ON CONFLICT (username) DO NOTHING", username, string(hash))
	if err != nil {
		return err
	}
	log.Printf("created initial OpenManage administrator %q", username)
	return nil
}

func (a *app) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/healthz" || r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/setup/status" || r.URL.Path == "/api/setup" {
			next.ServeHTTP(w, r)
			return
		}
		cookie, err := r.Cookie("om_session")
		if err != nil || cookie.Value == "" {
			if tu, tid, ok := a.tokenUser(r); ok && apiTokenMayRead(r.Method, r.URL.Path) {
				if !apiTokenAllow(tid, time.Now()) {
					w.Header().Set("Retry-After", "60")
					writeError(w, http.StatusTooManyRequests, "too many requests; slow down")
					return
				}
				ctx := context.WithValue(r.Context(), userContextKey, tu)
				ctx = context.WithValue(ctx, tokenAuthContextKey, true)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		hash := tokenHash(cookie.Value)
		var user authUser
		var csrfHash string
		err = a.db.QueryRow(r.Context(), `
			SELECT u.id::text,u.username,u.role,s.csrf_hash
			FROM sessions s JOIN users u ON u.id=s.user_id
			WHERE s.token_hash=$1 AND s.expires_at > NOW() AND u.disabled_at IS NULL`, hash).Scan(&user.ID, &user.Username, &user.Role, &csrfHash)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "session expired or invalid")
			return
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
			csrfCookie, cookieErr := r.Cookie("om_csrf")
			csrfHeader := r.Header.Get("X-CSRF-Token")
			if cookieErr != nil || csrfCookie.Value == "" || csrfHeader == "" ||
				subtle.ConstantTimeCompare([]byte(csrfCookie.Value), []byte(csrfHeader)) != 1 ||
				(csrfHash != "" && subtle.ConstantTimeCompare([]byte(tokenHash(csrfHeader)), []byte(csrfHash)) != 1) {
				writeError(w, http.StatusForbidden, "CSRF validation failed")
				return
			}
		}
		ctx := context.WithValue(r.Context(), userContextKey, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decodeJSONBody(w, r, loginBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if len(in.Username) > maxUsernameLength || len(in.Password) > maxPasswordLength {
		writeError(w, http.StatusBadRequest, "username or password is too long")
		return
	}
	clientIP := requestClientIP(r)
	nameKey := "user:" + strings.ToLower(in.Username)
	for _, key := range []string{clientIP, nameKey} {
		if blocked, retryAfter := loginAttempts.isBlocked(key, time.Now()); blocked {
			writeLoginRateLimited(w, retryAfter)
			return
		}
	}
	var user authUser
	var passwordHash string
	// Names match without regard to case (phones and autofill capitalise); an exact match wins; a case-only match counts only when no other account shares the name ignoring case.
	err := a.db.QueryRow(r.Context(), "SELECT id::text,username,role,password_hash FROM users WHERE disabled_at IS NULL AND (username=$1 OR (lower(username)=lower($1) AND (SELECT count(*) FROM users c WHERE lower(c.username)=lower($1))=1)) LIMIT 1", in.Username).
		Scan(&user.ID, &user.Username, &user.Role, &passwordHash)
	if err != nil {
		// Same bcrypt work for an unknown name, so the response time does not reveal it.
		passwordHash = dummyPasswordHash()
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(in.Password)) != nil || err != nil {
		loginAttempts.recordFailure(clientIP, time.Now())
		loginAttempts.recordFailure(nameKey, time.Now())
		time.Sleep(loginFailureSleep)
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if a.totpEnabled(r.Context(), user.ID) {
		if strings.TrimSpace(in.Code) == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "two-step code required", "totp_required": true})
			return
		}
		if !a.checkSecondFactor(r.Context(), user.ID, in.Code) {
			loginAttempts.recordFailure(clientIP, time.Now())
			loginAttempts.recordFailure(nameKey, time.Now())
			time.Sleep(loginFailureSleep)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "that two-step code is not valid", "totp_required": true})
			return
		}
	}
	loginAttempts.clear(clientIP)
	loginAttempts.clear(nameKey)

	sessionToken, err := randomToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	csrfToken, err := randomToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), "DELETE FROM sessions WHERE expires_at <= NOW()"); err == nil {
		_, err = tx.Exec(r.Context(), "INSERT INTO sessions(token_hash,user_id,expires_at,csrf_hash) VALUES($1,$2,NOW()+INTERVAL '12 hours',$3)", tokenHash(sessionToken), user.ID, tokenHash(csrfToken))
	}
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "auth.login", "session", user.ID, map[string]string{})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session and audit event")
		return
	}
	// Secure follows the deployment (plain-HTTP LAN installs); HttpOnly and SameSite are always set.
	// nosemgrep
	http.SetCookie(w, &http.Cookie{Name: "om_session", Value: sessionToken, Path: "/", HttpOnly: true, Secure: a.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: 43200}) // #nosec G124
	// CSRF double-submit cookie must be readable by the page script; Secure follows the deployment (plain-HTTP LAN installs).
	// nosemgrep
	http.SetCookie(w, &http.Cookie{Name: "om_csrf", Value: csrfToken, Path: "/", HttpOnly: false, Secure: a.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: 43200}) // #nosec G124
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "csrf_token": csrfToken, "actions": actionsFor(user.Role)})
}

func (a *app) me(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if isToken, _ := r.Context().Value(tokenAuthContextKey).(bool); isToken {
		writeJSON(w, http.StatusOK, map[string]any{"user": user, "actions": actionsFor(user.Role)})
		return
	}
	cookie, err := r.Cookie("om_csrf")
	if err != nil || cookie.Value == "" {
		writeError(w, http.StatusUnauthorized, "session requires login")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "csrf_token": cookie.Value, "actions": actionsFor(user.Role)})
}

func (a *app) logout(w http.ResponseWriter, r *http.Request) {
	cookie, _ := r.Cookie("om_session")
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not end session")
		return
	}
	defer tx.Rollback(r.Context())
	if cookie != nil && cookie.Value != "" {
		if _, err = tx.Exec(r.Context(), "DELETE FROM sessions WHERE token_hash=$1", tokenHash(cookie.Value)); err != nil {
			writeError(w, http.StatusInternalServerError, "could not end session")
			return
		}
	}
	if err = insertAuditEvent(r.Context(), tx, user.ID, "auth.logout", "session", user.ID, map[string]string{}); err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not end session and record audit event")
		return
	}
	// Secure follows the deployment (plain-HTTP LAN installs); HttpOnly and SameSite are always set.
	// nosemgrep
	http.SetCookie(w, &http.Cookie{Name: "om_session", Value: "", Path: "/", HttpOnly: true, Secure: a.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: -1}) // #nosec G124
	// CSRF double-submit cookie must be readable by the page script; Secure follows the deployment (plain-HTTP LAN installs).
	// nosemgrep
	http.SetCookie(w, &http.Cookie{Name: "om_csrf", Value: "", Path: "/", HttpOnly: false, Secure: a.secureCookie, SameSite: http.SameSiteStrictMode, MaxAge: -1}) // #nosec G124
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	if err := a.db.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "database": "unavailable"})
		return
	}
	if a.keyErr != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "database": "ok", "encryption_key": "unreadable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "ok"})
}

func (a *app) loadDevices(ctx context.Context) ([]device, error) {
	rows, err := a.db.Query(ctx, `SELECT `+deviceColumns+` FROM devices ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]device, 0)
	for rows.Next() {
		var d device
		if err := rows.Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.HasKey, &d.WifiAbsent); err != nil {
			return nil, err
		}
		d.Enrollable = isPrivateDeviceIP(d.Address)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (a *app) listDevices(w http.ResponseWriter, r *http.Request) {
	out, err := a.loadDevices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read devices")
		return
	}
	if user, ok := r.Context().Value(userContextKey).(authUser); ok {
		out = a.withStoredTemperatures(r.Context(), user.Role, out)
	}
	writeJSON(w, http.StatusOK, out)
}

// errDeviceAddressTaken means another device already uses the address.
var errDeviceAddressTaken = errors.New("a device with this address already exists")

// claimDeviceAddress serialises concurrent adds of one address (transaction-scoped advisory
// lock) and reports errDeviceAddressTaken when a device already has it, so two requests
// cannot create two rows that manage the same device (security review S12).
func claimDeviceAddress(ctx context.Context, tx pgx.Tx, address string) error {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('device-address:' || $1))", address); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM devices WHERE address=$1", address).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return errDeviceAddressTaken
	}
	return nil
}

func (a *app) createDevice(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "create_device") {
		return
	}
	var in struct {
		Name     string `json:"name"`
		Address  string `json:"address"`
		Model    string `json:"model"`
		Firmware string `json:"firmware"`
		Role     string `json:"role"`
		DHCPHost bool   `json:"dhcp_host"`
	}
	if err := decodeJSONBody(w, r, deviceBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if in.Role == "" {
		in.Role = "access_point"
	}
	if !validDeviceRole(in.Role) {
		writeError(w, http.StatusBadRequest, "role must be access_point or router")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Address = strings.TrimSpace(in.Address)
	in.Model = strings.TrimSpace(in.Model)
	in.Firmware = strings.TrimSpace(in.Firmware)
	if in.Name == "" || in.Address == "" {
		writeError(w, http.StatusBadRequest, "name and address are required")
		return
	}
	if len(in.Name) > maxDeviceFieldLength || len(in.Address) > maxDeviceAddressLength || len(in.Model) > maxDeviceFieldLength || len(in.Firmware) > maxDeviceFieldLength {
		writeError(w, http.StatusBadRequest, "device fields are too long")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create device")
		return
	}
	defer tx.Rollback(r.Context())
	if err = claimDeviceAddress(r.Context(), tx, in.Address); errors.Is(err, errDeviceAddressTaken) {
		writeError(w, http.StatusConflict, "a device with this address already exists")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create device")
		return
	}
	var d device
	err = tx.QueryRow(r.Context(), `INSERT INTO devices(name,address,model,firmware,status,role,dhcp_host) VALUES($1,$2,$3,$4,'unknown',$5,$6) RETURNING id::text,name,address,model,firmware,status,last_seen_at,created_at,FALSE,role,dhcp_host,FALSE`, in.Name, in.Address, in.Model, in.Firmware, in.Role, in.DHCPHost).
		Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.WifiAbsent)
	if err == nil {
		err = setUserFact(r.Context(), tx, ufDevice, d.ID, user.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(r.Context(), tx, user.ID, "device.create", "device", d.ID, map[string]string{"name": d.Name, "address": d.Address})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create device and record audit event")
		return
	}
	d.Enrollable = isPrivateDeviceIP(d.Address)
	writeJSON(w, http.StatusCreated, d)
}

func (a *app) getDevice(w http.ResponseWriter, r *http.Request) {
	if !validUUID(r.PathValue("id")) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var d device
	err := a.db.QueryRow(r.Context(), `SELECT `+deviceColumns+` FROM devices WHERE id=$1`, r.PathValue("id")).
		Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.HasKey, &d.WifiAbsent)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load device")
		return
	}
	d.Enrollable = isPrivateDeviceIP(d.Address)
	writeJSON(w, http.StatusOK, d)
}

// deleteDeviceRequest is the optional body of DELETE /api/devices/{id}. The device name
// must be repeated, and backups are removed only when delete_backups is true.
type deleteDeviceRequest struct {
	ConfirmName   string `json:"confirm_name"`
	DeleteBackups bool   `json:"delete_backups"`
}

func (a *app) deleteDevice(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "delete_device") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var req deleteDeviceRequest
	if r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, 4096, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
	}
	user := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete device")
		return
	}
	defer tx.Rollback(r.Context())
	var name string
	err = tx.QueryRow(r.Context(), `SELECT name FROM devices WHERE id=$1 FOR NO KEY UPDATE`, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete device")
		return
	}
	if req.ConfirmName != name {
		writeError(w, http.StatusBadRequest, "type the device name to confirm")
		return
	}
	busy, err := claimDevice(r.Context(), tx, id, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete device")
		return
	}
	if busy != "" {
		writeError(w, http.StatusConflict, busy+"; wait for it to finish before removing the device")
		return
	}
	var backups int
	if err = tx.QueryRow(r.Context(), `SELECT count(*) FROM device_backups WHERE device_id=$1`, id).Scan(&backups); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete device")
		return
	}
	if backups > 0 && !req.DeleteBackups {
		writeError(w, http.StatusConflict, fmt.Sprintf("this device has %d backup(s), which would be deleted with it; confirm to delete them too", backups))
		return
	}
	if _, err = tx.Exec(r.Context(), "DELETE FROM devices WHERE id=$1", id); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete device")
		return
	}
	if err = setUserFact(r.Context(), tx, ufDevice, id, user.ID, true); err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete device")
		return
	}
	defer a.invalidateNetworkState()
	if err = insertAuditEvent(r.Context(), tx, user.ID, "device.delete", "device", id, map[string]any{"id": id, "backups_deleted": backups}); err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete device and record audit event")
		return
	}
	a.radius.Load().invalidateClients()
	a.forgetDevice(id)
	w.WriteHeader(http.StatusNoContent)
}

// forgetDevice clears everything held in memory about a deleted device. Without it the
// device's old leases keep showing in the address list and conflict checks until a restart.
func (a *app) forgetDevice(id string) {
	a.clientPolls.forget(id)
	a.usagePolls.forget(id)
	a.snapshotRetry.forget(id)
	a.backupRetry.forget(id)
	a.usageOffload.forget(id)
	a.usageNlbw.forget(id)
	a.leaseNames.forget(id)
	a.clientIPs.forget(id)
	a.wifiLabels.forget(id)
	a.ipamObs.forget(id)
}

func (a *app) listAudit(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_audit") {
		return
	}
	// Optional paging and filters: before (RFC 3339 time of the oldest event already shown),
	// device (resource id), action (prefix, e.g. "device."), limit (1-200, default 100).
	q := r.URL.Query()
	limit := 100
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v >= 1 && v <= 200 {
		limit = v
	}
	var before any
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "before must be an RFC 3339 time")
			return
		}
		before = t
	}
	var device any
	if v := q.Get("device"); v != "" {
		if !validUUID(v) {
			writeError(w, http.StatusBadRequest, "invalid device filter")
			return
		}
		device = strings.ToLower(v)
	}
	var action any
	if v := q.Get("action"); v != "" {
		if len(v) > 64 || strings.ContainsAny(v, "%_\\") {
			writeError(w, http.StatusBadRequest, "invalid action filter")
			return
		}
		action = v + "%"
	}
	rows, err := a.db.Query(r.Context(), `
		SELECT e.id, COALESCE(u.username,'system'),e.action,e.resource_type,e.resource_id::text,e.details,e.created_at
		FROM audit_events e LEFT JOIN users u ON u.id=e.user_id
		WHERE ($1::timestamptz IS NULL OR e.created_at < $1)
		  AND ($2::text IS NULL OR e.resource_id::text = $2)
		  AND ($3::text IS NULL OR e.action LIKE $3)
		ORDER BY e.created_at DESC LIMIT $4`, before, device, action, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not query audit events")
		return
	}
	defer rows.Close()
	out := make([]auditEvent, 0)
	for rows.Next() {
		var e auditEvent
		if err := rows.Scan(&e.ID, &e.Username, &e.Action, &e.ResourceType, &e.ResourceID, &e.Details, &e.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read audit events")
			return
		}
		out = append(out, e)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read audit events")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// insertAuditEvent records an action; an empty userID records it as the system.
func insertAuditEvent(ctx context.Context, tx pgx.Tx, userID, action, resourceType, resourceID string, details any) error {
	data, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		"INSERT INTO audit_events(user_id,action,resource_type,resource_id,details) VALUES(NULLIF($1,'')::uuid,$2,$3,$4,$5)",
		userID, action, resourceType, resourceID, string(data))
	return err
}

func validUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i := 0; i < len(value); i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if value[i] != '-' {
				return false
			}
			continue
		}
		ch := value[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

func randomToken(bytes int) (string, error) {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func frontendFallback(next http.Handler) http.Handler {
	assets := frontendHandler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/" {
			// Serve real embedded assets when present; fall back to index.html for SPA routes.
			sub, err := fs.Sub(webFS, "web/dist")
			if err == nil {
				if _, statErr := fs.Stat(sub, strings.TrimPrefix(r.URL.Path, "/")); statErr == nil {
					assets.ServeHTTP(w, r)
					return
				}
			}
		}
		index, err := webFS.ReadFile("web/dist/index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Serves the embedded SPA index, not user input.
		// nosemgrep
		_, _ = w.Write(index)
	})
}

func frontendHandler() http.Handler {
	sub, err := fs.Sub(webFS, "web/dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	return http.FileServer(http.FS(sub))
}

// securityHeadersWith adds HSTS when the deployment serves cookies as Secure (HTTPS).
func securityHeadersWith(next http.Handler, hsts bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hsts {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; font-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		} else if r.URL.Path == "/sw.js" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

// Request-size limits. Small JSON APIs get tight caps; enrollment carries a private key.
const (
	loginBodyLimit         = 4 * 1024
	deviceBodyLimit        = 8 * 1024
	enrollmentBodyLimit    = 32 * 1024
	monitoringBodyLimit    = 4 * 1024
	maxUsernameLength      = 128
	maxPasswordLength      = 1024
	maxDeviceFieldLength   = 128
	maxDeviceAddressLength = 255

	// apiRequestTimeout bounds database and device work per API request. It must stay
	// below the server WriteTimeout so handlers can still write their error response.
	apiRequestTimeout  = 25 * time.Second
	serverWriteTimeout = 30 * time.Second
)

var errTrailingJSON = errors.New("request must contain a single JSON object")

// decodeJSONBody reads exactly one JSON object of at most limit bytes into dst,
// rejecting unknown fields and trailing data.
// bodyOption changes how decodeJSONBody treats the body.
type bodyOption int

// allowEmpty accepts an empty body as "no fields", so a plain POST works.
const allowEmpty bodyOption = 1

func decodeJSONBody(w http.ResponseWriter, r *http.Request, limit int64, dst any, opts ...bodyOption) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) && len(opts) > 0 && opts[0] == allowEmpty {
			return nil
		}
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errTrailingJSON
	}
	return nil
}

// withDeadline bounds one API request: a context deadline so database queries and device
// operations cannot outlive the request, and, for routes longer than apiRequestTimeout, a
// matching response write deadline (the server-wide one is shorter).
func withDeadline(timeout time.Duration, h func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if timeout > apiRequestTimeout {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout + longWriteGrace))
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		h(w, r.WithContext(ctx))
	}
}

// longWriteGrace leaves room to write the response after a long request's own deadline.
const longWriteGrace = 5 * time.Second

// writeJSONTestHook is nil in production. Tests set it to inspect the value before encoding.
var writeJSONTestHook func(any)

func writeJSON(w http.ResponseWriter, status int, v any) {
	v = normalizeJSON(v)
	if writeJSONTestHook != nil {
		writeJSONTestHook(v)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// writeErrorCode adds a stable, machine-readable code so the UI can show specific guidance.
func writeErrorCode(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": message, "code": code})
}

func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
