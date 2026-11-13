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
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

//go:embed all:web/dist
var webFS embed.FS

type app struct {
	db           *pgxpool.Pool
	secureCookie bool
	// installStep runs one recorded package install; tests replace it. Nil means the real one.
	installStep func(id int64)
	// snapshotRetry holds back scheduled snapshots of devices that just failed.
	snapshotRetry retryTracker
	// backupRetry does the same for scheduled configuration backups.
	backupRetry retryTracker
	// clientPolls remembers when each AP was last asked for its Wi-Fi clients.
	clientPolls pollTracker
	// usagePolls remembers when each device's interface counters were last read.
	usagePolls pollTracker
	// portClients holds the MACs each wired port last saw (in memory only).
	portClients portClientCache
	// usageOffload holds each device's flow offload flags (in memory only).
	usageOffload usageOffloadCache
	// usageNlbw remembers which routers have nlbwmon (memory only).
	usageNlbw usageNlbwCache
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
	// rdns names clients by reverse DNS of their IP when no DHCP host reports them.
	rdns reverseDNS
	// reservationDeps replaces the device-side effects of a reservation or pool change; tests
	// set it. Nil means a real SSH session and real snapshots.
	reservationDeps func(ctx context.Context, deviceID string) reservationDeps
	// autoRuns keeps one automatic-rule evaluation per router in flight (phase I3b).
	autoRuns autoRunTracker
	// staleRuns does the same for the stale-reservation rule.
	staleRuns autoRunTracker
	// planAutoRuns keeps one address-plan Auto evaluation per router in flight (phase I5).
	planAutoRuns autoRunTracker
	// guestPassLocks serialises guest key file changes per device (phase E3c).
	guestPassLocks keyedMutex
	// vlanPathLocks serialises tagged-path tests per router (V3).
	vlanPathLocks keyedMutex
	// vlanApplyLocks serialises router applies and undos per router (V4).
	vlanApplyLocks keyedMutex
	// vlanAPApplyLocks serialises access-point applies and undos (V5).
	vlanAPApplyLocks keyedMutex
	// vlanPathDeps replaces the device-side tagged-path test; tests set it.
	vlanPathDeps func(ctx context.Context, plan vlanPathPlan, userID string) (status, detail, cleanup string)
	// guestPassDeps replaces the device-side effects of a guest pass change; tests set it.
	guestPassDeps func(ctx context.Context, deviceID string) (pskDeps, string)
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
	// radius is nil unless OPENMANAGE_RADIUS_LISTEN is set.
	radius *radiusServer
}

type contextKey string

const userContextKey contextKey = "openmanage-user"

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

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dsn := env("DATABASE_URL", "postgres://openmanage:openmanage@localhost:5432/openmanage?sslmode=disable")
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
	defer pool.Close()

	if err = applyMigrations(ctx, pool); err != nil {
		log.Fatalf("database migration: %v", err)
	}
	if err = bootstrapAdmin(ctx, pool); err != nil {
		log.Fatalf("admin bootstrap: %v", err)
	}

	trustedProxies = parseTrustedProxies(env("OPENMANAGE_TRUSTED_PROXY", ""))
	a := &app{db: pool, secureCookie: strings.EqualFold(env("OPENMANAGE_COOKIE_SECURE", "false"), "true"), guestBot: newGuestBotManager()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/healthz", a.health)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("GET /api/auth/me", a.me)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("GET /api/audit", a.listAudit)
	mux.HandleFunc("GET /api/devices", a.listDevices)
	mux.HandleFunc("POST /api/devices", a.createDevice)
	mux.HandleFunc("GET /api/devices/{id}", a.getDevice)
	mux.HandleFunc("DELETE /api/devices/{id}", a.deleteDevice)
	mux.HandleFunc("PATCH /api/devices/{id}", a.updateDeviceRole)
	mux.HandleFunc("PUT /api/devices/{id}/wifi-absent", a.setWifiAbsent)
	mux.HandleFunc("GET /api/devices/{id}/wiring", a.getDeviceWiring)
	mux.HandleFunc("PUT /api/devices/{id}/wiring", a.putDeviceWiring)
	mux.HandleFunc("PATCH /api/devices/{id}/wiring/ports", a.patchDevicePortLabel)
	mux.HandleFunc("POST /api/devices/{id}/enroll", a.enrollDevice)
	mux.HandleFunc("POST /api/device-bootstrap/probe", a.bootstrapProbe)
	mux.HandleFunc("POST /api/device-bootstrap", a.bootstrapDevice)
	mux.HandleFunc("POST /api/devices/{id}/health-check", a.runDeviceHealthCheck)
	mux.HandleFunc("GET /api/devices/{id}/activity", a.deviceActivity)
	mux.HandleFunc("GET /api/maintenance-ops", a.listMaintenanceOps)
	mux.HandleFunc("GET /api/devices/{id}/maintenance-ops", a.listDeviceMaintenanceOps)
	mux.HandleFunc("POST /api/devices/{id}/maintenance", a.runMaintenanceOp)
	mux.HandleFunc("POST /api/devices/{id}/config-snapshots", a.captureConfigSnapshot)
	mux.HandleFunc("GET /api/devices/{id}/config-snapshots", a.listConfigSnapshots)
	mux.HandleFunc("GET /api/devices/{id}/config-snapshots/{snapshot}/changes", a.configSnapshotChanges)
	mux.HandleFunc("POST /api/devices/{id}/config-snapshots/{snapshot}/acknowledge", a.acknowledgeConfigDrift)
	mux.HandleFunc("POST /api/devices/{id}/backups", a.createDeviceBackup)
	mux.HandleFunc("GET /api/devices/{id}/backups", a.listDeviceBackups)
	mux.HandleFunc("POST /api/devices/{id}/backups/{backup}/download", a.downloadDeviceBackup)
	mux.HandleFunc("DELETE /api/devices/{id}/backups/{backup}", a.deleteDeviceBackup)
	mux.HandleFunc("POST /api/devices/{id}/backups/{backup}/restore", a.restoreDeviceBackup)
	mux.HandleFunc("GET /api/devices/{id}/restores", a.listDeviceRestores)
	mux.HandleFunc("POST /api/devices/{id}/firmware-inventory", a.captureFirmwareInventory)
	mux.HandleFunc("GET /api/devices/{id}/firmware-inventory", a.getFirmwareInventory)
	mux.HandleFunc("GET /api/devices/{id}/firmware-plan", a.getFirmwarePlan)
	mux.HandleFunc("GET /api/devices/{id}/firmware-stock-diff", a.getFirmwareStockDiff)
	mux.HandleFunc("GET /api/package-sources", a.listPackageSources)
	mux.HandleFunc("POST /api/package-sources", a.createPackageSource)
	mux.HandleFunc("POST /api/package-sources/{id}/confirm", a.confirmPackageSource)
	mux.HandleFunc("POST /api/package-sources/{id}/check-update", a.checkPackageSourceUpdate)
	mux.HandleFunc("DELETE /api/package-sources/{id}", a.deletePackageSource)
	mux.HandleFunc("GET /api/devices/{id}/firmware-upgrades", a.listFirmwareUpgrades)
	mux.HandleFunc("POST /api/devices/{id}/firmware-upgrades", a.startFirmwareUpgrade)
	mux.HandleFunc("POST /api/devices/{id}/firmware-upgrades/{job}/cancel", a.cancelFirmwareUpgrade)
	mux.HandleFunc("POST /api/devices/{id}/firmware-upgrades/{job}/flash", a.flashFirmwareUpgrade)
	mux.HandleFunc("POST /api/devices/{id}/firmware-upgrades/{job}/acknowledge", a.acknowledgeFirmwareUpgrade)
	mux.HandleFunc("GET /api/devices/{id}/package-set", a.getDevicePackageSet)
	mux.HandleFunc("PUT /api/devices/{id}/package-set", a.putDevicePackageSet)
	mux.HandleFunc("POST /api/devices/{id}/package-set/revisions/{revision}/restore", a.restoreDevicePackageSetRevision)
	mux.HandleFunc("GET /api/devices/{id}/package-installs", a.listPackageInstalls)
	mux.HandleFunc("POST /api/devices/{id}/package-installs", a.installPackageSource)
	mux.HandleFunc("GET /api/devices/{id}/package-removals", a.listPackageRemovals)
	mux.HandleFunc("POST /api/devices/{id}/package-removals", a.removeDevicePackage)
	mux.HandleFunc("GET /api/devices/{id}/wifi-package", a.getWifiPackagePreview)
	mux.HandleFunc("GET /api/devices/{id}/wifi-package-upgrades", a.listWifiPackageUpgrades)
	mux.HandleFunc("POST /api/devices/{id}/wifi-package-upgrades", a.startWifiPackageUpgrade)
	mux.HandleFunc("POST /api/devices/{id}/wifi-package-upgrades/{upgrade_id}/cancel", a.cancelWifiPackageUpgrade)
	mux.HandleFunc("GET /api/devices/{id}/package-reinstalls", a.getPackageReinstalls)
	mux.HandleFunc("GET /api/devices/{id}/package-reinstall-batches", a.listPackageReinstallBatches)
	mux.HandleFunc("POST /api/devices/{id}/package-reinstall-batches", a.startPackageReinstallBatch)
	mux.HandleFunc("GET /api/firmware/settings", a.getFirmwareSettings)
	mux.HandleFunc("PUT /api/firmware/settings", a.updateFirmwareSettings)
	mux.HandleFunc("GET /api/firmware/releases", a.listFirmwareReleases)
	mux.HandleFunc("GET /api/firmware/rollouts", a.listFirmwareRollouts)
	mux.HandleFunc("POST /api/firmware/rollouts", a.createFirmwareRollout)
	mux.HandleFunc("GET /api/firmware/rollouts/{rollout}", a.getFirmwareRollout)
	mux.HandleFunc("POST /api/firmware/rollouts/{rollout}/preview", a.previewFirmwareRollout)
	mux.HandleFunc("GET /api/firmware/rollouts/{rollout}/qualification-status", a.getFirmwareRolloutQualificationStatus)
	mux.HandleFunc("POST /api/firmware/rollouts/{rollout}/start", a.startFirmwareRollout)
	mux.HandleFunc("POST /api/firmware/rollouts/{rollout}/devices/{device}/prepare", a.prepareFirmwareRolloutDevice)
	mux.HandleFunc("POST /api/firmware/rollouts/{rollout}/advance", a.advanceFirmwareRollout)
	mux.HandleFunc("POST /api/firmware/rollouts/{rollout}/pause", a.pauseFirmwareRollout)
	mux.HandleFunc("POST /api/firmware/rollouts/{rollout}/resume", a.resumeFirmwareRollout)
	mux.HandleFunc("POST /api/firmware/rollouts/{rollout}/cancel", a.cancelFirmwareRollout)
	mux.HandleFunc("GET /api/firmware/hardware-qualifications", a.listFirmwareHardwareQualifications)
	mux.HandleFunc("POST /api/firmware/hardware-qualifications", a.createFirmwareHardwareQualification)
	mux.HandleFunc("GET /api/config-settings", a.listWritableSettings)
	mux.HandleFunc("GET /api/config-schema", a.getConfigSchema)
	mux.HandleFunc("GET /api/wifi/roaming-check", a.roamingCheck)
	mux.HandleFunc("POST /api/wifi/roaming-check/refresh", a.refreshRoamingCheck)
	mux.HandleFunc("GET /api/settings/best-practice", a.practiceCheck)
	mux.HandleFunc("POST /api/settings/best-practice/dismissals", a.practiceDismiss)
	mux.HandleFunc("DELETE /api/settings/best-practice/dismissals", a.practiceDismiss)
	mux.HandleFunc("POST /api/settings/best-practice/fix", a.practiceFixPreview)
	mux.HandleFunc("POST /api/settings/best-practice/undo", a.practiceUndoPreview)
	mux.HandleFunc("GET /api/wifi/advisor", a.wifiAdvisor)
	mux.HandleFunc("GET /api/wifi/advisor/radio-plan", a.wifiAdvisorRadioPlan)
	mux.HandleFunc("GET /api/attention", a.listAttention)
	mux.HandleFunc("POST /api/attention/{key}/dismiss", a.dismissAttention)
	mux.HandleFunc("DELETE /api/attention/{key}", a.restoreAttention)
	mux.HandleFunc("GET /api/wifi/roaming-learned", a.wifiRoamingLearned)
	mux.HandleFunc("GET /api/shared-settings", a.listSharedSettings)
	mux.HandleFunc("GET /api/shared-settings/drift", a.sharedSettingsDrift)
	mux.HandleFunc("GET /api/shared-wifi", a.listSharedWifi)
	mux.HandleFunc("PUT /api/shared-wifi", a.putSharedWifi)
	mux.HandleFunc("DELETE /api/shared-wifi", a.deleteSharedWifi)
	mux.HandleFunc("POST /api/shared-wifi/preview", a.previewSharedWifi)
	mux.HandleFunc("GET /api/shared-wifi/runs", a.listSharedWifiRuns)
	mux.HandleFunc("POST /api/shared-wifi/runs/{run}/apply", a.applySharedWifi)
	mux.HandleFunc("GET /api/shared-wifi/drift", a.sharedWifiDrift)
	mux.HandleFunc("GET /api/shared-settings/wifi", a.listWifiSharedSettings)
	mux.HandleFunc("POST /api/shared-settings/adopt", a.adoptSharedSetting)
	mux.HandleFunc("PUT /api/shared-settings", a.putSharedSetting)
	mux.HandleFunc("DELETE /api/shared-settings", a.deleteSharedSetting)
	mux.HandleFunc("POST /api/shared-settings/preview", a.previewSharedSettings)
	mux.HandleFunc("GET /api/shared-settings/runs", a.listSharedRuns)
	mux.HandleFunc("POST /api/shared-settings/runs/{run}/apply", a.applySharedSettings)
	mux.HandleFunc("POST /api/shared-settings/runs/{run}/undo", a.undoSharedSettings)
	mux.HandleFunc("GET /api/wifi/auto-channel", a.autoChannelStatus)
	mux.HandleFunc("PUT /api/wifi/auto-channel", a.updateAutoChannel)
	mux.HandleFunc("POST /api/wifi/auto-channel/preview", a.previewAutoChannel)
	mux.HandleFunc("POST /api/wifi/auto-channel/changes/{id}/revert", a.revertAutoChannel)
	mux.HandleFunc("POST /api/wifi/roaming-profile/preview", a.previewRoamingProfile)
	mux.HandleFunc("GET /api/wifi/roaming-profile/runs", a.listRoamingRuns)
	mux.HandleFunc("POST /api/wifi/roaming-profile/{run}/apply", a.applyRoamingProfile)
	mux.HandleFunc("POST /api/wifi/roaming-profile/{run}/undo", a.undoRoamingProfile)
	mux.HandleFunc("GET /api/guest-wifi", a.listGuestWifiGroups)
	mux.HandleFunc("POST /api/devices/{id}/wifi-secret", a.previewWifiSecret)
	mux.HandleFunc("GET /api/devices/{id}/wifi-secret", a.listWifiSecrets)
	mux.HandleFunc("POST /api/devices/{id}/wifi-secret/{change}/apply", a.applyWifiSecret)
	mux.HandleFunc("POST /api/devices/{id}/template/preview", a.previewDeviceTemplate)
	mux.HandleFunc("POST /api/devices/{id}/template", a.applyDeviceTemplate)
	mux.HandleFunc("GET /api/devices/{id}/template/runs", a.listDeviceTemplateRuns)
	mux.HandleFunc("POST /api/devices/{id}/template/runs/{run}/release-backup", a.releaseTemplateBackup)
	mux.HandleFunc("GET /api/devices/{id}/guest-wifi", a.listGuestWifi)
	mux.HandleFunc("GET /api/devices/{id}/guest-pass", a.guestPassPreviewHandler)
	mux.HandleFunc("GET /api/devices/{id}/guest-pass-keys", a.listGuestPassKeys)
	mux.HandleFunc("POST /api/devices/{id}/guest-pass-keys", a.createGuestPassKey)
	mux.HandleFunc("GET /api/devices/{id}/guest-pass-keys/{key}", a.getGuestPassKey)
	mux.HandleFunc("DELETE /api/devices/{id}/guest-pass-keys/{key}", a.removeGuestPassKey)
	mux.HandleFunc("GET /api/devices/{id}/guest-wifi/{section}/qr.svg", a.guestWifiQR)
	mux.HandleFunc("POST /api/devices/{id}/guest-wifi/{section}/send", a.sendGuestWifiQR)
	mux.HandleFunc("GET /api/chat-destinations", a.listChatDestinations)
	mux.HandleFunc("POST /api/chat-destinations", a.createChatDestination)
	mux.HandleFunc("PATCH /api/chat-destinations/{id}", a.updateChatDestination)
	mux.HandleFunc("DELETE /api/chat-destinations/{id}", a.deleteChatDestination)
	mux.HandleFunc("POST /api/chat-destinations/telegram/find-chats", a.findTelegramChats)
	mux.HandleFunc("GET /api/bot-chats/{destination}", a.listBotChatRoles)
	mux.HandleFunc("POST /api/bot-chats/{destination}", a.createBotChatRole)
	mux.HandleFunc("DELETE /api/bot-chats/{destination}/{chat}", a.deleteBotChatRole)
	mux.HandleFunc("GET /api/guest-bot", a.getGuestBot)
	mux.HandleFunc("PUT /api/guest-bot", a.putGuestBot)
	mux.HandleFunc("GET /api/network/topology", a.getNetworkTopology)
	mux.HandleFunc("GET /api/network/switches", a.listNetworkSwitches)
	mux.HandleFunc("POST /api/network/switches", a.createNetworkSwitch)
	mux.HandleFunc("PATCH /api/network/switches/{id}", a.updateNetworkSwitch)
	mux.HandleFunc("DELETE /api/network/switches/{id}", a.deleteNetworkSwitch)
	mux.HandleFunc("POST /api/network/vlan-plan", a.postVLANPlan)
	mux.HandleFunc("POST /api/network/vlan-path-tests/preview", a.previewVLANPathTest)
	mux.HandleFunc("POST /api/network/vlan-path-tests/{id}/run", a.runVLANPathTest)
	mux.HandleFunc("GET /api/network/vlan-path-tests", a.listVLANPathTests)
	mux.HandleFunc("POST /api/network/vlan-applies/preview", a.previewVLANApply)
	mux.HandleFunc("POST /api/network/vlan-applies/{id}/apply", a.applyVLANApply)
	mux.HandleFunc("POST /api/network/vlan-applies/{id}/undo", a.undoVLANApply)
	mux.HandleFunc("GET /api/network/vlan-applies", a.listVLANApplies)
	mux.HandleFunc("POST /api/network/vlan-ap-applies/preview", a.previewVLANAPApply)
	mux.HandleFunc("POST /api/network/vlan-ap-applies/{id}/apply", a.applyVLANAPApply)
	mux.HandleFunc("POST /api/network/vlan-ap-applies/{id}/undo", a.undoVLANAPApply)
	mux.HandleFunc("GET /api/network/vlan-ap-applies", a.listVLANAPApplies)
	mux.HandleFunc("POST /api/network/vlan-ssid-applies/preview", a.previewVLANSSID)
	mux.HandleFunc("POST /api/network/vlan-ssid-applies/{id}/apply", a.applyVLANSSID)
	mux.HandleFunc("POST /api/network/vlan-ssid-applies/{id}/undo", a.undoVLANSSID)
	mux.HandleFunc("GET /api/network/vlan-ssid-applies", a.listVLANSSID)
	mux.HandleFunc("GET /api/ipam", a.listIPAM)
	mux.HandleFunc("GET /api/ipam/free", a.ipamFreeAddressHandler)
	mux.HandleFunc("GET /api/ipam/pool-suggestions", a.listPoolSuggestions)
	mux.HandleFunc("PUT /api/ipam/notes/{ip}", a.putIPAMNote)
	mux.HandleFunc("POST /api/devices/{id}/dhcp-reservations/preview", a.previewDHCPReservation)
	mux.HandleFunc("GET /api/devices/{id}/dhcp-reservation-changes", a.listDHCPReservationChanges)
	mux.HandleFunc("POST /api/dhcp-reservation-changes/{change}/apply", a.applyDHCPReservation)
	mux.HandleFunc("POST /api/devices/{id}/dhcp-reservation-changes/{change}/undo", a.undoDHCPReservation)
	mux.HandleFunc("GET /api/ipam/plan", a.getIPAMPlan)
	mux.HandleFunc("GET /api/devices/{id}/dhcp-check", a.getDHCPCheck)
	mux.HandleFunc("PUT /api/devices/{id}/ipam-plan/roles/{name}", a.putPlanRole)
	mux.HandleFunc("DELETE /api/devices/{id}/ipam-plan/roles/{name}", a.deletePlanRole)
	mux.HandleFunc("PUT /api/devices/{id}/ipam-plan/tags", a.putPlanTag)
	mux.HandleFunc("GET /api/ipam/plan/auto", a.listPlanAuto)
	mux.HandleFunc("PUT /api/devices/{id}/ipam-plan/auto", a.putPlanAuto)
	mux.HandleFunc("DELETE /api/ipam/plan/auto-changes/{id}", a.forgetPlanAutoChange)
	mux.HandleFunc("GET /api/ipam/auto", a.listAutoIPAM)
	mux.HandleFunc("PUT /api/devices/{id}/ipam-auto-rule", a.putAutoRule)
	mux.HandleFunc("GET /api/ipam/stale-rules", a.listStaleRules)
	mux.HandleFunc("PUT /api/devices/{id}/ipam-stale-rule", a.putStaleRule)
	mux.HandleFunc("POST /api/ipam/auto-changes/{id}/undo", a.undoAutoChange)
	mux.HandleFunc("POST /api/ipam/auto-changes/{id}/rearm", a.rearmAutoChange)
	mux.HandleFunc("GET /api/devices/{id}/settings", a.getDeviceSettings)
	mux.HandleFunc("GET /api/devices/{id}/config-changes", a.listConfigChanges)
	mux.HandleFunc("POST /api/devices/{id}/config-changes", a.previewConfigChange)
	mux.HandleFunc("POST /api/devices/{id}/config-changes/{change}/apply", a.applyConfigChange)
	mux.HandleFunc("GET /api/devices/{id}/config-change-batches", a.listConfigChangeBatches)
	mux.HandleFunc("POST /api/devices/{id}/config-change-batches", a.previewConfigChangeBatch)
	mux.HandleFunc("POST /api/devices/{id}/config-change-batches/{change}/apply", a.applyConfigChangeBatch)
	mux.HandleFunc("POST /api/devices/{id}/config-change-batches/{change}/undo", a.undoBatchPreview)
	mux.HandleFunc("POST /api/auth/password", a.changeOwnPassword)
	mux.HandleFunc("GET /api/users", a.listUsers)
	mux.HandleFunc("POST /api/users", a.createUser)
	mux.HandleFunc("PATCH /api/users/{id}", a.updateUser)
	mux.HandleFunc("POST /api/users/{id}/password", a.resetUserPassword)
	mux.HandleFunc("GET /api/network-users", a.listNetworkUsers)
	mux.HandleFunc("POST /api/network-users", a.createNetworkUser)
	mux.HandleFunc("PATCH /api/network-users/{id}", a.updateNetworkUser)
	mux.HandleFunc("POST /api/network-users/{id}/password", a.resetNetworkUserPassword)
	mux.HandleFunc("GET /api/radius", a.getRADIUSStatus)
	mux.HandleFunc("PUT /api/radius/settings", a.updateRADIUSSettings)
	mux.HandleFunc("GET /api/radius/ca.pem", a.downloadRADIUSCA)
	mux.HandleFunc("GET /api/radius/apple-profile", a.downloadAppleWiFiProfile)
	mux.HandleFunc("POST /api/devices/{id}/radius-secret", a.rotateRADIUSSecret)
	mux.HandleFunc("DELETE /api/devices/{id}/radius-secret", a.deleteRADIUSSecret)
	mux.HandleFunc("GET /api/floor-plan", a.getFloorPlan)
	mux.HandleFunc("PUT /api/floor-plan", a.putFloorPlan)
	mux.HandleFunc("GET /api/floor-plan/image", a.getFloorPlanImage)
	mux.HandleFunc("PUT /api/floor-plan/image", a.putFloorPlanImage)
	mux.HandleFunc("DELETE /api/floor-plan/image", a.deleteFloorPlanImage)
	mux.HandleFunc("GET /api/wifi-clients", a.listWifiClients)
	mux.HandleFunc("GET /api/wifi-clients/status", a.wifiPollStatus)
	mux.HandleFunc("PATCH /api/wifi-clients/{id}", a.updateWifiClient)
	mux.HandleFunc("DELETE /api/wifi-clients", a.clearWifiClients)
	mux.HandleFunc("GET /api/wifi-client-events", a.listWifiClientEvents)
	mux.HandleFunc("GET /api/wifi/room-stays", a.wifiRoomStays)
	mux.HandleFunc("GET /api/wifi/calibration", a.listCalibration)
	mux.HandleFunc("POST /api/wifi/calibration", a.addCalibration)
	mux.HandleFunc("DELETE /api/wifi/calibration", a.resetCalibration)
	mux.HandleFunc("GET /api/home-assistant", a.getHomeAssistant)
	mux.HandleFunc("PUT /api/home-assistant", a.putHomeAssistant)
	mux.HandleFunc("POST /api/home-assistant/test", a.testHomeAssistant)
	mux.HandleFunc("GET /api/home-assistant/api", a.getHAAPI)
	mux.HandleFunc("PUT /api/home-assistant/api", a.putHAAPI)
	mux.HandleFunc("POST /api/home-assistant/api/sync", a.syncHAAPI)
	mux.HandleFunc("PUT /api/home-assistant/api/areas/{id}", a.putHAAPIArea)
	mux.HandleFunc("PUT /api/home-assistant/api/anchors/{id}", a.putHAAPIAnchor)
	mux.HandleFunc("GET /api/monitoring/settings", a.getMonitoringSettings)
	mux.HandleFunc("PUT /api/monitoring/settings", a.updateMonitoringSettings)
	mux.HandleFunc("GET /api/monitoring/history", a.listMonitoringHistory)
	mux.HandleFunc("GET /api/usage", a.getUsage)
	mux.HandleFunc("GET /api/usage/clients", a.getClientUsage)
	mux.HandleFunc("GET /api/usage/devices", a.getDeviceUsage)
	mux.HandleFunc("DELETE /api/usage", a.clearUsage)
	radiusDone := make(chan struct{})
	if addr := strings.TrimSpace(env("OPENMANAGE_RADIUS_LISTEN", "")); addr != "" {
		key, keyErr := encryptionKey()
		if keyErr != nil {
			log.Fatalf("RADIUS listener: %v", keyErr)
		}
		conn, listenErr := net.ListenPacket("udp", addr)
		if listenErr != nil {
			log.Fatalf("RADIUS listener: %v", listenErr)
		}
		cert, info, certErr := ensureRADIUSCertificate(ctx, pool, key)
		if certErr != nil {
			log.Fatalf("RADIUS certificate: %v", certErr)
		}
		log.Printf("RADIUS CA fingerprint %s; server certificate valid until %s", info.CAFingerprint, info.ServerNotAfter.Format(time.DateOnly))
		a.radius = newRADIUSServer(pool, key, addr, cert)
		log.Printf("RADIUS listening on udp %s", addr)
		go func() {
			defer close(radiusDone)
			a.radius.serve(ctx, conn)
		}()
	} else {
		close(radiusDone)
	}
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		a.monitorLoop(ctx)
	}()
	go a.recoverFirmwareUpgradesAtStartup(ctx)
	go a.recoverPackageInstallsAtStartup(ctx)
	go a.recoverPackageRemovalsAtStartup(ctx)
	go a.recoverWifiPackageUpgradesAtStartup(ctx)
	go a.recoverPackageReinstallBatchesAtStartup(ctx)
	go a.recoverChangeRunsAtStartup(ctx)
	go a.reconcileAddressMovesAtStartup(ctx)
	// Guest pass expiry and the guest bot supervisor are no-ops when not configured.
	go a.guestPassExpiryLoop(ctx)
	go a.guestBotLoop(ctx)

	handler := securityHeadersWith(frontendFallback(apiDeadline(a.authMiddleware(mux))), a.secureCookie)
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
		if e := srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			log.Fatalf("HTTP server: %v", e)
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
	select {
	case <-radiusDone:
	case <-monitorWait.Done():
		log.Printf("RADIUS listener did not stop before timeout")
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
	if username == "" || len(password) < 12 || strings.Contains(strings.ToLower(password), "replace-with") {
		return errors.New("no users exist: set OPENMANAGE_ADMIN_USERNAME and OPENMANAGE_ADMIN_PASSWORD (at least 12 characters) for first startup")
	}
	if len(password) > 72 {
		return errors.New("OPENMANAGE_ADMIN_PASSWORD must be no more than 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "INSERT INTO users(username,password_hash,role) VALUES($1,$2,'admin') ON CONFLICT (username) DO NOTHING", username, string(hash))
	if err != nil {
		return err
	}
	log.Printf("created initial OpenManage administrator %q", username)
	return nil
}

func (a *app) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/healthz" || r.URL.Path == "/api/auth/login" {
			next.ServeHTTP(w, r)
			return
		}
		cookie, err := r.Cookie("om_session")
		if err != nil || cookie.Value == "" {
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

// requireAnyRole enforces authorization at the API boundary; UI visibility is not a security control.
func requireAnyRole(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return false
	}
	for _, role := range allowed {
		if user.Role == role {
			return true
		}
	}
	writeError(w, http.StatusForbidden, "insufficient role for this action")
	return false
}

func (a *app) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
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
	err := a.db.QueryRow(r.Context(), "SELECT id::text,username,role,password_hash FROM users WHERE username=$1 AND disabled_at IS NULL", in.Username).
		Scan(&user.ID, &user.Username, &user.Role, &passwordHash)
	if err != nil {
		// Same bcrypt work for an unknown name, so the response time does not reveal it.
		passwordHash = dummyPasswordHash()
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(in.Password)) != nil || err != nil {
		loginAttempts.recordFailure(clientIP, time.Now())
		loginAttempts.recordFailure(nameKey, time.Now())
		time.Sleep(300 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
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
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "csrf_token": csrfToken})
}

func (a *app) me(w http.ResponseWriter, r *http.Request) {
	user, ok := r.Context().Value(userContextKey).(authUser)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	cookie, err := r.Cookie("om_csrf")
	if err != nil || cookie.Value == "" {
		writeError(w, http.StatusUnauthorized, "session requires login")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "csrf_token": cookie.Value})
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
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "ok"})
}

func (a *app) listDevices(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT `+deviceColumns+` FROM devices ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not query devices")
		return
	}
	defer rows.Close()
	out := make([]device, 0)
	for rows.Next() {
		var d device
		if err := rows.Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.HasKey, &d.WifiAbsent); err != nil {
			writeError(w, http.StatusInternalServerError, "could not read devices")
			return
		}
		d.Enrollable = isPrivateDeviceIP(d.Address)
		out = append(out, d)
	}
	if rows.Err() != nil {
		writeError(w, http.StatusInternalServerError, "could not read devices")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *app) createDevice(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin", "operator") {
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
	var d device
	err = tx.QueryRow(r.Context(), `INSERT INTO devices(name,address,model,firmware,status,role,dhcp_host) VALUES($1,$2,$3,$4,'unknown',$5,$6) RETURNING id::text,name,address,model,firmware,status,last_seen_at,created_at,FALSE,role,dhcp_host,FALSE`, in.Name, in.Address, in.Model, in.Firmware, in.Role, in.DHCPHost).
		Scan(&d.ID, &d.Name, &d.Address, &d.Model, &d.Firmware, &d.Status, &d.LastSeenAt, &d.CreatedAt, &d.ConfigDrift, &d.Role, &d.DHCPHost, &d.WifiAbsent)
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
	if errors.Is(err, pgx.ErrNoRows) || err != nil {
		writeError(w, http.StatusNotFound, "device not found")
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
	if !requireAnyRole(w, r, "admin") {
		return
	}
	id := r.PathValue("id")
	if !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	var req deleteDeviceRequest
	if r.ContentLength != 0 {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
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
	busy, err := vlanDeviceBusy(r.Context(), tx, id)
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
	if err = insertAuditEvent(r.Context(), tx, user.ID, "device.delete", "device", id, map[string]any{"id": id, "backups_deleted": backups}); err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete device and record audit event")
		return
	}
	a.radius.invalidateClients()
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) listAudit(w http.ResponseWriter, r *http.Request) {
	if !requireAnyRole(w, r, "admin") {
		return
	}
	rows, err := a.db.Query(r.Context(), `
		SELECT e.id, COALESCE(u.username,'system'),e.action,e.resource_type,e.resource_id::text,e.details,e.created_at
		FROM audit_events e LEFT JOIN users u ON u.id=e.user_id
		ORDER BY e.created_at DESC LIMIT 100`)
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

func securityHeaders(next http.Handler) http.Handler { return securityHeadersWith(next, false) }

// securityHeadersWith adds HSTS when the deployment serves cookies as Secure (HTTPS).
func securityHeadersWith(next http.Handler, hsts bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hsts {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; font-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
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
func decodeJSONBody(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errTrailingJSON
	}
	return nil
}

// apiDeadline gives every API request a context deadline so database queries and
// device operations cannot outlive the HTTP write timeout.
func apiDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		timeout := apiRequestTimeout
		if isBackupCreate(r) {
			timeout = backupJobTimeout
		}
		if isPackageSourceCreate(r) {
			timeout = packageRequestTimeout
		}
		if isAutoChannelLong(r) {
			timeout = acRequestTimeout
		}
		if isConfigBatchApply(r) {
			timeout = configBatchApplyTimeout
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// isConfigBatchApply matches POST /api/devices/{id}/config-change-batches/{change}/apply,
// which may re-address and then reconnect to the device before it can answer.
func isConfigBatchApply(r *http.Request) bool {
	p := r.URL.Path
	return r.Method == http.MethodPost && strings.HasPrefix(p, "/api/devices/") &&
		strings.HasSuffix(p, "/apply") && strings.Contains(p, "/config-change-batches/") && strings.Count(p, "/") == 6
}

// isBackupCreate matches POST /api/devices/{id}/backups, the one request that may outlast
// apiRequestTimeout because building an archive on a slow device takes long.
func isBackupCreate(r *http.Request) bool {
	p := r.URL.Path
	return r.Method == http.MethodPost && strings.HasPrefix(p, "/api/devices/") && strings.HasSuffix(p, "/backups") &&
		strings.Count(p, "/") == 4
}

func writeJSON(w http.ResponseWriter, status int, v any) {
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
