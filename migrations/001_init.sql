-- migrations/001_init.sql
-- game_matchmaking_server initial schema (idempotent)

BEGIN;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version     TEXT PRIMARY KEY,
    applied_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- admin_users: tài khoản quản trị trang web Admin
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS admin_users (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username        TEXT NOT NULL,
    password_hash   TEXT NOT NULL,               -- Argon2id (PHC string)
    role            TEXT NOT NULL DEFAULT 'operator',
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at   TIMESTAMPTZ,
    CONSTRAINT admin_users_username_format CHECK (username ~ '^[a-zA-Z0-9._-]{3,64}$'),
    CONSTRAINT admin_users_role_check CHECK (role IN ('super_admin', 'operator'))
);
CREATE UNIQUE INDEX IF NOT EXISTS admin_users_username_lower_uq ON admin_users (lower(username));

-- ---------------------------------------------------------------------------
-- games: danh sách game và cấu hình mode (modes_json)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS games (
    game_id      TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'enabled',
    modes_json   JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT games_game_id_format CHECK (game_id ~ '^[a-z0-9][a-z0-9_-]{1,63}$'),
    CONSTRAINT games_name_length CHECK (char_length(name) BETWEEN 1 AND 100),
    CONSTRAINT games_status_check CHECK (status IN ('enabled', 'disabled')),
    CONSTRAINT games_modes_is_array CHECK (jsonb_typeof(modes_json) = 'array')
);
CREATE INDEX IF NOT EXISTS games_status_idx ON games (status);

-- ---------------------------------------------------------------------------
-- registration_keys: khóa cho Game Logic Server tự đăng ký (theo từng game)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS registration_keys (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    game_id       TEXT NOT NULL REFERENCES games (game_id) ON DELETE CASCADE,
    name          TEXT NOT NULL DEFAULT '',
    region        TEXT,                          -- NULL = mọi region
    key_hash      TEXT NOT NULL,                 -- hex(SHA-256(key)), không bao giờ lưu key gốc
    key_prefix    TEXT NOT NULL,                 -- 16 ký tự đầu của key, để nhận diện
    key_last4     TEXT NOT NULL,
    auto_approve  BOOLEAN NOT NULL DEFAULT TRUE, -- TRUE = auto_approve, FALSE = require_approval (pending)
    created_by    UUID REFERENCES admin_users (id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at  TIMESTAMPTZ,
    revoked_at    TIMESTAMPTZ,
    CONSTRAINT registration_keys_key_hash_format CHECK (key_hash ~ '^[0-9a-f]{64}$'),
    CONSTRAINT registration_keys_region_format CHECK (region IS NULL OR region ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
    CONSTRAINT registration_keys_name_length CHECK (char_length(name) <= 100)
);
CREATE UNIQUE INDEX IF NOT EXISTS registration_keys_key_hash_uq ON registration_keys (key_hash);
CREATE INDEX IF NOT EXISTS registration_keys_game_id_idx ON registration_keys (game_id);

-- ---------------------------------------------------------------------------
-- game_servers: danh sách Game Logic Server (manual + auto)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS game_servers (
    server_id            TEXT PRIMARY KEY,
    game_id              TEXT NOT NULL REFERENCES games (game_id) ON DELETE CASCADE,
    region               TEXT NOT NULL,
    source               TEXT NOT NULL,
    client_host          TEXT NOT NULL,
    client_port          INTEGER NOT NULL,
    control_url          TEXT NOT NULL,
    max_rooms            INTEGER NOT NULL,
    status               TEXT NOT NULL DEFAULT 'enabled',
    metadata_json        JSONB NOT NULL DEFAULT '{}'::jsonb,
    registration_key_id  UUID REFERENCES registration_keys (id) ON DELETE SET NULL,
    last_registered_at   TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT game_servers_server_id_format CHECK (server_id ~ '^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$'),
    CONSTRAINT game_servers_region_format CHECK (region ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
    CONSTRAINT game_servers_source_check CHECK (source IN ('manual', 'auto')),
    CONSTRAINT game_servers_status_check CHECK (status IN ('enabled', 'draining', 'disabled', 'pending', 'offline')),
    CONSTRAINT game_servers_client_port_range CHECK (client_port BETWEEN 1 AND 65535),
    CONSTRAINT game_servers_client_host_length CHECK (char_length(client_host) BETWEEN 1 AND 255),
    CONSTRAINT game_servers_control_url_format CHECK (control_url ~ '^https?://[^/?#@]+/?$'),
    CONSTRAINT game_servers_max_rooms_positive CHECK (max_rooms >= 1),
    CONSTRAINT game_servers_metadata_is_object CHECK (jsonb_typeof(metadata_json) = 'object'),
    CONSTRAINT game_servers_manual_not_pending_offline CHECK (NOT (source = 'manual' AND status IN ('pending', 'offline')))
);
CREATE INDEX IF NOT EXISTS game_servers_game_region_status_idx ON game_servers (game_id, region, status);
CREATE INDEX IF NOT EXISTS game_servers_status_idx ON game_servers (status);

-- ---------------------------------------------------------------------------
-- audit_logs: nhật ký thao tác
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS audit_logs (
    id           BIGSERIAL PRIMARY KEY,
    actor_type   TEXT NOT NULL,
    admin_id     UUID REFERENCES admin_users (id) ON DELETE SET NULL,
    actor_name   TEXT NOT NULL DEFAULT '',
    action       TEXT NOT NULL,
    target_type  TEXT NOT NULL,
    target_id    TEXT NOT NULL DEFAULT '',
    diff_json    JSONB NOT NULL DEFAULT '{}'::jsonb,
    ip_address   TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT audit_logs_actor_type_check CHECK (actor_type IN ('admin', 'game_server', 'system')),
    CONSTRAINT audit_logs_target_type_check CHECK (target_type IN ('admin_user', 'game', 'registration_key', 'server'))
);
CREATE INDEX IF NOT EXISTS audit_logs_created_at_idx ON audit_logs (created_at DESC);
CREATE INDEX IF NOT EXISTS audit_logs_target_idx ON audit_logs (target_type, target_id);
CREATE INDEX IF NOT EXISTS audit_logs_action_idx ON audit_logs (action);

INSERT INTO schema_migrations (version) VALUES ('001_init') ON CONFLICT (version) DO NOTHING;

COMMIT;
