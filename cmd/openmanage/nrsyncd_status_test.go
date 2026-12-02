package main

import (
	"net/http"
	"strings"
	"testing"
)

// nrsyncd is only read, never installed from the internet by OpenManage. The install and
// remove routes were removed (code review A2); it comes back later as a package source.
func TestNrsyncdHasNoWriteRoutes(t *testing.T) {
	t.Parallel()
	registerRoutes(&app{}, func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		if strings.Contains(pattern, "nrsyncd") && !strings.HasPrefix(pattern, "GET ") {
			t.Errorf("nrsyncd must be read-only, found route %q", pattern)
		}
	})
}
