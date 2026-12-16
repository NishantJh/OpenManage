package settingscatalog

import "testing"

func TestValidIPv4OrCIDR(t *testing.T) {
	for v, ok := range map[string]bool{"192.168.1.1": true, "192.168.1.1/24": true, "192.168.1.1/0": false, "192.168.1.1/x": false, "fe80::1": false, "": false} {
		if got := ValidIPv4OrCIDR(v) == ""; got != ok {
			t.Errorf("%q valid=%v want %v", v, got, ok)
		}
	}
}
