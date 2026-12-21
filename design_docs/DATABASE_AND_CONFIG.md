# Database & Configuration — game_matchmaking_server

Tài liệu này đặc tả PostgreSQL, cấu trúc `modes_json` và thuật toán ghép trận của MMF, keyspace Redis, cùng toàn bộ biến môi trường.

## Mục lục

1. [PostgreSQL — migration `001_init.sql`](#1-postgresql--migration-001_initsql)
2. [`modes_json` — JSON Schema, ví dụ và thuật toán MMF](#2-modes_json--json-schema-ví-dụ-và-thuật-toán-mmf)
3. [Redis keyspace & Pub/Sub](#3-redis-keyspace--pubsub)
4. [Biến môi trường](#4-biến-môi-trường)

---

## 1. PostgreSQL — migration `001_init.sql`

- File: `migrations/001_init.sql`. Được mount vào `/docker-entrypoint-initdb.d` của container `postgres` (chạy khi volume mới) **và** được `admin-api` chạy khi khởi động nếu `DB_MIGRATE_ON_START=true`.
- `admin-api` quản lý bảng `schema_migrations(version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ)`, chạy từng file theo thứ tự tên trong một transaction và dùng advisory lock (`pg_advisory_lock`) để nhiều instance không chạy song song. Vì vậy file SQL PHẢI chạy lại an toàn (idempotent).
- Dùng kiểu `TEXT` + `CHECK` thay cho `ENUM` của PostgreSQL để dễ mở rộng ở các migration sau.
- Cần PostgreSQL ≥ 13 (có sẵn `gen_random_uuid()`).

```sql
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
    status          TEXT NOT NULL DEFAULT 'active',
    can_read        BOOLEAN NOT NULL DEFAULT TRUE,
    can_write       BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at   TIMESTAMPTZ,
    CONSTRAINT admin_users_username_format CHECK (username ~ '^[a-zA-Z0-9._-]{3,64}$'),
    CONSTRAINT admin_users_role_check CHECK (role IN ('super_admin', 'operator')),
    CONSTRAINT admin_users_status_check CHECK (status IN ('pending', 'active', 'disabled')),
    CONSTRAINT admin_users_write_implies_read CHECK (NOT can_write OR can_read),
    CONSTRAINT admin_users_root_permissions CHECK (role <> 'super_admin' OR (can_read AND can_write AND status = 'active' AND is_active)),
    CONSTRAINT admin_users_active_sync CHECK (is_active = (status = 'active'))
);
CREATE UNIQUE INDEX IF NOT EXISTS admin_users_username_lower_uq ON admin_users (lower(username));
CREATE UNIQUE INDEX IF NOT EXISTS admin_users_single_root_uq
    ON admin_users ((role)) WHERE role = 'super_admin';
CREATE INDEX IF NOT EXISTS admin_users_status_idx ON admin_users (status);

-- Giữ is_active đồng bộ với status = 'active'.
CREATE OR REPLACE FUNCTION admin_users_sync_is_active() RETURNS trigger AS $$
BEGIN
    NEW.is_active := (NEW.status = 'active');
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS admin_users_sync_is_active_trg ON admin_users;
CREATE TRIGGER admin_users_sync_is_active_trg
    BEFORE INSERT OR UPDATE ON admin_users
    FOR EACH ROW EXECUTE FUNCTION admin_users_sync_is_active();

-- ---------------------------------------------------------------------------
-- games: danh sách game và cấu hình mode (modes_json)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS games (
    game_id      TEXT PRIMARY KEY,
    game_code    TEXT NOT NULL,                  -- gửi tới user_service khi xác thực người chơi; không cần duy nhất
    name         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'enabled',
    modes_json   JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT games_game_id_format CHECK (game_id ~ '^[a-z0-9][a-z0-9_-]{1,63}$'),
    CONSTRAINT games_game_code_length CHECK (char_length(btrim(game_code)) BETWEEN 1 AND 255),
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
    health_url           TEXT NOT NULL,          -- URL đầy đủ dùng để kiểm tra máy chủ còn sống
    accept_url           TEXT NOT NULL,          -- URL đầy đủ dùng để yêu cầu máy chủ nhận lobby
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
    CONSTRAINT game_servers_health_url_format CHECK (health_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_accept_url_format CHECK (accept_url ~ '^https?://[^/?#@]+(/[^?#]*)?$'),
    CONSTRAINT game_servers_metadata_is_object CHECK (jsonb_typeof(metadata_json) = 'object'),
    CONSTRAINT game_servers_manual_not_pending CHECK (NOT (source = 'manual' AND status = 'pending'))
);
CREATE INDEX IF NOT EXISTS game_servers_game_region_status_idx ON game_servers (game_id, region, status);
CREATE INDEX IF NOT EXISTS game_servers_status_idx ON game_servers (status);
CREATE UNIQUE INDEX IF NOT EXISTS game_servers_health_url_normalized_uq
    ON game_servers (lower(rtrim(btrim(health_url), '/')));
CREATE UNIQUE INDEX IF NOT EXISTS game_servers_accept_url_normalized_uq
    ON game_servers (lower(rtrim(btrim(accept_url), '/')));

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
```

### 1.0. Quyền của tài khoản admin

Bảng `admin_users` trong `migrations/001_init.sql` có các cột `status`, `can_read` và `can_write`:

- `status` nhận `pending`, `active`, `disabled`.
- `can_write` thì bắt buộc `can_read`.
- `super_admin` (root) luôn có cả read và write và luôn `active`. Chỉ có tối đa một `super_admin`.
- `is_active` được trigger đồng bộ bằng `status = 'active'`.
- Tài khoản đăng ký công khai được tạo với `role = 'operator'`, `status = 'pending'`. Từ chối tài khoản `pending` sẽ xóa dòng của tài khoản.

### 1.0.1. URL của Game Logic Server

Bảng `game_servers` trong `migrations/001_init.sql` lưu hai URL đầy đủ:

- Địa chỉ client do Game Logic Server trả về khi chấp nhận lobby qua `POST /internal/rooms/accept`. Giới hạn số phòng do chính Game Logic Server quyết định.
- `health_url` và `accept_url` đều `NOT NULL`.
- `game_servers_health_url_format`: `health_url` là URL `http`/`https`, không có userinfo, query hoặc fragment. Đường dẫn có thể là bất kỳ đường dẫn nào.
- `game_servers_accept_url_format`: `accept_url` là URL `http`/`https`, không có userinfo, query hoặc fragment. Đường dẫn có thể là bất kỳ đường dẫn nào.
- Unique index `game_servers_health_url_normalized_uq` và `game_servers_accept_url_normalized_uq` trên URL sau khi bỏ dấu `/` cuối và chuyển về chữ thường, để hai yêu cầu đồng thời không cùng lưu một URL. Hai URL chỉ khác dấu `/` cuối hoặc chữ hoa/thường được coi là trùng.
- `game_servers_manual_not_pending`: máy chủ `source=manual` không được có trạng thái `pending`, và được có trạng thái `offline`.

### 1.0.2. `game_code`

Bảng `games` trong `migrations/001_init.sql` có cột `game_code TEXT NOT NULL`, với `games_game_code_length` yêu cầu độ dài sau khi bỏ khoảng trắng ở hai đầu nằm trong khoảng 1 đến 255. `game_code` được gửi tới user_service khi xác thực người chơi và không cần duy nhất.

### 1.1. Seed tài khoản Admin đầu tiên

Khi `admin-api` khởi động, sau migration: nếu `admin_users` **chưa có dòng nào**, tạo `username = ADMIN_INIT_USER`, `password_hash = Argon2id(ADMIN_INIT_PASSWORD)`, `role = 'super_admin'`. Nếu đã có tài khoản thì không làm gì (đổi `ADMIN_INIT_PASSWORD` sau này không ghi đè mật khẩu). Nếu bảng rỗng mà `ADMIN_INIT_PASSWORD` rỗng → `admin-api` thoát với lỗi rõ ràng.

Tham số Argon2id khuyến nghị: `memory=64*1024` KiB, `iterations=3`, `parallelism=2`, `saltLength=16`, `keyLength=32`.

### 1.2. Đồng bộ sang Redis

| Bảng | Khi nào ghi Redis |
|---|---|
| `games` | Tạo/sửa/xóa → ghi/xóa `mm:cfg:game:{game_id}`, cập nhật `mm:cfg:games:enabled`, publish sự kiện `entity="game"`. |
| `game_servers` | Mọi thay đổi (Admin, tự đăng ký, deregister, tự offline) → dựng lại `mm:cfg:servers`, publish `entity="server"`. |
| `registration_keys` | Không cache; `admin-api` luôn tra PostgreSQL. |

---

## 2. `modes_json` — JSON Schema, ví dụ và thuật toán MMF

### 2.1. JSON Schema

`modes_json` là một **mảng** các object Mode. `admin-api` PHẢI validate khi tạo/sửa game; `mmf` và `frontend` đọc giá trị đã được validate.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://kemnetservices.example/schemas/modes.json",
  "title": "games.modes_json",
  "type": "array",
  "minItems": 1,
  "maxItems": 50,
  "items": { "$ref": "#/$defs/mode" },
  "$defs": {
    "mode": {
      "type": "object",
      "additionalProperties": false,
      "required": [
        "mode_id",
        "display_name",
        "enabled",
        "team_count",
        "players_per_team",
        "initial_mmr_range",
        "expand_step",
        "expand_interval_sec",
        "max_mmr_range",
        "max_wait_sec",
        "allow_bot_fill",
        "ready_check_enabled",
        "ready_check_timeout_sec"
      ],
      "properties": {
        "mode_id": {
          "type": "string",
          "pattern": "^[a-z0-9][a-z0-9_-]{1,63}$",
          "description": "Định danh mode, duy nhất trong một game."
        },
        "display_name": { "type": "string", "minLength": 1, "maxLength": 100 },
        "enabled": { "type": "boolean" },
        "team_count": { "type": "integer", "minimum": 1, "maximum": 100 },
        "players_per_team": { "type": "integer", "minimum": 1, "maximum": 100 },
        "initial_mmr_range": { "type": "number", "minimum": 0 },
        "expand_step": { "type": "number", "minimum": 0 },
        "expand_interval_sec": { "type": "integer", "minimum": 1 },
        "max_mmr_range": { "type": "number", "minimum": 0 },
        "max_wait_sec": { "type": "integer", "minimum": 5, "maximum": 3600 },
        "allow_bot_fill": { "type": "boolean" },
        "ready_check_enabled": { "type": "boolean" },
        "ready_check_timeout_sec": { "type": "integer", "minimum": 5, "maximum": 60 }
      }
    }
  }
}
```

Ràng buộc bổ sung (kiểm tra trong code, ngoài JSON Schema):

- `mode_id` không trùng nhau trong cùng một game.
- `max_mmr_range >= initial_mmr_range`.
- `team_count * players_per_team <= 200` (tổng số người tối đa trong một lobby).
- `max_wait_sec` PHẢI nhỏ hơn `TICKET_STATE_TTL_SEC`.
- `ready_check_enabled` được lưu nhưng **Phase 1 bỏ qua** (không có bước xác nhận); dành cho Phase 2.

Ý nghĩa:

| Trường | Ý nghĩa |
|---|---|
| `team_count` | Số đội trong một trận. `1` = chế độ tự do tất cả chung một nhóm (ví dụ battle royale). |
| `players_per_team` | Số người mỗi đội. Kích thước lobby = `team_count × players_per_team`. |
| `initial_mmr_range` | Độ lệch MMR tối đa (về mỗi phía) mà một ticket chấp nhận ngay khi vừa vào hàng đợi. |
| `expand_step` | Mỗi lần nới, độ lệch tăng thêm bao nhiêu. |
| `expand_interval_sec` | Cứ sau bấy nhiêu giây chờ thì nới một lần. |
| `max_mmr_range` | Trần của độ lệch sau khi nới. |
| `max_wait_sec` | Thời gian chờ tối đa; quá hạn thì bot fill (nếu bật) hoặc `QUEUE_TIMEOUT`. |
| `allow_bot_fill` | Cho phép lấp chỗ trống bằng bot khi có ticket chờ quá `max_wait_sec`. |

### 2.2. Ví dụ

```json
[
  {
    "mode_id": "duel",
    "display_name": "Duel 1v1",
    "enabled": true,
    "team_count": 2,
    "players_per_team": 1,
    "initial_mmr_range": 100,
    "expand_step": 50,
    "expand_interval_sec": 10,
    "max_mmr_range": 600,
    "max_wait_sec": 60,
    "allow_bot_fill": false,
    "ready_check_enabled": false,
    "ready_check_timeout_sec": 15
  },
  {
    "mode_id": "squad_5v5",
    "display_name": "Squad 5v5",
    "enabled": true,
    "team_count": 2,
    "players_per_team": 5,
    "initial_mmr_range": 150,
    "expand_step": 50,
    "expand_interval_sec": 15,
    "max_mmr_range": 800,
    "max_wait_sec": 120,
    "allow_bot_fill": true,
    "ready_check_enabled": true,
    "ready_check_timeout_sec": 15
  }
]
```

### 2.3. Thuật toán MMF

Đầu vào: `director` gọi `InvokeMatchmakingFunctions` **một lần cho mỗi `(game_id, mode, region)`** đang có ít nhất một ticket chờ, với profile:

- `profile.name = "mm.<game_id>"` (Open Match 2 cắt phần sau dấu chấm cuối khi ghi telemetry, nên giữ số lượng tên profile thấp).
- `profile.pools = { "all": { tag_present_filters: ["game:<game_id>", "mode:<mode>", "region:<region>"] } }`.
- `profile.extensions["mm.params"]` = `google.protobuf.StringValue` chứa JSON `{"game_id","mode","region","now"}` (`now` = Unix seconds theo đồng hồ của `director`).

MMF xử lý:

1. Gom pool từ các chunk. Nếu mode không tồn tại hoặc `enabled=false` hoặc game `disabled` → không trả match nào.
2. Với mỗi ticket, đọc `mmr` từ JSON trong extension `mm.user_data`. Nếu `user_data` thiếu `mmr`, không phải JSON object hoặc `mmr` không phải số hữu hạn thì dùng `mmr = 0`. Ticket không có extension `mm.user_data` dùng `attributes.double_args["mmr"]`. Đọc `queued_at` từ extension `mm.meta` (nếu thiếu, dùng `attributes.creation_time`).
3. `wait(t) = max(0, now - queued_at)`.
4. **Độ lệch chấp nhận được của ticket `t`:**

   ```text
   allowed(t) = min(max_mmr_range, initial_mmr_range + expand_step * floor(wait(t) / expand_interval_sec))
   ```

5. **Điều kiện tương thích:** hai ticket `a`, `b` tương thích khi `|mmr(a) - mmr(b)| <= min(allowed(a), allowed(b))` (cả hai đều chấp nhận nhau).
6. **Ghép (greedy, ưu tiên người chờ lâu):**
   1. Sắp xếp ticket theo `queued_at` tăng dần (chờ lâu nhất trước); bằng nhau thì theo `ticket.id`.
   2. `S = team_count × players_per_team`.
   3. Duyệt lần lượt từng ticket `anchor` chưa được ghép:
      - `C` = các ticket chưa ghép khác `anchor` và tương thích với `anchor`.
      - Sắp xếp `C` theo `|mmr - mmr(anchor)|` tăng dần, rồi `queued_at` tăng dần.
      - Lần lượt thử thêm từng ứng viên `c` vào nhóm, chỉ nhận `c` nếu `c` tương thích với **mọi** thành viên hiện có của nhóm. Dừng khi nhóm đủ `S` người.
      - Nếu nhóm đủ `S` người → tạo match.
      - Nếu chưa đủ và `allow_bot_fill = true` và `wait(anchor) >= max_wait_sec` → tạo match với các thành viên hiện có (ít nhất là `anchor`) và thêm bot cho đủ `S`.
      - Nếu chưa đủ và không bot fill → bỏ qua `anchor` (các ticket vẫn ở hàng đợi cho chu kỳ sau).
7. **Chia đội:** sắp xếp thành viên (người thật trước, bot sau) theo `mmr` giảm dần, chia lần lượt vòng tròn (round-robin) vào đội 1..`team_count` để cân bằng MMR. Bot có `mmr` = trung bình MMR người thật trong lobby.
8. **Kết quả:** mỗi match có `match.rosters["team_1"] ... match.rosters["team_N"]` chứa các ticket người thật của đội đó; `match.extensions["mm.result"]` = `StringValue` JSON:

   ```json
   {
     "game_id": "game_demo_1v1",
     "mode": "duel",
     "region": "ap-southeast",
     "teams": [
       { "team": 1, "members": [ { "ticket_id": "<om_ticket_id>", "user_id": "u_101", "is_bot": false } ] },
       { "team": 2, "members": [ { "ticket_id": "<om_ticket_id>", "user_id": "u_204", "is_bot": false } ] }
     ]
   }
   ```

   Bot có `"ticket_id": ""`, `"user_id": "bot_<n>"`, `"is_bot": true`.
9. Một ticket chỉ xuất hiện trong tối đa một match của cùng một lần chạy MMF.

Ví dụ nới MMR: mode `duel` ở trên, hai người có MMR 1000 và 1180. Lúc mới vào, `allowed = 100` → lệch 180 > 100 → chưa ghép. Sau 20s, `allowed = 100 + 50 × 2 = 200` → 180 ≤ 200 → ghép được.

### 2.4. Xử lý phía `director` sau khi nhận match

1. Sinh `match_id`, tìm máy chủ cho `(game_id, region)` (xem `DESIGN.md` mục 7.4).
2. Thành công → sinh `join_token` cho từng người thật, gọi `POST /internal/rooms/accept`, publish `match_found` cho từng ticket (tra public `ticket_id` qua `mm:ticket:om:{om_ticket_id}`), tăng `mm:stats:matches_created_total`.
3. Không có máy chủ → `ActivateTickets` các ticket người thật, đặt `mm:ticket:{ticket_id}.no_server_since` nếu chưa có. Nếu `now - no_server_since >= NO_SERVER_REQUEUE_GRACE_SEC` → publish `error` `NO_SERVER_AVAILABLE`, `DeactivateTickets`, dọn trạng thái. Khi một lần cấp phòng thành công thì xóa `no_server_since`.
4. Mỗi chu kỳ, `director` quét `mm:tickets:waiting`: ticket có `now - queued_at > max_wait_sec` và mode **không** bật `allow_bot_fill` → publish `QUEUE_TIMEOUT`, `DeactivateTickets`, dọn trạng thái. Với mode bật bot fill, MMF sẽ tạo lobby có bot ở lần chạy kế tiếp; nếu ticket vẫn chờ quá `max_wait_sec + 30` (ví dụ game bị lỗi cấu hình) thì cũng `QUEUE_TIMEOUT`.
5. Ticket đang chờ mà game bị `disabled` hoặc bị xóa, hoặc mode bị tắt → publish `GAME_DISABLED` (game) hoặc `INVALID_MODE` (mode), dọn trạng thái.

Lưu ý với bot fill: ticket được `om-core` vô hiệu hóa khi nằm trong match; nếu sau đó không cấp được phòng thì kích hoạt lại như bước 3.

---

## 3. Redis keyspace & Pub/Sub

Tiền tố chung `mm:` cho mọi khóa của repo. Open Match 2 dùng khóa riêng của nó trong cùng Redis DB; **không** chạy `FLUSHDB`/`FLUSHALL`.

### 3.1. Cấu hình (cache từ PostgreSQL)

| Key | Kiểu | TTL | Nội dung / người ghi / người đọc |
|---|---|---|---|
| `mm:cfg:game:{game_id}` | String (JSON) | Không | `{"game_id","name","status","modes":[Mode...],"updated_at"}`. Ghi: `admin-api`. Đọc: `frontend`, `mmf`, `director`. |
| `mm:cfg:games:enabled` | Set | Không | Tập `game_id` có `status=enabled`. `director` dùng để biết game nào cần chạy. |
| `mm:cfg:servers` | Hash | Không | field = `server_id`, value = JSON `{"server_id","game_id","region","source","health_url","accept_url","status"}`. Ghi: `admin-api`, `director` (khi tự offline). Đọc: `director`, `admin-api`. |
| `mm:cfg:version` | String (integer) | Không | `INCR` mỗi lần cấu hình đổi, giúp service phát hiện cache cũ khi resync. |

### 3.2. Ticket & hàng đợi

| Key | Kiểu | TTL | Nội dung |
|---|---|---|---|
| `mm:ticket:{ticket_id}` | Hash | `TICKET_STATE_TTL_SEC` | `om_ticket_id`, `user_id`, `game_id`, `mode`, `region`, `mmr`, `queued_at`, `frontend_id`, `state` (`queued`/`matched`/`closed`), `no_server_since` (tùy chọn). `ticket_id` là public id `tkt_...`. |
| `mm:ticket:om:{om_ticket_id}` | String | `TICKET_STATE_TTL_SEC` | public `ticket_id`, để `director` tra ngược từ ticket trong match của Open Match 2. |
| `mm:user_ticket:{game_id}:{user_id}` | String | `TICKET_STATE_TTL_SEC` | public `ticket_id`. Tạo bằng `SET NX`; chỉ xóa nếu giá trị vẫn là ticket đó (dùng script Lua so sánh rồi xóa). |
| `mm:tickets:waiting` | Sorted Set | Không | member = public `ticket_id`, score = `queued_at`. `frontend` thêm khi `queued`, xóa khi kết thúc; `director` quét timeout; `admin-api` đếm cho overview. Định kỳ dọn member không còn `mm:ticket:{ticket_id}`. |
| `mm:queues:active` | Set | Không | member = `"{game_id}|{mode}|{region}"`. `frontend` thêm khi có ticket vào hàng đợi. `director` duyệt tập này, bỏ member không còn ticket chờ nào. |

### 3.3. Máy chủ game — trạng thái tạm

| Key | Kiểu | TTL | Nội dung |
|---|---|---|---|
| `mm:server:cooldown:{server_id}` | String | `SERVER_COOLDOWN_SEC` (15–30s) | Lý do (`health_timeout`, `health_failed`, `accept_failed`, `accept_rejected`...). Tồn tại = đang cooldown. |
| `mm:server:failures:{server_id}` | String (integer) | Không | Số lần lỗi liên tiếp. Reset về 0 khi liveness thành công, khi `POST /internal/rooms/accept` chấp nhận lobby, khi ping thành công, hoặc khi máy chủ tự đăng ký lại. |
| `mm:server:health:{server_id}` | String (JSON) | 24h | `HealthResult` gần nhất (từ `director`, `admin-api`). |

### 3.4. Session, rate limit, thống kê

| Key | Kiểu | TTL | Nội dung |
|---|---|---|---|
| `mm:admin:session:{sha256_hex(session_token)}` | String (JSON) | `ADMIN_SESSION_TTL_MIN` (gia hạn khi dùng) | `{"admin_id","username","role","created_at"}`. Chỉ lưu hash của token trong cookie. |
| `mm:admin:sessions_by_user:{admin_id}` | Set | `ADMIN_SESSION_TTL_MIN` | Các hash session của tài khoản, để xóa session khác khi đổi mật khẩu. |
| `mm:admin:login_fail:{username_lower}:{ip}` | String (integer) | `ADMIN_LOGIN_WINDOW_SEC` | Đếm lần đăng nhập sai. |
| `mm:ratelimit:ws_ip:{ip}:{minute}` | String (integer) | 120s | Rate limit `find_match` theo IP. |
| `mm:ratelimit:ws_user:{user_id}:{minute}` | String (integer) | 120s | Rate limit `find_match` theo `user_id`. |
| `mm:ratelimit:register_ip:{ip}:{minute}` | String (integer) | 120s | Rate limit `/api/internal/servers/*`. |
| `mm:ratelimit:admin_register_ip:{ip}:{minute}` | String (integer) | 120s | Rate limit `POST /api/admin/auth/register`, tối đa 10 lần mỗi phút theo IP. |
| `mm:stats:matches_created_total` | String (integer) | Không | `director` tăng mỗi khi cấp phòng thành công. |

`{minute}` = `floor(unix_seconds / 60)`. Rate limit = `INCR`; nếu kết quả là 1 thì `EXPIRE 120`; vượt ngưỡng thì từ chối.

### 3.5. Pub/Sub

| Channel | Publisher | Subscriber | Payload |
|---|---|---|---|
| `mm:events:config.changed` | `admin-api`, `director` (tự offline) | `frontend`, `mmf`, `director`, `admin-api` | `{"entity":"game"|"server"|"servers"|"all","game_id":"...","server_id":"...","version":12,"at":1797825600}` (`game_id`/`server_id` chỉ có khi liên quan). |
| `mm:match:result:{ticket_id}` | `director` | `frontend` đang giữ kết nối của ticket | Xem bên dưới. |

Payload kết quả:

```json
// Thành công
{
  "type": "match_found",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "match_id": "m_01JFG8W0ABCDEF0123456789AB",
  "game_id": "game_demo_1v1",
  "mode": "duel",
  "region": "ap-southeast",
  "server_id": "mock-gs-01",
  "server_host": "127.0.0.1",
  "server_port": 7777,
  "team": 1,
  "join_token": "<token>",
  "expires_at": 1797825660,
  "players": [ { "user_id": "u_101", "team": 1, "is_bot": false }, { "user_id": "u_204", "team": 2, "is_bot": false } ]
}

// Thất bại
{
  "type": "error",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "code": "QUEUE_TIMEOUT",
  "message": "no match found within max_wait_sec"
}
```

`frontend` subscribe `mm:match:result:{ticket_id}` ngay sau khi trả `queued`, unsubscribe khi ticket kết thúc hoặc kết nối đóng. Pub/Sub không lưu tin nhắn: nếu client đã ngắt trước khi kết quả tới thì `frontend` bỏ qua (ticket đã bị hủy khi ngắt kết nối; nếu vẫn nhận được `match_found` cho ticket đã hủy thì chỉ log).

### 3.6. Khóa phân tán của `director`

| Key | Kiểu | TTL | Nội dung |
|---|---|---|---|
| `mm:director:cycle_lock` | String | `2 × DIRECTOR_INTERVAL_MS` | `SET NX PX` với giá trị là `director_id`. Chỉ instance giữ khóa chạy chu kỳ ghép, tránh hai director cùng xử lý. |
| `mm:director:sweep_lock` | String | 5s | Khóa cho việc quét timeout. |

---

## 4. Biến môi trường

Mọi service đọc cấu hình từ biến môi trường. Cột "Service" cho biết service nào dùng biến đó.

### 4.1. Chung

| Biến | Mặc định | Service | Mô tả |
|---|---|---|---|
| `LOG_LEVEL` | `info` | tất cả | `debug`, `info`, `warn`, `error`. Log JSON ra stdout. |
| `DEFAULT_REGION` | `ap-southeast` | `frontend`, `admin-api`, `mock-game-server` | Region dùng khi không gửi. |
| `CONFIG_RESYNC_INTERVAL_SEC` | `30` | `frontend`, `mmf`, `director` | Chu kỳ đọc lại toàn bộ cache cấu hình từ Redis. |

### 4.2. PostgreSQL

| Biến | Mặc định | Service | Mô tả |
|---|---|---|---|
| `POSTGRES_DB` | `matchmaking` | `postgres` | Tên DB. |
| `POSTGRES_USER` | `mm_user` | `postgres` | User DB. |
| `POSTGRES_PASSWORD` | *(bắt buộc)* | `postgres` | Mật khẩu DB. |
| `DATABASE_URL` | *(bắt buộc)* | `admin-api`, `mmf`, `director`, `frontend` | `postgres://user:pass@postgres:5432/matchmaking?sslmode=disable`. `frontend`, `mmf`, `director` chỉ đọc (dự phòng khi cache miss). |
| `DB_MIGRATE_ON_START` | `true` | `admin-api` | Chạy `migrations/*.sql` khi khởi động. |

### 4.3. Redis

| Biến | Mặc định | Service | Mô tả |
|---|---|---|---|
| `REDIS_ADDR` | `redis:6379` | `frontend`, `admin-api`, `mmf`, `director` | |
| `REDIS_USERNAME` | `default` | như trên | |
| `REDIS_PASSWORD` | *(bắt buộc)* | như trên + `redis`, `om-core` | Redis bật `requirepass` vì `om-core` luôn gửi mật khẩu. |
| `REDIS_DB` | `0` | như trên | PHẢI là `0` khi dùng chung Redis với `om-core`. |

### 4.4. Open Match 2 (`om-core`)

| Biến | Mặc định | Mô tả |
|---|---|---|
| `OM_CORE_IMAGE` | `us-docker.pkg.dev/open-match-public-images/open-match2/om-core:latest` | Image; nên ghim tag/digest cụ thể khi production. |
| `OM_GRPC_PORT` | `50581` | Cổng gRPC. |
| `OM_REDIS_WRITE_HOST` / `OM_REDIS_READ_HOST` | `redis` | Host Redis. |
| `OM_REDIS_WRITE_PORT` / `OM_REDIS_READ_PORT` | `6379` | |
| `OM_REDIS_WRITE_USER` / `OM_REDIS_READ_USER` | `default` | |
| `OM_REDIS_WRITE_PASSWORD` / `OM_REDIS_READ_PASSWORD` | `= REDIS_PASSWORD` | |
| `OM_OTEL_SIDECAR` | `false` | Không chạy sidecar OpenTelemetry trong compose. |
| `OM_CACHE_TICKET_TTL_MS` | `600000` | TTL mặc định của ticket trong Open Match 2 (10 phút). |

| Biến | Mặc định | Service | Mô tả |
|---|---|---|---|
| `OM_CORE_ADDR` | `om-core:50581` | `frontend`, `director` | Địa chỉ gRPC của `om-core`. |
| `MMF_ADDR` | `mmf:50502` | `director` | Địa chỉ MMF mà `director` đưa cho `om-core`. |

### 4.5. `frontend`

| Biến | Mặc định | Mô tả |
|---|---|---|
| `FRONTEND_HTTP_ADDR` | `:8080` | Địa chỉ lắng nghe HTTP/WebSocket. |
| `FRONTEND_PORT` | `8080` | Cổng publish ra host (compose). |
| `AUTH_MODE` | `disabled` | `enabled` hoặc `disabled`. `enabled` xác thực với `user_service`; `disabled` không xác thực và lấy `user_data` từ client. |
| `USER_SERVICE_PROTOCOL` | `grpc` | `grpc` hoặc `http`, dùng khi `AUTH_MODE=enabled`. |
| `USER_SERVICE_ADDR` | rỗng | Bắt buộc khi `AUTH_MODE=enabled` và `USER_SERVICE_PROTOCOL=grpc`, ví dụ `user-service:9090`. |
| `USER_SERVICE_TLS` | `false` | Dùng cho gRPC. |
| `USER_SERVICE_URL` | rỗng | Bắt buộc khi `AUTH_MODE=enabled` và `USER_SERVICE_PROTOCOL=http`, ví dụ `http://user-service:8080`. |
| `USER_SERVICE_TIMEOUT_MS` | `2000` | Timeout cho lời gọi `user_service`. |
| `RATE_LIMIT_IP_PER_MIN` | `60` | Số `find_match` tối đa mỗi phút cho một IP. |
| `RATE_LIMIT_USER_PER_MIN` | `10` | Số `find_match` tối đa mỗi phút cho một `user_id`. |
| `TICKET_STATE_TTL_SEC` | `900` | TTL trạng thái ticket và khóa user trên Redis; cũng là `expiration_time` của ticket Open Match 2. |
| `WS_MAX_MESSAGE_BYTES` | `4096` | Kích thước frame tối đa. |
| `WS_IDLE_TIMEOUT_SEC` | `30` | Thời gian chờ message đầu tiên. |
| `WS_ALLOWED_ORIGINS` | `*` | Danh sách origin cách nhau bởi dấu phẩy, hoặc `*`. |
| `TRUST_PROXY_HEADERS` | `false` | Lấy IP từ `X-Forwarded-For`. |

### 4.6. `admin-api` & `admin-web`

| Biến | Mặc định | Mô tả |
|---|---|---|
| `ADMIN_API_HTTP_ADDR` | `:8082` | |
| `ADMIN_INIT_USER` | `admin` | Username `super_admin` seed lần đầu. |
| `ADMIN_INIT_PASSWORD` | *(bắt buộc)* | Mật khẩu seed lần đầu, tối thiểu 8 ký tự. |
| `ADMIN_SESSION_TTL_MIN` | `720` | Thời hạn session (phút), gia hạn khi có request. |
| `ADMIN_COOKIE_SECURE` | `false` | Đặt `true` khi chạy sau HTTPS. |
| `ADMIN_LOGIN_MAX_FAILURES` | `5` | |
| `ADMIN_LOGIN_WINDOW_SEC` | `900` | |
| `ADMIN_WEB_BIND` | `127.0.0.1` | Địa chỉ host để bind cổng `admin-web`. |
| `ADMIN_WEB_PORT` | `8081` | Cổng host của `admin-web`. |
| `REGISTRATION_ALLOWED_CONTROL_CIDRS` | rỗng | Danh sách CIDR cách nhau bởi dấu phẩy; rỗng = cho phép mọi địa chỉ (chỉ nên dùng trong mạng tin cậy). |
| `REGISTRATION_RATE_LIMIT_IP_PER_MIN` | `30` | Rate limit cho `/api/internal/servers/*`. |

### 4.7. `mmf`

| Biến | Mặc định | Mô tả |
|---|---|---|
| `MMF_GRPC_ADDR` | `:50502` | |
| `MMF_HTTP_ADDR` | `:9102` | Health HTTP. |

### 4.8. `director` & Game Logic Server

| Biến | Mặc định | Service | Mô tả |
|---|---|---|---|
| `DIRECTOR_HTTP_ADDR` | `:9103` | `director` | Health HTTP. |
| `DIRECTOR_INTERVAL_MS` | `1000` | `director` | Chu kỳ chạy ghép trận. |
| `GAME_SERVER_SECRET` | *(bắt buộc)* | `director`, `admin-api`, Game Logic Server | Giá trị header `X-Game-Server-Secret`. |
| `HEALTHCHECK_TIMEOUT_MS` | `1500` | `director`, `admin-api` | Timeout `GET /internal/health`. |
| `ACCEPT_TIMEOUT_MS` | `3000` | `director` | Timeout `POST <accept_url>`. |
| `SERVER_COOLDOWN_SEC` | `20` | `director` | Thời gian cooldown (khuyến nghị 15–30). |
| `SERVER_OFFLINE_FAILURE_THRESHOLD` | `3` | `director` | Số lần lỗi liên tiếp để đánh dấu máy chủ `auto` là `offline`. |
| `NO_SERVER_REQUEUE_GRACE_SEC` | `15` | `director` | Thời gian chờ cấp lại phòng trước khi báo `NO_SERVER_AVAILABLE`. |

### 4.9. `mock-game-server`

| Biến | Mặc định | Mô tả |
|---|---|---|
| `SERVER_ID` | `mock-gs-01` | |
| `GAME_ID` | `game_demo_1v1` | |
| `REGION` | `ap-southeast` | |
| `CLIENT_HOST` | `127.0.0.1` | Địa chỉ client (chạy trên host) dùng để gọi `POST /join`. |
| `CLIENT_PORT` | `7777` | |
| `CONTROL_LISTEN_ADDR` | `:9000` | Cổng control lắng nghe trong container. |
| `CONTROL_URL` | `http://mock-game-server:9000` | Địa chỉ `admin-api`/`director` gọi tới. |
| `MAX_ROOMS` | `50` | |
| `MATCHMAKING_REGISTER_URL` | `http://admin-api:8082` | Base URL để gọi register/deregister. Rỗng = không tự đăng ký (dùng khi Admin đăng ký thủ công). |
| `MM_REGISTRATION_KEY` | rỗng | Registration Key. Rỗng = không tự đăng ký. |
| `REGISTER_RETRY_MAX` | `30` | Số lần thử đăng ký lại khi lỗi mạng (mỗi 2s). |
| `DEREGISTER_ON_SHUTDOWN` | `true` | Gọi deregister khi nhận `SIGTERM`. |
| `MOCK_GS_CLIENT_LISTEN_ADDR` | `:7777` | Cổng giả lập client. |
| `MOCK_GS_FORCE_HEALTH_STATUS` | rỗng | Nếu đặt (`dead`) thì health luôn trả `alive: false` (dùng cho test). |
| `MOCK_GS_REGISTRATION_KEY` | rỗng | Chỉ dùng trong `.env`/compose để truyền vào `MM_REGISTRATION_KEY` của container. |
