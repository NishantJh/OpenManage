package main

import (
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	routeParamRe = regexp.MustCompile(`\{[^}/]*\}`)
	docPathRe    = regexp.MustCompile("`?(?:GET|POST|PUT|PATCH|DELETE)? ?(/api/[A-Za-z0-9_./{}\\-]*)")
)

// TestAPIDocListsEveryRoute fails when a registered route has no mention in docs/api.md.
// Parameter names are ignored, so {id} and {deviceId} match each other.
func TestAPIDocListsEveryRoute(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for _, m := range docPathRe.FindAllStringSubmatch(string(raw), -1) {
		documented[routeParamRe.ReplaceAllString(strings.TrimRight(m[1], "."), "{}")] = true
	}
	var missing []string
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		path := pattern
		if i := strings.IndexByte(pattern, ' '); i >= 0 {
			path = pattern[i+1:]
		}
		if !strings.HasPrefix(path, "/api/") {
			return
		}
		if !documented[routeParamRe.ReplaceAllString(path, "{}")] {
			missing = append(missing, pattern)
		}
	})
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d routes are missing from docs/api.md:\n%s", len(missing), strings.Join(missing, "\n"))
	}
}
