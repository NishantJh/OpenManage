package main

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// settingsExportOperation names the settings view for role checks: it is admin-only because
// the stored configuration holds every option. Other writers also use it as the live full
// export (preview, apply checks). The view itself redacts secret-looking values.
var settingsExportOperation = operation{
	Name: "uci_export", Label: "Configuration export", Class: operationRead,
	Roles: rolesAdmin, Timeout: healthCheckTimeout, OutputLimit: configExportLimit,
	Audit: auditBestEffort, command: "uci export",
}

type settingsOption struct {
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"`
	Secret bool   `json:"secret"`
}

type settingsSection struct {
	Name    string           `json:"name"`
	Type    string           `json:"type"`
	Options []settingsOption `json:"options"`
}

type settingsPackage struct {
	// Version is a keyed digest of the package's values, for detecting that the
	// device changed after the page loaded. It is computed over the unredacted
	// values, so it also covers secret options.
	Version  string            `json:"version"`
	Sections []settingsSection `json:"sections"`
}

type deviceSettings struct {
	DeviceID   string    `json:"device_id"`
	CapturedAt time.Time `json:"captured_at"`
	// ReadAt is when a device last returned this configuration; ReadSource is who read it
	// (poll, backup, refresh, apply, outside_change). The page shows both as a freshness line.
	ReadAt     time.Time                  `json:"read_at"`
	ReadSource string                     `json:"read_source"`
	Packages   map[string]settingsPackage `json:"packages"`
	// Fields are the per-device Wi-Fi fields that the fixed schema cannot list.
	Fields []settingField `json:"fields"`
	// InterfaceFields are the live network interfaces, with management-address edits held back.
	InterfaceFields []settingField `json:"interface_fields"`
	// DHCPFields are the live dnsmasq and DHCP pool fields.
	DHCPFields []settingField `json:"dhcp_fields"`
	// FirewallFields are the policy fields of the live firewall zones, by zone name.
	FirewallFields []settingField `json:"firewall_fields"`
}

// getDeviceSettings serves the settings view from the store (docs/settings-full.md 6.1): the
// device's newest stored configuration, grouped by package, secrets redacted. It opens no SSH
// session, so an offline device still shows its settings. The page calls
// POST /api/devices/{id}/refresh to bring the store up to date; read_at says how fresh it is.
func (a *app) getDeviceSettings(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	if !validUUID(deviceID) {
		writeError(w, http.StatusBadRequest, "invalid device ID")
		return
	}
	if !requireOperationRoles(w, r, []operation{settingsExportOperation}) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()
	var address string
	if err := a.db.QueryRow(ctx, `SELECT address FROM devices WHERE id=$1`, deviceID).Scan(&address); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "could not load the device")
		return
	}
	sc, found, err := a.stateConfigOf(ctx, deviceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "the stored configuration could not be read")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "No configuration has been read from this device yet. Use Refresh, or check that the device is reachable.")
		return
	}
	key, err := encryptionKey()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "SSH operations are disabled: server encryption key is not configured")
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	writeJSON(w, http.StatusOK, buildDeviceSettings(deviceID, sc, address, key, canDo(user.Role, "edit_settings_fields")))
}

// buildDeviceSettings turns a stored configuration into the settings view. It is pure: no
// network, no database.
func buildDeviceSettings(deviceID string, sc stateConfig, address string, key []byte, canEdit bool) deviceSettings {
	cfg := sc.Cfg
	fields := wirelessFields(cfg)
	for i := range fields {
		fields[i].Editable = canEdit && batchEditableField(fields[i])
	}
	interfaces := interfaceFields(cfg, address)
	for i := range interfaces {
		interfaces[i].Editable = canEdit &&
			(batchEditableField(interfaces[i]) || (interfaces[i].Management && addressEditableField(interfaces[i])))
	}
	dhcp := dhcpFields(cfg)
	for i := range dhcp {
		dhcp[i].Editable = canEdit && batchEditableField(dhcp[i])
	}
	firewall := firewallFields(cfg)
	for i := range firewall {
		firewall[i].Editable = canEdit && batchEditableField(firewall[i])
	}
	return deviceSettings{
		DeviceID: deviceID, CapturedAt: sc.ReadAt, ReadAt: sc.ReadAt, ReadSource: sc.Source,
		Packages: groupSettings(cfg, key), Fields: fields, InterfaceFields: interfaces, DHCPFields: dhcp, FirewallFields: firewall,
	}
}

// groupSettings turns a parsed UCI export into per-package sections with secret
// values redacted and a keyed version token per package.
func groupSettings(cfg uciConfig, key []byte) map[string]settingsPackage {
	types := map[string]map[string]string{}              // package -> section -> type
	options := map[string]map[string]map[string]string{} // package -> section -> option -> value
	for path, value := range cfg {
		parts := strings.Split(path, ".")
		switch len(parts) {
		case 2:
			if types[parts[0]] == nil {
				types[parts[0]] = map[string]string{}
			}
			types[parts[0]][parts[1]] = value
		case 3:
			if options[parts[0]] == nil {
				options[parts[0]] = map[string]map[string]string{}
			}
			if options[parts[0]][parts[1]] == nil {
				options[parts[0]][parts[1]] = map[string]string{}
			}
			options[parts[0]][parts[1]][parts[2]] = value
		}
	}
	pkgs := map[string]settingsPackage{}
	for pkg, sections := range types {
		sp := settingsPackage{}
		sp.Version = packageSettingsVersion(cfg, pkg, key)
		names := make([]string, 0, len(sections))
		for name := range sections {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			sec := settingsSection{Name: name, Type: sections[name]}
			opts := options[pkg][name]
			optNames := make([]string, 0, len(opts))
			for o := range opts {
				optNames = append(optNames, o)
			}
			sort.Strings(optNames)
			for _, o := range optNames {
				so := settingsOption{Name: o}
				if secretOptionName(o) || hasURLCredentials(opts[o]) {
					so.Secret = true
				} else {
					so.Value = opts[o]
				}
				sec.Options = append(sec.Options, so)
			}
			sp.Sections = append(sp.Sections, sec)
		}
		pkgs[pkg] = sp
	}
	return pkgs
}

// packageSettingsVersion covers every exported path in a UCI package, including
// section types and empty sections. Length-prefixing prevents values containing
// delimiters or newlines from making distinct configurations hash identically.
func packageSettingsVersion(cfg uciConfig, pkg string, key []byte) string {
	prefix := pkg + "."
	paths := make([]string, 0)
	for path := range cfg {
		if strings.HasPrefix(path, prefix) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	var canonical strings.Builder
	canonical.WriteString(strconv.Itoa(len(paths)))
	canonical.WriteByte(':')
	for _, path := range paths {
		value := cfg[path]
		canonical.WriteString(strconv.Itoa(len(path)))
		canonical.WriteByte(':')
		canonical.WriteString(path)
		canonical.WriteString(strconv.Itoa(len(value)))
		canonical.WriteByte(':')
		canonical.WriteString(value)
	}
	return keyedDigest(key, "openmanage:settings-version:v2", canonical.String())
}
