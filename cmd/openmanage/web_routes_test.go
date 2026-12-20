package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	webAPIPathRe  = regexp.MustCompile("[\"'`](/api/[^\"'`\\s]*)[\"'`]")
	webTemplateRe = regexp.MustCompile(`\$\{[^}]*\}`)
	// Dark-gated routes are omitted from registerRoutes until their gate flips to true.
	darkGatedRoutes = map[string]bool{
		"/api/usage/flows":                               !liveFlowsUnlocked,
		"/api/geo/countries":                             !geoBlockUnlocked,
		"/api/geo/blocks":                                !geoBlockUnlocked,
		"/api/geo/blocks/preview":                        !geoBlockUnlocked,
		"/api/geo/blocks/apply":                          !geoBlockUnlocked,
		"/api/geo/blocks/reapply":                        !geoBlockUnlocked,
		"/api/router/check":                              !apOnlyUnlocked,
		"/api/network/vlan2/mdns/preview":                !vlan2Unlocked,
		"/api/network/vlan2/ap-guest/preview":            !vlan2Unlocked,
		"/api/network/vlan2/runs":                        !vlan2Unlocked,
		"/api/network/vlan2/mdns/install-avahi":          !vlan2Unlocked,
		"/api/network/vlan2/runs/{x}/apply":              !vlan2Unlocked,
		"/api/network/vlan2/runs/{x}/undo":               !vlan2Unlocked,
		"/api/guest-bot/devices":                         !guestBotCreateUnlocked,
		"/api/guest-bot/networks":                        !guestBotCreateUnlocked,
		"/api/guest-bot/networks/{x}":                    !guestBotCreateUnlocked,
		"/api/ipam/sweep":                                !apOnlyUnlocked,
		"/api/ipam/leases/import":                        !apOnlyUnlocked,
		"/api/ipam/wake":                                 !wolUnlocked,
		"/api/ipam/wake/install":                         !wolUnlocked,
		"/api/guest-wifi/wizard":                         true, // demo-only until backend lands
		"/api/devices/{x}/ap-speed":                      !apSpeedUnlocked,
		"/api/devices/{x}/ap-speed/install":              !apSpeedUnlocked,
		"/api/devices/{x}/ap-speed/run":                  !apSpeedUnlocked,
		"/api/devices/{x}/sqm":                           !sqmUnlocked,
		"/api/devices/{x}/sqm/check":                     !sqmUnlocked,
		"/api/devices/{x}/sqm/speedtest":                 !sqmUnlocked,
		"/api/devices/{x}/sqm/not-now":                   !sqmUnlocked,
		"/api/devices/{x}/sqm/preview":                   !sqmUnlocked,
		"/api/devices/{x}/sqm/apply":                     !sqmUnlocked,
		"/api/devices/{x}/sqm/tuner":                     !sqmUnlocked,
		"/api/devices/{x}/sqm/tuner/run":                 !sqmUnlocked,
		"/api/devices/{x}/sqm/tuner/apply":               !sqmUnlocked,
		"/api/network/mesh/precheck":                     !wifiLinkUnlocked,
		"/api/network/mesh/preview":                      !wifiLinkUnlocked,
		"/api/devices/{x}/router-setup-probe":            !routerSetupUnlocked,
		"/api/network/mesh-groups":                       !meshJoinUnlocked,
		"/api/network/mesh-groups/plan":                  !meshJoinUnlocked,
		"/api/network/mesh-groups/commit":                !meshJoinUnlocked,
		"/api/network/mesh-groups/{x}":                   !meshJoinUnlocked,
		"/api/network/mesh-groups/{x}/members/{x}":       !meshJoinUnlocked,
		"/api/network/mesh-groups/stored%3A1/members/d3": !meshJoinUnlocked,
		"/api/first-contact/find":                        !apOnlyUnlocked,
		"/api/first-contact/adopt":                       !apOnlyUnlocked,
		"/api/first-contact/root-password":               !apOnlyUnlocked,
	}
)

// registeredRoutePaths returns every path pattern passed to registerRoutes, split into segments.
func registeredRoutePaths() [][]string {
	var routes [][]string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		path := pattern
		if i := strings.IndexByte(pattern, ' '); i >= 0 {
			path = pattern[i+1:]
		}
		routes = append(routes, strings.Split(strings.Trim(path, "/"), "/"))
	})
	return routes
}

func segmentMatches(route, call string) bool {
	return route == call ||
		(strings.HasPrefix(route, "{") && strings.HasSuffix(route, "}")) ||
		(strings.HasPrefix(call, "{") && strings.HasSuffix(call, "}"))
}

func pathHasRoute(routes [][]string, path string) bool {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	for _, route := range routes {
		if len(route) != len(segs) {
			continue
		}
		ok := true
		for i := range route {
			if !segmentMatches(route[i], segs[i]) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// pathPrefixHasRoute handles paths built by appending an id or suffix at run time,
// such as "/api/devices/" + id. Some route must start with the fixed part.
func pathPrefixHasRoute(routes [][]string, prefix string) bool {
	segs := strings.Split(strings.Trim(prefix, "/"), "/")
	for _, route := range routes {
		if len(route) < len(segs) {
			continue
		}
		ok := true
		for i := range segs {
			if !segmentMatches(route[i], segs[i]) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// TestWebAPIPathsHaveRoutes fails when web/src calls an /api path that no registered
// route answers. This is how the missing roaming-check route (#523) went unnoticed.
func TestWebAPIPathsHaveRoutes(t *testing.T) {
	t.Parallel()
	routes := registeredRoutePaths()
	if len(routes) < 100 {
		t.Fatalf("only %d routes registered; test setup is wrong", len(routes))
	}
	root := filepath.Join("..", "..", "web", "src")
	if _, err := os.Stat(root); err != nil {
		t.Skip("web/src not found")
	}
	checked := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".tsx")) {
			return err
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range webAPIPathRe.FindAllStringSubmatch(string(body), -1) {
			path := webTemplateRe.ReplaceAllString(m[1], "{x}")
			if i := strings.IndexAny(path, "?#"); i >= 0 {
				path = path[:i]
			}
			if path == "/api" || path == "/api/" {
				continue
			}
			checked++
			found := false
			if strings.HasSuffix(path, "/") || strings.HasSuffix(path, "{x}") && !strings.Contains(m[1], "/{x}") {
				found = pathPrefixHasRoute(routes, path) || darkGatedRoutes[path]
			} else {
				found = pathHasRoute(routes, path) || darkGatedRoutes[path]
			}
			if !found {
				t.Errorf("%s calls %s but no route is registered for it", p, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("only %d web API paths found; scan is broken", checked)
	}
}

func TestServiceWorkerHeaders(t *testing.T) {
	t.Parallel()
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := securityHeadersWith(ok, false)

	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/sw.js", nil))
	if got := res.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("/sw.js Cache-Control = %q, want %q", got, "no-cache")
	}

	apiRes := httptest.NewRecorder()
	h.ServeHTTP(apiRes, httptest.NewRequest(http.MethodGet, "/api/devices", nil))
	if got := apiRes.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("/api/devices Cache-Control = %q, want %q", got, "no-store")
	}

	rootRes := httptest.NewRecorder()
	h.ServeHTTP(rootRes, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := rootRes.Header().Get("Cache-Control"); got != "" {
		t.Fatalf("/ Cache-Control = %q, want empty", got)
	}
}
