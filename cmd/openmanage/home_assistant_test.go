package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eclipse/paho.mqtt.golang/packets"
)

// fakeMQTT records what would be sent to the broker. It stands in for the Paho client.
type fakeMQTT struct {
	mu    sync.Mutex
	calls []fakeMQTTCall
	err   error
}

type fakeMQTTCall struct {
	Cfg  mqttConfig
	Msgs []mqttMessage
}

func (f *fakeMQTT) Publish(_ context.Context, cfg mqttConfig, msgs []mqttMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fakeMQTTCall{Cfg: cfg, Msgs: append([]mqttMessage(nil), msgs...)})
	return f.err
}

func (f *fakeMQTT) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeMQTT) last() fakeMQTTCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func (f *fakeMQTT) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func testHASettings() haSettings {
	return haSettings{Host: "ha.local", Port: 8883, TLS: true, TopicPrefix: "openmanage", DiscoveryPrefix: "homeassistant"}
}

func TestRoomOccupancyCountsConnectedClientsPerRoom(t *testing.T) {
	t.Parallel()
	l := testLayout()
	hall, bed := roomRef{"hall", "Hall"}, roomRef{"bed", "Bedroom"}
	clients := []presenceClient{
		{ID: "a", Room: hall, HaveRoom: true, Connected: true},
		{ID: "b", Room: hall, HaveRoom: true, Connected: true},
		{ID: "c", Room: bed, HaveRoom: true, Connected: false}, // recently disconnected: not counted
		{ID: "d", HaveRoom: false, Connected: true},            // AP not on the plan
		{ID: "e", Room: roomRef{"deleted", "Gone"}, HaveRoom: true, Connected: true},
	}
	got := roomOccupancy(l, clients)
	if !reflect.DeepEqual(got, map[string]int{"hall": 2, "bed": 0}) {
		t.Fatalf("%v", got)
	}
}

// The counts payload is a bare integer and nothing in any message names a client.
func TestHAMessagesHoldNoIdentifiers(t *testing.T) {
	t.Parallel()
	s := testHASettings()
	rooms := []roomRef{{"hall", "Hall"}, {"bed", "Bedroom"}}
	// Identifiers the messages must never contain.
	secrets := []string{"aa:bb:cc:00:00:01", "AA:BB:CC", strings.Repeat("ab", 32), "Alice's iPhone", "alice-iphone.lan"}
	msgs := haMessages(s, rooms, map[string]int{"hall": 3, "bed": 0}, nil)
	if len(msgs) != 4 {
		t.Fatalf("one discovery and one state message per room: %d", len(msgs))
	}
	topics := map[string]string{}
	for _, m := range msgs {
		topics[m.Topic] = string(m.Payload)
		if !m.Retain {
			t.Fatalf("every room message is retained: %s", m.Topic)
		}
		for _, secret := range secrets {
			if strings.Contains(m.Topic+string(m.Payload), secret) {
				t.Fatalf("message leaks %q: %s %s", secret, m.Topic, m.Payload)
			}
		}
	}
	if topics["openmanage/room/hall/count"] != "3" || topics["openmanage/room/bed/count"] != "0" {
		t.Fatalf("counts are plain integers: %v", topics)
	}
	for topic, payload := range topics {
		if strings.HasSuffix(topic, "/count") {
			var n int
			if _, err := fmt.Sscanf(payload, "%d", &n); err != nil || fmt.Sprint(n) != payload {
				t.Fatalf("state payload must be an integer: %q", payload)
			}
		}
	}
}

func TestHADiscoveryPayloadShape(t *testing.T) {
	t.Parallel()
	s := testHASettings()
	msgs := haMessages(s, []roomRef{{"hall", "Hall"}}, map[string]int{"hall": 1}, nil)
	if msgs[0].Topic != "homeassistant/sensor/openmanage/hall/config" {
		t.Fatalf("discovery topic: %s", msgs[0].Topic)
	}
	var got map[string]any
	if err := json.Unmarshal(msgs[0].Payload, &got); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"device", "expire_after", "has_entity_name", "icon", "name", "state_class", "state_topic", "unique_id", "unit_of_measurement"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("discovery keys: %v", keys)
	}
	if got["state_topic"] != "openmanage/room/hall/count" || got["unique_id"] != "openmanage_room_hall" ||
		got["name"] != "Hall Wi-Fi devices" || got["state_class"] != "measurement" || got["unit_of_measurement"] != "devices" {
		t.Fatalf("%v", got)
	}
	if got["expire_after"].(float64) != haExpireAfter.Seconds() {
		t.Fatalf("expire_after: %v", got["expire_after"])
	}
	dev := got["device"].(map[string]any)
	if dev["name"] != "OpenManage" || !reflect.DeepEqual(dev["identifiers"], []any{"openmanage"}) {
		t.Fatalf("device: %v", dev)
	}
}

func TestHAMessagesClearRemovedRooms(t *testing.T) {
	t.Parallel()
	s := testHASettings()
	msgs := haMessages(s, []roomRef{{"hall", "Hall"}}, map[string]int{"hall": 1}, []string{"old"})
	if len(msgs) != 4 {
		t.Fatalf("%d", len(msgs))
	}
	for _, m := range msgs[2:] {
		if len(m.Payload) != 0 || !m.Retain {
			t.Fatalf("a removed room is cleared with an empty retained message: %+v", m)
		}
	}
	if msgs[2].Topic != "homeassistant/sensor/openmanage/old/config" || msgs[3].Topic != "openmanage/room/old/count" {
		t.Fatalf("%s %s", msgs[2].Topic, msgs[3].Topic)
	}
}

func TestApplyHAInputValidation(t *testing.T) {
	t.Parallel()
	cur := testHASettings()
	str := func(s string) *string { return &s }
	yes := true
	bad := []struct {
		name string
		in   haInput
	}{
		{"scheme in host", haInput{Host: str("mqtt://ha.local")}},
		{"port in host", haInput{Host: str("ha.local:1883")}},
		{"path in host", haInput{Host: str("ha.local/x")}},
		{"wildcard prefix", haInput{TopicPrefix: str("open/#")}},
		{"plus prefix", haInput{TopicPrefix: str("a/+/b")}},
		{"sys prefix", haInput{TopicPrefix: str("$SYS/x")}},
		{"too many parts", haInput{DiscoveryPrefix: str("a/b/c/d/e")}},
		{"bad CA", haInput{CAPEM: str("not a certificate")}},
		{"port zero", haInput{Port: new(int)}},
	}
	for _, tc := range bad {
		if _, _, _, msg := applyHAInput(cur, tc.in); msg == "" {
			t.Errorf("%s: accepted", tc.name)
		}
	}
	if _, _, _, msg := applyHAInput(haSettings{Port: 8883, TopicPrefix: "openmanage", DiscoveryPrefix: "homeassistant"}, haInput{Enabled: &yes}); msg == "" {
		t.Error("enabling without a broker host was accepted")
	}
	port := 1883
	next, _, _, msg := applyHAInput(cur, haInput{Host: str(" 192.168.1.10 "), Port: &port, TopicPrefix: str("/home/oman/"), DiscoveryPrefix: str("")})
	if msg != "" || next.Host != "192.168.1.10" || next.Port != 1883 || next.TopicPrefix != "home/oman" || next.DiscoveryPrefix != "homeassistant" {
		t.Fatalf("%+v %q", next, msg)
	}
	if _, _, _, msg := applyHAInput(cur, haInput{Host: str("homeassistant.local"), Enabled: &yes}); msg != "" {
		t.Fatal(msg)
	}
	// Credentials: omitted fields leave them alone, clear_credentials wins.
	_, _, changed, _ := applyHAInput(cur, haInput{})
	if changed {
		t.Fatal("no credential fields means no change")
	}
	_, patch, changed, _ := applyHAInput(cur, haInput{Password: str("p")})
	if !changed || patch == nil || patch.Password != "p" {
		t.Fatalf("%+v %v", patch, changed)
	}
}

func TestValidCAPEM(t *testing.T) {
	t.Parallel()
	if !validCAPEM("") {
		t.Fatal("an empty CA means the system roots")
	}
	if validCAPEM("-----BEGIN CERTIFICATE-----\nnope\n-----END CERTIFICATE-----") {
		t.Fatal("garbage accepted")
	}
	if validCAPEM(strings.Repeat("a", haCAMaxBytes+1)) {
		t.Fatal("oversized CA accepted")
	}
}

func TestClassifyMQTTConnectError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err  error
		want error
	}{
		{packets.ErrorRefusedBadUsernameOrPassword, errMQTTAuth},
		{packets.ErrorRefusedNotAuthorised, errMQTTAuth},
		{x509.UnknownAuthorityError{}, errMQTTTLS},
		{&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, errMQTTTLS},
		{&net.DNSError{Err: "timeout", IsTimeout: true}, errMQTTTimeout},
		{errors.New("connection refused to 10.0.0.1 user=bob pass=secret"), errMQTTConnect},
	}
	for _, tc := range cases {
		if got := classifyMQTTConnectError(tc.err); got != tc.want {
			t.Errorf("%v -> %v, want %v", tc.err, got, tc.want)
		}
	}
	// Unknown errors never put their own text into the status.
	msg := mqttStatusMessage(errors.New("dial tcp 10.0.0.1: password=hunter2"))
	if strings.Contains(msg, "hunter2") || msg == "" {
		t.Fatalf("%q", msg)
	}
}

func TestHomeAssistantStatePublishRules(t *testing.T) {
	t.Parallel()
	var h homeAssistantState
	t0 := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	if !h.shouldPublish("a", t0) {
		t.Fatal("first publish")
	}
	h.published("a", t0)
	if h.shouldPublish("a", t0.Add(time.Minute)) {
		t.Fatal("unchanged counts are not re-sent before the heartbeat")
	}
	if !h.shouldPublish("b", t0.Add(time.Minute)) {
		t.Fatal("a change is sent at once")
	}
	if !h.shouldPublish("a", t0.Add(haHeartbeat)) {
		t.Fatal("the heartbeat re-sends")
	}
	h.failed(t0.Add(time.Minute))
	if h.shouldPublish("b", t0.Add(time.Minute+haRetryBackoff-time.Second)) {
		t.Fatal("backoff after a failure")
	}
	if !h.shouldPublish("b", t0.Add(time.Minute+haRetryBackoff)) {
		t.Fatal("retry after the backoff")
	}
	h.reset()
	if !h.shouldPublish("a", t0) {
		t.Fatal("reset forgets everything")
	}
}
