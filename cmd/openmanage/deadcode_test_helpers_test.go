package main

import (
	"context"
	"net/http"
	"strings"
)

// Helpers only the tests call. They live here so production code has no unreachable
// functions (checked by deadcode in CI).

func decryptSecret(key, ciphertext []byte) ([]byte, error) {
	return openSecret(key, ciphertext, sshKeyAAD)
}

func ceilKB(bytes int64) int64 { return (bytes + 1023) / 1024 }

func planSharedDevice(d sharedDevice, cfg uciConfig, profile []sharedSetting) roamingEntry {
	return planSharedDeviceWithDomains(d, cfg, profile, nil)
}

func securityHeaders(next http.Handler) http.Handler { return securityHeadersWith(next, false) }

func (a *app) reinstallCandidates(ctx context.Context, wanted []string, m firmwareManifest) ([]reinstallCandidate, error) {
	return a.reinstallCandidatesWithDesired(ctx, wanted, nil, m)
}

// leaseTablesTruncated reports whether either lease list of the client-poll output reached
// the per-list line cap (wifiClientsOperation prints at most ipamObsMax lines of each), so
// some leases may be missing.
func leaseTablesTruncated(preamble string) bool {
	section, n := "", 0
	check := func() bool { return (section == "##leases" || section == "##leaseips") && n >= ipamObsMax }
	for _, line := range strings.Split(preamble, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "##") {
			if check() {
				return true
			}
			section, n = line, 0
			continue
		}
		if line != "" {
			n++
		}
	}
	return check()
}

func (s *signalStats) add(dbm int, connected bool) {
	dbm = clampDBM(dbm)
	if s.Samples == 0 || dbm < s.Min {
		s.Min = dbm
	}
	if s.Samples == 0 || dbm > s.Max {
		s.Max = dbm
	}
	s.Samples++
	if connected {
		s.Connected++
	}
	s.Hist[signalBin(dbm)]++
}

// merge adds another summary into s.
func (s *signalStats) merge(o signalStats) {
	if o.Samples == 0 {
		return
	}
	if s.Samples == 0 || o.Min < s.Min {
		s.Min = o.Min
	}
	if s.Samples == 0 || o.Max > s.Max {
		s.Max = o.Max
	}
	s.Samples += o.Samples
	s.Connected += o.Connected
	for i, n := range o.Hist {
		s.Hist[i] += n
	}
}

func (o ipamFixOption) request(name string) dhcpReservationRequest {
	req := dhcpReservationRequest{Op: o.Op, Section: o.Section, TargetIP: o.TargetIP, TargetMAC: o.TargetMAC, TargetName: o.TargetName}
	if o.Op == reservationOpRemove {
		return req
	}
	req.IP, req.Name, req.FromIP, req.FromIPPrefixes, req.AddMACs = o.IP, o.Name, o.FromIP, o.FromIPPrefixes, o.AddMACs
	if name != "" {
		req.Name = name
	}
	return req
}
