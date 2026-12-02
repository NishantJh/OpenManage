package main

import (
	"bytes"
	"testing"
	"time"

	"layeh.com/radius"
	"layeh.com/radius/rfc2865"
	"layeh.com/radius/rfc2869"
)

func TestEAPFailurePacket(t *testing.T) {
	t.Parallel()
	code, attrs := eapFailure(7)
	if code != radius.CodeAccessReject {
		t.Fatalf("eapFailure code = %v, want CodeAccessReject", code)
	}
	var raw []byte
	for _, avp := range attrs {
		if avp.Type != rfc2869.EAPMessage_Type {
			t.Fatalf("attribute type %d is not EAP-Message", avp.Type)
		}
		raw = append(raw, avp.Attribute...)
	}
	msg, err := parseEAP(raw)
	if err != nil {
		t.Fatalf("the failure packet does not decode: %v", err)
	}
	if msg.code != eapCodeFailure || msg.id != 7 {
		t.Fatalf("decoded packet = code %d id %d, want failure id 7", msg.code, msg.id)
	}
}

func TestChallengeAttrs(t *testing.T) {
	t.Parallel()
	p := eapPacket{code: eapCodeRequest, id: 3, typ: eapTypeTTLS, data: []byte{ttlsFlagStart}}
	state := []byte("state-bytes")
	attrs := challengeAttrs(p, state)
	if len(attrs) != 2 {
		t.Fatalf("challengeAttrs produced %d attributes, want 2 (EAP-Message and State)", len(attrs))
	}
	if attrs[0].Type != rfc2869.EAPMessage_Type {
		t.Fatalf("first attribute type %d is not EAP-Message", attrs[0].Type)
	}
	msg, err := parseEAP(attrs[0].Attribute)
	if err != nil || msg.code != p.code || msg.id != p.id || msg.typ != p.typ || !bytes.Equal(msg.data, p.data) {
		t.Fatalf("the challenge EAP-Message does not decode back: %+v %v", msg, err)
	}
	if attrs[1].Type != rfc2865.State_Type || !bytes.Equal(attrs[1].Attribute, state) {
		t.Fatalf("second attribute is not the given State bytes")
	}
}

func TestEAPSessionTable(t *testing.T) {
	t.Parallel()
	now := time.Now()
	table := &eapSessions{}
	e := &eapSession{deviceID: "550e8400-e29b-41d4-a716-446655440000", station: "aa:bb:cc:dd:ee:ff",
		created: now, lastSeen: now, conn: newEAPConn(), lastReqID: 5}

	t.Run("add returns a state the table knows", func(t *testing.T) {
		state, ok := table.add(e, now)
		if !ok || state == "" {
			t.Fatal("add did not return a state")
		}
		if got := table.get(state, e.deviceID, now); got != e {
			t.Fatal("get did not return the added session")
		}
	})
	t.Run("touch moves lastSeen", func(t *testing.T) {
		later := now.Add(2 * time.Minute)
		table.touch(e, later)
		if !e.lastSeen.Equal(later) {
			t.Fatalf("lastSeen = %v, want %v", e.lastSeen, later)
		}
	})
	t.Run("remove makes the state unknown", func(t *testing.T) {
		state, ok := table.add(e, now)
		if !ok {
			t.Fatal("add did not return a state")
		}
		table.remove(state)
		if got := table.get(state, e.deviceID, now); got != nil {
			t.Fatal("get after remove still returned the session")
		}
	})
	t.Run("touching or removing an unknown state does not panic", func(t *testing.T) {
		other := &eapSession{deviceID: "550e8400-e29b-41d4-a716-446655440000", station: "aa:bb:cc:dd:ee:00",
			created: now, lastSeen: now, conn: newEAPConn(), lastReqID: 5}
		table.touch(other, now)
		table.remove("no-such-state")
		if got := table.get("no-such-state", e.deviceID, now); got != nil {
			t.Fatal("an unknown state returned a session")
		}
	})
}

func TestFreqToChannel(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		freq     int
		wantCh   int
		wantBand string
	}{
		{"2412 is channel 1", 2412, 1, "2g"},
		{"2437 is channel 6", 2437, 6, "2g"},
		{"2472 is channel 13", 2472, 13, "2g"},
		{"2484 is channel 14", 2484, 14, "2g"},
		{"2411 is outside every band", 2411, 0, ""},
		{"2485 is outside every band", 2485, 0, ""},
		{"5180 is channel 36", 5180, 36, "5g"},
		{"5500 is channel 100", 5500, 100, "5g"},
		{"5885 is channel 177", 5885, 177, "5g"},
		{"5159 is outside every band", 5159, 0, ""},
		{"5955 is channel 1", 5955, 1, "6g"},
		{"7115 is channel 233", 7115, 233, "6g"},
		{"7116 is outside every band", 7116, 0, ""},
		{"0 is outside every band", 0, 0, ""},
		{"-1 is outside every band", -1, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ch, band := freqToChannel(c.freq)
			if ch != c.wantCh || band != c.wantBand {
				t.Fatalf("freqToChannel(%d) = (%d, %q), want (%d, %q)", c.freq, ch, band, c.wantCh, c.wantBand)
			}
		})
	}
}

func TestTruncateBotText(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		max  int
		want string
	}{
		{"shorter than max unchanged", "hello", 10, "hello"},
		{"exactly max unchanged", "hello", 5, "hello"},
		{"longer gets max-1 runes plus ellipsis", "abcdef", 4, "abc…"},
		{"multi-byte text cut by runes not bytes", "ééééé", 3, "éé…"},
		{"max 1 gives just the ellipsis", "abcdef", 1, "…"},
		{"empty string unchanged", "", 5, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := truncateBotText(c.in, c.max); got != c.want {
				t.Fatalf("truncateBotText(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
			}
		})
	}
}
