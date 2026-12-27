package main

import "strings"

// Feed installs (apk add / opkg install from the live feed) are guarded by one shared shell
// function. A senior admin checks three things before installing from a feed:
//  1. free flash and RAM, so a full overlay never breaks later config saves;
//  2. a dry run (apk add --simulate / opkg install --noaction), so the feed is reachable and
//     the kernel modules match the running kernel (a mismatch cannot be satisfied);
//  3. the dry run upgrades or replaces nothing already installed. Partial upgrades are unsafe
//     (his 2026-12-09 rule), so the answer is "update the firmware first".
//
// The guard prints "OM_GUARD:<reason>" on stderr and exits 3; executeRaw turns that into a
// plain sentence for the page. Package names are constants, never from the browser.
const feedGuardExit = 3

// om_t runs a command and kills it after $1 seconds (BusyBox has no timeout). Only for reads
// such as the index update: killing a running install can break the package database.
const feedTimeLimitFn = `om_t() { om_s=$1; shift; "$@" & om_p=$!; ` +
	`( om_i=0; while [ $om_i -lt $om_s ] && kill -0 $om_p; do sleep 1 || exit 0; om_i=$((om_i+1)); done; kill $om_p ) >/dev/null 2>&1 </dev/null & ` +
	`wait $om_p; }; `

// feedUpdateSeconds bounds the package index update: a device without a working route or DNS
// to its feed can otherwise hang until the whole SSH command times out.
const feedUpdateSeconds = "60"

const feedGuardFn = feedTimeLimitFn + `om_guard() { ` +
	`F=$(df -k /overlay 2>/dev/null | awk 'NR==2{print $4}'); [ -n "$F" ] || F=$(df -k / 2>/dev/null | awk 'NR==2{print $4}'); ` +
	`M=$(awk '/^MemAvailable:/{print $2}' /proc/meminfo 2>/dev/null); ` +
	`[ "${F:-0}" -ge 2048 ] || { echo "OM_GUARD:space" >&2; return 3; }; ` +
	`[ "${M:-0}" -ge 8192 ] || { echo "OM_GUARD:memory" >&2; return 3; }; ` +
	`if command -v opkg >/dev/null 2>&1; then ` +
	`{ [ -n "$OM_FEED_UPDATED" ] || om_t ` + feedUpdateSeconds + ` opkg update >/dev/null 2>&1; } || { echo "OM_GUARD:feed" >&2; return 3; }; ` +
	`S=$(opkg install --noaction "$@" 2>&1) || { echo "OM_GUARD:simulate" >&2; return 3; }; ` +
	`echo "$S" | grep -Eq '^(Upgrading|Downgrading) ' && { echo "OM_GUARD:upgrade" >&2; return 3; }; ` +
	`N=$(echo "$S" | grep -c '^Installing '); ` +
	`elif command -v apk >/dev/null 2>&1; then ` +
	`{ [ -n "$OM_FEED_UPDATED" ] || om_t ` + feedUpdateSeconds + ` apk update >/dev/null 2>&1; } || { echo "OM_GUARD:feed" >&2; return 3; }; ` +
	`S=$(apk add --simulate "$@" 2>&1 </dev/null) || { echo "OM_GUARD:simulate" >&2; return 3; }; ` +
	`echo "$S" | grep -Eqi '^[[:space:]]*(\([0-9]+/[0-9]+\)[[:space:]]+)?(upgrading|downgrading|replacing|purging)' && { echo "OM_GUARD:upgrade" >&2; return 3; }; ` +
	`N=$(echo "$S" | grep -ciE '^[[:space:]]*(\([0-9]+/[0-9]+\)[[:space:]]+)?installing'); ` +
	`else echo "OM_GUARD:nomanager" >&2; return 3; fi; ` +
	`[ "${F:-0}" -ge $((2048 + 512 * ${N:-0})) ] || { echo "OM_GUARD:space" >&2; return 3; }; return 0; }; ` +
	`om_add() { if command -v opkg >/dev/null 2>&1; then opkg install "$@" 2>&1; else apk add "$@" 2>&1; fi; }; `

// feedGuardFnQuoted is the guard function for embedding inside a single-quoted sh -c script.
func feedGuardFnQuoted() string { return strings.ReplaceAll(feedGuardFn, "'", `'\''`) }

// feedInstallScript returns the guarded install for a shell word list of packages, for
// example "sqm-scripts kmod-sched-cake" or "$P". It stops before installing when a guard fails.
func feedInstallScript(pkgs string) string {
	return feedGuardFn + `om_guard ` + pkgs + ` || exit 3; om_add ` + pkgs
}

// feedGuardMessages are the plain sentences shown for each guard reason.
var feedGuardMessages = map[string]string{
	"space":     "the device does not have enough free flash space for this package; nothing was installed",
	"memory":    "the device does not have enough free memory to install this package; nothing was installed",
	"feed":      "the device could not reach its package feed; nothing was installed",
	"simulate":  "the package cannot be installed from the device's feed (missing or built for another kernel); update the firmware first. Nothing was installed",
	"upgrade":   "installing this would upgrade other installed packages; update the firmware first. Nothing was installed",
	"nomanager": "the device has no package manager; nothing was installed",
}

// feedGuardError turns captured stderr into a plain sentence, or "" when it has no guard line.
func feedGuardError(stderr string) string {
	i := strings.Index(stderr, "OM_GUARD:")
	if i < 0 {
		return ""
	}
	code := strings.TrimSpace(strings.SplitN(stderr[i+len("OM_GUARD:"):], "\n", 2)[0])
	return feedGuardMessages[code]
}
