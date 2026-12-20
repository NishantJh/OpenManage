package main

import "strings"

// A plain-words guess at what a device is, for naming a reservation (plan.md Section 11). It
// comes from the same small vendor table as the role suggestions (ipam_plan_vendor.go): the
// maker from the MAC's first three bytes and the most likely kind of device. It is a hint
// only; most MACs are not in the table and get no guess.

// planOUIMakers groups the prefixes of planOUIHints by maker.
var planOUIMakers = map[string][]string{
	"Amazon":        {"00:fc:8b", "0c:47:c9", "38:f7:3d", "40:b4:cd", "44:65:0d", "68:37:e9", "74:c2:46", "ac:63:be", "f0:27:2d", "fc:65:de"},
	"Apple":         {"00:03:93", "00:0a:27", "00:0a:95", "00:1b:63", "00:1e:c2", "00:23:df", "00:25:00", "00:26:bb", "3c:07:54", "3c:15:c2", "68:ab:1e", "7c:d1:c3", "a4:83:e7", "a8:5c:2c", "f0:18:98", "f0:db:e2", "f4:f1:5a"},
	"Epson":         {"00:00:48", "44:d2:44", "a4:ee:57"},
	"Espressif":     {"08:3a:f2", "24:0a:c4", "24:6f:28", "30:ae:a4", "3c:71:bf", "7c:9e:bd", "84:0d:8e", "84:f3:eb", "a4:cf:12", "cc:50:e3", "dc:4f:22", "ec:fa:bc"},
	"Google":        {"00:1a:11", "1c:f2:9a", "3c:5a:b4", "54:60:09", "6c:ad:f8", "94:eb:2c", "9c:4e:20", "a4:77:33", "f4:f5:d8"},
	"HP or Brother": {"00:1f:29", "00:21:5a", "2c:41:38", "30:e1:71", "3c:d9:2b", "9c:b6:54", "00:80:77", "30:05:5c", "b4:22:00"},
	"Hikvision":     {"44:19:b6", "bc:ad:28", "c0:56:e3"},
	"Intel":         {"00:15:17", "00:1b:21", "00:1e:67", "00:24:d7", "3c:97:0e", "7c:5c:f8", "94:65:9c", "a4:bb:6d"},
	"Philips Hue":   {"00:17:88"},
	"Raspberry Pi":  {"28:cd:c1", "2c:cf:67", "b8:27:eb", "dc:a6:32", "e4:5f:01"},
	"Roku":          {"00:0d:4b", "ac:3a:7a", "b0:a7:37", "cc:6d:a0", "d8:31:34", "dc:3a:5e"},
	"Samsung":       {"00:12:fb", "00:15:99", "00:16:32", "00:1d:25", "00:21:19", "00:23:d6", "00:24:54", "00:26:37", "5c:0a:5b", "78:1f:db", "8c:77:12", "e8:50:8b"},
	"Sonos":         {"00:0e:58", "48:a6:b8", "5c:aa:fd", "78:28:ca", "b8:e9:37"},
	"TP-Link":       {"00:27:19", "14:cc:20", "50:c7:bf", "98:da:c4", "a4:2b:b0", "c0:25:e9", "ec:08:6b", "f4:f2:6d"},
	"Ubiquiti":      {"00:15:6d", "04:18:d6", "24:a4:3c", "44:d9:e7", "68:d7:9a", "74:ac:b9", "78:8a:20", "80:2a:a8", "f0:9f:c2"},
	"Xiaomi":        {"00:9e:c8", "04:cf:8c", "0c:1d:af", "28:6c:07", "34:ce:00", "50:64:2b", "64:09:80", "78:11:dc", "8c:be:be", "f0:b4:29"},
}

var planOUIMaker = func() map[string]string {
	out := map[string]string{}
	for maker, prefixes := range planOUIMakers {
		for _, p := range prefixes {
			out[p] = maker
		}
	}
	return out
}()

// deviceKindWords maps a role hint to the words shown to the user and the word used in a name.
var deviceKindWords = map[string][2]string{
	"phone":   {"a phone", "phone"},
	"laptop":  {"a laptop or PC", "pc"},
	"media":   {"a TV, streaming box or speaker", "media"},
	"iot":     {"a smart-home device", "smart"},
	"printer": {"a printer", "printer"},
	"camera":  {"a camera", "camera"},
	"server":  {"a small computer", "computer"},
	"infra":   {"a router, access point or switch", "network"},
}

const privateMACGuess = "A phone, tablet or laptop using a private Wi-Fi address"

// deviceGuess returns what the device probably is and a hostname-safe name to offer, or two
// empty strings. A random private MAC says nothing about the maker, so it gets words but no name.
func deviceGuess(mac string) (guess, name string) {
	m, ok := normalizeMAC(mac)
	if !ok {
		return "", ""
	}
	if isPrivateMAC(m) {
		return privateMACGuess, ""
	}
	maker := ouiVendor(m)
	if maker == "" {
		maker = planOUIMaker[m[:8]]
	}
	if maker == "" {
		return "", ""
	}
	hints := planOUIHints[m[:8]]
	if len(hints) == 0 {
		hints = vendorRoleHints[maker]
	}
	if len(hints) == 0 {
		return "", ""
	}
	kind := deviceKindWords[hints[0]]
	slug := strings.ToLower(strings.NewReplacer(" or ", "-", " ", "-").Replace(maker))
	return maker + ", most likely " + kind[0], slug + "-" + kind[1]
}
