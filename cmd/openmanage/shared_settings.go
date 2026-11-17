package main

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Shared settings (plan.md Section 14, slice S1). A profile entry is one curated safe setting
// key with a value and a scope: all devices, a role (router or ap) or one device; the narrowest
// scope wins. The profile is stored in shared_settings. docs/settings.md has the
// full model. S1 carries timezone, zone name and NTP only; the DNS domain waits for DNS-service
// detection. Management and disruptive keys stay per-device.

const (
	sharedBodyLimit = 8 * 1024
	scopeAll        = "all"
	scopeRole       = "role"
	scopeDevice     = "device"
)

type sharedSetting struct {
	Key       string    `json:"key"`
	ScopeKind string    `json:"scope_kind"`
	ScopeRef  string    `json:"scope_ref"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// sharedItem is one option change on one device. Before is nil when the option was absent;
// After is nil when an undo deletes the option.
type sharedItem struct {
	Setting string  `json:"setting"`
	Label   string  `json:"label"`
	Before  *string `json:"before"`
	After   *string `json:"after"`
}

type sharedKeyInfo struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	Help  string `json:"help"`
}

func sharedScopeLabel(key string) string {
	if wk, ok := parseWifiSharedKey(key); ok {
		return wk.SSID + " (" + wk.Band + ") " + wk.Option
	}
	f, _ := settingsField(key)
	return f.Label
}

type sharedResolution struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Key        string `json:"key"`
	Label      string `json:"label"`
	Value      string `json:"value"`
	ScopeKind  string `json:"scope_kind"`
	ScopeRef   string `json:"scope_ref"`
	Reason     string `json:"reason"`
}

type wifiSharedNetwork struct {
	Key         string   `json:"key"`
	SSID        string   `json:"ssid"`
	Band        string   `json:"band"`
	DeviceNames []string `json:"device_names"`
}

// wifiNetworkIdentities lists the SSID and band of every access-point interface in a
// configuration. The identity is stable across devices; the section name is not.
func wifiNetworkIdentities(cfg uciConfig) []wifiSharedNetwork {
	seen := map[string]*wifiSharedNetwork{}
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
			continue
		}
		if mode := cfg[path+".mode"]; mode != "" && mode != "ap" {
			continue
		}
		ssid := cfg[path+".ssid"]
		if ssid == "" {
			continue
		}
		band := radioBand(cfg, "wireless."+cfg[path+".device"])
		key := wifiSharedKeyFor(ssid, band, "ieee80211w")
		if _, ok := parseWifiSharedKey(key); !ok {
			continue
		}
		if seen[key] == nil {
			seen[key] = &wifiSharedNetwork{Key: key, SSID: ssid, Band: band}
		}
	}
	out := make([]wifiSharedNetwork, 0, len(seen))
	for _, n := range seen {
		out = append(out, *n)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SSID != out[j].SSID {
			return out[i].SSID < out[j].SSID
		}
		return out[i].Band < out[j].Band
	})
	return out
}

type sharedDriftItem struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Profile string  `json:"profile"`
	Current *string `json:"current"`
}

type sharedDriftEntry struct {
	DeviceID   string            `json:"device_id"`
	DeviceName string            `json:"device_name"`
	Role       string            `json:"role"`
	Status     string            `json:"status"` // in_sync, drifted, no_snapshot, no_profile, unreadable
	Reason     string            `json:"reason,omitempty"`
	SnapshotAt *time.Time        `json:"snapshot_at,omitempty"`
	Items      []sharedDriftItem `json:"items"`
}

// planSharedDrift compares the resolved profile with the device's latest stored snapshot.
// It is a cheap read-only view; the fleet preview still reads the live device before apply.
func planSharedDrift(d sharedDevice, cfg uciConfig, profile []sharedSetting) sharedDriftEntry {
	e := sharedDriftEntry{DeviceID: d.ID, DeviceName: d.Name, Role: d.Role, Items: []sharedDriftItem{}}
	drifted := false
	for _, key := range sharedSettingKeys {
		want, ok := resolveShared(profile, key, d.Role, d.ID)
		if !ok {
			continue
		}
		f, ok := sharedDeviceField(key, cfg)
		if !ok {
			continue
		}
		cur, exists := readSettingFromConfig(cfg, f)
		item := sharedDriftItem{Key: key, Label: f.Label, Profile: want}
		if exists {
			item.Current = strPtr(cur)
		}
		if !exists || cur != want {
			drifted = true
		}
		e.Items = append(e.Items, item)
	}
	switch {
	case len(e.Items) == 0:
		e.Status = "no_profile"
		e.Reason = "No shared setting applies to this device."
	case drifted:
		e.Status = "drifted"
	default:
		e.Status = "in_sync"
	}
	return e
}

func (a *app) sharedSettingsDrift(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "shared_settings_drift") {
		return
	}
	profile, err := a.loadSharedProfile(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared settings")
		return
	}
	devices, err := a.loadSharedDevices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	out := []sharedDriftEntry{}
	for _, d := range devices {
		cfg, captured, found, err := a.latestSnapshotConfig(r.Context(), d.ID)
		if err != nil {
			out = append(out, sharedDriftEntry{DeviceID: d.ID, DeviceName: d.Name, Role: d.Role, Status: "unreadable", Reason: "The latest configuration snapshot could not be read.", Items: []sharedDriftItem{}})
			continue
		}
		if !found {
			out = append(out, sharedDriftEntry{DeviceID: d.ID, DeviceName: d.Name, Role: d.Role, Status: "no_snapshot", Reason: "No configuration snapshot is stored for this device yet.", Items: []sharedDriftItem{}})
			continue
		}
		e := planSharedDrift(d, cfg, profile)
		e.SnapshotAt = &captured
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

// listWifiSharedSettings serves GET /api/shared-settings/wifi: the networks that can carry
// a Wi-Fi shared key and the Wi-Fi entries already in the profile.
func (a *app) listWifiSharedSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_wifi_shared_settings") {
		return
	}
	profile, err := a.loadSharedProfile(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared settings")
		return
	}
	devices, err := a.loadSharedDevices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	byKey := map[string]*wifiSharedNetwork{}
	for _, d := range devices {
		cfg, _, found, err := a.latestSnapshotConfig(r.Context(), d.ID)
		if err != nil || !found {
			continue
		}
		for _, n := range wifiNetworkIdentities(cfg) {
			if byKey[n.Key] == nil {
				byKey[n.Key] = &wifiSharedNetwork{Key: n.Key, SSID: n.SSID, Band: n.Band}
			}
			byKey[n.Key].DeviceNames = append(byKey[n.Key].DeviceNames, d.Name)
		}
	}
	networks := make([]wifiSharedNetwork, 0, len(byKey))
	for _, n := range byKey {
		sort.Strings(n.DeviceNames)
		networks = append(networks, *n)
	}
	sort.Slice(networks, func(i, j int) bool {
		if networks[i].SSID != networks[j].SSID {
			return networks[i].SSID < networks[j].SSID
		}
		return networks[i].Band < networks[j].Band
	})
	entries := []sharedSetting{}
	for _, s := range profile {
		if _, ok := parseWifiSharedKey(s.Key); ok {
			entries = append(entries, s)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"networks": networks, "entries": entries})
}

type sharedAdoptRequest struct {
	DeviceID string `json:"device_id"`
	Key      string `json:"key"`
}

// adoptSharedSetting makes the device's current value the profile for that device, as a
// device-scoped entry. Other devices keep their existing profile.
func (a *app) adoptSharedSetting(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "adopt_shared_setting") {
		return
	}
	var in sharedAdoptRequest
	if err := decodeJSONBody(w, r, sharedBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid adopt request")
		return
	}
	if !validUUID(in.DeviceID) || !sharedKeyAllowed(in.Key) {
		writeError(w, http.StatusBadRequest, "invalid device or setting")
		return
	}
	cfg, _, found, err := a.latestSnapshotConfig(r.Context(), in.DeviceID)
	if err != nil || !found {
		writeError(w, http.StatusBadRequest, "no configuration snapshot is stored for this device yet")
		return
	}
	f, ok := sharedDeviceField(in.Key, cfg)
	if !ok {
		writeError(w, http.StatusBadRequest, "this setting cannot be shared")
		return
	}
	value, exists := readSettingFromConfig(cfg, f)
	if !exists {
		writeError(w, http.StatusBadRequest, "this device does not have a value for that setting")
		return
	}
	if msg := f.Validate(value); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not adopt the device value")
		return
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO shared_settings (key,scope_kind,scope_ref,value,updated_by) VALUES($1,$2,$3,$4,$5)
		ON CONFLICT (key,scope_kind,scope_ref) DO UPDATE SET value=EXCLUDED.value,updated_by=EXCLUDED.updated_by,updated_at=NOW()`,
		in.Key, scopeDevice, strings.ToLower(in.DeviceID), value, user.ID)
	if err == nil {
		err = setUserFact(ctx, tx, ufSharedSet, in.Key+":"+scopeDevice+":"+strings.ToLower(in.DeviceID), user.ID, false)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, "shared_settings.adopt", "shared_setting", in.Key,
			map[string]any{"key": in.Key, "device_id": in.DeviceID})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not adopt the device value")
		return
	}
	// Answer with a JSON body instead of 204: every client parses the response, and an empty
	// body fails the older ones before they can reload the list.
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func sharedKeyAllowed(key string) bool {
	for _, k := range sharedSettingKeys {
		if k == key {
			return true
		}
	}
	_, ok := parseWifiSharedKey(key)
	return ok
}

// Wi-Fi keys are addressed by the stable network identity (SSID plus band), not by a
// device-specific UCI section. Each device maps the key to its own wifi-iface sections.
type wifiSharedKey struct {
	SSID   string
	Band   string
	Option string
}

func wifiSharedKeyFor(ssid, band, option string) string {
	return "wifi:" + base64.RawURLEncoding.EncodeToString([]byte(ssid)) + ":" + band + ":" + option
}

func parseWifiSharedKey(key string) (wifiSharedKey, bool) {
	parts := strings.Split(key, ":")
	if len(parts) != 4 || parts[0] != "wifi" || (parts[2] != "2g" && parts[2] != "5g" && parts[2] != "6g") {
		return wifiSharedKey{}, false
	}
	ssid, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(ssid) == 0 || len(ssid) > 32 {
		return wifiSharedKey{}, false
	}
	switch parts[3] {
	case "ieee80211w", "country", "htmode", "roaming":
	default:
		return wifiSharedKey{}, false
	}
	return wifiSharedKey{SSID: string(ssid), Band: parts[2], Option: parts[3]}, true
}

// validateSharedSetting checks a profile entry against the allowed keys, the field's own
// validation and the scope rules.
func validateSharedSetting(s sharedSetting) string {
	if !sharedKeyAllowed(s.Key) {
		return "this setting cannot be shared"
	}
	if wk, ok := parseWifiSharedKey(s.Key); ok {
		switch wk.Option {
		case "ieee80211w":
			if s.Value != "0" && s.Value != "1" && s.Value != "2" {
				return "management frame protection must be 0, 1 or 2"
			}
		case "country":
			if len(s.Value) != 2 || s.Value[0] < 'A' || s.Value[0] > 'Z' || s.Value[1] < 'A' || s.Value[1] > 'Z' {
				return "country must be a two-letter uppercase code"
			}
		case "htmode":
			f, _ := settingsField("wireless.radio0.htmode")
			if msg := f.Validate(s.Value); msg != "" {
				return msg
			}
		case "roaming":
			if s.Value != "0" && s.Value != "1" {
				return "roaming helpers must be 0 or 1"
			}
		}
		return validateSharedScope(s.ScopeKind, s.ScopeRef)
	}
	f, ok := settingsField(s.Key)
	if !ok {
		return "this setting cannot be shared"
	}
	if msg := f.Validate(s.Value); msg != "" {
		return msg
	}
	return validateSharedScope(s.ScopeKind, s.ScopeRef)
}

// validateSharedScope checks the scope kind and reference.
func validateSharedScope(kind, ref string) string {
	switch kind {
	case scopeAll:
		if ref != "" {
			return "a setting for all devices has no scope reference"
		}
	case scopeRole:
		if ref != "router" && ref != "ap" {
			return "role must be router or ap"
		}
	case scopeDevice:
		if !validUUID(ref) {
			return "invalid device ID"
		}
	default:
		return "scope must be all, role or device"
	}
	return ""
}

// normalizeSharedScope lowercases a device ID so it matches PostgreSQL's canonical UUID text.
func normalizeSharedScope(kind, ref string) string {
	if kind == scopeDevice {
		return strings.ToLower(ref)
	}
	return ref
}

func sharedRoleRef(role string) string {
	if role == "router" {
		return "router"
	}
	return "ap"
}

// resolveShared returns the value that applies to a device for one key: device scope beats
// role scope beats all.
func resolveShared(profile []sharedSetting, key, role, deviceID string) (string, bool) {
	value, _, _, ok := resolveSharedDetail(profile, key, role, deviceID)
	return value, ok
}

// resolveSharedDetail also returns the winning scope so the UI can explain why a value
// applies to a device.
func resolveSharedDetail(profile []sharedSetting, key, role, deviceID string) (value, scopeKind, scopeRef string, ok bool) {
	rank := 0
	for _, s := range profile {
		if s.Key != key {
			continue
		}
		r := 0
		switch {
		case s.ScopeKind == scopeDevice && s.ScopeRef == deviceID:
			r = 3
		case s.ScopeKind == scopeRole && s.ScopeRef == sharedRoleRef(role):
			r = 2
		case s.ScopeKind == scopeAll:
			r = 1
		}
		if r > rank {
			value, scopeKind, scopeRef, rank = s.Value, s.ScopeKind, s.ScopeRef, r
		}
	}
	return value, scopeKind, scopeRef, rank > 0
}

type sharedDevice struct {
	ID      string
	Name    string
	Role    string
	Variant hostapdVariant
}

// planSharedDevice compares the resolved profile with one device's live configuration.
// Values that already match are dropped (the batch code rejects a no-op), options the device
// does not have are reported as skipped.
// sharedDeviceField resolves a profile key against the live configuration. The dnsmasq
// section is anonymous on many devices, so those keys map to the discovered section.
func sharedDeviceField(key string, cfg uciConfig) (settingField, bool) {
	if key == "dhcp.dnsmasq.domain" || key == "dhcp.dnsmasq.server" {
		section, _ := detectDNSService(cfg)
		if section == "" {
			return settingField{}, false
		}
		return dhcpField(section, strings.TrimPrefix(key, "dhcp.dnsmasq."))
	}
	return settingsField(key)
}

// planSharedDeviceWithDomains takes the mobility domain chosen for the whole preview so
// every participating access point enables 802.11r under the same domain.
func planSharedDeviceWithDomains(d sharedDevice, cfg uciConfig, profile []sharedSetting, domains map[string]string) roamingEntry {
	e := roamingEntry{DeviceID: d.ID, DeviceName: d.Name, Variant: variantUnknown, Items: []sharedItem{}, Sections: []roamingSectionPlan{}}
	var skipped []string
	resolved := 0
	for _, key := range sharedSettingKeys {
		want, ok := resolveShared(profile, key, d.Role, d.ID)
		if !ok {
			continue
		}
		resolved++
		f, ok := sharedDeviceField(key, cfg)
		if !ok {
			skipped = append(skipped, "this setting is not available on this device.")
			continue
		}
		cur, exists := readSettingFromConfig(cfg, f)
		if !exists {
			skipped = append(skipped, f.Label+" is not available on this device.")
			continue
		}
		_, present := cfg[f.Config+"."+f.Section+"."+f.Option]
		if present && cur == want {
			continue
		}
		if present && f.Validate(cur) != "" {
			// The undo batch must pass the same validation, so a value it could not put back
			// is left for the device page instead of being overwritten without a way back.
			skipped = append(skipped, f.Label+" has a value that cannot be restored by undo; change it on the device page.")
			continue
		}
		item := sharedItem{Setting: f.Key, Label: f.Label, After: strPtr(want)}
		if present {
			item.Before = strPtr(cur)
		}
		e.Items = append(e.Items, item)
	}
	wifiKeys := map[string]wifiSharedKey{}
	for _, s := range profile {
		if wk, ok := parseWifiSharedKey(s.Key); ok {
			if _, found := resolveShared(profile, s.Key, d.Role, d.ID); found {
				wifiKeys[s.Key] = wk
			}
		}
	}
	keys := make([]string, 0, len(wifiKeys))
	for k := range wifiKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// Radio-wide settings (country, channel width) belong to one radio, so several
	// networks on that band must not add the same option more than once.
	seenSettings := map[string]string{}
	for _, key := range keys {
		wk := wifiKeys[key]
		want, _ := resolveShared(profile, key, d.Role, d.ID)
		resolved++
		matched := 0
		radios := map[string]bool{}
		for _, sec := range apSectionsFor(cfg, wk.SSID) {
			if sec.Band != wk.Band {
				continue
			}
			matched++
			if sec.Disabled {
				skipped = append(skipped, "The network is turned off on one radio, so it is left unchanged.")
				continue
			}
			if wk.Option == "roaming" {
				psk := false
				if ok, p := roamingEncryptionOK(sec.Encryption); ok {
					psk = p
				} else {
					skipped = append(skipped, "The roaming helpers need a WPA2/WPA3 personal passphrase network.")
					continue
				}
				domain := ""
				if domains != nil {
					domain = domains[wk.SSID]
				}
				if domain == "" {
					domain = commonMobilityDomain(cfg, wk.SSID, wk.Band)
				}
				if domain == "" {
					domain = defaultMobilityDomain(wk.SSID)
				}
				if want == "1" {
					switch d.Variant {
					case variantMini:
						skipped = append(skipped, "This access point has the minimal Wi-Fi package; fast roaming needs the full one.")
						continue
					case variantUnknown:
						skipped = append(skipped, "This access point's Wi-Fi package could not be read or is not recognised, so fast roaming was not planned.")
						continue
					}
					skipped = append(skipped, iotWarning)
					for _, opt := range desiredRoamingOptions(psk, d.Variant, domain) {
						f, ok := settingsField("wireless." + sec.Name + "." + opt.Option)
						if !ok {
							continue
						}
						cur, present := readSettingFromConfig(cfg, f)
						if present && roamingValueEqual(opt.Option, cur, opt.Value) {
							continue
						}
						setting := "wireless." + sec.Name + "." + opt.Option
						if prev, ok := seenSettings[setting]; ok {
							if prev != opt.Value {
								skipped = append(skipped, "the profile sets "+setting+" to both "+prev+" and "+opt.Value+"; the first value is used")
							}
							continue
						}
						seenSettings[setting] = opt.Value
						item := sharedItem{Setting: setting, Label: wk.SSID + " (" + wk.Band + ") " + opt.Option, After: strPtr(opt.Value)}
						if present {
							item.Before = strPtr(cur)
						}
						e.Items = append(e.Items, item)
					}
				} else {
					for _, opt := range []string{"ieee80211r", "mobility_domain", "ft_over_ds", "ft_psk_generate_local", "ieee80211k", "bss_transition"} {
						f, ok := settingsField("wireless." + sec.Name + "." + opt)
						if !ok {
							continue
						}
						cur, present := readSettingFromConfig(cfg, f)
						if !present {
							continue
						}
						setting := "wireless." + sec.Name + "." + opt
						if _, ok := seenSettings[setting]; ok {
							continue
						}
						seenSettings[setting] = ""
						e.Items = append(e.Items, sharedItem{Setting: setting, Label: wk.SSID + " (" + wk.Band + ") " + opt, Before: strPtr(cur)})
					}
				}
				continue
			}
			section, label := sec.Name, wk.SSID+" ("+wk.Band+") management frame protection"
			if wk.Option != "ieee80211w" {
				radio := cfg["wireless."+sec.Name+".device"]
				if radio == "" || radios[radio] {
					continue
				}
				radios[radio] = true
				section = radio
				if wk.Option == "country" {
					label = wk.SSID + " (" + wk.Band + ") country code"
				} else {
					label = wk.SSID + " (" + wk.Band + ") channel width"
				}
			}
			f, ok := settingsField("wireless." + section + "." + wk.Option)
			if !ok {
				skipped = append(skipped, label+" is not available for "+wk.SSID+".")
				continue
			}
			cur, present := readSettingFromConfig(cfg, f)
			if (!present && want == "0") || (present && cur == want) {
				continue
			}
			setting := "wireless." + section + "." + wk.Option
			if prev, ok := seenSettings[setting]; ok {
				if prev != want {
					skipped = append(skipped, "the profile sets "+setting+" to both "+prev+" and "+want+"; the first value is used")
				}
				continue
			}
			seenSettings[setting] = want
			item := sharedItem{Setting: setting, Label: label, After: strPtr(want)}
			if present {
				item.Before = strPtr(cur)
			}
			e.Items = append(e.Items, item)
		}
		if matched == 0 {
			skipped = append(skipped, "This device does not offer "+wk.SSID+" on "+wk.Band+".")
		}
	}
	switch {
	case len(e.Items) > 0:
		e.Status = entryReady
		e.Warnings = skipped
	case len(skipped) > 0:
		e.Status = entrySkipped
		e.Reason = skipped[0]
	case resolved == 0:
		e.Status = entrySkipped
		e.Reason = "No shared setting applies to this device."
	default:
		e.Status = entryUnchanged
	}
	return e
}

// sharedMobilityDomains picks one mobility domain per SSID across the whole preview. When
// devices disagree, the most common existing domain wins (ties lexicographic) so enabling
// roaming does not leave access points on different domains.
func sharedMobilityDomains(byID map[string]roamingLive) map[string]string {
	counts := map[string]map[string]int{}
	for _, l := range byID {
		for path, typ := range l.Cfg {
			parts := strings.Split(path, ".")
			if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
				continue
			}
			ssid, domain := l.Cfg[path+".ssid"], l.Cfg[path+".mobility_domain"]
			if ssid == "" || domain == "" {
				continue
			}
			if counts[ssid] == nil {
				counts[ssid] = map[string]int{}
			}
			counts[ssid][domain]++
		}
	}
	out := map[string]string{}
	for ssid, domains := range counts {
		best, bestN := "", 0
		for domain, n := range domains {
			if n > bestN || (n == bestN && domain < best) {
				best, bestN = domain, n
			}
		}
		if best != "" {
			out[ssid] = best
		}
	}
	return out
}

// commonMobilityDomain returns the mobility domain every matching section already shares,
// so enabling roaming keeps a domain the access points were already using.
func commonMobilityDomain(cfg uciConfig, ssid, band string) string {
	domain := ""
	for _, sec := range apSectionsFor(cfg, ssid) {
		if sec.Band != band {
			continue
		}
		d := cfg["wireless."+sec.Name+".mobility_domain"]
		if d == "" {
			continue
		}
		if domain == "" {
			domain = d
		} else if domain != d {
			return ""
		}
	}
	return domain
}

// planSharedUndo restores the backed-up values of one applied entry against the live
// configuration. Options already at their backed-up value are left alone; the warnings name
// options that were changed after the run.
func planSharedUndo(applied roamingEntry, cfg uciConfig) ([]sharedItem, []string) {
	var out []sharedItem
	var warnings []string
	for _, it := range applied.Items {
		f, ok := settingsField(it.Setting)
		if !ok {
			continue
		}
		cur, exists := readSettingFromConfig(cfg, f)
		if !exists {
			warnings = append(warnings, applied.DeviceName+": "+it.Label+" is no longer available; it was skipped.")
			continue
		}
		_, present := cfg[f.Config+"."+f.Section+"."+f.Option]
		if it.After != nil && (!present || cur != *it.After) {
			warnings = append(warnings, applied.DeviceName+": "+it.Label+" was changed after the run; it is restored to the original anyway.")
		}
		undo := sharedItem{Setting: it.Setting, Label: it.Label}
		if present {
			undo.Before = strPtr(cur)
		}
		switch {
		case it.Before == nil && !present:
			continue
		case it.Before == nil:
			undo.After = nil
		case present && cur == *it.Before:
			continue
		default:
			undo.After = strPtr(*it.Before)
		}
		out = append(out, undo)
	}
	return out, warnings
}

// sharedInputs turns items into batch changes. A nil After deletes the option.
func sharedInputs(items []sharedItem) []configBatchInput {
	out := make([]configBatchInput, 0, len(items))
	for _, it := range items {
		in := configBatchInput{Setting: it.Setting}
		if it.After == nil {
			in.Remove = true
		} else {
			in.Value = *it.After
		}
		out = append(out, in)
	}
	return out
}

// sortSharedEntries puts access points first and the router last, so a mistake on the router
// never strands access points that were already changed. Ties sort by name.
func sortSharedEntries(entries []roamingEntry, roles map[string]string) {
	sort.SliceStable(entries, func(i, j int) bool {
		ri, rj := roles[entries[i].DeviceID] == "router", roles[entries[j].DeviceID] == "router"
		if ri != rj {
			return rj
		}
		return entries[i].DeviceName < entries[j].DeviceName
	})
}

func (a *app) loadSharedProfile(ctx context.Context) ([]sharedSetting, error) {
	rows, err := a.db.Query(ctx, `SELECT key, scope_kind, scope_ref, value, updated_at FROM shared_settings ORDER BY key, scope_kind, scope_ref`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []sharedSetting{}
	for rows.Next() {
		var s sharedSetting
		if err := rows.Scan(&s.Key, &s.ScopeKind, &s.ScopeRef, &s.Value, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (a *app) loadSharedDevices(ctx context.Context) ([]sharedDevice, error) {
	rows, err := a.db.Query(ctx, `SELECT d.id::text, d.name, d.role FROM devices d
		JOIN device_credentials c ON c.device_id=d.id ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sharedDevice
	for rows.Next() {
		var d sharedDevice
		if err := rows.Scan(&d.ID, &d.Name, &d.Role); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// listSharedSettings serves GET /api/shared-settings: the profile and the keys it may carry.
func (a *app) listSharedSettings(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "list_shared_settings") {
		return
	}
	profile, err := a.loadSharedProfile(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load shared settings")
		return
	}
	keys := []sharedKeyInfo{}
	for _, k := range sharedSettingKeys {
		f, _ := settingsField(k)
		keys = append(keys, sharedKeyInfo{Key: k, Label: f.Label, Kind: string(f.Kind), Help: f.Help})
	}
	devices, err := a.loadSharedDevices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load devices")
		return
	}
	allKeys := append([]string{}, sharedSettingKeys...)
	seenKey := map[string]bool{}
	for _, k := range allKeys {
		seenKey[k] = true
	}
	for _, s := range profile {
		if _, ok := parseWifiSharedKey(s.Key); ok && !seenKey[s.Key] {
			seenKey[s.Key] = true
			allKeys = append(allKeys, s.Key)
		}
	}
	resolutions := []sharedResolution{}
	for _, d := range devices {
		for _, k := range allKeys {
			value, scopeKind, scopeRef, ok := resolveSharedDetail(profile, k, d.Role, d.ID)
			if !ok {
				continue
			}
			reason := "All devices"
			switch scopeKind {
			case scopeDevice:
				reason = "Device override"
			case scopeRole:
				if scopeRef == "router" {
					reason = "Router role"
				} else {
					reason = "Access point role"
				}
			}
			resolutions = append(resolutions, sharedResolution{DeviceID: d.ID, DeviceName: d.Name, Key: k, Label: sharedScopeLabel(k), Value: value, ScopeKind: scopeKind, ScopeRef: scopeRef, Reason: reason})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": profile, "keys": keys, "resolutions": resolutions})
}

type sharedSettingRequest struct {
	Key       string `json:"key"`
	ScopeKind string `json:"scope_kind"`
	ScopeRef  string `json:"scope_ref"`
	Value     string `json:"value"`
}

// putSharedSetting serves PUT /api/shared-settings: set or replace one profile entry.
func (a *app) putSharedSetting(w http.ResponseWriter, r *http.Request) {
	a.changeSharedSetting(w, r, true)
}

// deleteSharedSetting serves DELETE /api/shared-settings: remove one profile entry. Devices
// keep their current values; the profile just stops asking for them.
func (a *app) deleteSharedSetting(w http.ResponseWriter, r *http.Request) {
	a.changeSharedSetting(w, r, false)
}

func (a *app) changeSharedSetting(w http.ResponseWriter, r *http.Request, set bool) {
	if !require(w, r, "change_shared_setting") {
		return
	}
	var in sharedSettingRequest
	if err := decodeJSONBody(w, r, sharedBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid shared setting request")
		return
	}
	s := sharedSetting{Key: in.Key, ScopeKind: in.ScopeKind, ScopeRef: normalizeSharedScope(in.ScopeKind, in.ScopeRef), Value: in.Value}
	msg := ""
	if set {
		msg = validateSharedSetting(s)
	} else if !sharedKeyAllowed(s.Key) {
		msg = "this setting cannot be shared"
	} else {
		msg = validateSharedScope(s.ScopeKind, s.ScopeRef)
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	user := r.Context().Value(userContextKey).(authUser)
	ctx := r.Context()
	tx, err := a.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the shared setting")
		return
	}
	defer tx.Rollback(ctx)
	action := "shared_settings.set"
	if set {
		if s.ScopeKind == scopeDevice {
			var one int
			if err = tx.QueryRow(ctx, `SELECT 1 FROM devices WHERE id=$1`, s.ScopeRef).Scan(&one); errors.Is(err, pgx.ErrNoRows) {
				writeError(w, http.StatusNotFound, "device not found")
				return
			}
		}
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO shared_settings (key,scope_kind,scope_ref,value,updated_by) VALUES($1,$2,$3,$4,$5)
				ON CONFLICT (key,scope_kind,scope_ref) DO UPDATE SET value=EXCLUDED.value,updated_by=EXCLUDED.updated_by,updated_at=NOW()`,
				s.Key, s.ScopeKind, s.ScopeRef, s.Value, user.ID)
		}
	} else {
		action = "shared_settings.remove"
		var ct pgconn.CommandTag
		ct, err = tx.Exec(ctx, `DELETE FROM shared_settings WHERE key=$1 AND scope_kind=$2 AND scope_ref=$3`, s.Key, s.ScopeKind, s.ScopeRef)
		if err == nil && ct.RowsAffected() == 0 {
			writeError(w, http.StatusNotFound, "shared setting not found")
			return
		}
	}
	if err == nil {
		err = setUserFact(ctx, tx, ufSharedSet, s.Key+":"+s.ScopeKind+":"+s.ScopeRef, user.ID, !set)
	}
	defer a.invalidateNetworkState()
	if err == nil {
		err = insertAuditEvent(ctx, tx, user.ID, action, "shared_setting", s.Key,
			map[string]any{"key": s.Key, "scope_kind": s.ScopeKind, "scope_ref": s.ScopeRef})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the shared setting")
		return
	}
	// Answer with a JSON body instead of 204: the page parses the response, and an empty body
	// fails older clients with "Unexpected end of JSON input" after a successful save.
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
