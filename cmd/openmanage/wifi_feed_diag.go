package main

import (
	"regexp"
	"strings"
	"time"
)

// wifiFeedDiagCommand is a read-only look at why the package feeds could not be refreshed. It
// changes nothing: it reads the clock, the default route, the first configured feed URL (apk
// repositories or opkg feeds), resolves that host and fetches that one index file to /dev/null.
const wifiFeedDiagCommand = `exec 2>/dev/null
echo @@clock; date +%Y
echo @@route; if ip route show default | grep -q default; then echo yes; else echo no; fi
U=$(cat /etc/apk/repositories.d/*.list /etc/apk/repositories 2>/dev/null | grep -E '^https?://' | head -n1)
[ -n "$U" ] || U=$(awk '$1 ~ /^src/ && $3 ~ /^https?:/ {print $3 "/Packages.gz"; exit}' /etc/opkg/distfeeds.conf /etc/opkg/customfeeds.conf 2>/dev/null)
echo @@url; echo "$U"
H=${U#*://}; H=${H%%/*}
echo @@dns; if [ -z "$H" ]; then echo none; elif nslookup "$H" 2>&1 | grep -qiE "can't resolve|NXDOMAIN|timed out|no servers|can't find|bad address"; then echo fail; else echo ok; fi
echo @@fetch
if [ -z "$U" ]; then echo nofeed; else
O=$(wget -T 10 -O /dev/null "$U" 2>&1); R=$?
if [ $R = 0 ]; then echo ok; else case "$O" in
*404*|*"Not Found"*) echo 404;;
*ertificate*|*SSL*|*TLS*|*"not supported"*) echo tls;;
*"esolve"*|*"bad address"*|*"nodename"*) echo dns;;
*) echo fail;; esac; fi
fi
true`

var wifiFeedDiagOperation = operation{
	Name: "wifi_package_feed_diag", Label: "Package feed check", Class: operationRead,
	Roles: rolesAdmin, Timeout: 45 * time.Second, OutputLimit: 1024,
	Audit: auditBestEffort, command: wifiFeedDiagCommand,
}

var feedURLPattern = regexp.MustCompile(`^https?://[A-Za-z0-9.-]+(:[0-9]+)?/[A-Za-z0-9._~/+-]{0,200}$`)

// wifiFeedCause is the detected reason the package feeds failed.
type wifiFeedCause struct {
	Kind string // no_route, dns, clock, tls, url, no_feed, unreachable
	Host string
}

// diagnoseWifiFeeds turns the diagnostic's output into one cause. It never guesses: a cause is
// named only when a probe showed it, otherwise the kind is "unreachable".
func diagnoseWifiFeeds(output string) wifiFeedCause {
	sec := splitInventorySections(output)
	first := func(k string) string {
		if len(sec[k]) == 0 {
			return ""
		}
		return strings.TrimSpace(sec[k][0])
	}
	c := wifiFeedCause{Kind: "unreachable"}
	if u := first("url"); feedURLPattern.MatchString(u) {
		h := u[strings.Index(u, "://")+3:]
		c.Host = h[:strings.Index(h, "/")]
	}
	fetch, route, dns, clock := first("fetch"), first("route"), first("dns"), first("clock")
	switch {
	case fetch == "nofeed":
		c.Kind = "no_feed"
	case fetch == "ok":
		// The index downloaded, so the earlier failure was brief; retrying can work.
		c.Kind = "transient"
	case route == "no":
		c.Kind = "no_route"
	case dns == "fail" || fetch == "dns":
		c.Kind = "dns"
	case fetch == "404":
		c.Kind = "url"
	case fetch == "tls" && len(clock) == 4 && clock < "2024":
		c.Kind = "clock"
	case fetch == "tls":
		c.Kind = "tls"
	}
	return c
}

// wifiFeedProblem is the plain sentence pair shown to the user: what is wrong, then what to do.
func wifiFeedProblem(c wifiFeedCause, manager, release string) string {
	host := c.Host
	if host == "" {
		host = "the package server"
	}
	switch c.Kind {
	case "no_route":
		return "This device has no internet connection (it has no default route). Connect its WAN or uplink to a network with internet, then try again."
	case "dns":
		return "This device cannot look up " + host + " (DNS fails). Check the DNS server in its network settings, or that the router it is plugged into gives out working DNS, then try again."
	case "url":
		return "The package server answered, but it has no packages at the address this device uses" + relNote(release) + ". The feed list on the device points to a wrong or retired path. Fix the feed URLs on the device (or upgrade it to a supported OpenWrt release), then try again."
	case "clock":
		return "This device's clock is wrong, so the secure connection to " + host + " is refused. Let it sync its time (it needs internet NTP), then try again."
	case "tls":
		return "This device cannot make a secure connection to " + host + " (certificates or HTTPS support are missing). Check the feed URLs and the ca-bundle package on the device, then try again."
	case "no_feed":
		return "This device has no package feeds configured (" + managerName(manager) + " has no repository list). Restore its feed list, then try again."
	case "transient":
		return "The package feeds did not answer in time, but they are reachable now. Try again."
	}
	return "The package feeds could not be reached, and no single cause was found (the route, DNS and the feed address did not show a clear fault). Check that the device has working internet, then try again."
}

func managerName(m string) string {
	if m == "apk" || m == "opkg" {
		return m
	}
	return "the package manager"
}

func relNote(release string) string {
	if release == "" {
		return ""
	}
	return " (OpenWrt " + release + ")"
}
