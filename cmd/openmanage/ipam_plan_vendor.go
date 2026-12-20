package main

import "strings"

// A small, curated vendor table for role suggestions (plan.md Section 11, phase I5). It is not
// the full IEEE registry: it lists common home vendors only, so it stays a few kilobytes and
// needs no network call. Each entry lists the most likely device kinds first, because one
// vendor can make several (Apple: phone, laptop, media player; Google: TV box, phone, sensor).
// A suggestion is still only a hint: the user confirms the tag.
//
// Keys are the first three octets in the lower-case form net.HardwareAddr.String() prints.
var planOUIHints = map[string][]string{
	// Apple, Inc.
	"00:03:93": {"phone", "laptop", "media", "iot"},
	"00:0a:27": {"phone", "laptop", "media", "iot"},
	"00:0a:95": {"phone", "laptop", "media", "iot"},
	"00:1b:63": {"phone", "laptop", "media", "iot"},
	"00:1e:c2": {"phone", "laptop", "media", "iot"},
	"00:23:df": {"phone", "laptop", "media", "iot"},
	"00:25:00": {"phone", "laptop", "media", "iot"},
	"00:26:bb": {"phone", "laptop", "media", "iot"},
	"3c:07:54": {"phone", "laptop", "media", "iot"},
	"3c:15:c2": {"phone", "laptop", "media", "iot"},
	"68:ab:1e": {"phone", "laptop", "media", "iot"},
	"7c:d1:c3": {"phone", "laptop", "media", "iot"},
	"a4:83:e7": {"phone", "laptop", "media", "iot"},
	"a8:5c:2c": {"phone", "laptop", "media", "iot"},
	"f0:18:98": {"phone", "laptop", "media", "iot"},
	"f0:db:e2": {"phone", "laptop", "media", "iot"},
	"f4:f1:5a": {"phone", "laptop", "media", "iot"},

	// Espressif Systems: most low-cost smart-home boards.
	"08:3a:f2": {"iot"},
	"24:0a:c4": {"iot"},
	"24:6f:28": {"iot"},
	"30:ae:a4": {"iot"},
	"3c:71:bf": {"iot"},
	"7c:9e:bd": {"iot"},
	"84:0d:8e": {"iot"},
	"84:f3:eb": {"iot"},
	"a4:cf:12": {"iot"},
	"cc:50:e3": {"iot"},
	"dc:4f:22": {"iot"},
	"ec:fa:bc": {"iot"},

	// Raspberry Pi Foundation.
	"28:cd:c1": {"server", "iot"},
	"2c:cf:67": {"server", "iot"},
	"b8:27:eb": {"server", "iot"},
	"dc:a6:32": {"server", "iot"},
	"e4:5f:01": {"server", "iot"},

	// Intel: laptops, desktops and small servers.
	"00:15:17": {"laptop", "server"},
	"00:1b:21": {"laptop", "server"},
	"00:1e:67": {"laptop", "server"},
	"00:24:d7": {"laptop", "server"},
	"3c:97:0e": {"laptop", "server"},
	"7c:5c:f8": {"laptop", "server"},
	"94:65:9c": {"laptop", "server"},
	"a4:bb:6d": {"laptop", "server"},

	// TP-Link: routers, access points and smart plugs.
	"00:27:19": {"infra", "iot"},
	"14:cc:20": {"infra", "iot"},
	"50:c7:bf": {"infra", "iot"},
	"98:da:c4": {"infra", "iot"},
	"a4:2b:b0": {"infra", "iot"},
	"c0:25:e9": {"infra", "iot"},
	"ec:08:6b": {"infra", "iot"},
	"f4:f2:6d": {"infra", "iot"},

	// Ubiquiti Networks.
	"00:15:6d": {"infra"},
	"04:18:d6": {"infra"},
	"24:a4:3c": {"infra"},
	"44:d9:e7": {"infra"},
	"68:d7:9a": {"infra"},
	"74:ac:b9": {"infra"},
	"78:8a:20": {"infra"},
	"80:2a:a8": {"infra"},
	"f0:9f:c2": {"infra"},

	// Philips Lighting (Hue).
	"00:17:88": {"iot"},

	// Sonos.
	"00:0e:58": {"media"},
	"48:a6:b8": {"media"},
	"5c:aa:fd": {"media"},
	"78:28:ca": {"media"},
	"b8:e9:37": {"media"},

	// Roku.
	"00:0d:4b": {"media"},
	"ac:3a:7a": {"media"},
	"b0:a7:37": {"media"},
	"cc:6d:a0": {"media"},
	"d8:31:34": {"media"},
	"dc:3a:5e": {"media"},

	// Google (Chromecast, Nest, Pixel).
	"00:1a:11": {"media", "phone", "iot"},
	"1c:f2:9a": {"media", "phone", "iot"},
	"3c:5a:b4": {"media", "phone", "iot"},
	"54:60:09": {"media", "phone", "iot"},
	"6c:ad:f8": {"media", "phone", "iot"},
	"94:eb:2c": {"media", "phone", "iot"},
	"9c:4e:20": {"media", "phone", "iot"},
	"a4:77:33": {"media", "phone", "iot"},
	"f4:f5:d8": {"media", "phone", "iot"},

	// Amazon (Echo, Fire TV, Ring).
	"00:fc:8b": {"media", "iot"},
	"0c:47:c9": {"media", "iot"},
	"38:f7:3d": {"media", "iot"},
	"40:b4:cd": {"media", "iot"},
	"44:65:0d": {"media", "iot"},
	"68:37:e9": {"media", "iot"},
	"74:c2:46": {"media", "iot"},
	"ac:63:be": {"media", "iot"},
	"f0:27:2d": {"media", "iot"},
	"fc:65:de": {"media", "iot"},

	// Samsung Electronics.
	"00:12:fb": {"phone", "media", "iot"},
	"00:15:99": {"phone", "media", "iot"},
	"00:16:32": {"phone", "media", "iot"},
	"00:1d:25": {"phone", "media", "iot"},
	"00:21:19": {"phone", "media", "iot"},
	"00:23:d6": {"phone", "media", "iot"},
	"00:24:54": {"phone", "media", "iot"},
	"00:26:37": {"phone", "media", "iot"},
	"5c:0a:5b": {"phone", "media", "iot"},
	"78:1f:db": {"phone", "media", "iot"},
	"8c:77:12": {"phone", "media", "iot"},
	"e8:50:8b": {"phone", "media", "iot"},

	// Xiaomi.
	"00:9e:c8": {"phone", "iot", "media"},
	"04:cf:8c": {"phone", "iot", "media"},
	"0c:1d:af": {"phone", "iot", "media"},
	"28:6c:07": {"phone", "iot", "media"},
	"34:ce:00": {"phone", "iot", "media"},
	"50:64:2b": {"phone", "iot", "media"},
	"64:09:80": {"phone", "iot", "media"},
	"78:11:dc": {"phone", "iot", "media"},
	"8c:be:be": {"phone", "iot", "media"},
	"f0:b4:29": {"phone", "iot", "media"},

	// HP and Brother printers.
	"00:1f:29": {"printer"},
	"00:21:5a": {"printer"},
	"2c:41:38": {"printer"},
	"30:e1:71": {"printer"},
	"3c:d9:2b": {"printer"},
	"9c:b6:54": {"printer"},
	"00:80:77": {"printer"},
	"30:05:5c": {"printer"},
	"b4:22:00": {"printer"},

	// Seiko Epson printers.
	"00:00:48": {"printer"},
	"44:d2:44": {"printer"},
	"a4:ee:57": {"printer"},

	// Hikvision cameras.
	"44:19:b6": {"camera"},
	"bc:ad:28": {"camera"},
	"c0:56:e3": {"camera"},
}

// vendorRoleHints maps a normalized maker name to the most likely device kinds. It lets the
// full OUI database feed role suggestions and device guesses for every prefix of a known maker,
// not only the curated prefixes in planOUIHints.
var vendorRoleHints = map[string][]string{
	"Apple":                {"phone", "laptop", "media", "iot"},
	"Espressif":            {"iot"},
	"Raspberry Pi":         {"server", "iot"},
	"Intel":                {"laptop", "server"},
	"TP-Link":              {"infra", "iot"},
	"Ubiquiti":             {"infra"},
	"Philips Hue":          {"iot"},
	"Sonos":                {"media"},
	"Roku":                 {"media"},
	"Google":               {"media", "phone", "iot"},
	"Amazon":               {"media", "iot"},
	"Samsung":              {"phone", "media", "iot"},
	"Xiaomi":               {"phone", "iot", "media"},
	"HP":                   {"printer"},
	"Brother":              {"printer"},
	"Epson":                {"printer"},
	"Hikvision":            {"camera"},
	"Synology":             {"server"},
	"NVIDIA":               {"media", "server"},
	"Proxmox":              {"server"},
	"Netgear":              {"infra"},
	"ASUS":                 {"infra", "laptop"},
	"D-Link":               {"infra"},
	"Cisco":                {"infra"},
	"Dell":                 {"laptop", "server"},
	"Lenovo":               {"laptop", "phone"},
	"Microsoft":            {"laptop", "media"},
	"Sony":                 {"media", "phone"},
	"LG":                   {"media", "phone"},
	"Huawei":               {"phone", "infra"},
	"OnePlus":              {"phone"},
	"Motorola":             {"phone"},
	"Nintendo":             {"media"},
	"Ring":                 {"iot", "camera"},
	"Shelly":               {"iot"},
	"Broadcom":             {"infra"},
	"Qualcomm":             {"phone"},
	"MediaTek":             {"phone", "media"},
	"QNAP":                 {"server"},
	"Seagate":              {"server"},
	"Toshiba":              {"laptop", "media"},
	"Kyocera":              {"printer"},
	"iRobot":               {"iot"},
	"Belkin":               {"infra", "iot"},
	"IKEA":                 {"iot"},
	"Tuya":                 {"iot"},
	"Realtek":              {"laptop", "media"},
	"Texas Instruments":    {"iot"},
	"Nordic Semiconductor": {"iot"},
	"Microchip":            {"iot"},
	"STMicroelectronics":   {"iot"},
	"NXP":                  {"iot"},
	"Infineon":             {"iot"},
	"Renesas":              {"iot"},
	"Arduino":              {"iot"},
	"Valve":                {"media"},
	"Meta":                 {"media"},
	"HTC":                  {"phone", "media"},
	"Fitbit":               {"iot"},
	"Garmin":               {"iot"},
	"Withings":             {"iot"},
	"Arlo":                 {"camera"},
	"Wyze":                 {"camera", "iot"},
	"Anker":                {"iot"},
	"Reolink":              {"camera"},
	"Dahua":                {"camera"},
	"Axis":                 {"camera"},
	"Bosch":                {"iot"},
	"Honeywell":            {"iot"},
	"Ecobee":               {"iot"},
	"Netatmo":              {"iot"},
	"tado":                 {"iot"},
	"Ruckus":               {"infra"},
	"Juniper":              {"infra"},
	"Fortinet":             {"infra"},
	"Peplink":              {"infra"},
	"Teltonika":            {"infra"},
	"GL.iNet":              {"infra"},
	"Zyxel":                {"infra"},
	"Tenda":                {"infra"},
	"Mercusys":             {"infra"},
	"Acer":                 {"laptop"},
	"MSI":                  {"laptop"},
	"ASRock":               {"laptop"},
	"Supermicro":           {"server"},
	"Western Digital":      {"server"},
	"SanDisk":              {"server"},
	"Kingston":             {"server"},
	"Crucial":              {"server"},
	"IBM":                  {"server"},
	"Fujitsu":              {"laptop", "server"},
	"Panasonic":            {"media", "laptop"},
	"Sharp":                {"media"},
	"Hitachi":              {"media", "server"},
	"Pioneer":              {"media"},
	"Denon":                {"media"},
	"Yamaha":               {"media"},
	"Onkyo":                {"media"},
	"Marantz":              {"media"},
	"Bose":                 {"media"},
	"JBL":                  {"media"},
	"Harman":               {"media"},
	"Bang & Olufsen":       {"media"},
	"Bluesound":            {"media"},
	"Vizio":                {"media"},
	"TCL":                  {"media"},
	"Hisense":              {"media"},
	"Insignia":             {"media"},
	"TrueNAS":              {"server"},
	"Unraid":               {"server"},
	"Asustor":              {"server"},
	"TerraMaster":          {"server"},
	"AMD":                  {"laptop", "server"},
	"ARM":                  {"iot"},
	"Marvell":              {"infra"},
	"Synaptics":            {"laptop"},
	"Goodix":               {"phone"},
	"Alps":                 {"phone"},
	"Omron":                {"iot"},
	"AUO":                  {"media"},
	"Innolux":              {"media"},
	"BOE":                  {"media"},
	"Foxconn":              {"phone", "laptop"},
	"Pegatron":             {"phone", "laptop"},
	"Quanta":               {"laptop", "server"},
	"Compal":               {"laptop"},
	"Wistron":              {"laptop"},
	"Inventec":             {"laptop"},
	"Lite-On":              {"laptop"},
	"Chicony":              {"laptop"},
	"Primax":               {"laptop"},
	"Sunrex":               {"laptop"},
	"Darfon":               {"laptop"},
	"Novatek":              {"media"},
	"Himax":                {"media"},
	"Ilitek":               {"phone"},
	"FocalTech":            {"phone"},
	"Sitronix":             {"phone"},
	"Raydium":              {"phone"},
	"HannStar":             {"media"},
	"Truly":                {"media"},
	"Chunghwa":             {"infra"},
}

// planRoleForTokens returns the first defined role that matches one of the tokens, in order.
func planRoleForTokens(tokens []string, roles []planRole) string {
	for _, token := range tokens {
		for _, r := range roles {
			name := strings.ToLower(r.Name)
			if name == token || strings.Contains(name, token) {
				return r.Name
			}
		}
	}
	return ""
}

// vendorRoleTokens returns the role hints for a MAC's vendor, or nil. Curated prefix hints win;
// otherwise the full OUI database's maker name is looked up in vendorRoleHints.
func vendorRoleTokens(mac string) []string {
	m, ok := normalizeMAC(mac)
	if !ok {
		return nil
	}
	if hints := planOUIHints[m[:8]]; len(hints) > 0 {
		return hints
	}
	if maker := ouiVendor(m); maker != "" {
		return vendorRoleHints[maker]
	}
	return nil
}

// suggestPlanRoleFor combines both signals: the hostname wins when it matches a defined role,
// otherwise the MAC vendor is tried. It still returns only roles the administrator defined.
func suggestPlanRoleFor(mac, hostname string, roles []planRole) string {
	if role := suggestPlanRole(hostname, roles); role != "" {
		return role
	}
	return planRoleForTokens(vendorRoleTokens(mac), roles)
}
