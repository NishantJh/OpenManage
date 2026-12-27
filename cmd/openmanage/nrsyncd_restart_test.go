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
	// a: broadcasting. b: enabled but hostapd never started it. c: radio off. d: switched off in config.
	stub("uci", `case "$*" in
"-X -q show wireless") printf 'wireless.radio0=wifi-device\nwireless.radio1=wifi-device\nwireless.a=wifi-iface\nwireless.b=wifi-iface\nwireless.c=wifi-iface\nwireless.d=wifi-iface\n';;
*.mode) echo ap;;
"-q get wireless.d.disabled") echo 1;;
"-q get wireless.c.device") echo radio1;;
*.device) echo radio0;;
"-q get wireless.radio1.disabled") echo 1;;
"-q get wireless.b.ssid") echo "Guest Wi-Fi";;
"-q get wireless.c.ssid") echo IoT;;
esac
`)
	stub("ubus", `case "$*" in
*network.wireless*) echo '{}';;
*"list hostapd.*"|*"list hostapd.phy0-ap0") echo hostapd.phy0-ap0;;
esac
`)
	stub("jsonfilter", `case "$*" in
*'"a"'*) echo phy0-ap0;;
*'"b"'*) echo phy0-ap1;;
esac
`)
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
	want := "nrsyncd only starts when every enabled Wi-Fi network is broadcasting (enabled: 3, broadcasting: 1). Not broadcasting: Guest Wi-Fi, IoT (its radio is off). Fix it or turn it off, then retry. A 5 GHz radio on a DFS channel is silent for 1 to 10 minutes while it checks for radar; refresh after that."
	if got := nrsyncdWaitWords(string(out)); got != want {
		t.Fatalf("got %q from %q", got, out)
	}
}
