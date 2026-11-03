-- Room stays and opt-in Home Assistant room presence (plan.md Section 12, R4).
-- Additive and idempotent. An older app version ignores both tables. Rolling back loses only
-- the stay history (it is derived from the placement estimates and refills from new polls)
-- and the Home Assistant settings; retained MQTT topics already on the broker stay there until
-- the feature is switched off in a version that has it.
--
-- wifi_room_stays: one row per period a tracked client was placed in one floor plan room. It
-- uses the same keyed client hash as wifi_clients and holds no MAC, so clearing a client or
-- pruning it removes its stays through the foreign key. room_name is the name when the stay
-- opened, so history survives a renamed or deleted room. ended_at NULL means the stay is open;
-- at most one stay per client is open. Rows are purged after 30 days with the roaming history.
CREATE TABLE IF NOT EXISTS wifi_room_stays (
    id BIGSERIAL PRIMARY KEY,
    client_key BYTEA NOT NULL REFERENCES wifi_clients(client_key) ON DELETE CASCADE,
    room_id TEXT NOT NULL CHECK (room_id ~ '^[A-Za-z0-9_-]{1,40}$'),
    room_name TEXT NOT NULL CHECK (char_length(room_name) BETWEEN 1 AND 60),
    started_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    ended_at TIMESTAMPTZ,
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE UNIQUE INDEX IF NOT EXISTS wifi_room_stays_open_idx ON wifi_room_stays (client_key) WHERE ended_at IS NULL;
CREATE INDEX IF NOT EXISTS wifi_room_stays_client_idx ON wifi_room_stays (client_key, started_at DESC);
CREATE INDEX IF NOT EXISTS wifi_room_stays_started_idx ON wifi_room_stays (started_at);

-- Single settings row for the optional Home Assistant MQTT publisher (outbound only; the
-- broker is the only network target). The username and password are one sealed JSON blob
-- (AES-GCM, AAD bound to this setting) and are never returned by the API. published_rooms
-- remembers which room topics are retained on the broker so they can be cleared.
CREATE TABLE IF NOT EXISTS home_assistant_settings (
    id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    broker_host TEXT NOT NULL DEFAULT '',
    broker_port INTEGER NOT NULL DEFAULT 8883 CHECK (broker_port BETWEEN 1 AND 65535),
    tls_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    ca_pem TEXT NOT NULL DEFAULT '',
    credentials_ciphertext BYTEA,
    username_set BOOLEAN NOT NULL DEFAULT FALSE,
    password_set BOOLEAN NOT NULL DEFAULT FALSE,
    topic_prefix TEXT NOT NULL DEFAULT 'openmanage',
    discovery_prefix TEXT NOT NULL DEFAULT 'homeassistant',
    published_rooms TEXT[] NOT NULL DEFAULT '{}',
    last_status TEXT NOT NULL DEFAULT '' CHECK (last_status IN ('','ok','error')),
    last_message TEXT NOT NULL DEFAULT '',
    last_attempt_at TIMESTAMPTZ,
    last_success_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
INSERT INTO home_assistant_settings (id) VALUES (TRUE) ON CONFLICT (id) DO NOTHING;
