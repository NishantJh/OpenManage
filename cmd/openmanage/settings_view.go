package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/settingscatalog"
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

type deviceWifiCapabilities struct {
	WpadVariant      string `json:"wpad_variant"`
	WpadPackage      string `json:"wpad_package,omitempty"`
	SupportsWPA3     bool   `json:"supports_wpa3"`
	SupportsOWE      bool   `json:"supports_owe"`
	WpadReason       string `json:"wpad_reason,omitempty"`
	SmartHomeClients int    `json:"smart_home_clients,omitempty"`
}

type deviceSettings struct {
	DeviceID   string    `json:"device_id"`
	CapturedAt time.Time `json:"captured_at"`
	// ReadAt is when a device last returned this configuration; ReadSource is who read it
	// (poll, backup, refresh, apply, outside_change). The page shows both as a freshness line.
	ReadAt           time.Time                  `json:"read_at"`
	ReadSource       string                     `json:"read_source"`
	Packages         map[string]settingsPackage `json:"packages"`
	WifiCapabilities *deviceWifiCapabilities    `json:"wifi_capabilities,omitempty"`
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
	ds := buildDeviceSettings(deviceID, sc, address, key, canDo(user.Role, "edit_settings_fields"))
	info := a.deviceWifiPackageInfo(ctx, deviceID)
	smartHome := a.deviceSmartHomeClientCount(ctx)
	ds.Fields = applyWifiSecurityCapabilities(ds.Fields, sc.Cfg, info)
	ds.WifiCapabilities = deviceWifiCapabilitiesFor(info, smartHome)
	writeJSON(w, http.StatusOK, ds)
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
	for _, list := range [][]settingField{fields, interfaces, dhcp, firewall} {
		settingscatalog.TagFields(list)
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

// devicePackageNames lists the installed package names. The store bucket
// (device / package, written by refresh and inventory ingest) is read first; the
// newest firmware inventory is only a fallback for devices the store has not seen.
// The bool is false when neither source knows the device's packages.
func (a *app) devicePackageNames(ctx context.Context, deviceID string) ([]string, bool) {
	if a == nil || a.db == nil {
		return nil, false
	}
	var names []string
	if rows, err := a.db.Query(ctx, `SELECT key FROM device_records WHERE device_id=$1 AND category='device' AND entity='package'`, deviceID); err == nil {
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				names = append(names, k)
			}
		}
		if rows.Err() != nil {
			names = nil
		}
		rows.Close()
	}
	if len(names) > 0 {
		return names, true
	}
	var raw []byte
	if err := a.db.QueryRow(ctx, `SELECT manifest FROM firmware_inventories WHERE device_id=$1 ORDER BY captured_at DESC, id DESC LIMIT 1`, deviceID).Scan(&raw); err != nil {
		return nil, false
	}
	var m firmwareManifest
	if json.Unmarshal(raw, &m) != nil {
		return nil, false
	}
	for _, p := range m.Packages {
		names = append(names, p.Name)
	}
	return names, true
}

func (a *app) deviceHasPackage(ctx context.Context, deviceID, name string) bool {
	names, _ := a.devicePackageNames(ctx, deviceID)
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

func (a *app) deviceWifiPackageInfo(ctx context.Context, deviceID string) wifiPackageInfo {
	names, ok := a.devicePackageNames(ctx, deviceID)
	if !ok {
		return wifiPackageInfo{Variant: variantUnknown}
	}
	return classifyHostapd(names)
}

func (a *app) deviceSmartHomeClientCount(ctx context.Context) int {
	if a == nil || a.db == nil {
		return 0
	}
	rows, err := a.db.Query(ctx, `SELECT COALESCE(NULLIF(label,''),dhcp_name) FROM wifi_clients WHERE NOT hidden`)
	if err != nil {
		return 0
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil && classifyClientType(name) == clientTypeSmart {
			count++
		}
	}
	if rows.Err() != nil {
		return 0
	}
	return count
}

func deviceWifiCapabilitiesFor(info wifiPackageInfo, smartHomeClients int) *deviceWifiCapabilities {
	restricted := info.Variant == variantMini || info.Variant == variantBasic
	unknown := info.Variant != variantFull && !restricted
	caps := &deviceWifiCapabilities{
		WpadVariant:      string(info.Variant),
		WpadPackage:      info.Package,
		SupportsWPA3:     info.Variant == variantFull,
		SupportsOWE:      info.Variant == variantFull,
		SmartHomeClients: smartHomeClients,
	}
	if restricted {
		caps.WpadReason = "WPA3 and open-encrypted (OWE) need a full wpad package (such as wpad-mbedtls or wpad-openssl). Upgrade the Wi-Fi package on the Updates page."
	} else if unknown {
		caps.WpadReason = "This device's Wi-Fi package could not be confirmed yet; refresh the device before enabling WPA3 or open-encrypted (OWE)."
	}
	return caps
}

func applyWifiSecurityCapabilities(fields []settingField, cfg uciConfig, info wifiPackageInfo) []settingField {
	if info.Variant == variantFull {
		return fields
	}
	unknown := info.Variant != variantMini && info.Variant != variantBasic
	out := append([]settingField(nil), fields...)
	for i := range out {
		f := &out[i]
		if f.Config != "wireless" || f.Option != "encryption" {
			continue
		}
		cur := strings.TrimSpace(cfg["wireless."+f.Section+".encryption"])
		filtered := make([]string, 0, len(f.Options))
		for _, opt := range f.Options {
			if (opt == "sae" || opt == "sae-mixed" || opt == "owe") && opt != cur {
				continue
			}
			filtered = append(filtered, opt)
		}
		f.Options = filtered
		if !strings.Contains(f.Help, "are hidden") {
			if unknown {
				f.Help = strings.TrimSpace(f.Help) + " WPA3 and open encrypted (OWE) are hidden until the device's Wi-Fi package is confirmed."
			} else {
				f.Help = strings.TrimSpace(f.Help) + " WPA3 and open encrypted (OWE) are hidden because this device runs a limited wpad package."
			}
		}
	}
	return out
}
