-- migrations/001_init.sql
-- game_matchmaking_server initial schema

BEGIN;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version     TEXT PRIMARY KEY,
    applied_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---------------------------------------------------------------------------
-- admin_users: tài khoản quản trị trang web Admin
-- ---------------------------------------------------------------------------
CREATE TABLE admin_users (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username        TEXT NOT NULL,
    password_hash   TEXT NOT NULL,               -- Argon2id (PHC string)
    role            TEXT NOT NULL DEFAULT 'operator',
    is_active       BOOLEAN NOT NULL DEFAULT TRUE,
    status          TEXT NOT NULL DEFAULT 'active',
    can_read        BOOLEAN NOT NULL DEFAULT TRUE,
    can_write       BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at   TIMESTAMPTZ,
    display_name    TEXT NOT NULL DEFAULT '',
    email           TEXT NOT NULL DEFAULT '',    -- duy nhất khi khác rỗng
    CONSTRAINT admin_users_username_format CHECK (username ~ '^[a-zA-Z0-9._-]{3,64}$'),
    CONSTRAINT admin_users_role_check CHECK (role IN ('super_admin', 'operator')),
    CONSTRAINT admin_users_status_check CHECK (status IN ('pending', 'active', 'disabled')),
    CONSTRAINT admin_users_write_implies_read CHECK (NOT can_write OR can_read),
    CONSTRAINT admin_users_root_permissions CHECK (role <> 'super_admin' OR (can_read AND can_write AND status = 'active' AND is_active)),
    CONSTRAINT admin_users_active_sync CHECK (is_active = (status = 'active'))
);
CREATE UNIQUE INDEX admin_users_username_lower_uq ON admin_users (lower(username));
CREATE UNIQUE INDEX admin_users_email_lower_uq ON admin_users (lower(email)) WHERE email <> '';
CREATE UNIQUE INDEX admin_users_single_root_uq
    ON admin_users ((role)) WHERE role = 'super_admin';
CREATE INDEX admin_users_status_idx ON admin_users (status);

-- Giữ is_active đồng bộ với status = 'active'.
CREATE FUNCTION admin_users_sync_is_active() RETURNS trigger AS $$
BEGIN
    NEW.is_active := (NEW.status = 'active');
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER admin_users_sync_is_active_trg
    BEFORE INSERT OR UPDATE ON admin_users
    FOR EACH ROW EXECUTE FUNCTION admin_users_sync_is_active();

-- ---------------------------------------------------------------------------
-- games: danh sách game và cấu hình mode (modes_json)
-- ---------------------------------------------------------------------------
CREATE TABLE games (
    game_id      TEXT PRIMARY KEY,
    game_code    TEXT NOT NULL,                  -- gửi tới user_service và do Game Client gửi lên; chữ thường và duy nhất
    name         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'enabled',
    modes_json            JSONB NOT NULL DEFAULT '[]'::jsonb,
    room_modes_json       JSONB NOT NULL DEFAULT '[]'::jsonb,
    team_match_modes_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT games_game_id_format CHECK (game_id ~ '^[a-z0-9][a-z0-9_-]{1,63}$'),
    CONSTRAINT games_game_code_length CHECK (char_length(btrim(game_code)) BETWEEN 1 AND 255),
    CONSTRAINT games_game_code_lowercase CHECK (game_code = lower(game_code)),
    CONSTRAINT games_name_length CHECK (char_length(name) BETWEEN 1 AND 100),
    CONSTRAINT games_status_check CHECK (status IN ('enabled', 'disabled')),
    CONSTRAINT games_modes_is_array CHECK (jsonb_typeof(modes_json) = 'array')
);
CREATE UNIQUE INDEX games_game_code_uq ON games (game_code);
CREATE INDEX games_status_idx ON games (status);

-- ---------------------------------------------------------------------------
-- registration_keys: khóa cho Game Logic Server tự đăng ký (theo từng game)
-- ---------------------------------------------------------------------------
CREATE TABLE registration_keys (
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
CREATE UNIQUE INDEX registration_keys_key_hash_uq ON registration_keys (key_hash);
CREATE INDEX registration_keys_game_id_idx ON registration_keys (game_id);

-- ---------------------------------------------------------------------------
-- game_servers: danh sách Game Logic Server
-- ---------------------------------------------------------------------------
CREATE TABLE game_servers (
    verification_code text NOT NULL DEFAULT '',
    server_secret text UNIQUE,
    verified_at timestamptz,
    server_id            TEXT PRIMARY KEY,
    game_id              TEXT NOT NULL REFERENCES games (game_id) ON DELETE CASCADE,
    region               TEXT NOT NULL,
    health_url           TEXT NOT NULL,          -- URL đầy đủ dùng để kiểm tra máy chủ còn sống
    accept_url           TEXT NOT NULL,          -- URL đầy đủ dùng để yêu cầu máy chủ nhận lobby
    drain_url            TEXT NOT NULL,
    resume_url           TEXT NOT NULL,
    config_url           TEXT NOT NULL,
    start_url        TEXT NOT NULL DEFAULT '',
    stop_url        TEXT NOT NULL DEFAULT '',
    reset_url        TEXT NOT NULL DEFAULT '',
    admission_paused     BOOLEAN NOT NULL DEFAULT false,
    is_approved          BOOLEAN NOT NULL DEFAULT false,
    is_online            BOOLEAN NOT NULL DEFAULT false,
    unresponsive         BOOLEAN NOT NULL DEFAULT false,
    unresponsive_since   TIMESTAMPTZ,
    metadata_json        JSONB NOT NULL DEFAULT '{}'::jsonb,
    registration_key_id  UUID REFERENCES registration_keys (id) ON DELETE SET NULL,
    last_registered_at   TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT game_servers_server_id_format CHECK (server_id ~ '^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$'),
    CONSTRAINT game_servers_region_format CHECK (region ~ '^[a-z0-9][a-z0-9-]{0,63}$'),
    CONSTRAINT game_servers_health_url_format CHECK (health_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_accept_url_format CHECK (accept_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_metadata_is_object CHECK (jsonb_typeof(metadata_json) = 'object'),
    CONSTRAINT game_servers_drain_url_format CHECK (drain_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_resume_url_format CHECK (resume_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_config_url_format CHECK (config_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_start_url_format CHECK (start_url = '' OR start_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_stop_url_format CHECK (stop_url = '' OR stop_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_reset_url_format CHECK (reset_url = '' OR reset_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_distinct_commands CHECK (lower(rtrim(drain_url, '/')) <> lower(rtrim(resume_url, '/')))
);
CREATE INDEX game_servers_game_region_online_idx ON game_servers (game_id, region, is_online);
CREATE INDEX game_servers_online_idx ON game_servers (is_online);
CREATE UNIQUE INDEX game_servers_health_url_normalized_uq
    ON game_servers (lower(rtrim(btrim(health_url), '/')));
CREATE UNIQUE INDEX game_servers_accept_url_normalized_uq
    ON game_servers (lower(rtrim(btrim(accept_url), '/')));

-- ---------------------------------------------------------------------------
-- audit_logs: nhật ký thao tác
-- ---------------------------------------------------------------------------
CREATE TABLE audit_logs (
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
CREATE INDEX audit_logs_created_at_idx ON audit_logs (created_at DESC);
CREATE INDEX audit_logs_target_idx ON audit_logs (target_type, target_id);
CREATE INDEX audit_logs_action_idx ON audit_logs (action);

INSERT INTO schema_migrations (version) VALUES ('001_init') ON CONFLICT (version) DO NOTHING;

COMMIT;
