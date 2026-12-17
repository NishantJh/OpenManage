package main

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

const netDumpPPPoE = `{"interface":[{"interface":"loopback","up":true,"route":[]},
{"interface":"lan","up":true,"proto":"static","route":[]},
{"interface":"wan","up":true,"proto":"pppoe","uptime":3600,"ipv4-address":[{"address":"49.37.1.2"}],"route":[{"target":"0.0.0.0","mask":0}]},
{"interface":"wan6","up":true,"proto":"dhcpv6","ipv6-address":[{"address":"2401::1"}],"route":[]}]}`

func netStateOut(dump, uptime, date, ntp string) string {
	return "@@dump\n" + dump + "\n@@gw\n10.64.64.64\n@@uptime\n" + uptime + "\n@@date\n" + date + "\n@@ntp\n" + ntp +
		"\n@@dns\ndnsmasq=dnsmasq\nnoresolv=\nservers=\ndnssec=1\nisp 10.0.0.53\n"
}

const netPingOK = "@@gw\n4 packets transmitted, 4 packets received, 0% packet loss\nround-trip min/avg/max = 5.1/6.2/8.0 ms\n" +
	"@@a\n3 packets transmitted, 3 packets received, 0% packet loss\nround-trip min/avg/max = 10.0/12.5/15.0 ms\n@@b\n@@v6\n"

func lookup(server, name, body string, s, e int) string {
	return "@@q " + server + " " + name + "\n" + body + "\n@@t " + itoa(s) + " " + itoa(e) + "\n"
}

func itoa(n int) string { return fmtInt(n) }

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

const nsOK = "Server: 127.0.0.1\nAddress: 127.0.0.1:53\n\nName: x\nAddress: 1.2.3.4"
const nsNX = "Server: 127.0.0.1\nAddress: 127.0.0.1:53\n\n** server can't find x: NXDOMAIN"

func TestNetHealthAllGood(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	dns := lookup("127.0.0.1", "openwrt.org", nsOK, 100, 102) + lookup("127.0.0.1", "om-check.invalid", nsNX, 102, 103) +
		lookup("127.0.0.1", "sigfail.verteiltesysteme.net", nsNX, 103, 104) + lookup("127.0.0.1", "sigok.verteiltesysteme.net", nsOK, 104, 105) +
		lookup("10.0.0.53", "openwrt.org", nsOK, 105, 108) + lookup("1.1.1.1", "om-check.invalid", nsNX, 108, 110)
	raw := netRaw{
		State:   operationResult{Status: "ok", Output: netStateOut(netDumpPPPoE, "5000", "1800000003", "enabled=1\nrunning=1")},
		Ping:    operationResult{Status: "ok", Output: netPingOK},
		DNS:     operationResult{Status: "ok", Output: dns},
		AskedAt: now, AnsweredAt: now.Add(time.Second),
	}
	h, next := buildHealthNet(raw, netPrev{}, now)
	if h.WANIface != "wan" || !h.WANUp || h.WANAddr != "49.37.1.2" || h.WANPrivate || !h.WANv6 || h.Gateway != "10.64.64.64" {
		t.Fatalf("wan %+v", h)
	}
	if h.DNSSEC != "ok" || len(h.DNS) != 6 || h.DNS[0].Ms != 20 {
		t.Fatalf("dns %+v", h.DNS)
	}
	for _, f := range h.Findings {
		if f.Severity != "ok" {
			t.Errorf("unexpected finding %+v", f)
		}
	}
	if next.UptimeS != 5000 || next.WANAddr != "49.37.1.2" {
		t.Fatalf("next %+v", next)
	}
}

func TestNetHealthProblems(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	dns := lookup("127.0.0.1", "openwrt.org", nsNX, 100, 101) + lookup("127.0.0.1", "om-check.invalid", nsOK, 101, 102) +
		lookup("10.0.0.53", "openwrt.org", nsNX, 102, 112) + lookup("1.1.1.1", "om-check.invalid", nsOK, 112, 113)
	state := netStateOut(strings.Replace(netDumpPPPoE, `"up":true,"proto":"pppoe"`, `"up":false,"proto":"pppoe","errors":[{"code":"AUTH_FAILED"}]`, 1),
		"60", "1800005000", "enabled=1\nrunning=0")
	raw := netRaw{State: operationResult{Status: "ok", Output: state}, DNS: operationResult{Status: "ok", Output: dns}, AskedAt: now, AnsweredAt: now}
	prev := netPrev{UptimeS: 9000, WANAddr: "1.1.1.1", Reboots: []int64{now.Unix() - 3600}}
	h, next := buildHealthNet(raw, prev, now)
	ids := map[string]string{}
	for _, f := range h.Findings {
		ids[f.ID] = f.Severity
	}
	for id, sev := range map[string]string{"wan": "bad", "ntp": "warn", "dns": "bad", "dns-hijack": "warn", "dns-upstream": "warn", "dns-intercept": "warn", "reboots": "warn"} {
		if ids[id] != sev {
			t.Errorf("%s = %q, want %q (%v)", id, ids[id], sev, ids)
		}
	}
	for _, f := range h.Findings {
		if f.ID == "wan" && !strings.Contains(f.Title, "provider rejected") {
			t.Errorf("wan error text: %q", f.Title)
		}
	}
	if h.Reboots24h != 2 || len(next.Reboots) != 2 {
		t.Errorf("reboots %d %v", h.Reboots24h, next.Reboots)
	}
	// A down WAN does not count as an address change.
	if h.IPChanges != 0 {
		t.Errorf("ip changes %d", h.IPChanges)
	}
}

func TestNetHealthAddressFlapAndPrivateWAN(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	prev := netPrev{WANAddr: "100.64.1.1", IPChanges: []int64{now.Unix() - 100, now.Unix() - 200, now.Unix() - 300}}
	dump := `{"interface":[{"interface":"wan","up":true,"proto":"dhcp","ipv4-address":[{"address":"100.64.9.9"}],"route":[{"target":"0.0.0.0","mask":0}]}]}`
	raw := netRaw{State: operationResult{Status: "ok", Output: netStateOut(dump, "9000", "1800000000", "enabled=1\nrunning=1")}, AskedAt: now, AnsweredAt: now}
	h, _ := buildHealthNet(raw, prev, now)
	if !h.WANPrivate || h.IPChanges != 4 {
		t.Fatalf("%+v", h)
	}
	ids := map[string]bool{}
	for _, f := range h.Findings {
		ids[f.ID] = true
	}
	if !ids["ip"] || !ids["wan"] {
		t.Fatalf("findings %v", h.Findings)
	}
}

func TestNetHealthAccessPointHasNoWAN(t *testing.T) {
	now := time.Now().UTC()
	dump := `{"interface":[{"interface":"loopback","up":true},{"interface":"lan","up":true,"proto":"dhcp","route":[]}]}`
	raw := netRaw{State: operationResult{Status: "ok", Output: netStateOut(dump, "10", "1", "enabled=1")}, AskedAt: now, AnsweredAt: now}
	h, _ := buildHealthNet(raw, netPrev{}, now)
	if h.WANIface != "" {
		t.Fatalf("an AP has no WAN: %+v", h)
	}
}

func TestNetHealthFailedReadsLeaveNoFindings(t *testing.T) {
	h, next := buildHealthNet(netRaw{}, netPrev{UptimeS: 5}, time.Now().UTC())
	if len(h.Findings) != 0 || next.UptimeS != 5 {
		t.Fatalf("%+v %+v", h, next)
	}
}

func TestParseNetPingAndJunk(t *testing.T) {
	p := netParsePing([]string{"x", "2 packets transmitted, 1 packets received, 50% packet loss", "round-trip min/avg/max = 1/2.5/4 ms"})
	if !p.Sent || p.LossPct != 50 || p.AvgMs == nil || *p.AvgMs != 2.5 {
		t.Fatalf("%+v", p)
	}
	if netParsePing([]string{"ping: bad address"}).Sent || netParsePing(nil).Sent {
		t.Fatal("junk must not count as sent")
	}
	if got := netParseDNS("@@q 1.1.1.1 x\n@@t 5 2\n@@q"); len(got) != 1 || got[0].Ms != 0 {
		t.Fatalf("bad times: %+v", got)
	}
}

func TestNetPrevRoundTrip(t *testing.T) {
	h := healthNet{CheckedAt: time.Unix(1_800_000_000, 0)}
	p := netPrev{UptimeS: 7, WANAddr: "1.2.3.4", Reboots: []int64{5, 6}, IPChanges: []int64{9}}
	rec := netRecord(h, p)
	back := parseNetPrev(rec.Fields)
	if back.UptimeS != 7 || back.WANAddr != "1.2.3.4" || len(back.Reboots) != 2 || len(back.IPChanges) != 1 {
		t.Fatalf("%+v", back)
	}
	if rec.Category != "device" || !volatileRecord(rec.Category, rec.Entity) || isConfigRecord(rec.Category, rec.Entity) {
		t.Fatal("network health must be a volatile facts record")
	}
}

// Every word must be a shell builtin, a shell variable or a stock OpenWrt/BusyBox tool; no
// `timeout` applet, no curl, dig, wget or nc (store review R1). A word outside the list fails here.
func TestNetCommandsUseOnlyStockTools(t *testing.T) {
	allowed := map[string]bool{}
	for _, w := range strings.Fields(`echo ubus call network interface dump route n awk gw cut d f1 proto uptime date uci q get system ntp enabled
		sysntpd init etc running x if then fi for in do done d dhcp dnsmasq noresolv servers dnssec dns nameserver print isp tmp resolv conf auto head
		ping tail c W A inet6 now read u nslookup s true e a b v6 gw1 dump em sleep sh rm bin sbin var run exit
		i NF via ip addr show peer sub default`) {
		allowed[w] = true
	}
	// words that are labels in echo strings or names of the fixed lookups
	for _, w := range strings.Fields(`state ntp enable dns openwrt org om check invalid sigfail verteiltesysteme net sigok name server
		resolv 1 d proc dev null ping6 t om-check`) {
		allowed[w] = true
	}
	word := regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`)
	for _, op := range netOperations {
		if strings.Contains(op.command, "`") {
			t.Errorf("%s uses backticks", op.Name)
		}
		for _, w := range word.FindAllString(op.command, -1) {
			if !allowed[w] {
				t.Errorf("%s uses unlisted word %q", op.Name, w)
			}
		}
		if op.Timeout <= 0 || op.Timeout > 30*time.Second || op.OutputLimit <= 0 || op.Class != operationRead {
			t.Errorf("%s must be a bounded read", op.Name)
		}
	}
}

func TestNetCommandsParseInShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for _, op := range netOperations {
		if out, err := exec.Command(sh, "-n", "-c", op.command).CombinedOutput(); err != nil {
			t.Errorf("%s: %v %s", op.Name, err, out)
		}
	}
}

func TestLoadWarning(t *testing.T) {
	d := parseHealthDetail("cpus 2\nload 0.5 3.5 1.0\n")
	found := false
	for _, w := range d.Warnings {
		found = found || strings.Contains(w, "busy")
	}
	if !found {
		t.Fatalf("%v", d.Warnings)
	}
	if d := parseHealthDetail("cpus 2\nload 0.5 1.0 1.0\n"); len(d.Warnings) != 0 {
		t.Fatalf("%v", d.Warnings)
	}
}

func netJudgeFor(gw, in netPing, hist netHist) healthNet {
	h := healthNet{WANIface: "wan", WANUp: true, GatewayPng: gw, Internet: in}
	netJudgeWAN(&h, hist)
	return h
}

func netFindingLevel(h healthNet, id string) string {
	for _, f := range h.Findings {
		if f.ID == id {
			return f.Severity
		}
	}
	return ""
}

func TestNetJudgeGatewayInfoWhenInternetWorks(t *testing.T) {
	ms := 20.0
	h := netJudgeFor(netPing{Sent: true, LossPct: 100}, netPing{Sent: true, LossPct: 0, AvgMs: &ms}, netHist{})
	if got := netFindingLevel(h, "gateway"); got != "info" {
		t.Fatalf("gateway level %q, want info when internet has no loss", got)
	}
	h = netJudgeFor(netPing{Sent: true, LossPct: 100}, netPing{Sent: true, LossPct: 100}, netHist{})
	if got := netFindingLevel(h, "gateway"); got != "bad" {
		t.Fatalf("gateway level %q, want bad when internet is down too", got)
	}
}

func TestNetJudgeOneLostPingNeedsWindow(t *testing.T) {
	ms := 20.0
	one := netPing{Sent: true, LossPct: 33, AvgMs: &ms}
	if got := netFindingLevel(netJudgeFor(netPing{}, one, netHist{}), "internet"); got != "ok" {
		t.Fatalf("one lost ping alone: %q, want ok", got)
	}
	quiet, noisy := 0.2, 4.0
	if got := netFindingLevel(netJudgeFor(netPing{}, one, netHist{LossPct30m: &quiet}), "internet"); got != "ok" {
		t.Fatalf("quiet window: %q, want ok", got)
	}
	if got := netFindingLevel(netJudgeFor(netPing{}, one, netHist{LossPct30m: &noisy}), "internet"); got != "warn" {
		t.Fatalf("lossy window: %q, want warn", got)
	}
	if got := netFindingLevel(netJudgeFor(netPing{}, netPing{Sent: true, LossPct: 66, AvgMs: &ms}, netHist{}), "internet"); got != "warn" {
		t.Fatalf("heavy loss: %q, want warn", got)
	}
}

func TestNetJudgeSlowFollowsBaseline(t *testing.T) {
	ms, base := 400.0, 550.0
	if got := netFindingLevel(netJudgeFor(netPing{}, netPing{Sent: true, AvgMs: &ms}, netHist{}), "internet"); got != "warn" {
		t.Fatalf("no baseline: %q, want warn", got)
	}
	if got := netFindingLevel(netJudgeFor(netPing{}, netPing{Sent: true, AvgMs: &ms}, netHist{BaselineMs: &base}), "internet"); got != "ok" {
		t.Fatalf("satellite baseline: %q, want ok", got)
	}
}
