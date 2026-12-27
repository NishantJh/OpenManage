package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The restart must not wait for nrsyncd's own 5 minute wait, and must say why it cannot start.
func TestNrsyncdRestartDoesNotHangWhenANetworkIsNotBroadcasting(t *testing.T) {
	dir := t.TempDir()
	stub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("uci", `case "$*" in
"-q show wireless") printf 'wireless.radio0=wifi-device\nwireless.radio1=wifi-device\nwireless.a=wifi-iface\nwireless.@wifi-iface[1]=wifi-iface\n';;
*.mode) echo ap;;
"-q get wireless.a.device") echo radio0;;
"-q get wireless.@wifi-iface[1].device") echo radio1;;
"-q get wireless.radio1.disabled") echo 1;;
"-q get wireless.@wifi-iface[1].ssid") echo "Guest Wi-Fi";;
esac
`)
	stub("ubus", `echo hostapd.phy0-ap0`)
	stub("nrsyncd", `sleep 30`)
	script := strings.ReplaceAll(nrsyncdRestartScript, "/etc/init.d/nrsyncd", "nrsyncd")
	cmd := exec.Command("sh", "-c", feedTimeLimitFn+"\n"+script)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	start := time.Now()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("restart waited for nrsyncd")
	}
	want := "nrsyncd only starts when every enabled Wi-Fi network is broadcasting (enabled: 2, broadcasting: 1). On a switched-off radio: Guest Wi-Fi. Turn the radio on or the network off, then retry."
	if got := nrsyncdWaitWords(string(out)); got != want {
		t.Fatalf("got %q from %q", got, out)
	}
}
