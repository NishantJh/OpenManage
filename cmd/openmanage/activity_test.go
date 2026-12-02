package main

import (
	"strings"
	"testing"
)

func TestRedactCommand(t *testing.T) {
	t.Parallel()
	got := redactCommand("uci set wireless.x.key=hunter2 && password: 'a b' token=abc")
	for _, secret := range []string{"hunter2", "a b", "abc"} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret %q leaked: %s", secret, got)
		}
	}
	if long := redactCommand(strings.Repeat("x", 1000)); len(long) > activityCommandSize+4 {
		t.Fatalf("not truncated: %d", len(long))
	}
}

func TestActivityLogRecordsAndBounds(t *testing.T) {
	t.Parallel()
	l := &activityLog{devices: map[string][]activityEntry{}}
	op := readOperation("uptime", "Uptime", "uptime")
	var first int64
	for i := 0; i < activityPerDevice+5; i++ {
		seq := l.start("d1", op)
		if i == 0 {
			first = seq
		}
		l.finish("d1", seq, operationResult{Status: "ok", Duration: 7})
	}
	all := l.since("d1", 0)
	if len(all) != activityPerDevice {
		t.Fatalf("want %d entries, got %d", activityPerDevice, len(all))
	}
	if all[0].Seq <= first || all[len(all)-1].Status != "ok" || all[len(all)-1].Duration != 7 {
		t.Fatalf("unexpected entries: %+v", all[len(all)-1])
	}
	if got := l.since("d1", all[len(all)-1].Seq); len(got) != 0 {
		t.Fatalf("since should return nothing newer, got %d", len(got))
	}
	if l.start("", op) != 0 || len(l.since("other", 0)) != 0 {
		t.Fatal("empty device ID must not record")
	}
}
