package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	pem2 "encoding/pem"
	"errors"
	"log"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Opt-in Home Assistant room presence over MQTT (plan.md Section 12, R4,
// docs/wifi.md). Outbound only: the app connects to the one broker the administrator
// configured, publishes, and disconnects. For each floor plan room it publishes the number of
// tracked clients currently placed there plus a retained Home Assistant discovery config for one
// sensor. It never publishes a MAC, name, hostname, label or client ID: the only per-client
// information that reaches the broker is the count. The broker username and password are one
// sealed blob (AAD bound to this setting) that the API never returns.

const (
	haBodyLimit      = 32 << 10
	haCAMaxBytes     = 16 << 10
	haHeartbeat      = 5 * time.Minute // state and discovery are re-sent at least this often
	haExpireAfter    = 3 * haHeartbeat // Home Assistant marks a sensor unavailable if nothing arrives
	haRetryBackoff   = 2 * time.Minute // after a failed publish, wait before the next attempt
	haDefaultPrefix  = "openmanage"
	haDefaultDiscPfx = "homeassistant"
	haCredentialsAAD = "openmanage:home-assistant-mqtt:v1"
	haTestPayload    = "OpenManage test"
)

var (
	haTopicPrefixPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}(/[A-Za-z0-9_-]{1,40}){0,3}$`)
	haHostPattern        = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
)

type haSettings struct {
	Enabled         bool
	Host            string
	Port            int
	TLS             bool
	CAPEM           string
	Credentials     []byte // sealed haCredentials; nil when none
	UsernameSet     bool
	PasswordSet     bool
	TopicPrefix     string
	DiscoveryPrefix string
	PublishedRooms  []string
	LastStatus      string
	LastMessage     string
	LastAttemptAt   *time.Time
	LastSuccessAt   *time.Time
	UpdatedAt       time.Time
}

type haCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

const haSettingsColumns = `enabled, broker_host, broker_port, tls_enabled, ca_pem, credentials_ciphertext, username_set, password_set,
	topic_prefix, discovery_prefix, published_rooms, last_status, last_message, last_attempt_at, last_success_at, updated_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanHASettings(row rowScanner) (haSettings, error) {
	var s haSettings
	err := row.Scan(&s.Enabled, &s.Host, &s.Port, &s.TLS, &s.CAPEM, &s.Credentials, &s.UsernameSet, &s.PasswordSet,
		&s.TopicPrefix, &s.DiscoveryPrefix, &s.PublishedRooms, &s.LastStatus, &s.LastMessage, &s.LastAttemptAt, &s.LastSuccessAt, &s.UpdatedAt)
	return s, err
}

func (a *app) loadHASettings(ctx context.Context) (haSettings, error) {
	return scanHASettings(a.db.QueryRow(ctx, `SELECT `+haSettingsColumns+` FROM home_assistant_settings WHERE id=TRUE`))
}

// haSettingsView is what the API returns. The credentials are reported only as set or not set.
type haSettingsView struct {
	Enabled         bool       `json:"enabled"`
	Host            string     `json:"host"`
	Port            int        `json:"port"`
	TLS             bool       `json:"tls"`
	CAPEM           string     `json:"ca_pem"` // a public certificate, not a secret
	UsernameSet     bool       `json:"username_set"`
	PasswordSet     bool       `json:"password_set"`
	TopicPrefix     string     `json:"topic_prefix"`
	DiscoveryPrefix string     `json:"discovery_prefix"`
	Rooms           int        `json:"published_rooms"`
	Status          string     `json:"status"` // "", "ok" or "error"
	Message         string     `json:"message"`
	LastAttemptAt   *time.Time `json:"last_attempt_at"`
	LastSuccessAt   *time.Time `json:"last_success_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (s haSettings) view() haSettingsView {
	return haSettingsView{Enabled: s.Enabled, Host: s.Host, Port: s.Port, TLS: s.TLS, CAPEM: s.CAPEM,
		UsernameSet: s.UsernameSet, PasswordSet: s.PasswordSet, TopicPrefix: s.TopicPrefix, DiscoveryPrefix: s.DiscoveryPrefix,
		Rooms: len(s.PublishedRooms), Status: s.LastStatus, Message: s.LastMessage,
		LastAttemptAt: s.LastAttemptAt, LastSuccessAt: s.LastSuccessAt, UpdatedAt: s.UpdatedAt}
}

func sealHACredentials(c haCredentials) ([]byte, error) {
	key, err := encryptionKey()
	if err != nil {
		return nil, err
	}
	blob, err := json.Marshal(c) // #nosec G117 -- sealed with the instance encryption key right after
	if err != nil {
		return nil, err
	}
	return sealSecret(key, blob, haCredentialsAAD)
}

func openHACredentials(ciphertext []byte) (haCredentials, error) {
	var c haCredentials
	if len(ciphertext) == 0 {
		return c, nil
	}
	key, err := encryptionKey()
	if err != nil {
		return c, err
	}
	blob, err := openSecret(key, ciphertext, haCredentialsAAD)
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(blob, &c)
	return c, err
}

// brokerConfig turns stored settings into a connection config, decrypting the credentials.
func (s haSettings) brokerConfig() (mqttConfig, error) {
	creds, err := openHACredentials(s.Credentials)
	if err != nil {
		return mqttConfig{}, err
	}
	return mqttConfig{Host: s.Host, Port: s.Port, TLS: s.TLS, CAPEM: s.CAPEM, Username: creds.Username, Password: creds.Password}, nil
}

func validBrokerHost(h string) bool {
	if len(h) == 0 || len(h) > 253 {
		return false
	}
	if ip := net.ParseIP(h); ip != nil {
		return true
	}
	return haHostPattern.MatchString(h)
}

func validHACredentialText(s string, max int) bool {
	if len(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return false
		}
	}
	return true
}

func validCAPEM(pem string) bool {
	if pem == "" {
		return true
	}
	if len(pem) > haCAMaxBytes || strings.Contains(pem, "PRIVATE KEY") || !x509.NewCertPool().AppendCertsFromPEM([]byte(pem)) {
		return false
	}
	// Only certificates: the stored text is shown back to administrators, so a private key pasted
	// next to the certificate must not be accepted.
	rest := []byte(pem)
	for {
		var block *pem2.Block
		block, rest = pem2.Decode(rest)
		if block == nil {
			return true
		}
		if block.Type != "CERTIFICATE" {
			return false
		}
	}
}

// ---- Topics and payloads ----

func haStateTopic(prefix, roomID string) string { return prefix + "/room/" + roomID + "/count" }
func haConfigTopic(discovery, roomID string) string {
	return discovery + "/sensor/openmanage/" + roomID + "/config"
}

type haDevice struct {
	Identifiers  []string `json:"identifiers"`
	Name         string   `json:"name"`
	Manufacturer string   `json:"manufacturer"`
}

// haDiscovery is the Home Assistant MQTT discovery config for one room sensor. It carries the
// room name (floor plan text the administrator typed) and no client information.
type haDiscovery struct {
	Name          string   `json:"name"`
	UniqueID      string   `json:"unique_id"`
	StateTopic    string   `json:"state_topic"`
	Unit          string   `json:"unit_of_measurement"`
	StateClass    string   `json:"state_class"`
	Icon          string   `json:"icon"`
	ExpireAfter   int      `json:"expire_after"`
	HasEntityName bool     `json:"has_entity_name"`
	Device        haDevice `json:"device"`
}

func haDiscoveryPayload(s haSettings, room roomRef) []byte {
	b, _ := json.Marshal(haDiscovery{
		Name: room.Name + " Wi-Fi devices", UniqueID: "openmanage_room_" + room.ID,
		StateTopic: haStateTopic(s.TopicPrefix, room.ID), Unit: "devices", StateClass: "measurement",
		Icon: "mdi:wifi", ExpireAfter: int(haExpireAfter.Seconds()), HasEntityName: true,
		Device: haDevice{Identifiers: []string{"openmanage"}, Name: "OpenManage", Manufacturer: "OpenManage"},
	})
	return b
}

// roomOccupancy counts the connected clients placed in each room of the layout. Every room
// has an entry, 0 included. It is the only per-client information that leaves the app.
func roomOccupancy(layout floorLayout, clients []presenceClient) map[string]int {
	logical := layout.logicalRooms()
	counts := make(map[string]int, len(logical))
	memberToCanon := make(map[string]string, len(layout.Rooms))
	for _, lr := range logical {
		counts[lr.Canonical.ID] = 0
		for _, m := range lr.Members {
			memberToCanon[m.ID] = lr.Canonical.ID
		}
	}
	for _, c := range clients {
		if c.Connected && c.HaveRoom {
			if cid, ok := memberToCanon[c.Room.ID]; ok {
				counts[cid]++
			}
		}
	}
	return counts
}

// haMessages builds the retained messages for the current rooms, plus empty retained messages
// for rooms published earlier that are gone from the plan.
func haMessages(s haSettings, rooms []roomRef, counts map[string]int, removed []string) []mqttMessage {
	var msgs []mqttMessage
	for _, r := range rooms {
		msgs = append(msgs,
			mqttMessage{Topic: haConfigTopic(s.DiscoveryPrefix, r.ID), Payload: haDiscoveryPayload(s, r), Retain: true},
			mqttMessage{Topic: haStateTopic(s.TopicPrefix, r.ID), Payload: []byte(strconv.Itoa(counts[r.ID])), Retain: true})
	}
	for _, id := range removed {
		msgs = append(msgs, haClearMessages(s, id)...)
	}
	return msgs
}

// haClearMessages empties the retained discovery and state topics of one room.
func haClearMessages(s haSettings, roomID string) []mqttMessage {
	return []mqttMessage{
		{Topic: haConfigTopic(s.DiscoveryPrefix, roomID), Retain: true},
		{Topic: haStateTopic(s.TopicPrefix, roomID), Retain: true},
	}
}

// ---- Publishing ----

// homeAssistantState is what the publisher remembers between ticks. In memory only: after a
// restart everything is sent once.
type homeAssistantState struct {
	mu          sync.Mutex
	last        string // digest of the messages last published successfully
	lastAt      time.Time
	nextAttempt time.Time
}

func (h *homeAssistantState) reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last, h.lastAt, h.nextAttempt = "", time.Time{}, time.Time{}
}

func (h *homeAssistantState) shouldPublish(digest string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now.Before(h.nextAttempt) {
		return false
	}
	return digest != h.last || now.Sub(h.lastAt) >= haHeartbeat
}

func (h *homeAssistantState) published(digest string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last, h.lastAt, h.nextAttempt = digest, now, time.Time{}
}

func (h *homeAssistantState) failed(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextAttempt = now.Add(haRetryBackoff)
}

func messagesDigest(msgs []mqttMessage) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Topic)
		b.WriteByte(0)
		b.Write(m.Payload)
		b.WriteByte(0)
	}
	return b.String()
}

func (a *app) mqttPublisher() mqttPublisher {
	if a.mqtt != nil {
		return a.mqtt
	}
	return pahoPublisher{}
}

// sendMQTT connects and publishes within the publish timeout.
func (a *app) sendMQTT(ctx context.Context, s haSettings, msgs []mqttMessage) error {
	cfg, err := s.brokerConfig()
	if err != nil {
		return errMQTTCredentials
	}
	ctx, cancel := context.WithTimeout(ctx, mqttPublishTimeout)
	defer cancel()
	return a.mqttPublisher().Publish(ctx, cfg, msgs)
}

var errMQTTCredentials = errors.New("the stored broker credentials could not be read (check OPENMANAGE_ENCRYPTION_KEY)")

func statusMessage(err error) string {
	if errors.Is(err, errMQTTCredentials) {
		return errMQTTCredentials.Error()
	}
	return mqttStatusMessage(err)
}

// recordHAStatus stores the outcome of the latest attempt. rooms, when not nil, replaces the
// list of rooms whose topics are retained on the broker.
func (a *app) recordHAStatus(ctx context.Context, ok bool, message string, rooms []string) {
	status := "error"
	if ok {
		status = "ok"
	}
	var err error
	if rooms != nil {
		_, err = a.db.Exec(ctx, `UPDATE home_assistant_settings SET last_status=$1, last_message=$2, last_attempt_at=NOW(),
			last_success_at=CASE WHEN $1='ok' THEN NOW() ELSE last_success_at END, published_rooms=$3 WHERE id=TRUE`, status, message, rooms)
	} else {
		_, err = a.db.Exec(ctx, `UPDATE home_assistant_settings SET last_status=$1, last_message=$2, last_attempt_at=NOW(),
			last_success_at=CASE WHEN $1='ok' THEN NOW() ELSE last_success_at END WHERE id=TRUE`, status, message)
	}
	if err != nil {
		log.Printf("home assistant status could not be stored")
	}
}

// publishRoomPresence is called every monitoring tick while client tracking is on. It sends the
// room counts when they changed (or the heartbeat is due) and, while the feature is off,
// retries clearing retained topics that an earlier clear could not reach.
func (a *app) publishRoomPresence(ctx context.Context, pollInterval time.Duration, now time.Time) {
	s, err := a.loadHASettings(ctx)
	if err != nil || s.Host == "" {
		return
	}
	if !s.Enabled {
		if len(s.PublishedRooms) > 0 && a.ha.shouldPublish("clear", now) {
			if a.clearRetained(ctx, s) {
				a.ha.reset()
			} else {
				a.ha.failed(now)
			}
		}
		return
	}
	layout, err := a.loadFloorLayout(ctx)
	if err != nil {
		return
	}
	clients, err := a.loadPresence(ctx, layout, pollInterval, 2*pollInterval, now)
	if err != nil {
		return
	}
	logical := layout.logicalRooms()
	rooms := make([]roomRef, 0, len(logical))
	ids := make([]string, 0, len(logical))
	current := map[string]bool{}
	for _, lr := range logical {
		r := lr.Canonical
		rooms = append(rooms, roomRef{ID: r.ID, Name: r.Name})
		ids = append(ids, r.ID)
		current[r.ID] = true
	}
	var removed []string
	for _, id := range s.PublishedRooms {
		if !current[id] {
			removed = append(removed, id)
		}
	}
	msgs := haMessages(s, rooms, roomOccupancy(layout, clients), removed)
	if len(msgs) == 0 {
		return
	}
	digest := messagesDigest(msgs)
	if !a.ha.shouldPublish(digest, now) {
		return
	}
	if err := a.sendMQTT(ctx, s, msgs); err != nil {
		log.Printf("home assistant publish failed")
		a.ha.failed(now)
		a.recordHAStatus(ctx, false, statusMessage(err), nil)
		return
	}
	a.ha.published(digest, now)
	a.recordHAStatus(ctx, true, "Published "+strconv.Itoa(len(rooms))+" rooms.", ids)
}

// clearRetained empties the retained topics of every room published earlier. It reports whether
// the broker took the messages; on failure the room list is kept so a later attempt can retry.
func (a *app) clearRetained(ctx context.Context, s haSettings) bool {
	var msgs []mqttMessage
	for _, id := range s.PublishedRooms {
		msgs = append(msgs, haClearMessages(s, id)...)
	}
	if len(msgs) == 0 {
		return true
	}
	if err := a.sendMQTT(ctx, s, msgs); err != nil {
		log.Printf("home assistant clear failed")
		a.recordHAStatus(ctx, false, "Could not clear the retained topics: "+statusMessage(err), nil)
		return false
	}
	a.recordHAStatus(ctx, true, "Cleared the retained room topics from the broker.", []string{})
	return true
}

// ---- API (administrator only) ----

func writeHAKeyError(w http.ResponseWriter, err error) {
	if errors.Is(err, errEncryptionKeyMissing) || errors.Is(err, errEncryptionKeyInvalid) {
		writeError(w, http.StatusServiceUnavailable, "server encryption key is not configured")
		return
	}
	writeError(w, http.StatusInternalServerError, "could not protect the broker credentials")
}

type haInput struct {
	Enabled          *bool   `json:"enabled"`
	Host             *string `json:"host"`
	Port             *int    `json:"port"`
	TLS              *bool   `json:"tls"`
	CAPEM            *string `json:"ca_pem"`
	Username         *string `json:"username"`
	Password         *string `json:"password"`
	ClearCredentials bool    `json:"clear_credentials"`
	TopicPrefix      *string `json:"topic_prefix"`
	DiscoveryPrefix  *string `json:"discovery_prefix"`
}

func (a *app) getHomeAssistant(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "get_home_assistant") {
		return
	}
	s, err := a.loadHASettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the Home Assistant settings")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.view())
}

// applyHAInput merges a request onto the current settings and validates the result. The
// returned string is a user-facing error message ("" when valid). Credentials are returned
// separately: changed says whether the sealed blob must be rewritten.
func applyHAInput(cur haSettings, in haInput) (next haSettings, creds *haCredentials, credsChanged bool, msg string) {
	next = cur
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.Host != nil {
		next.Host = strings.TrimSpace(*in.Host)
	}
	if in.Port != nil {
		next.Port = *in.Port
	}
	if in.TLS != nil {
		next.TLS = *in.TLS
	}
	if in.CAPEM != nil {
		next.CAPEM = strings.TrimSpace(*in.CAPEM)
	}
	if in.TopicPrefix != nil {
		next.TopicPrefix = strings.Trim(strings.TrimSpace(*in.TopicPrefix), "/")
		if next.TopicPrefix == "" {
			next.TopicPrefix = haDefaultPrefix
		}
	}
	if in.DiscoveryPrefix != nil {
		next.DiscoveryPrefix = strings.Trim(strings.TrimSpace(*in.DiscoveryPrefix), "/")
		if next.DiscoveryPrefix == "" {
			next.DiscoveryPrefix = haDefaultDiscPfx
		}
	}
	switch {
	case next.Host != "" && !validBrokerHost(next.Host):
		return next, nil, false, "the broker host must be a hostname or an IP address, without a scheme or port"
	case next.Port < 1 || next.Port > 65535:
		return next, nil, false, "the broker port must be between 1 and 65535"
	case !validCAPEM(next.CAPEM):
		return next, nil, false, "the CA certificate must be PEM text holding at least one certificate (at most 16 KB)"
	case !haTopicPrefixPattern.MatchString(next.TopicPrefix):
		return next, nil, false, "the topic prefix must be 1 to 4 parts of letters, digits, - or _, separated by /"
	case !haTopicPrefixPattern.MatchString(next.DiscoveryPrefix):
		return next, nil, false, "the discovery prefix must be 1 to 4 parts of letters, digits, - or _, separated by /"
	case next.Enabled && next.Host == "":
		return next, nil, false, "set the broker host before enabling"
	}
	switch {
	case in.ClearCredentials:
		next.UsernameSet, next.PasswordSet, next.Credentials = false, false, nil
		return next, &haCredentials{}, true, ""
	case in.Username != nil || in.Password != nil:
		c := haCredentials{}
		if in.Username != nil {
			c.Username = *in.Username
		}
		if in.Password != nil {
			c.Password = *in.Password
		}
		return next, &c, true, ""
	}
	return next, nil, false, ""
}

func (a *app) putHomeAssistant(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "put_home_assistant") {
		return
	}
	var in haInput
	if err := decodeJSONBody(w, r, haBodyLimit, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant settings")
		return
	}
	defer tx.Rollback(r.Context())
	old, err := scanHASettings(tx.QueryRow(r.Context(), `SELECT `+haSettingsColumns+` FROM home_assistant_settings WHERE id=TRUE FOR UPDATE`))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant settings")
		return
	}
	next, patch, credsChanged, msg := applyHAInput(old, in)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	moved := old.Host != next.Host || old.Port != next.Port || old.TLS != next.TLS || old.CAPEM != next.CAPEM ||
		old.TopicPrefix != next.TopicPrefix || old.DiscoveryPrefix != next.DiscoveryPrefix || credsChanged
	if !next.Enabled && moved && len(old.PublishedRooms) > 0 {
		// The retained topics still sit on the old broker under the old prefixes. Only the saved
		// settings can find them again, so they must not be changed until they are cleared.
		writeError(w, http.StatusConflict, "turn publishing off first and wait for the retained topics to be cleared before changing the broker, credentials or prefixes")
		return
	}
	credsAudit := "unchanged"
	if credsChanged {
		// Merge onto what is stored so sending only a new password keeps the username.
		merged := haCredentials{}
		if !in.ClearCredentials {
			var err error
			if merged, err = openHACredentials(old.Credentials); err != nil && len(old.Credentials) > 0 {
				writeHAKeyError(w, err)
				return
			}
			if in.Username != nil {
				merged.Username = patch.Username
			}
			if in.Password != nil {
				merged.Password = patch.Password
			}
			if !validHACredentialText(merged.Username, 128) || !validHACredentialText(merged.Password, 256) {
				writeError(w, http.StatusBadRequest, "the username and password must be plain text (128 and 256 characters at most)")
				return
			}
			if merged.Password != "" && merged.Username == "" {
				writeError(w, http.StatusBadRequest, "a password needs a username")
				return
			}
		}
		next.UsernameSet, next.PasswordSet = merged.Username != "", merged.Password != ""
		next.Credentials = nil
		credsAudit = "cleared"
		if next.UsernameSet || next.PasswordSet {
			ct, err := sealHACredentials(merged)
			if err != nil {
				writeHAKeyError(w, err)
				return
			}
			next.Credentials = ct
			credsAudit = "set"
		}
	}
	if _, err := tx.Exec(r.Context(), `UPDATE home_assistant_settings SET enabled=$1, broker_host=$2, broker_port=$3, tls_enabled=$4, ca_pem=$5,
		credentials_ciphertext=$6, username_set=$7, password_set=$8, topic_prefix=$9, discovery_prefix=$10, updated_at=NOW() WHERE id=TRUE`,
		next.Enabled, next.Host, next.Port, next.TLS, next.CAPEM, next.Credentials, next.UsernameSet, next.PasswordSet,
		next.TopicPrefix, next.DiscoveryPrefix); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant settings")
		return
	}
	// The audit record never holds the credentials, only whether they were set or cleared.
	if err := insertAuditEvent(r.Context(), tx, actor.ID, "home_assistant.update", "home_assistant", "",
		map[string]any{"enabled": next.Enabled, "host": next.Host, "port": next.Port, "tls": next.TLS, "ca_set": next.CAPEM != "",
			"credentials": credsAudit, "topic_prefix": next.TopicPrefix, "discovery_prefix": next.DiscoveryPrefix}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant settings")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the Home Assistant settings")
		return
	}
	a.ha.reset()
	// Switching off, or pointing at another broker or topic prefix, leaves retained topics on the
	// old target; clear them there while the old settings are still known. If the broker cannot
	// be reached the room list is kept and the monitoring loop retries while the feature is off.
	if len(old.PublishedRooms) > 0 && old.Host != "" && (!next.Enabled || moved) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), mqttPublishTimeout+5*time.Second)
		if !a.clearRetained(ctx, old) && next.Enabled {
			// Pointed at a new broker while the old one was unreachable: the old topics cannot be
			// found again, so forget them rather than clear the new broker's topics by mistake.
			_, _ = a.db.Exec(ctx, `UPDATE home_assistant_settings SET published_rooms='{}' WHERE id=TRUE`)
		}
		cancel()
	}
	s, err := a.loadHASettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the Home Assistant settings")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.view())
}

// testHomeAssistant publishes one non-retained message to <prefix>/test using the saved
// settings (enabled or not), so the connection, TLS and login can be checked before turning
// the feature on. The message holds no client information.
func (a *app) testHomeAssistant(w http.ResponseWriter, r *http.Request) {
	if !require(w, r, "test_home_assistant") {
		return
	}
	actor := r.Context().Value(userContextKey).(authUser)
	s, err := a.loadHASettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the Home Assistant settings")
		return
	}
	if s.Host == "" {
		writeError(w, http.StatusBadRequest, "save the broker host first")
		return
	}
	ctx := context.WithoutCancel(r.Context())
	sendErr := a.sendMQTT(ctx, s, []mqttMessage{{Topic: s.TopicPrefix + "/test", Payload: []byte(haTestPayload)}})
	message := "Test message sent to " + s.TopicPrefix + "/test."
	if sendErr != nil {
		log.Printf("home assistant test failed")
		message = statusMessage(sendErr)
	}
	a.recordHAStatus(ctx, sendErr == nil, message, nil)
	if err := a.auditHATest(ctx, actor.ID, sendErr == nil); err != nil {
		log.Printf("home assistant test could not be audited")
	}
	updated, err := a.loadHASettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the Home Assistant settings")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, updated.view())
}

func (a *app) auditHATest(ctx context.Context, userID string, ok bool) error {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := insertAuditEvent(ctx, tx, userID, "home_assistant.test", "home_assistant", "", map[string]any{"ok": ok}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
