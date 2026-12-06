package main

import (
	"errors"
	"strings"
	"testing"
)

func TestAttentionFailureForFirmwareReasons(t *testing.T) {
	cases := map[error]string{
		errBuildServerTimeout:                                    "did not answer in time",
		errBuildServerDNS:                                        "look up",
		errBuildServerUnreachable:                                "cannot reach",
		errBuildServerNotFound:                                   "no release list",
		errors.New("the build server answered HTTP 502"):         "answered with an error",
		errors.New("the stored build server address is invalid"): "not valid",
	}
	for err, want := range cases {
		f := attentionFailureFor("firmware", err)
		if f.Label != "Firmware updates" || !strings.Contains(f.Reason, want) {
			t.Errorf("%v: got %+v, want reason containing %q", err, f, want)
		}
	}
	if f := attentionFailureFor("ipam", errors.New("secret 10.0.0.1")); strings.Contains(f.Reason, "10.0.0.1") {
		t.Errorf("raw error leaked: %+v", f)
	}
}
