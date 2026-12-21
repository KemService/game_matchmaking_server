# Bước 02 — PostgreSQL và Redis

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 01.

**Mục tiêu:** tạo schema PostgreSQL, lớp truy cập dữ liệu, lớp Redis theo keyspace đã đặc tả, model cấu hình game và cache cấu hình dùng chung.

## Tài liệu tham chiếu

- [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md), mục 1, 2.1 và 3
- [docs/DESIGN.md](../docs/DESIGN.md), mục 6.3
- [docs/IMPLEMENTATION_PLAN.md](../docs/IMPLEMENTATION_PLAN.md), bước 2

## File cần tạo hoặc sửa

| File | Trách nhiệm |
|---|---|
| `migrations/001_init.sql` | Chép đúng SQL ở DATABASE_AND_CONFIG mục 1: `schema_migrations`, `admin_users`, `games`, `registration_keys`, `game_servers`, `audit_logs`, các constraint và index. |
| `internal/storage/postgres/db.go` | Kết nối bằng `pgx/v5` từ `DATABASE_URL`, ping để phục vụ `/readyz`. |
| `internal/storage/postgres/migrate.go` | Embed `migrations/*.sql`. Tạo `schema_migrations` nếu chưa có. Giữ `pg_advisory_lock` trong lúc chạy. Mỗi file chưa áp dụng chạy trong một transaction. Bỏ qua version đã có. |
| `internal/storage/postgres/migrate_test.go` | Migration chạy hai lần vẫn thành công và đủ 5 bảng. Test cần PostgreSQL; bỏ qua có thông báo nếu không có `DATABASE_URL` dành cho test. |
| `internal/storage/postgres/repo.go` | Truy vấn cho 5 bảng: admin user, game, registration key, game server, audit log. Phân trang danh sách. Ghi audit không chứa mật khẩu, hash mật khẩu, key hoặc hash key. |
| `internal/storage/redisstore/keys.go` | Hằng số và hàm tạo mọi key, channel có tiền tố `mm:`. |
| `internal/storage/redisstore/store.go` | Client có `REDIS_USERNAME`, `REDIS_PASSWORD`, `REDIS_DB`. Cache cấu hình, Pub/Sub, khóa ticket của user, rate limit, cooldown, bộ đếm lỗi, session Admin, trạng thái ticket, thống kê. |
| `internal/storage/redisstore/store_test.go` | Khóa `SET NX`, xóa khóa chỉ khi giá trị còn khớp, rate limit, cooldown có TTL. Dùng `miniredis` hoặc Redis thật. |
| `internal/games/modes.go` | Model `Game` và `Mode`. Validate `modes_json` theo JSON Schema mục 2.1 và ràng buộc bổ sung. Lỗi chỉ ra đường dẫn trường, ví dụ `modes[0].team_count`. |
| `internal/games/modes_test.go` | Mode hợp lệ, trùng `mode_id`, `max_mmr_range < initial_mmr_range`, tổng người chơi vượt 200, `max_wait_sec` không nhỏ hơn `TICKET_STATE_TTL_SEC`. |
| `internal/configcache/cache.go` | Cache game và máy chủ trong RAM. Subscribe `mm:events:config.changed`. Đọc lại toàn bộ từ Redis mỗi `CONFIG_RESYNC_INTERVAL_SEC`. Khi Redis thiếu key, đọc PostgreSQL ở chế độ chỉ đọc rồi ghi lại cache. |
| `internal/tickets/state.go` | Cấu trúc trạng thái ticket trên Redis: public `ticket_id`, `om_ticket_id`, user, game, mode, region, MMR, `queued_at`, trạng thái `queued`/`matched`/`closed`, `no_server_since`. Ánh xạ hai chiều giữa public id và id của Open Match. |

## Migration

File SQL phải idempotent vì được chạy ở hai nơi:

- PostgreSQL chạy file trong `/docker-entrypoint-initdb.d` khi volume mới.
- `admin-api` chạy migration khi `DB_MIGRATE_ON_START=true`.

Dòng cuối của file mẫu ghi `INSERT INTO schema_migrations (version) VALUES ('001_init') ON CONFLICT (version) DO NOTHING;`. Migration runner dùng cùng version `001_init` để lần chạy sau không áp dụng lại.

Không đổi `TEXT` + `CHECK` thành `ENUM`.

## Key Redis

Giữ đúng tên trong DATABASE_AND_CONFIG mục 3:

- Cấu hình: `mm:cfg:game:{game_id}`, `mm:cfg:games:enabled`, `mm:cfg:servers`, `mm:cfg:version`
- Ticket: `mm:ticket:{ticket_id}`, `mm:ticket:om:{om_ticket_id}`, `mm:user_ticket:{game_id}:{user_id}`, `mm:tickets:waiting`, `mm:queues:active`
- Máy chủ: `mm:server:cooldown:{server_id}`, `mm:server:failures:{server_id}`, `mm:server:health:{server_id}`
- Session và giới hạn: `mm:admin:session:{sha256_hex(session_token)}`, `mm:admin:sessions_by_user:{admin_id}`, `mm:admin:login_fail:{username_lower}:{ip}`, `mm:ratelimit:ws_ip:{ip}:{minute}`, `mm:ratelimit:ws_user:{user_id}:{minute}`, `mm:ratelimit:register_ip:{ip}:{minute}`
- Thống kê: `mm:stats:matches_created_total`
- Director: `mm:director:cycle_lock`, `mm:director:sweep_lock`
- Pub/Sub: `mm:events:config.changed`, `mm:match:result:{ticket_id}`

Không gọi `FLUSHDB` hoặc `FLUSHALL`, vì Open Match 2 dùng chung Redis DB 0.

Khóa user được tạo bằng `SET NX` với TTL `TICKET_STATE_TTL_SEC`. Chỉ xóa bằng script Lua khi giá trị vẫn là ticket cần xóa.

Rate limit dùng `INCR`. Nếu kết quả bằng 1 thì đặt `EXPIRE 120`. `{minute}` = `floor(unix_seconds / 60)`.

Mỗi lần cấu hình đổi, tăng `mm:cfg:version`.

## Validate mode

- Mảng có từ 1 đến 50 mode; không có thuộc tính ngoài schema.
- `mode_id` khớp `^[a-z0-9][a-z0-9_-]{1,63}$` và không trùng trong cùng game.
- `team_count`, `players_per_team`: số nguyên từ 1 đến 100; tích không quá 200.
- `max_mmr_range >= initial_mmr_range`.
- `max_wait_sec` từ 5 đến 3600 và nhỏ hơn `TICKET_STATE_TTL_SEC`.
- `expand_interval_sec >= 1`.
- `ready_check_timeout_sec` từ 5 đến 60.
- `ready_check_enabled` được lưu; Phase 1 không thực hiện Ready Check.

## Điều kiện hoàn thành

- [x] `migrations/001_init.sql` khớp đặc tả và chạy lại an toàn.
- [x] Repository thao tác được 5 bảng.
- [x] Key Redis đúng tên đặc tả.
- [x] Khóa user, rate limit và cooldown có test.
- [x] Validate `modes_json` trả lỗi có vị trí trường.
- [x] Cache cấu hình nhận sự kiện thay đổi và tự resync định kỳ.
- [x] `go build ./...` thành công.

## Kiểm tra

```sh
go build ./...
```

File test vẫn được viết trong bước này. Việc chạy test được để tới bước 09, khi kiểm chứng tổng thể Phase 1.
