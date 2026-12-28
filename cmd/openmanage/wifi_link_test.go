package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestParseMeshScan(t *testing.T) {
	t.Parallel()
	out := `@@scan
ap phy1-ap0 aa:bb:cc:dd:ee:01 -62 Home
ap phy1-ap0 aa:bb:cc:dd:ee:02 -80 Shed
ap phy1-ap0 aa:bb:cc:dd:ee:03 not-a-number Broken
garbage
`
	aps := parseMeshScan(out)
	if len(aps) != 2 {
		t.Fatalf("aps = %+v", aps)
	}
	if aps[0].SignalDBm != -62 || aps[0].SSID != "Home" || aps[1].SignalDBm != -80 {
		t.Fatalf("aps = %+v", aps)
	}
}

func TestParseMeshScanTwoDecimals(t *testing.T) {
	t.Parallel()
	out := "@@scan\nap phy1-ap0 aa:bb:cc:dd:ee:01 -8.00 Near\nap phy1-ap0 aa:bb:cc:dd:ee:02 -62.50 Far\n"
	aps := parseMeshScan(out)
	if len(aps) != 2 || aps[0].SignalDBm != -8 || aps[1].SignalDBm != -63 {
		t.Fatalf("aps = %+v", aps)
	}
}

func TestMeshLinkHealth(t *testing.T) {
	t.Parallel()
	if h := meshLinkHealthFor(nil, nil); h.Status != "unknown" {
		t.Fatalf("no nodes = %+v", h)
	}
	weak := -80
	if h := meshLinkHealthFor([]meshNodeView{{MeshPeers: 1}}, &weak); h.Status != "weak" {
		t.Fatalf("weak = %+v", h)
	}
	strong := -55
	if h := meshLinkHealthFor([]meshNodeView{{MeshPeers: 1}}, &strong); h.Status != "ok" {
		t.Fatalf("ok = %+v", h)
	}
	if h := meshLinkHealthFor([]meshNodeView{{MeshPeers: 0}}, &strong); h.Status != "down" {
		t.Fatalf("down = %+v", h)
	}
}

func TestMeshLinkRollbackWindow(t *testing.T) {
	t.Parallel()
	if meshRollbackSeconds != 300 {
		t.Fatalf("the Wi-Fi link window must be 5 minutes, got %d", meshRollbackSeconds)
	}
}

func TestMeshApplyOutcome(t *testing.T) {
	t.Parallel()
	if ready, _ := meshApplyOutcome("applied", meshPeerProbe{Peers: 1, FramesSeen: 10}); !ready {
		t.Fatal("an up peer with frames must allow the unplug")
	}
	if ready, detail := meshApplyOutcome("applied", meshPeerProbe{}); ready || !strings.Contains(detail, "wired configuration") {
		t.Fatalf("an up-but-silent peer must not allow the unplug: %v %q", ready, detail)
	}
	if ready, detail := meshApplyOutcome("rolled_back", meshPeerProbe{Peers: 1, FramesSeen: 10}); ready || !strings.Contains(detail, "wired configuration") {
		t.Fatalf("a rollback must keep the wired configuration: %v %q", ready, detail)
	}
	if ready, detail := meshApplyOutcome("failed", meshPeerProbe{}); ready || !strings.Contains(detail, "wired configuration") {
		t.Fatalf("a failure must keep the wired configuration: %v %q", ready, detail)
	}
}

func TestMeshScanCommandUsesOnlyStockTools(t *testing.T) {
	t.Parallel()
	allowed := map[string]bool{
		"echo": true, "scan": true, "for": true, "i": true, "in": true, "do": true, "done": true,
		"iw": true, "dev": true, "awk": true, "print": true, "iface": true, "v": true, "bss": true,
		"signal": true, "sig": true, "ssid": true, "sub": true, "if": true, "ap": true, "true": true,
		"n": true, "null": true, "Interface": true, "BSS": true, "SSID": true, "t": true,
		// The idle-radio check and ap-force scan: shell words, BusyBox head/grep and iw arguments.
		"ap-force": true, "o": true, "w": true, "j": true, "s": true, "info": true, "wiphy": true, "busy": true,
		"head": true, "grep": true, "c": true, "station": true, "dump": true, "Station": true, "then": true,
		"elif": true, "else": true, "fi": true, "continue": true, "failed": true,
	}
	for _, word := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_-]*`).FindAllString(meshScanOperation.command, -1) {
		if !allowed[word] {
			t.Errorf("mesh scan uses %q; stock OpenWrt may not have it", word)
		}
	}
}

func TestMeshLinkRoutesAreDarkWhileLocked(t *testing.T) {
	t.Parallel()
	if wifiLinkUnlocked {
		t.Skip("gate is unlocked; the pre-check and preview routes are expected")
	}
	var paths []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		paths = append(paths, pattern)
	})
	apply := false
	for _, p := range paths {
		if strings.Contains(p, "/mesh/apply") {
			apply = true
		}
		if strings.Contains(p, "/mesh/precheck") || strings.Contains(p, "/mesh/preview") {
			t.Fatalf("locked gate registered %s", p)
		}
	}
	if !apply {
		t.Fatal("the live mesh apply route must stay registered while the new routes are dark")
	}
}
