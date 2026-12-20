package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/hex"
	"net"
	"strings"
)

// Full IEEE OUI database (MA-L, MA-M and MA-S), bundled offline. The data file is generated
// from the IEEE registry CSVs:
//
//	https://standards-oui.ieee.org/oui/oui.csv
//	https://standards-oui.ieee.org/oui28/mam.csv
//	https://standards-oui.ieee.org/oui36/oui36.csv
//
// Each line is "PREFIX<TAB>ORGANIZATION". Prefixes are upper-case hex, 6, 7 or 9 digits long.
// The lookup uses the longest matching prefix, so MA-M and MA-S assignments work too.
//
//go:embed oui_data.tsv.gz
var ouiData []byte

// ouiVendors maps an upper-case hex prefix to a friendly maker name. Unknown makers keep a
// cleaned version of the IEEE organization name.
var ouiVendors = map[string]string{}

func init() {
	zr, err := gzip.NewReader(bytes.NewReader(ouiData))
	if err != nil {
		panic("oui: embedded database is not gzip: " + err.Error())
	}
	defer zr.Close()
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		tab := strings.IndexByte(line, '\t')
		if tab <= 0 || tab == len(line)-1 {
			continue
		}
		prefix := strings.ToUpper(strings.TrimSpace(line[:tab]))
		if !isHexString(prefix) {
			continue
		}
		if name := normalizeVendor(line[tab+1:]); name != "" {
			ouiVendors[prefix] = name
		}
	}
	if err := sc.Err(); err != nil {
		panic("oui: could not read embedded database: " + err.Error())
	}
}

// ouiVendor returns the maker for a MAC address or a masked MAC hint such as
// "dc:a6:32:••:••:••". It returns "" when the prefix is unknown or the address is invalid.
func ouiVendor(mac string) string {
	h := macHexPrefix(mac)
	if len(h) < 6 {
		return ""
	}
	for _, n := range []int{9, 7, 6} {
		if len(h) >= n {
			if name, ok := ouiVendors[h[:n]]; ok {
				return name
			}
		}
	}
	return ""
}

// vendorForClient returns the maker from the MAC prefix when the OUI database knows it. When
// the prefix is private or unknown, a clear device name such as "iPhone" or "Galaxy S23" is
// used as a hint. The MAC lookup always wins.
func vendorForClient(name, macHint string) string {
	if v := ouiVendor(macHint); v != "" {
		return v
	}
	return vendorFromName(name)
}

// vendorForClientRow resolves the maker from the sealed full MAC when the key is available, so
// MA-M and MA-S prefixes work too. It falls back to the masked hint. The MAC is only used for
// the lookup and is never returned or logged.
func vendorForClientRow(key []byte, id, name, macHint string, ciphertext []byte) string {
	if len(key) > 0 && len(ciphertext) > 0 {
		if k, err := hex.DecodeString(id); err == nil && len(k) > 0 {
			if mac, err := openSecret(key, ciphertext, clientAAD(k)); err == nil {
				return vendorForClient(name, string(mac))
			}
		}
	}
	return vendorForClient(name, macHint)
}

// vendorFromName is a conservative fallback for devices with a private or unknown MAC. It
// matches whole words or word prefixes, so "iPhone" and "shellyplug-1" match but "engineering"
// does not match "ring".
func vendorFromName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return ""
	}
	n = strings.NewReplacer("-", " ", "_", " ", ".", " ", "/", " ", "(", " ", ")", " ").Replace(n)
	switch {
	case strings.Contains(n, "fire tv"), strings.Contains(n, "firetv"):
		return "Amazon"
	case strings.Contains(n, "tp link"), strings.Contains(n, "tplink"):
		return "TP-Link"
	case strings.Contains(n, "d link"), strings.Contains(n, "dlink"):
		return "D-Link"
	case strings.Contains(n, "gl inet"), strings.Contains(n, "glinet"):
		return "GL.iNet"
	case strings.Contains(n, "lite on"), strings.Contains(n, "liteon"):
		return "Lite-On"
	case strings.Contains(n, "bang olufsen"), strings.Contains(n, "b&o"):
		return "Bang & Olufsen"
	case strings.Contains(n, "western digital"):
		return "Western Digital"
	case strings.Contains(n, "raspberry pi"):
		return "Raspberry Pi"
	case strings.Contains(n, "apple tv"):
		return "Apple"
	}
	tokens := strings.Fields(n)
	has := func(words ...string) bool {
		for _, t := range tokens {
			for _, w := range words {
				if t == w || strings.HasPrefix(t, w) {
					return true
				}
			}
		}
		return false
	}
	switch {
	case has("iphone", "ipad", "ipod", "macbook", "imac", "macmini", "macpro", "airpods", "homepod", "apple"):
		return "Apple"
	case has("galaxy", "samsung"):
		return "Samsung"
	case has("pixel", "chromecast", "nest", "google"):
		return "Google"
	case has("echo", "alexa", "kindle", "amazon"):
		return "Amazon"
	case has("ring"):
		return "Ring"
	case has("roku"):
		return "Roku"
	case has("sonos"):
		return "Sonos"
	case has("playstation", "ps5", "ps4"):
		return "PlayStation"
	case has("sony"):
		return "Sony"
	case has("xbox"):
		return "Xbox"
	case has("microsoft", "surface"):
		return "Microsoft"
	case has("nintendo"):
		return "Nintendo"
	case has("oneplus"):
		return "OnePlus"
	case has("xiaomi", "redmi", "poco"):
		return "Xiaomi"
	case has("huawei"):
		return "Huawei"
	case has("motorola", "moto"):
		return "Motorola"
	case has("shelly"):
		return "Shelly"
	case has("esp32", "esp8266", "espressif", "tasmota", "esphome"):
		return "Espressif"
	case has("raspberry"):
		return "Raspberry Pi"
	case has("hue"):
		return "Philips Hue"
	case has("philips"):
		return "Philips"
	case has("epson"):
		return "Epson"
	case has("hp", "hewlett"):
		return "HP"
	case has("brother"):
		return "Brother"
	case has("hikvision"):
		return "Hikvision"
	case has("nvidia", "shield"):
		return "NVIDIA"
	case has("proxmox"):
		return "Proxmox"
	case has("netgear"):
		return "Netgear"
	case has("asus"):
		return "ASUS"
	case has("cisco"):
		return "Cisco"
	case has("dell"):
		return "Dell"
	case has("lenovo", "thinkpad"):
		return "Lenovo"
	case has("lg", "webos"):
		return "LG"
	case has("arlo"):
		return "Arlo"
	case has("wyze"):
		return "Wyze"
	case has("anker", "eufy"):
		return "Anker"
	case has("reolink"):
		return "Reolink"
	case has("dahua"):
		return "Dahua"
	case has("axis"):
		return "Axis"
	case has("bosch"):
		return "Bosch"
	case has("honeywell"):
		return "Honeywell"
	case has("ecobee"):
		return "Ecobee"
	case has("netatmo"):
		return "Netatmo"
	case has("tado"):
		return "tado"
	case has("ruckus"):
		return "Ruckus"
	case has("juniper"):
		return "Juniper"
	case has("fortinet"):
		return "Fortinet"
	case has("peplink"):
		return "Peplink"
	case has("teltonika"):
		return "Teltonika"
	case has("zyxel"):
		return "Zyxel"
	case has("tenda"):
		return "Tenda"
	case has("mercusys"):
		return "Mercusys"
	case has("acer"):
		return "Acer"
	case has("msi"):
		return "MSI"
	case has("asrock"):
		return "ASRock"
	case has("supermicro"):
		return "Supermicro"
	case has("sandisk"):
		return "SanDisk"
	case has("kingston"):
		return "Kingston"
	case has("crucial"):
		return "Crucial"
	case has("ibm"):
		return "IBM"
	case has("fujitsu"):
		return "Fujitsu"
	case has("panasonic"):
		return "Panasonic"
	case has("sharp"):
		return "Sharp"
	case has("hitachi"):
		return "Hitachi"
	case has("pioneer"):
		return "Pioneer"
	case has("denon", "heos"):
		return "Denon"
	case has("yamaha"):
		return "Yamaha"
	case has("onkyo"):
		return "Onkyo"
	case has("marantz"):
		return "Marantz"
	case has("bose"):
		return "Bose"
	case has("jbl"):
		return "JBL"
	case has("harman"):
		return "Harman"
	case has("bluesound"):
		return "Bluesound"
	case has("vizio"):
		return "Vizio"
	case has("tcl"):
		return "TCL"
	case has("hisense"):
		return "Hisense"
	case has("insignia"):
		return "Insignia"
	case has("truenas"):
		return "TrueNAS"
	case has("unraid"):
		return "Unraid"
	case has("asustor"):
		return "Asustor"
	case has("terramaster"):
		return "TerraMaster"
	case has("amd"):
		return "AMD"
	case has("arm"):
		return "ARM"
	case has("marvell"):
		return "Marvell"
	case has("synaptics"):
		return "Synaptics"
	case has("goodix"):
		return "Goodix"
	case has("alps"):
		return "Alps"
	case has("omron"):
		return "Omron"
	case has("auo"):
		return "AUO"
	case has("innolux"):
		return "Innolux"
	case has("boe"):
		return "BOE"
	case has("foxconn"):
		return "Foxconn"
	case has("pegatron"):
		return "Pegatron"
	case has("quanta"):
		return "Quanta"
	case has("compal"):
		return "Compal"
	case has("wistron"):
		return "Wistron"
	case has("inventec"):
		return "Inventec"
	case has("chicony"):
		return "Chicony"
	case has("primax"):
		return "Primax"
	case has("sunrex"):
		return "Sunrex"
	case has("darfon"):
		return "Darfon"
	case has("novatek"):
		return "Novatek"
	case has("himax"):
		return "Himax"
	case has("ilitek"):
		return "Ilitek"
	case has("focaltech"):
		return "FocalTech"
	case has("sitronix"):
		return "Sitronix"
	case has("raydium"):
		return "Raydium"
	case has("hannstar"):
		return "HannStar"
	case has("truly"):
		return "Truly"
	case has("chunghwa"):
		return "Chunghwa"
	}
	return ""
}

// macHexPrefix returns up to 12 upper-case hex digits from the first octets of a MAC address
// or a masked MAC hint. It stops at the first non-hex octet, so a hint yields its 6 known digits.
func macHexPrefix(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if hw, err := net.ParseMAC(s); err == nil && len(hw) == 6 {
		return strings.ToUpper(hex.EncodeToString(hw))
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ':' || r == '-' })
	if len(parts) >= 3 {
		var b strings.Builder
		for _, p := range parts {
			if len(p) != 2 || !isHexString(p) {
				break
			}
			b.WriteString(strings.ToUpper(p))
			if b.Len() >= 12 {
				break
			}
		}
		if b.Len() >= 6 {
			return b.String()
		}
	}
	if len(s) >= 6 && isHexString(s) {
		if len(s) > 12 {
			s = s[:12]
		}
		return strings.ToUpper(s)
	}
	return ""
}

func isHexString(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

type vendorRule struct {
	brand    string
	prefixes []string
	contains []string
}

// vendorRules maps IEEE organization names to the short maker names the UI and the brand
// badges use. Prefixes are matched on a word boundary, so "intel" does not match "intelligent"
// and "ring" does not match "engineering". Order matters: more specific rules come first.
var vendorRules = []vendorRule{
	{"Apple", []string{"apple"}, nil},
	{"Raspberry Pi", []string{"raspberry pi"}, nil},
	{"Google", []string{"google", "nest labs"}, nil},
	{"Samsung", []string{"samsung"}, nil},
	{"Amazon", []string{"amazon", "blink by amazon"}, nil},
	{"Sonos", []string{"sonos"}, nil},
	{"Roku", []string{"roku"}, nil},
	{"TP-Link", []string{"tp-link"}, nil},
	{"Ubiquiti", []string{"ubiquiti"}, nil},
	{"Intel", []string{"intel"}, nil},
	{"Philips Hue", []string{"philips lighting", "signify"}, nil},
	{"Philips", []string{"philips"}, nil},
	{"Xiaomi", []string{"xiaomi", "beijing xiaomi"}, nil},
	{"Epson", []string{"seiko epson"}, nil},
	{"HP", []string{"hp inc", "hewlett packard"}, nil},
	{"Brother", []string{"brother industries"}, nil},
	{"Hikvision", nil, []string{"hikvision"}},
	{"Espressif", []string{"espressif"}, nil},
	{"NVIDIA", []string{"nvidia"}, nil},
	{"Proxmox", []string{"proxmox"}, nil},
	{"Netgear", []string{"netgear"}, nil},
	{"Asustor", []string{"asustor"}, nil},
	{"ASUS", []string{"asustek", "asus"}, nil},
	{"D-Link", []string{"d-link"}, nil},
	{"Cisco", []string{"cisco"}, nil},
	{"Dell", []string{"dell"}, nil},
	{"Motorola", []string{"motorola"}, nil},
	{"Lenovo", []string{"lenovo"}, nil},
	{"Microsoft", []string{"microsoft"}, nil},
	{"PlayStation", []string{"sony interactive entertainment", "sony computer entertainment"}, nil},
	{"Sony", []string{"sony"}, nil},
	{"LG", []string{"lg electronics"}, nil},
	{"Huawei", []string{"huawei"}, nil},
	{"OnePlus", []string{"oneplus"}, nil},
	{"Nintendo", []string{"nintendo"}, nil},
	{"Ring", []string{"ring llc"}, nil},
	{"Shelly", []string{"shelly"}, nil},
	{"Broadcom", []string{"broadcom"}, nil},
	{"Qualcomm", []string{"qualcomm"}, nil},
	{"MediaTek", []string{"mediatek"}, nil},
	{"Synology", []string{"synology"}, nil},
	{"QNAP", []string{"qnap"}, nil},
	{"Seagate", []string{"seagate"}, nil},
	{"Toshiba", []string{"toshiba"}, nil},
	{"Kyocera", []string{"kyocera"}, nil},
	{"iRobot", []string{"irobot"}, nil},
	{"Belkin", []string{"belkin"}, nil},
	{"IKEA", []string{"ikea"}, nil},
	{"Tuya", []string{"tuya"}, nil},
	{"Realtek", []string{"realtek"}, nil},
	{"Texas Instruments", []string{"texas instruments"}, nil},
	{"Nordic Semiconductor", []string{"nordic semiconductor"}, nil},
	{"Microchip", []string{"microchip"}, nil},
	{"STMicroelectronics", []string{"stmicroelectronics"}, nil},
	{"NXP", []string{"nxp"}, nil},
	{"Infineon", []string{"infineon"}, nil},
	{"Renesas", []string{"renesas"}, nil},
	{"Arduino", []string{"arduino"}, nil},
	{"Valve", []string{"valve corporation"}, nil},
	{"Meta", []string{"meta platforms"}, nil},
	{"HTC", []string{"htc corporation"}, nil},
	{"Fitbit", []string{"fitbit"}, nil},
	{"Garmin", []string{"garmin"}, nil},
	{"Withings", []string{"withings"}, nil},
	{"Arlo", []string{"arlo technology"}, nil},
	{"Wyze", []string{"wyze"}, nil},
	{"Anker", []string{"anker"}, nil},
	{"Reolink", []string{"reolink"}, nil},
	{"Dahua", nil, []string{"dahua"}},
	{"Axis", []string{"axis communications"}, nil},
	{"Bosch", []string{"robert bosch", "bosch"}, nil},
	{"Honeywell", []string{"honeywell"}, nil},
	{"Ecobee", []string{"ecobee"}, nil},
	{"Netatmo", []string{"netatmo"}, nil},
	{"tado", []string{"tado"}, nil},
	{"Ruckus", []string{"ruckus"}, nil},
	{"Juniper", []string{"juniper networks"}, nil},
	{"Fortinet", []string{"fortinet"}, nil},
	{"Peplink", []string{"peplink"}, nil},
	{"Teltonika", nil, []string{"teltonika"}},
	{"GL.iNet", []string{"gl technologies"}, nil},
	{"Zyxel", []string{"zyxel"}, nil},
	{"Tenda", []string{"tenda"}, nil},
	{"Mercusys", []string{"mercusys"}, nil},
	{"Acer", []string{"acer"}, nil},
	{"MSI", []string{"micro-star"}, nil},
	{"ASRock", []string{"asrock"}, nil},
	{"Supermicro", []string{"supermicro"}, nil},
	{"Western Digital", []string{"western digital", "hgst"}, nil},
	{"SanDisk", []string{"sandisk"}, nil},
	{"Kingston", []string{"kingston"}, nil},
	{"Crucial", []string{"crucial"}, nil},
	{"IBM", []string{"ibm"}, nil},
	{"Fujitsu", []string{"fujitsu"}, nil},
	{"Panasonic", []string{"panasonic"}, nil},
	{"Sharp", []string{"sharp"}, nil},
	{"Hitachi", []string{"hitachi"}, nil},
	{"Pioneer", []string{"pioneer"}, nil},
	{"Denon", nil, []string{"denon"}},
	{"Yamaha", []string{"yamaha"}, nil},
	{"Onkyo", []string{"onkyo"}, nil},
	{"Marantz", []string{"marantz"}, nil},
	{"Bose", []string{"bose"}, nil},
	{"JBL", []string{"jbl"}, nil},
	{"Harman", []string{"harman"}, nil},
	{"Bang & Olufsen", []string{"bang & olufsen"}, nil},
	{"Bluesound", []string{"bluesound"}, nil},
	{"Vizio", []string{"vizio"}, nil},
	{"TCL", []string{"tcl"}, nil},
	{"Hisense", []string{"hisense"}, nil},
	{"Insignia", []string{"insignia"}, nil},
	{"TrueNAS", []string{"ixsystems"}, nil},
	{"Unraid", []string{"lime technology"}, nil},
	{"TerraMaster", []string{"terramaster"}, nil},
	{"AMD", []string{"amd", "advanced micro devices"}, nil},
	{"ARM", []string{"arm"}, nil},
	{"Marvell", []string{"marvell"}, nil},
	{"Synaptics", []string{"synaptics"}, nil},
	{"Goodix", nil, []string{"goodix"}},
	{"Alps", []string{"alps"}, nil},
	{"Omron", []string{"omron"}, nil},
	{"AUO", []string{"auo"}, nil},
	{"Innolux", []string{"innolux"}, nil},
	{"BOE", []string{"boe technology"}, nil},
	{"Foxconn", []string{"foxconn", "hon hai"}, nil},
	{"Pegatron", []string{"pegatron"}, nil},
	{"Quanta", []string{"quanta"}, nil},
	{"Compal", []string{"compal"}, nil},
	{"Wistron", []string{"wistron"}, nil},
	{"Inventec", []string{"inventec"}, nil},
	{"Lite-On", []string{"lite-on"}, nil},
	{"Chicony", []string{"chicony"}, nil},
	{"Primax", []string{"primax"}, nil},
	{"Sunrex", []string{"sunrex"}, nil},
	{"Darfon", []string{"darfon"}, nil},
	{"Novatek", []string{"novatek"}, nil},
	{"Himax", []string{"himax"}, nil},
	{"Ilitek", []string{"ilitek"}, nil},
	{"FocalTech", []string{"focaltech"}, nil},
	{"Sitronix", []string{"sitronix"}, nil},
	{"Raydium", []string{"raydium"}, nil},
	{"HannStar", []string{"hannstar"}, nil},
	{"Truly", []string{"truly"}, nil},
	{"Chunghwa", []string{"chunghwa"}, nil},
}

// normalizeVendor turns an IEEE organization name into a short maker name. Unknown makers keep
// a cleaned version of the organization name; "Private" and registry placeholders become "".
func normalizeVendor(raw string) string {
	s := strings.Join(strings.Fields(raw), " ")
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	if lower == "private" || strings.Contains(lower, "ieee registration authority") {
		return ""
	}
	for _, rule := range vendorRules {
		for _, p := range rule.prefixes {
			if hasBrandPrefix(lower, p) {
				return rule.brand
			}
		}
		for _, c := range rule.contains {
			if strings.Contains(lower, c) {
				return rule.brand
			}
		}
	}
	return cleanVendorName(s)
}

// hasBrandPrefix reports whether s starts with brand followed by a word boundary. It keeps
// short names such as "intel" and "ring" from matching "intelligent" and "engineering".
func hasBrandPrefix(s, brand string) bool {
	if !strings.HasPrefix(s, brand) {
		return false
	}
	if len(s) == len(brand) {
		return true
	}
	switch s[len(brand)] {
	case ' ', ',', '.', '-', '(', '/', '_':
		return true
	}
	return false
}

var vendorSuffixes = []string{
	", inc.", " inc.", " inc", ", inc", ", llc", " llc", " co., ltd.", " co.,ltd.", " co., ltd", " co.,ltd",
	" co.,ltd", " corporation", " corp.", " corp", ", corp", " limited", " ltd.", " ltd", ", ltd", " gmbh", " ag",
	" b.v.", " bv", " s.a.", " sa", " srl", " s.r.l.", " s.p.a.", " spa", " ab", " a/s", " oy",
	" k.k.", " kk", " pte. ltd.", " pte ltd", " private limited", " co.", " company",
}

// cleanVendorName trims common legal suffixes from an unknown IEEE organization name so the
// maker text stays readable in a client row.
func cleanVendorName(raw string) string {
	s := strings.Join(strings.Fields(raw), " ")
	for {
		lower := strings.ToLower(s)
		changed := false
		for _, suffix := range vendorSuffixes {
			if strings.HasSuffix(lower, suffix) {
				s = strings.TrimSpace(strings.TrimRight(s[:len(s)-len(suffix)], " ,"))
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
	if s == "" {
		return raw
	}
	return s
}
