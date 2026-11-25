package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NishantJh/OpenManage/cmd/openmanage/autochannel"
)

// Service health before confirm (settings-full L0e, review P1-2). A change whose UCI value
// reads back can still leave dnsmasq or a radio down; SSH keeps working, so the old check
// confirmed it. The engine reads the running state before the apply and, after the reload
// settled, requires what was up to be up again, polling until the confirm deadline.

// applyHealthOperation is one fixed read: the dnsmasq service entry and the wireless status.
var applyHealthOperation = operation{
	Name: "apply_health", Label: "Service health", Class: operationRead, Roles: rolesAdmin,
	Timeout: changeStepTimeout, OutputLimit: 96 * 1024, Audit: auditBestEffort,
	command: `echo "@@dnsmasq"; ubus call service list '{"name":"dnsmasq"}' 2>/dev/null | head -c 16384; ` +
		`echo "@@wireless"; ubus call network.wireless status 2>/dev/null | head -c 49152; ` +
		`echo "@@hostapd"; for o in $(ubus list 'hostapd.*' 2>/dev/null); do echo "== $o"; ubus call "$o" get_status 2>/dev/null | head -c 2048; done; true`,
}

// applyHealth is the running state of the services a change can stop.
type applyHealth struct {
	DnsmasqKnown    bool            // the service list answered
	DnsmasqRunning  bool            // at least one running instance
	RadiosKnown     bool            // the wireless status answered
	RadiosUp        map[string]bool // UCI radio name -> up
	HostapdKnown    bool            // at least one hostapd.* get_status answered
	HostapdEnabled  map[string]bool // hostapd object -> status == "ENABLED"
	HostapdDisabled map[string]bool // hostapd object -> explicit status != "ENABLED"
}

func parseHostapdStatusSection(lines []string) (known bool, enabled, disabled map[string]bool) {
	enabled, disabled = map[string]bool{}, map[string]bool{}
	var cur string
	var buf []string
	flush := func() {
		if cur == "" || len(buf) == 0 {
			return
		}
		var st struct {
			Status string `json:"status"`
		}
		if json.Unmarshal([]byte(strings.Join(buf, "\n")), &st) == nil && st.Status != "" {
			known = true
			if st.Status == "ENABLED" {
				enabled[cur] = true
			} else {
				disabled[cur] = true
			}
		}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "== ") {
			flush()
			cur = strings.TrimSpace(strings.TrimPrefix(line, "== "))
			buf = buf[:0]
			continue
		}
		if cur != "" {
			buf = append(buf, line)
		}
	}
	flush()
	return known, enabled, disabled
}

func parseApplyHealth(output string) applyHealth {
	sections := splitInventorySections(output)
	h := applyHealth{
		RadiosUp:        map[string]bool{},
		HostapdEnabled:  map[string]bool{},
		HostapdDisabled: map[string]bool{},
	}
	var svc map[string]struct {
		Instances map[string]struct {
			Running bool `json:"running"`
		} `json:"instances"`
	}
	if json.Unmarshal([]byte(strings.Join(sections["dnsmasq"], "\n")), &svc) == nil && svc != nil {
		h.DnsmasqKnown = true
		for _, inst := range svc["dnsmasq"].Instances {
			if inst.Running {
				h.DnsmasqRunning = true
			}
		}
	}
	if radios := parseWirelessStatus(sections["wireless"]); radios != nil {
		h.RadiosKnown = true
		for _, r := range radios {
			h.RadiosUp[r.Name] = r.Up
		}
	}
	if known, en, dis := parseHostapdStatusSection(sections["hostapd"]); known {
		h.HostapdKnown = true
		h.HostapdEnabled, h.HostapdDisabled = en, dis
	}
	return h
}

func readApplyHealth(session *deviceSession) (applyHealth, bool) {
	res := session.run(applyHealthOperation)
	if res.Status != "ok" {
		return applyHealth{}, false
	}
	return parseApplyHealth(res.Output), true
}

// healthWatches says which services a change to these configs can stop. Empty means
// unknown, which watches everything.
func healthWatches(touched []string) (dnsmasq, wifi bool) {
	if len(touched) == 0 {
		return true, true
	}
	for _, c := range touched {
		switch c {
		case "dhcp":
			dnsmasq = true
		case "network":
			dnsmasq, wifi = true, true
		case "wireless":
			wifi = true
		}
	}
	return dnsmasq, wifi
}

// compare returns why the services are not healthy after the apply, or "". Only what was
// running before counts, so a service that was already down is not blamed on the change.
func (before applyHealth) compare(after applyHealth, dnsmasq, wifi bool) string {
	if dnsmasq && before.DnsmasqKnown && before.DnsmasqRunning && after.DnsmasqKnown && !after.DnsmasqRunning {
		return "the DHCP and DNS service (dnsmasq) did not come back up"
	}
	if wifi && before.RadiosKnown && after.RadiosKnown {
		var down []string
		for radio, up := range before.RadiosUp {
			if up && !after.RadiosUp[radio] {
				down = append(down, radio)
			}
		}
		if len(down) > 0 {
			sort.Strings(down)
			return "Wi-Fi did not come back up (" + strings.Join(down, ", ") + ")"
		}
	}
	if wifi && after.HostapdKnown {
		var bad []string
		for iface, wasEn := range before.HostapdEnabled {
			if wasEn && !after.HostapdEnabled[iface] {
				bad = append(bad, iface)
			}
		}
		for iface := range after.HostapdDisabled {
			if !before.HostapdDisabled[iface] {
				bad = append(bad, iface)
			}
		}
		if len(bad) > 0 {
			sort.Strings(bad)
			return "Wi-Fi interface is not ENABLED (" + strings.Join(bad, ", ") + ")"
		}
	}
	return ""
}

// startDnsmasqOperation is the one fixed write used after a rollback (see restoreDnsmasq).
var startDnsmasqOperation = maintenanceOperation("start_dnsmasq", "Start DHCP and DNS", "/etc/init.d/dnsmasq start")

// engineHealth reads the state before the apply and returns the checker for the settle
// step, or nil when the device could not be read (then nothing is judged). The second
// result, when set, starts dnsmasq again after a successful rollback if it ran before and
// is down now: `init stop` removes the procd instance, so the rollback's reload has
// nothing to restart (lab 2026-11-21).
func engineHealth(s *stagedApplySpec) (func(*deviceSession) string, func(*deviceSession)) {
	if s.Health != nil || s.NoHealth {
		return s.Health, nil
	}
	dnsmasq, wifi := healthWatches(s.Touched)
	before, ok := readApplyHealth(s.Session)
	if !ok || (!dnsmasq && !wifi) {
		return nil, nil
	}
	s.defaults()
	open := s.Open
	check := func(verify *deviceSession) string {
		after, ok := readApplyHealth(verify)
		if !ok && open != nil {
			// The held connection can die while the services reload; read over a new one
			// so the real reason is reported instead of "could not read".
			if fresh, err := open(); err == nil {
				after, ok = readApplyHealth(fresh)
				fresh.Close()
			}
		}
		if !ok {
			return "OpenManage could not read the service state after applying"
		}
		return before.compare(after, dnsmasq, wifi)
	}
	if !dnsmasq || !before.DnsmasqKnown || !before.DnsmasqRunning {
		return check, nil
	}
	return check, func(sess *deviceSession) {
		if after, ok := readApplyHealth(sess); ok && after.DnsmasqKnown && !after.DnsmasqRunning {
			sess.runWriteFixed(startDnsmasqOperation)
		}
	}
}

// --- radio channel list (preview and apply) -------------------------------------------------

// parseRadioChannels lists the channel numbers each wiphy allows, from the acInfoOperation
// output. Disabled channels and "no IR" channels are left out, so a country that forbids a
// channel shows as missing. All bands are read (parseACScan keeps only 5 and 6 GHz).
func parseRadioChannels(output string) map[string]map[int]bool {
	out := map[string]map[int]bool{}
	phy := ""
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if rest, ok := strings.CutPrefix(line, "@@"); ok {
			f := strings.Fields(rest)
			phy = ""
			if len(f) == 2 && f[0] == "phy" && acIfaceName.MatchString(f[1]) {
				phy = f[1]
				out[phy] = map[int]bool{}
			}
			continue
		}
		if phy == "" {
			continue
		}
		if m := acPhyLine.FindStringSubmatch(line); m != nil {
			ch, _ := strconv.Atoi(m[2])
			rest := m[3] + m[4]
			if ch > 0 && !strings.Contains(rest, "disabled") && !strings.Contains(rest, "no IR") {
				out[phy][ch] = true
			}
		}
	}
	return out
}

// radioChannelListGuard refuses a numeric channel that the radio's chip and country do not
// allow. Fail closed: a radio whose channel list cannot be tied to it is refused. A batch that
// also changes the country is not judged against the old country's list.
func radioChannelListGuard(cfg uciConfig, items []configBatchItem, output string) string {
	radios := map[string]string{}
	countryChanged := false
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "wireless" || item.Remove {
			continue
		}
		switch f.Option {
		case "channel":
			if _, err := strconv.Atoi(item.NewValue); err == nil {
				radios[f.Section] = item.NewValue
			}
		case "country":
			countryChanged = true
		}
	}
	if len(radios) == 0 || countryChanged {
		return ""
	}
	const cannotRead = "could not read the radio's channel list"
	scan := parseACScan(output)
	lists := parseRadioChannels(output)
	names := make([]string, 0, len(radios))
	for r := range radios {
		names = append(names, r)
	}
	sort.Strings(names)
	for _, radio := range names {
		phy := radioPhy(scan, radio)
		list := lists[phy]
		if phy == "" || len(list) == 0 {
			return cannotRead + " for " + radio
		}
		ch, _ := strconv.Atoi(radios[radio])
		if !list[ch] {
			return fmt.Sprintf("channel %d is not allowed on this radio (%s) with the country set on the device", ch, radio)
		}
	}
	return ""
}

// batchNeedsChannelList says whether the batch changes a numeric channel.
func batchNeedsChannelList(items []configBatchItem) bool {
	for _, item := range items {
		if f, ok := settingsField(item.Setting); ok && f.Config == "wireless" && f.Option == "channel" && !item.Remove {
			if _, err := strconv.Atoi(item.NewValue); err == nil {
				return true
			}
		}
	}
	return false
}

// radioListMessage reads the live channel lists once and applies radioChannelListGuard. It
// opens a session only when the batch changes a channel. When the DFS gate is open it also
// applies dfsChannelGuard against the same read, and annotates DFS items for the preview.
func (a *app) radioListMessage(ctx context.Context, deviceID string, target deviceTarget, cfg uciConfig, items []configBatchItem, allowDFS, annotate bool) string {
	if !batchNeedsChannelList(items) {
		return ""
	}
	session, err := openDeviceSession(ctx, target, 15*time.Second)
	if err != nil {
		return "could not read the radio's channel list"
	}
	defer session.Close()
	res := session.run(acInfoOperation)
	if res.Status != "ok" {
		return "could not read the radio's channel list"
	}
	scan := parseACScan(res.Output)
	a.ingestChannelScan(ctx, ingestSourcePoll, deviceID, scan)
	if msg := radioChannelListGuard(cfg, items, res.Output); msg != "" {
		return msg
	}
	if !dfsUnlocked {
		return ""
	}
	if msg := dfsChannelGuard(cfg, items, dfsGuard{Unlocked: true, AllowDFS: allowDFS, ChannelList: res.Output}); msg != "" {
		return msg
	}
	if annotate {
		for i := range items {
			if dfsChannelItem(cfg, items[i]) {
				items[i].Note = dfsPreviewNote(cfg, items[i], scan)
			}
		}
	}
	return ""
}

// dfsChannelItem reports whether an item sets a DFS channel, using the one list in
// autochannel (5 GHz 52-144).
func dfsChannelItem(cfg uciConfig, item configBatchItem) bool {
	f, ok := settingsField(item.Setting)
	if !ok || f.Config != "wireless" || f.Option != "channel" || item.Remove {
		return false
	}
	n, err := strconv.Atoi(item.NewValue)
	return err == nil && autochannel.StaticDFS(radioBand(cfg, "wireless."+f.Section), n)
}

func batchHasDFSChannel(cfg uciConfig, items []configBatchItem) bool {
	for _, item := range items {
		if dfsChannelItem(cfg, item) {
			return true
		}
	}
	return false
}

// dfsGuard is what the editor knows when it judges a DFS channel: whether the compile-time
// gate is open, the stored auto-channel DFS switch, and the live channel list from
// acInfoOperation when one was read.
type dfsGuard struct {
	Unlocked    bool
	AllowDFS    bool
	ChannelList string
}

// dfsChannelGuard refuses DFS channels in the settings editor. While the gate is closed it
// returns today's message without touching a device. With the gate open it follows the
// auto-channel switch: the switch off keeps the refusal and says where to turn it on; the
// switch on accepts only a channel the live list allows, whose state is not unavailable and
// whose width fits (autochannel.Usable). Weather-radar channels stay refused always.
// Auto channel has its own switch and applies through the same engine, so this guard is not
// part of settingsGuardMessage.
func dfsChannelGuard(cfg uciConfig, items []configBatchItem, g dfsGuard) string {
	for _, item := range items {
		if !dfsChannelItem(cfg, item) {
			continue
		}
		locked := "channel " + item.NewValue + " needs radar checking (DFS), which keeps the radio off for about a minute; pick a channel from 36 to 48 or 149 to 165"
		if !g.Unlocked {
			return locked
		}
		if !g.AllowDFS {
			return locked + "; turn on DFS in Wi-Fi > Channels to allow it"
		}
		if msg := dfsUsableMessage(cfg, item, g.ChannelList); msg != "" {
			return msg
		}
	}
	return ""
}

// dfsUsableMessage explains why the live channel list does not accept a DFS channel, or ""
// when it does. autochannel.Usable makes the decision; the checks here only name the reason.
func dfsUsableMessage(cfg uciConfig, item configBatchItem, list string) string {
	f, _ := settingsField(item.Setting)
	radio := f.Section
	ch, _ := strconv.Atoi(item.NewValue)
	if autochannel.Weather(ch) {
		return "channel " + item.NewValue + " is a weather-radar channel (120 to 128) and is never used"
	}
	scan := parseACScan(list)
	phy := radioPhy(scan, radio)
	allowed := scan.Phy[phy]
	if phy == "" || len(allowed) == 0 {
		return "could not read " + radio + "'s channel list; the DFS channel was not used"
	}
	r := autochannel.Radio{Band: "5g", WidthMHz: autochannel.Width(cfg["wireless."+radio+".htmode"]), Allowed: allowed}
	if _, ok := autochannel.Usable(r, ch, autochannel.Settings{AllowDFS: true}); ok {
		return ""
	}
	cov := autochannel.Covered("5g", ch, r.WidthMHz)
	if cov == nil {
		return fmt.Sprintf("channel %d with width %d MHz does not fit on this radio", ch, r.WidthMHz)
	}
	for _, c := range cov {
		info, ok := allowed[c]
		switch {
		case !ok:
			return fmt.Sprintf("channel %d is not allowed on this radio (%s) with the country set on the device", ch, radio)
		case autochannel.Weather(c):
			return fmt.Sprintf("channel %d with width %d MHz overlaps a weather-radar channel (120 to 128)", ch, r.WidthMHz)
		case info.Unavailable:
			return fmt.Sprintf("channel %d is unavailable right now (radar non-occupancy period); pick another channel", ch)
		}
	}
	return "channel " + item.NewValue + " cannot be used on this radio right now"
}

// dfsPreviewNote is the plain preview line for one DFS channel item: the radio, the number
// of connected devices that will drop (count only, never a MAC) and the radar wait.
func dfsPreviewNote(cfg uciConfig, item configBatchItem, scan acScanData) string {
	f, _ := settingsField(item.Setting)
	note := "Radio " + f.Section + " is silent for about 1 minute while it checks channel " + item.NewValue + " for radar"
	if n, known := radioClientCount(scan, f.Section); known {
		note += fmt.Sprintf("; %d connected device%s will drop and reconnect", n, attentionPlural(n))
	} else {
		note += "; the connected devices will drop and reconnect"
	}
	return note + "."
}

// radioPhy finds the wiphy behind one UCI radio, or "" when it cannot be tied to it.
func radioPhy(scan acScanData, radio string) string {
	for _, iface := range scan.RadioIfaces[radio] {
		if scan.Ifaces[iface] != nil && scan.Ifaces[iface].Phy != "" {
			return scan.Ifaces[iface].Phy
		}
	}
	return ""
}

// radioClientCount sums the connected devices of one radio. known is false when any count
// could not be read, so the preview never shows a made-up number.
func radioClientCount(scan acScanData, radio string) (n int, known bool) {
	known = true
	for _, iface := range scan.RadioIfaces[radio] {
		i := scan.Ifaces[iface]
		if i == nil {
			continue
		}
		if i.Clients < 0 {
			known = false
			continue
		}
		n += i.Clients
	}
	return n, known
}
