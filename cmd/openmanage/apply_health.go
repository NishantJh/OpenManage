package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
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

// applyHealthOperation is one fixed read: the dnsmasq service entry, the wireless status, every
// hostapd BSS state and the live channel of each BSS. The channel comes from `iw dev`, because
// hostapd may move a radio after radar without changing the configured UCI value.
var applyHealthOperation = operation{
	Name: "apply_health", Label: "Service health", Class: operationRead, Roles: rolesAdmin,
	Timeout: changeStepTimeout, OutputLimit: 96 * 1024, Audit: auditBestEffort,
	command: `echo "@@dnsmasq"; ubus call service list '{"name":"dnsmasq"}' 2>/dev/null | head -c 16384; ` +
		`echo "@@wireless"; ubus call network.wireless status 2>/dev/null | head -c 49152; ` +
		`echo "@@hostapd"; for o in $(ubus list 'hostapd.*' 2>/dev/null); do echo "== $o"; ubus call "$o" get_status 2>/dev/null | head -c 2048; done; ` +
		`echo "@@chan"; for o in $(ubus list 'hostapd.*' 2>/dev/null); do i=${o#hostapd.}; echo "== $i"; iw dev "$i" info 2>/dev/null | grep -m1 'channel '; done; true`,
}

// applyHealth is the running state of the services a change can stop.
type applyHealth struct {
	DnsmasqKnown    bool                // the service list answered
	DnsmasqRunning  bool                // at least one running instance
	RadiosKnown     bool                // the wireless status answered
	RadiosUp        map[string]bool     // UCI radio name -> up
	RadioIfaces     map[string][]string // UCI radio name -> interface names
	SectionIface    map[string]string   // UCI wifi-iface section -> interface name
	HostapdKnown    bool                // at least one hostapd.* get_status answered
	HostapdState    map[string]string   // hostapd object -> raw status ("ENABLED", "DFS", ...)
	HostapdEnabled  map[string]bool     // hostapd object -> status == "ENABLED"
	HostapdDisabled map[string]bool     // hostapd object -> explicit status != "ENABLED"
	IfaceChannel    map[string]int      // interface name -> live channel from `iw dev`
	// RemovalExpected is set on the "before" read when the change deletes a Wi-Fi interface:
	// a hostapd object that was ENABLED and is gone afterwards is then the intended result.
	RemovalExpected bool
	// DnsmasqRemovalExpected is set when the change deletes the dnsmasq section (undo of an
	// added om_dnsmasq): dnsmasq stopping is then the goal, not a failure.
	DnsmasqRemovalExpected bool
}

func parseHostapdStatusSection(lines []string) (known bool, state map[string]string) {
	state = map[string]string{}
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
			state[cur] = st.Status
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
	return known, state
}

// parseWirelessIfnames reads radio -> interface names from the same wireless status JSON.
func parseWirelessIfnames(lines []string) map[string][]string {
	if len(lines) == 0 {
		return nil
	}
	var raw map[string]struct {
		Interfaces []struct {
			Ifname string `json:"ifname"`
		} `json:"interfaces"`
	}
	if json.Unmarshal([]byte(strings.Join(lines, "\n")), &raw) != nil {
		return nil
	}
	out := map[string][]string{}
	for radio, v := range raw {
		for _, i := range v.Interfaces {
			if acIfaceName.MatchString(i.Ifname) {
				out[radio] = append(out[radio], i.Ifname)
			}
		}
	}
	return out
}

// parseSectionIfnames reads wifi-iface section -> interface name from the wireless status
// JSON. A section netifd did not set up (turned off, or failed) has no entry.
func parseSectionIfnames(lines []string) map[string]string {
	var raw map[string]struct {
		Interfaces []struct {
			Section string `json:"section"`
			Ifname  string `json:"ifname"`
		} `json:"interfaces"`
	}
	if json.Unmarshal([]byte(strings.Join(lines, "\n")), &raw) != nil {
		return nil
	}
	out, unnamed := map[string]string{}, false
	for _, v := range raw {
		for _, i := range v.Interfaces {
			unnamed = unnamed || (i.Section == "" && i.Ifname != "")
			if i.Section != "" && acIfaceName.MatchString(i.Ifname) {
				out[i.Section] = i.Ifname
			}
		}
	}
	if len(out) == 0 && unnamed {
		return nil // this build does not name the sections: unknown, not "off"
	}
	return out
}

var applyIfaceChannelLine = regexp.MustCompile(`^\s*channel ([0-9]+) \(`)

// parseIfaceChannels reads the `iw dev <if> info` channel lines, one per hostapd interface.
func parseIfaceChannels(lines []string) map[string]int {
	out := map[string]int{}
	cur := ""
	for _, line := range lines {
		if strings.HasPrefix(line, "== ") {
			cur = strings.TrimSpace(strings.TrimPrefix(line, "== "))
			continue
		}
		if cur == "" {
			continue
		}
		if m := applyIfaceChannelLine.FindStringSubmatch(line); m != nil {
			if ch, err := strconv.Atoi(m[1]); err == nil && ch > 0 {
				out[cur] = ch
			}
		}
	}
	return out
}

func parseApplyHealth(output string) applyHealth {
	sections := splitInventorySections(output)
	h := applyHealth{
		RadiosUp:        map[string]bool{},
		RadioIfaces:     map[string][]string{},
		HostapdState:    map[string]string{},
		HostapdEnabled:  map[string]bool{},
		HostapdDisabled: map[string]bool{},
		IfaceChannel:    map[string]int{},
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
	if ifnames := parseWirelessIfnames(sections["wireless"]); ifnames != nil {
		h.RadioIfaces = ifnames
	}
	h.SectionIface = parseSectionIfnames(sections["wireless"])
	if known, states := parseHostapdStatusSection(sections["hostapd"]); known {
		h.HostapdKnown = true
		h.HostapdState = states
		for iface, st := range states {
			if st == "ENABLED" {
				h.HostapdEnabled[iface] = true
			} else {
				h.HostapdDisabled[iface] = true
			}
		}
	}
	if chans := parseIfaceChannels(sections["chan"]); len(chans) > 0 {
		h.IfaceChannel = chans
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
	return before.compareExcept(after, dnsmasq, wifi, nil, nil)
}

// compareExcept is compare with some radios and hostapd interfaces left out. A DFS change
// expects its own radio to be off during the radar check; every other radio must stay up.
func (before applyHealth) compareExcept(after applyHealth, dnsmasq, wifi bool, skipRadios, skipIfaces map[string]bool) string {
	if dnsmasq && !before.DnsmasqRemovalExpected && before.DnsmasqKnown && before.DnsmasqRunning && after.DnsmasqKnown && !after.DnsmasqRunning {
		return "the DHCP and DNS service (dnsmasq) did not come back up"
	}
	if wifi && before.RadiosKnown && after.RadiosKnown {
		var down []string
		for radio, up := range before.RadiosUp {
			if up && !after.RadiosUp[radio] && !skipRadios[radio] {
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
			if wasEn && !after.HostapdEnabled[iface] && !skipIfaces[iface] {
				if _, present := after.HostapdState[iface]; !present && before.RemovalExpected {
					continue
				}
				bad = append(bad, iface)
			}
		}
		for iface := range after.HostapdDisabled {
			if !before.HostapdDisabled[iface] && !skipIfaces[iface] {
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

// dfsApply is one radio a batch moves to a DFS channel, with the gate open. The health step
// waits for the channel availability check instead of judging that radio by "up". OpenManage
// never sets the channel again: if hostapd moves the radio after radar, Moved reports it once
// and the change is confirmed as it is.
type dfsApply struct {
	Radio       string
	Channel     int
	FromChannel int // the channel the radio had before the apply; 0 when unknown
	Moved       func(channel int)
	moved       bool // Moved was already called for this radio
	sawDFS      bool // hostapd reported the radar check at least once
}

// check judges one DFS radio from one health read. "" means the radio is up: on the requested
// channel, or on another one after radar (reported through Moved). Any other result is why it
// is not ready yet; the settle loop polls it until the confirm deadline.
func (d *dfsApply) check(after applyHealth, ifaces []string) string {
	if len(ifaces) == 0 {
		return "could not tell which Wi-Fi interface belongs to " + d.Radio
	}
	if !after.HostapdKnown {
		return "could not read the Wi-Fi state of " + d.Radio + " after applying"
	}
	for _, iface := range ifaces {
		state := after.HostapdState["hostapd."+iface]
		if state == "DFS" {
			d.sawDFS = true
		}
		if state != "ENABLED" {
			return "radio " + d.Radio + " did not come up on channel " + strconv.Itoa(d.Channel) +
				" within " + strconv.Itoa(dfsRollbackSeconds) + " s"
		}
	}
	for _, iface := range ifaces {
		ch := after.IfaceChannel[iface]
		if ch <= 0 || ch == d.Channel {
			continue
		}
		// A different channel is only a radar move once the radar check was seen, or when it
		// is not the channel the radio had before the apply. A slow reload still shows the old
		// channel as ENABLED, and that must not be confirmed as a move.
		if !d.sawDFS && (d.FromChannel == 0 || ch == d.FromChannel) {
			return "radio " + d.Radio + " is still on channel " + strconv.Itoa(ch) +
				"; waiting for the radar check"
		}
		if !d.moved {
			d.moved = true
			if d.Moved != nil {
				d.Moved(ch)
			}
		}
		return ""
	}
	return ""
}

// dfsHealthCheck judges the DFS radios in one health read: every other radio and dnsmasq
// must be as before, and each DFS radio must finish its radar check. A radio that was off
// before the change is left alone: there is nothing to wait for.
func dfsHealthCheck(before, after applyHealth, targets []dfsApply, dnsmasq, wifi bool) string {
	skipRadios, skipIfaces := map[string]bool{}, map[string]bool{}
	for _, d := range targets {
		skipRadios[d.Radio] = true
		for _, iface := range before.RadioIfaces[d.Radio] {
			skipIfaces["hostapd."+iface] = true
		}
	}
	if reason := before.compareExcept(after, dnsmasq, wifi, skipRadios, skipIfaces); reason != "" {
		return reason
	}
	for i := range targets {
		d := &targets[i]
		if before.RadiosKnown && !before.RadiosUp[d.Radio] {
			continue
		}
		if reason := d.check(after, before.RadioIfaces[d.Radio]); reason != "" {
			return reason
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
func engineHealth(s *stagedApplySpec) (func(*deviceSession) string, func(*deviceSession), string) {
	if s.Health != nil || s.NoHealth {
		return s.Health, nil, ""
	}
	dnsmasq, wifi := healthWatches(s.Touched)
	before, ok := readApplyHealth(s.Session)
	if refuse := dfsHealthRefusal(ok, s.DFS); refuse != "" {
		return nil, nil, refuse
	}
	if s.Require != nil && !ok {
		return nil, nil, "could not read the Wi-Fi state before the change, so the result could not be checked; nothing was applied"
	}
	wan := watchesWAN(s.Touched)
	var wanBefore applyWANProbe
	if wan && ok {
		wanBefore = readApplyWANProbe(s.Session)
		wan = wanBefore.Known && (wanBefore.GatewayOK || wanBefore.PublicOK)
	}
	if !ok || (!dnsmasq && !wifi && !wan && len(s.DFS) == 0) {
		return nil, nil, ""
	}
	s.defaults()
	before.RemovalExpected = s.RemovesWifi
	before.DnsmasqRemovalExpected = s.RemovesDnsmasq
	open := s.Open
	readAfter := func(verify *deviceSession) (applyHealth, bool) {
		after, ok := readApplyHealth(verify)
		if !ok && open != nil {
			// The held connection can die while the services reload; read over a new one
			// so the real reason is reported instead of "could not read".
			if fresh, err := open(); err == nil {
				after, ok = readApplyHealth(fresh)
				fresh.Close()
			}
		}
		return after, ok
	}
	check := func(verify *deviceSession) string {
		after, ok := readAfter(verify)
		if !ok {
			return "OpenManage could not read the service state after applying"
		}
		var reason string
		if len(s.DFS) == 0 {
			reason = before.compare(after, dnsmasq, wifi)
		} else {
			// The DFS radios are off on purpose during the radar check; every other radio and
			// dnsmasq must be exactly as before. A drop there rolls back at once.
			reason = dfsHealthCheck(before, after, s.DFS, dnsmasq, wifi)
		}
		if reason == "" && s.Require != nil {
			reason = s.Require(after)
		}
		if reason == "" && wan {
			// Polled until the confirm deadline, so a line that needs a few seconds to
			// redial (PPPoE, DHCP) gets them; a probe that cannot run is not blamed.
			after := readApplyWANProbe(verify)
			if !after.Known && open != nil {
				if fresh, err := open(); err == nil {
					after = readApplyWANProbe(fresh)
					fresh.Close()
				}
			}
			reason = wanBefore.compareWAN(after)
		}
		return reason
	}
	if !dnsmasq || !before.DnsmasqKnown || !before.DnsmasqRunning {
		return check, nil, ""
	}
	return check, func(sess *deviceSession) {
		if after, ok := readApplyHealth(sess); ok && after.DnsmasqKnown && !after.DnsmasqRunning {
			sess.runWriteFixed(startDnsmasqOperation)
		}
	}, ""
}

// dfsHealthRefusal is the fail-closed rule for a DFS batch whose pre-apply read failed: the
// health step cannot wait for a radar check it cannot see, so the apply is refused before
// anything is written. Other batches keep today's behaviour.
func dfsHealthRefusal(beforeOK bool, targets []dfsApply) string {
	if beforeOK || len(targets) == 0 {
		return ""
	}
	return "OpenManage could not read the Wi-Fi state before applying, so it cannot wait for the radar check"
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

// dfsApplyTargets lists the DFS radios a batch moves when the gate is open. It is empty while
// the gate is closed, so the batch keeps today's behaviour exactly.
func dfsApplyTargets(cfg uciConfig, items []configBatchItem, unlocked bool) []dfsApply {
	if !unlocked {
		return nil
	}
	var out []dfsApply
	for _, item := range items {
		if !dfsChannelItem(cfg, item) {
			continue
		}
		f, _ := settingsField(item.Setting)
		ch, _ := strconv.Atoi(item.NewValue)
		from, _ := strconv.Atoi(cfg["wireless."+f.Section+".channel"])
		out = append(out, dfsApply{Radio: f.Section, Channel: ch, FromChannel: from})
	}
	return out
}

// dfsNoHealth keeps the old no-health rule for a DFS batch while the gate is closed; with it
// open the DFS-aware health check takes over.
func dfsNoHealth(cfg uciConfig, items []configBatchItem, unlocked bool) bool {
	return !unlocked && batchHasDFSChannel(cfg, items)
}

// dfsRollback is the rollback window for a batch: the longer DFS window when it moves a radio
// to a DFS channel, else 0 so stagedApplySpec.defaults keeps the normal 60 s.
func dfsRollback(targets []dfsApply) int {
	if len(targets) == 0 {
		return 0
	}
	return dfsRollbackSeconds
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
		f, _ := settingsField(item.Setting)
		if msg := dfsUplinkMessage(cfg, f.Section); msg != "" {
			return msg
		}
		if msg := dfsUsableMessage(cfg, items, item, g.ChannelList); msg != "" {
			return msg
		}
	}
	return dfsWidthGuard(cfg, items, g)
}

// batchOptionValue is the value the batch sets for one option on one radio, or the live value
// when the batch does not touch it. It lets the DFS checks judge the width the batch will
// actually apply, not the old one.
func batchOptionValue(cfg uciConfig, items []configBatchItem, radio, option string) string {
	key := "wireless." + radio + "." + option
	for _, item := range items {
		if item.Setting == key && !item.Remove {
			return item.NewValue
		}
	}
	return cfg[key]
}

// batchSetsOption reports whether the batch sets one option on one radio.
func batchSetsOption(items []configBatchItem, radio, option string) bool {
	key := "wireless." + radio + "." + option
	for _, item := range items {
		if item.Setting == key && !item.Remove {
			return true
		}
	}
	return false
}

// dfsWidthGuard refuses a width-only change on a radio that is already on a DFS channel when
// the new width would overlap a weather channel or not fit. Only with the gate open and the
// switch on; while locked the editor behaves exactly as before.
func dfsWidthGuard(cfg uciConfig, items []configBatchItem, g dfsGuard) string {
	if !g.Unlocked || !g.AllowDFS {
		return ""
	}
	for _, item := range items {
		f, ok := settingsField(item.Setting)
		if !ok || f.Config != "wireless" || f.Option != "htmode" || item.Remove {
			continue
		}
		radio := f.Section
		// A channel change in the same batch is judged by dfsUsableMessage with the new width;
		// do not judge the width again against the old channel.
		if batchSetsOption(items, radio, "channel") {
			continue
		}
		ch, err := strconv.Atoi(cfg["wireless."+radio+".channel"])
		if err != nil || !autochannel.StaticDFS(radioBand(cfg, "wireless."+radio), ch) {
			continue
		}
		scan := parseACScan(g.ChannelList)
		phy := radioPhy(scan, radio)
		allowed := scan.Phy[phy]
		if phy == "" || len(allowed) == 0 {
			return "could not read " + radio + "'s channel list; the width change was not used"
		}
		width := autochannel.Width(item.NewValue)
		r := autochannel.Radio{Band: "5g", WidthMHz: width, Allowed: allowed}
		if _, ok := autochannel.Usable(r, ch, autochannel.Settings{AllowDFS: true}); ok {
			continue
		}
		cov := autochannel.Covered("5g", ch, width)
		if cov == nil {
			return fmt.Sprintf("width %d MHz does not fit on channel %d", width, ch)
		}
		for _, c := range cov {
			info, ok := allowed[c]
			switch {
			case !ok:
				return fmt.Sprintf("width %d MHz on channel %d is not allowed on this radio (%s)", width, ch, radio)
			case autochannel.Weather(c):
				return fmt.Sprintf("width %d MHz on channel %d overlaps a weather-radar channel (120 to 128)", width, ch)
			case info.Unavailable:
				return fmt.Sprintf("channel %d is unavailable right now (radar non-occupancy period); pick another channel", ch)
			}
		}
		return fmt.Sprintf("width %d MHz cannot be used on channel %d right now", width, ch)
	}
	return ""
}

// dfsUplinkMessage refuses a DFS change on a radio that also carries an uplink or mesh link,
// the same rule auto channel uses: that radio is the device's only network path, and the
// radar check would keep it off for about a minute. "" means the radio is safe to move.
func dfsUplinkMessage(cfg uciConfig, radio string) string {
	for path, typ := range cfg {
		parts := strings.Split(path, ".")
		if len(parts) != 2 || parts[0] != "wireless" || typ != "wifi-iface" {
			continue
		}
		if cfg[path+".device"] != radio || cfg[path+".disabled"] == "1" {
			continue
		}
		if mode := cfg[path+".mode"]; mode != "" && mode != "ap" {
			return "this radio also carries a " + mode + " link (uplink or mesh); a DFS channel change would cut it off"
		}
	}
	return ""
}

// dfsRegionBlocks reports whether the regulatory database has no radar rules for this radio,
// so a DFS channel cannot start. UNSET is the kernel's word for "no DFS region"; unknown means
// the read failed. Both fail closed. Only while the DFS gate is open.
func dfsRegionBlocks(region string, unlocked bool) bool {
	if !unlocked {
		return false
	}
	return region == "" || region == "UNSET" || region == "unknown"
}

// dfsRegionRefusal is the plain reason a DFS channel cannot start on a radio whose country has
// no radar rules. The country is named when the device reported it.
func dfsRegionRefusal(reg acRegDomain) string {
	if reg.DFS == "" || reg.DFS == "unknown" {
		return "OpenManage could not read this device's radar rules, so DFS channels cannot start; pick a channel from 36 to 48 or 149 to 165"
	}
	if reg.Country == "" || reg.Country == "00" {
		return "this device's country has no radar rules in its regulatory database, so DFS channels cannot start; pick a channel from 36 to 48 or 149 to 165"
	}
	return "this device's country (" + reg.Country + ") has no radar rules in its regulatory database, so DFS channels cannot start; pick a channel from 36 to 48 or 149 to 165"
}

// dfsRegionNote is the Channels card line for a radio whose country has no radar rules.
func dfsRegionNote(reg acRegDomain) string {
	if reg.DFS == "" {
		return ""
	}
	if reg.DFS == "unknown" {
		return "OpenManage could not read this device's radar rules, so DFS channels cannot be used."
	}
	if reg.DFS != "UNSET" {
		return ""
	}
	if reg.Country == "" || reg.Country == "00" {
		return "This device's country has no radar rules in its regulatory database, so DFS channels cannot be used."
	}
	return "This device's country (" + reg.Country + ") has no radar rules in its regulatory database, so DFS channels cannot be used."
}

// dfsUsableMessage explains why the live channel list does not accept a DFS channel, or ""
// when it does. autochannel.Usable makes the decision; the checks here only name the reason.
// The width is the one the batch sets for that radio, not the old one.
func dfsUsableMessage(cfg uciConfig, items []configBatchItem, item configBatchItem, list string) string {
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
	if reg := scan.regFor(phy); dfsRegionBlocks(reg.DFS, true) {
		return dfsRegionRefusal(reg)
	}
	width := autochannel.Width(batchOptionValue(cfg, items, radio, "htmode"))
	r := autochannel.Radio{Band: "5g", WidthMHz: width, Allowed: allowed}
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

// recordRadarAfterApply stores a radar move OpenManage saw during a DFS apply, through the
// same read and store path the auto channel poll uses. It opens its own connection because
// the apply's sessions may be gone, and outlives the request (the apply may finish after the
// response deadline). A failed read stores nothing; the next poll catches up.
func (a *app) recordRadarAfterApply(ctx context.Context, deviceID string, target deviceTarget) {
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	session, err := openDeviceSession(rctx, target, changeStepTimeout)
	if err != nil {
		return
	}
	defer session.Close()
	res := session.run(acInfoOperation)
	if res.Status != "ok" {
		return
	}
	dfs := map[int]string{}
	for _, states := range parseACScan(res.Output).dfsState {
		for ch, state := range states {
			dfs[ch] = state
		}
	}
	res = session.run(radarLogOperation)
	if res.Status != "ok" {
		return
	}
	a.ingestRadar(rctx, ingestSourcePoll, deviceID, res.Output, dfs)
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
