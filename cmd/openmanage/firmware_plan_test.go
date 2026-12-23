package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestValidBuildServerURL(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"https://sysupgrade.openwrt.org/":  "https://sysupgrade.openwrt.org",
		"https://asu.example.com/sub":      "https://asu.example.com/sub",
		"http://192.168.1.20:8000":         "http://192.168.1.20:8000",
		"http://asu.lan":                   "",
		"http://8.8.8.8":                   "",
		"https://user:pw@asu.example.com":  "",
		"https://asu.example.com/?token=x": "",
		"ftp://asu.example.com":            "",
		"sysupgrade.openwrt.org":           "",
	} {
		got, ok := validBuildServerURL(raw)
		if (want == "") == ok || got != want {
			t.Errorf("%q: got %q %v, want %q", raw, got, ok, want)
		}
	}
}

func TestCompareReleases(t *testing.T) {
	t.Parallel()
	ordered := []string{"23.05.5", "24.10.0-rc0", "24.10.0-rc1", "24.10.0", "24.10.4", "24.10-SNAPSHOT", "25.12.0-rc2", "25.12.0", "25.12.10", "SNAPSHOT"}
	for i := 1; i < len(ordered); i++ {
		if compareReleases(ordered[i-1], ordered[i]) >= 0 {
			t.Errorf("%s should sort before %s", ordered[i-1], ordered[i])
		}
	}
	if releaseBranch("25.12.2") != "25.12" || releaseBranch("24.10-SNAPSHOT") != "24.10" || releaseBranch("SNAPSHOT") != "SNAPSHOT" {
		t.Fatal("branch of a release")
	}
	if rv, ok := parseReleaseVersion("24.10.0-rc0"); !ok || !rv.releaseCandidate {
		t.Fatal("rc0 must retain release-candidate identity")
	}
	for _, bad := range []string{"", "25.12", "../x", "25.12.2/../../", "25.12.2 "} {
		if releaseVersionPattern.MatchString(bad) {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestResolveProfile(t *testing.T) {
	t.Parallel()
	p := asuProfiles{Profiles: map[string]asuProfile{"cudy_wr3000-v1": {SupportedDevices: []string{"cudy,wr3000-v1", "cudy,wr3000-v1-alt"}}}}
	if got, ok := resolveProfile("cudy,wr3000-v1", p); !ok || got != "cudy_wr3000-v1" {
		t.Fatalf("direct: %q %v", got, ok)
	}
	if got, ok := resolveProfile("cudy,wr3000-v1-alt", p); !ok || got != "cudy_wr3000-v1" {
		t.Fatalf("alias: %q %v", got, ok)
	}
	if _, ok := resolveProfile("other,board", p); ok {
		t.Fatal("unknown board must not resolve")
	}
}

func TestPlanPackages(t *testing.T) {
	t.Parallel()
	m := firmwareManifest{
		UserInstalled:   []string{"luci-theme-fluent", "wpad-openssl", "libfoo20240329", "old-dropped", "old-name"},
		RemovedDefaults: []string{"wpad-basic-mbedtls", "gone-default"},
	}
	defaults := map[string]bool{"wpad-basic-mbedtls": true, "busybox": true}
	available := map[string]bool{"wpad-openssl": true, "libfoo": true, "new-name": true}
	changes := []asuPackageChange{
		{Source: "old-name", Target: "new-name", Revision: 100},
		{Source: "old-dropped", Revision: 100},
		{Source: "wpad-openssl", Target: "future", Revision: 999},
	}
	var plan firmwarePlan
	planPackages(m, defaults, available, changes, 0, 500, &plan)
	if !slices.Equal(plan.Packages, []string{"libfoo", "new-name", "wpad-openssl", "-wpad-basic-mbedtls"}) {
		t.Fatalf("packages = %v", plan.Packages)
	}
	if !slices.Equal(plan.Unavailable, []string{"luci-theme-fluent"}) || !slices.Equal(plan.Dropped, []string{"old-dropped"}) ||
		len(plan.Renamed) != 1 || plan.Renamed[0] != (packageRename{"old-name", "new-name"}) {
		t.Fatalf("plan = %+v", plan)
	}
	if !slices.Equal(plan.RemovedDefaults, []string{"wpad-basic-mbedtls"}) {
		t.Fatalf("removed defaults = %v (a removal that is no longer a default is not requested)", plan.RemovedDefaults)
	}
}

func TestPlanPackagesABIVersionRename(t *testing.T) {
	t.Parallel()
	// A same-release reinstall lists libgcc1/jansson4, but the feed names them libgcc/jansson.
	// They are kept under the feed name, not reported as unavailable.
	m := firmwareManifest{UserInstalled: []string{"libgcc1", "jansson4"}}
	available := map[string]bool{"libgcc": true, "jansson": true}
	var plan firmwarePlan
	planPackages(m, map[string]bool{}, available, nil, 0, 0, &plan)
	if !slices.Equal(plan.Kept, []string{"libgcc", "jansson"}) {
		t.Fatalf("kept = %v", plan.Kept)
	}
	if len(plan.Unavailable) != 0 {
		t.Fatalf("unavailable = %v", plan.Unavailable)
	}
}

// fakeASU serves the ASU and upstream JSON the plan reads, in the shapes the ASU
// server (asu/main.py, asu/util.py) and owut use.
func fakeASU(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	var srv *httptest.Server
	files := map[string]string{
		"/json/v1/overview.json": `{"latest":["25.12.2","24.10.4"],"upstream_url":"UPSTREAM","branches":{
			"25.12":{"enabled":true,"path":"releases/{version}","versions":["25.12.2","25.12.1","25.12-SNAPSHOT"],"targets":{"mediatek/filogic":"aarch64_cortex-a53","x86/64":"x86_64"},
				"package_changes":[{"source":"luci-app-oldname","target":"luci-app-newname","revision":30000}]},
			"24.10":{"enabled":true,"path":"releases/{version}","versions":["24.10.4","24.10.0"],"targets":{"mediatek/filogic":"aarch64_cortex-a53"}},
			"21.02":{"enabled":false,"path":"releases/{version}","versions":["21.02.7"]}}}`,
		"/releases/25.12.2/targets/mediatek/filogic/profiles.json": `{"version_code":"r32400-abc","arch_packages":"aarch64_cortex-a53",
			"default_packages":["busybox","dnsmasq","wpad-basic-mbedtls","luci"],"linux_kernel":{"version":"6.12.74"},
			"profiles":{"cudy_wr3000-v1":{"device_packages":["kmod-mt7915e","-dnsmasq"],"supported_devices":["cudy,wr3000-v1"],"titles":[{"vendor":"Cudy","model":"WR3000","variant":"v1"}]}}}`,
		"/json/v1/releases/25.12.2/targets/mediatek/filogic/index.json":    `{"architecture":"aarch64_cortex-a53","packages":{"kmod-mt7915e":"6.12"}}`,
		"/json/v1/releases/25.12.2/packages/aarch64_cortex-a53-index.json": `{"luci-app-newname":"1.0","tcpdump":"4.99","wpad-openssl":"2025"}`,
	}
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(strings.ReplaceAll(body, "UPSTREAM", srv.URL)))
	}))
	t.Cleanup(srv.Close)
	old := buildServer
	buildServer = newBuildServerClient()
	buildServer.http.Transport = srv.Client().Transport
	t.Cleanup(func() { buildServer = old })
	return srv, &hits
}

func TestFirmwarePlanAgainstFakeASU(t *testing.T) {
	// Serial: fakeASU swaps the global buildServer.
	srv, hits := fakeASU(t)
	ctx := context.Background()
	ov, err := fetchOverview(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var versions []string
	for _, r := range overviewReleases(ov) {
		versions = append(versions, r.Version)
	}
	if !slices.Equal(versions, []string{"25.12-SNAPSHOT", "25.12.2", "25.12.1", "24.10.4", "24.10.0"}) {
		t.Fatalf("releases = %v (disabled branches are hidden, newest first)", versions)
	}

	m := firmwareManifest{
		Release: "25.12.1", Target: "mediatek/filogic", BoardName: "cudy,wr3000-v1", PackageManager: "apk", ROMKnown: true,
		UserInstalled:   []string{"luci-theme-fluent", "luci-app-oldname", "tcpdump"},
		RemovedDefaults: []string{"wpad-basic-mbedtls", "dnsmasq"},
	}
	plan, err := firmwarePlanFor(ctx, srv.URL, m, "25.12.2")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Profile != "cudy_wr3000-v1" || plan.ProfileTitle != "Cudy WR3000 v1" || plan.VersionCode != "r32400-abc" || plan.Kernel != "6.12.74" || plan.PackageManager != "apk" {
		t.Fatalf("plan identity = %+v", plan)
	}
	if !slices.Equal(plan.Packages, []string{"luci-app-newname", "tcpdump", "-wpad-basic-mbedtls"}) {
		t.Fatalf("packages = %v (dnsmasq is not a default for this profile, so it is not removed again)", plan.Packages)
	}
	if !slices.Equal(plan.Unavailable, []string{"luci-theme-fluent"}) || len(plan.Blockers) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	before := hits.Load()
	if _, err := firmwarePlanFor(ctx, srv.URL, m, "25.12.2"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != before {
		t.Fatal("release metadata should come from the cache the second time")
	}

	m.BoardName = "unknown,board"
	if plan, err = firmwarePlanFor(ctx, srv.URL, m, "25.12.2"); err != nil || len(plan.Blockers) != 1 {
		t.Fatalf("unknown board: %v %+v", err, plan.Blockers)
	}
	m.BoardName = "cudy,wr3000-v1"
	if plan, err = firmwarePlanFor(ctx, srv.URL, m, "24.10.4"); err != nil || len(plan.Blockers) == 0 || plan.PackageManager != "opkg" {
		t.Fatalf("apk to opkg must be blocked: %v %+v", err, plan)
	}
	if _, err = firmwarePlanFor(ctx, srv.URL, m, "21.02.7"); err == nil {
		t.Fatal("a disabled branch is not offered")
	}
}

func TestBuildServerRefusesCrossHostRedirect(t *testing.T) {
	t.Parallel()
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	defer other.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/x", http.StatusFound)
	}))
	defer srv.Close()
	c := newBuildServerClient()
	c.http.Transport = srv.Client().Transport
	var out map[string]any
	if err := c.getJSON(context.Background(), srv.URL+"/json/v1/overview.json", &out); err == nil {
		t.Fatal("a redirect to another host must be refused")
	}
}

func TestFirmwareEndpointRoles(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		role    string
	}{
		"settings update needs admin": {(&app{}).updateFirmwareSettings, "operator"},
		"releases need operator":      {(&app{}).listFirmwareReleases, "readonly"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", strings.NewReader(`{}`))
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, authUser{ID: "u", Role: tc.role}))
		rec := httptest.NewRecorder()
		tc.handler(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, rec.Code)
		}
	}
}

func TestPlanPackagesGatesChangesOnInstalledRevision(t *testing.T) {
	t.Parallel()
	m := firmwareManifest{UserInstalled: []string{"old-name"}}
	available := map[string]bool{"old-name": true, "new-name": true}
	changes := []asuPackageChange{{Source: "old-name", Target: "new-name", Revision: 100}}

	var before firmwarePlan
	planPackages(m, nil, available, changes, 90, 500, &before)
	if !slices.Equal(before.Packages, []string{"new-name"}) || len(before.Renamed) != 1 {
		t.Fatalf("a device older than the change is renamed: %+v", before)
	}
	var after firmwarePlan
	planPackages(m, nil, available, changes, 200, 500, &after)
	if !slices.Equal(after.Packages, []string{"old-name"}) || len(after.Renamed) != 0 {
		t.Fatalf("a device already past the change keeps the name it has: %+v", after)
	}
}

func TestPlanPackagesKeepsRemovedDefaultsRemovedUnderNewName(t *testing.T) {
	t.Parallel()
	m := firmwareManifest{RemovedDefaults: []string{"firewall", "odhcpd", "same"}}
	defaults := map[string]bool{"firewall4": true, "same": true}
	changes := []asuPackageChange{
		{Source: "firewall", Target: "firewall4", Revision: 10},
		{Source: "odhcpd", Revision: 10},
	}
	var plan firmwarePlan
	planPackages(m, defaults, map[string]bool{}, changes, 0, 500, &plan)
	if !slices.Equal(plan.Packages, []string{"-firewall4", "-same"}) {
		t.Fatalf("packages = %v (a removed default stays removed under its new name; a dropped one needs no removal)", plan.Packages)
	}
}

func TestPlanPackagesRequestsStockImagePackages(t *testing.T) {
	t.Parallel()
	m := firmwareManifest{
		UserInstalled: []string{"luci-theme-fluent"},
		ImagePackages: []string{"busybox", "luci", "luci-base", "luci-mod-dashboard", "uhttpd", "libfoo20240329", "image-only", "old-dropped"},
	}
	defaults := map[string]bool{"busybox": true, "uhttpd": true}
	available := map[string]bool{"luci": true, "luci-base": true, "luci-mod-dashboard": true, "uhttpd": true, "libfoo": true, "busybox": true}
	changes := []asuPackageChange{{Source: "old-dropped", Revision: 100}}
	var plan firmwarePlan
	planPackages(m, defaults, available, changes, 0, 500, &plan)
	if !slices.Equal(plan.Packages, []string{"libfoo", "luci", "luci-base", "luci-mod-dashboard"}) {
		t.Fatalf("packages = %v", plan.Packages)
	}
	if !slices.Equal(plan.NotIncluded, []string{"image-only", "old-dropped"}) {
		t.Fatalf("not included = %v", plan.NotIncluded)
	}
}

func TestPlanPackagesUsesWorldNotDependencies(t *testing.T) {
	t.Parallel()
	m := firmwareManifest{
		PackageManager: "opkg",
		World:          []string{"busybox", "luci", "tcpdump"},
		// ImagePackages still lists every non-user package, including dependencies.
		ImagePackages: []string{"busybox", "luci", "libfoo", "opkg", "kmod-x"},
	}
	defaults := map[string]bool{"busybox": true}
	available := map[string]bool{"luci": true, "tcpdump": true, "libfoo": true, "opkg": true, "kmod-x": true}
	var plan firmwarePlan
	planPackages(m, defaults, available, nil, 0, 500, &plan)
	if !slices.Contains(plan.Packages, "luci") || !slices.Contains(plan.Packages, "tcpdump") {
		t.Fatalf("world packages missing: %v", plan.Packages)
	}
	for _, dep := range []string{"libfoo", "opkg", "kmod-x"} {
		if slices.Contains(plan.Packages, dep) {
			t.Fatalf("dependency %s must not be requested: %v", dep, plan.Packages)
		}
	}
}

func TestInventoryTruncationBlocksPlanning(t *testing.T) {
	t.Parallel()
	blockers := inventoryBlockers(firmwareManifest{Truncated: true})
	if len(blockers) != 1 || !strings.Contains(blockers[0], "truncated") {
		t.Fatalf("blockers = %v", blockers)
	}
	if len(inventoryBlockers(firmwareManifest{})) != 0 {
		t.Fatal("a complete inventory must not block")
	}
}

// The AX23 case: its image was built by ASU/owut, so every extra sits in the ROM world.
func TestPlanPackagesKeepsAsuBuiltDeviceExtras(t *testing.T) {
	t.Parallel()
	extras := []string{"bmx7", "bmx7-uci-config", "usteer", "luci-app-usteer", "watchcat", "luci-app-watchcat", "owut",
		"attendedsysupgrade-common", "luci-app-attendedsysupgrade", "ethtool", "iwinfo", "luci-compat", "luci-lib-base", "luci-lib-ip",
		"luci-lib-ipkg", "luci-lib-jsonc", "luci-lib-nixio", "luci-lua-runtime", "luci-mod-dashboard", "rpcd-mod-rpcsys",
		"ucode-mod-lua", "ucode-mod-uclient", "libopenssl3", "libopenssl-conf", "libopenssl-legacy", "libatomic1", "liblucihttp-lua",
		"kmod-crypto-acompress", "kmod-lib-lzo", "wpad-openssl"}
	var pkgs []firmwarePackage
	avail := map[string]bool{"wpad-basic-mbedtls": true, "busybox": true}
	for _, n := range append(extras, "busybox") {
		pkgs = append(pkgs, firmwarePackage{Name: n})
		avail[n] = true
	}
	m := firmwareManifest{Packages: pkgs, ImagePackages: append(extras, "busybox"), ROMKnown: true}
	defaults := map[string]bool{"busybox": true, "wpad-basic-mbedtls": true}
	var plan firmwarePlan
	planPackages(m, defaults, avail, nil, 0, 500, &plan)
	for _, n := range extras {
		if !slices.Contains(plan.Packages, n) {
			t.Errorf("%s missing from the build request %v", n, plan.Packages)
		}
	}
	if !slices.Contains(plan.Packages, "-wpad-basic-mbedtls") || !slices.Equal(plan.RemovedDefaults, []string{"wpad-basic-mbedtls"}) {
		t.Fatalf("wpad swap must be kept: %v", plan.Packages)
	}
}

// A default that is new in the release (24.10 -> 25.12) must not be removed just
// because the device lacks it; only swapped families are.
func TestPlanPackagesDoesNotRemoveNewReleaseDefaults(t *testing.T) {
	t.Parallel()
	m := firmwareManifest{Packages: []firmwarePackage{{Name: "busybox"}, {Name: "wpad-openssl"}, {Name: "dnsmasq-full"}}}
	defaults := map[string]bool{"busybox": true, "apk-mbedtls": true, "kmod-mt7915e": true, "wpad-basic-mbedtls": true, "dnsmasq": true}
	avail := map[string]bool{"busybox": true, "wpad-openssl": true, "dnsmasq-full": true}
	var plan firmwarePlan
	planPackages(m, defaults, avail, nil, 0, 500, &plan)
	if !slices.Equal(plan.RemovedDefaults, []string{"dnsmasq", "wpad-basic-mbedtls"}) {
		t.Fatalf("removed = %v", plan.RemovedDefaults)
	}
	if slices.Contains(plan.Packages, "-apk-mbedtls") || slices.Contains(plan.Packages, "-kmod-mt7915e") {
		t.Fatalf("new defaults removed: %v", plan.Packages)
	}
}

func TestPlanPackagesTracksImagePackageRenames(t *testing.T) {
	t.Parallel()
	m := firmwareManifest{ImagePackages: []string{"luci-app-old"}}
	var plan firmwarePlan
	planPackages(m, nil, map[string]bool{"luci-app-new": true}, []asuPackageChange{{Source: "luci-app-old", Target: "luci-app-new", Revision: 100}}, 0, 500, &plan)
	if !slices.Equal(plan.Packages, []string{"luci-app-new"}) || len(plan.Renamed) != 1 || plan.Renamed[0] != (packageRename{"luci-app-old", "luci-app-new"}) {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestPlanPackagesKeepsAccessCriticalRemovedDefaults(t *testing.T) {
	t.Parallel()
	defaults := map[string]bool{
		"dropbear": true, "kmod-mt7915e": true, "apk-mbedtls": true,
		"base-files": true, "wpad-basic-mbedtls": true,
	}
	available := map[string]bool{}
	for name := range defaults {
		available[name] = true
	}
	available["wpad-openssl"] = true
	m := firmwareManifest{
		Packages:        []firmwarePackage{{Name: "wpad-openssl"}},
		ImagePackages:   []string{"wpad-openssl"},
		RemovedDefaults: []string{"dropbear", "kmod-mt7915e", "apk-mbedtls", "base-files"},
		ROMKnown:        true,
	}
	var plan firmwarePlan
	planPackages(m, defaults, available, nil, 0, 500, &plan)

	for _, name := range []string{"dropbear", "kmod-mt7915e", "apk-mbedtls", "base-files"} {
		if slices.Contains(plan.Packages, "-"+name) || slices.Contains(plan.RemovedDefaults, name) {
			t.Errorf("%s must be retained in the image: packages=%v removed=%v", name, plan.Packages, plan.RemovedDefaults)
		}
	}
	if !slices.Contains(plan.Packages, "-wpad-basic-mbedtls") {
		t.Fatalf("a non-critical wpad variant swap should remain possible: %v", plan.Packages)
	}
	if len(plan.Warnings) != 4 {
		t.Fatalf("want one warning for each retained access-critical default, got %v", plan.Warnings)
	}
}

func TestInstalledReleaseVersion(t *testing.T) {
	for in, want := range map[string]string{
		"OpenWrt 25.12.5 r32100-abc":  "25.12.5",
		"OpenWrt 24.10.0-rc2 r1-x":    "24.10.0-rc2",
		"OpenWrt SNAPSHOT r1-x":       "SNAPSHOT",
		"OpenWrt 24.10-SNAPSHOT r1-x": "24.10-SNAPSHOT",
		"OpenWrt":                     "",
		"OpenWrt 25.12.5":             "25.12.5",
	} {
		if got := installedReleaseVersion(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestOlderThanInstalledSnapshot(t *testing.T) {
	t.Parallel()
	m := firmwareManifest{Release: "25.12-SNAPSHOT", Revision: "r32295-abc"}
	order := compareReleases("25.12.7", m.Release)
	if olderThanInstalled(order, "25.12.7", "r33553-def", m) {
		t.Error("a later revision is not a downgrade")
	}
	if !olderThanInstalled(order, "25.12.0", "r32000-def", m) {
		t.Error("an earlier revision is a downgrade")
	}
	if !olderThanInstalled(order, "25.12.7", "", m) {
		t.Error("without revisions the release order decides")
	}
}

// The feeds list libiptext6 and libusb-1.0; the device reports them with the ABI attached.
// Both must be requested, and names that really end in a digit stay as they are.
func TestPlanPackagesDashedABI(t *testing.T) {
	t.Parallel()
	available := map[string]bool{"libiptext6": true, "libusb-1.0": true, "libpcre2": true, "ip6tables-nft": true}
	m := firmwareManifest{UserInstalled: []string{"libiptext6-0", "libusb-1.0-0", "libpcre2", "ip6tables-nft"}}
	var plan firmwarePlan
	planPackages(m, map[string]bool{}, available, nil, 0, 0, &plan)
	want := []string{"ip6tables-nft", "libiptext6", "libpcre2", "libusb-1.0"}
	if !slices.Equal(plan.Packages, want) || len(plan.Unavailable) != 0 {
		t.Errorf("packages = %v, unavailable = %v", plan.Packages, plan.Unavailable)
	}
}
