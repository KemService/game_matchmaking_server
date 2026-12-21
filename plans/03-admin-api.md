# Bước 03 — admin-api

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 02.

**Mục tiêu:** xây REST API quản trị và API nội bộ để Game Logic Server tự đăng ký, kèm xác thực Admin, đồng bộ cấu hình sang Redis và audit log.

## Tài liệu tham chiếu

- [docs/API_CONTRACTS.md](../docs/API_CONTRACTS.md), mục 0, 3, 4, 5 và 6
- [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md), mục 1.1 và 1.2
- [docs/DESIGN.md](../docs/DESIGN.md), mục 7 và mục 10

## File cần tạo hoặc sửa

| File | Trách nhiệm |
|---|---|
| `cmd/admin-api/main.go` | Cờ `-healthcheck`, kết nối PostgreSQL và Redis, migration, seed, nạp cache, HTTP server trên `ADMIN_API_HTTP_ADDR`, tắt êm. |
| `internal/auth/adminauth.go` | Băm và kiểm tra mật khẩu Argon2id. Session Redis lưu hash của token cookie. Cookie `mm_admin_session`. Kiểm tra `X-Requested-With`. Đếm đăng nhập sai. |
| `internal/auth/adminauth_test.go` | Argon2id xác minh đúng/sai mật khẩu; định dạng PHC. |
| `internal/servers/health.go` | Gọi `GET <control_url>/internal/health` với `X-Game-Server-Secret`. Không theo redirect. Kiểm tra `control_url` và CIDR cho phép. So sánh secret bằng `crypto/subtle.ConstantTimeCompare` khi service này đóng vai trò phía nhận. |
| `internal/adminapi/router.go` | Đăng ký route bằng `net/http`, middleware session, CSRF, `/healthz`, `/readyz`. |
| `internal/adminapi/auth.go` | Login, logout, me, đổi mật khẩu. |
| `internal/adminapi/games.go` | CRUD game, validate mode, đồng bộ Redis, audit. |
| `internal/adminapi/keys.go` | Tạo, liệt kê, thu hồi Registration Key. |
| `internal/adminapi/servers.go` | CRUD máy chủ thủ công, PATCH trạng thái, approve, ping, xóa. |
| `internal/adminapi/register.go` | `POST /api/internal/servers/register` và `POST /api/internal/servers/deregister`. |
| `internal/adminapi/overview.go` | Overview và danh sách audit log. |
| `internal/adminapi/*_test.go` | Chuyển trạng thái máy chủ, lỗi key, envelope lỗi, CSRF. |

## Khởi động

1. Nếu `DB_MIGRATE_ON_START=true`, chạy migration.
2. Nếu `admin_users` chưa có dòng nào, tạo `super_admin` từ `ADMIN_INIT_USER` và `ADMIN_INIT_PASSWORD`. Mật khẩu rỗng thì thoát với lỗi rõ ràng. Nếu đã có tài khoản, không ghi đè mật khẩu.
3. Argon2id: `memory=64*1024` KiB, `iterations=3`, `parallelism=2`, `saltLength=16`, `keyLength=32`, lưu dạng chuỗi PHC.
4. Nạp toàn bộ game và máy chủ từ PostgreSQL vào Redis, publish `mm:events:config.changed` với `{"entity":"all"}`.

## Xác thực Admin

| Endpoint | Thành công |
|---|---|
| `POST /api/admin/auth/login` | `200`, body `AdminUser`, `Set-Cookie` |
| `POST /api/admin/auth/logout` | `204`, xóa session và cookie |
| `GET /api/admin/auth/me` | `200` `AdminUser` |
| `POST /api/admin/auth/change-password` | `204` |

Cookie: `mm_admin_session`, `Path=/api/admin`, `HttpOnly`, `SameSite=Strict`, `Max-Age=ADMIN_SESSION_TTL_MIN*60`, thêm `Secure` khi `ADMIN_COOKIE_SECURE=true`. Redis chỉ lưu SHA-256 của token. Session được gia hạn khi dùng.

Mọi `POST`, `PUT`, `PATCH`, `DELETE`, kể cả login, thiếu `X-Requested-With: XMLHttpRequest` → `403 CSRF_HEADER_MISSING`.

Chưa đăng nhập → `401 UNAUTHENTICATED`.

Sai thông tin đăng nhập hoặc tài khoản bị vô hiệu → `401 INVALID_CREDENTIALS`, cùng thông báo.

Sai quá `ADMIN_LOGIN_MAX_FAILURES` lần trong `ADMIN_LOGIN_WINDOW_SEC`, theo username viết thường và IP → `429 RATE_LIMITED`.

`new_password` dài 8–128 ký tự. Đổi mật khẩu xóa các session khác của cùng tài khoản, giữ session hiện tại.

## Games

- `GET /api/admin/games?status=&q=&page=&page_size=`
- `POST /api/admin/games` → `201`; trùng `game_id` → `409 CONFLICT`
- `GET /api/admin/games/{game_id}`
- `PUT /api/admin/games/{game_id}`; body có `game_id` khác path → `400 VALIDATION_ERROR`; `status` bắt buộc
- `DELETE /api/admin/games/{game_id}` → `204`; còn máy chủ `enabled` → `409 CONFLICT`

Sau thay đổi thành công: ghi `mm:cfg:game:{game_id}`, cập nhật `mm:cfg:games:enabled`, tăng version, publish sự kiện `entity="game"`, ghi audit `game.create`, `game.update` hoặc `game.delete`.

## Registration Keys

- `GET /api/admin/games/{game_id}/registration-keys`: gồm key đã thu hồi, mới nhất trước.
- `POST /api/admin/games/{game_id}/registration-keys` → `201`, chỉ response này có trường `key`. `auto_approve` mặc định `true`.
- `DELETE /api/admin/registration-keys/{key_id}` đặt `revoked_at`, `204`, idempotent. Không đổi trạng thái máy chủ đã đăng ký bằng key đó.

Database chỉ lưu `key_hash`, `key_prefix`, `key_last4`. Danh sách không trả `key`.

## Máy chủ game

- Danh sách lọc theo `game_id`, `region`, `status`, `source`, có phân trang.
- `POST /api/admin/servers` tạo `source=manual`, không kiểm tra ngược health. `status` ban đầu là `enabled` hoặc `disabled`.
- `PATCH` cho phép đổi sang `enabled`, `draining`, `disabled` theo chuyển trạng thái hợp lệ ở DESIGN mục 7.5. Đặt `pending` hoặc `offline`, hoặc đưa `pending` sang `enabled` bằng PATCH → `409 INVALID_STATUS_TRANSITION`. Không đổi `game_id` và `source`.
- `POST /api/admin/servers/{server_id}/approve`: chỉ từ `pending` sang `enabled`.
- `POST /api/admin/servers/{server_id}/ping`: luôn `200`, kết quả nằm trong `health`. Lưu `mm:server:health:{server_id}`. Ping thành công xóa cooldown và bộ đếm lỗi. Máy chủ `auto` đang `offline` được đưa về `enabled`.
- `DELETE` xóa bản ghi và key Redis liên quan.
- Response `GameServer` bổ sung `in_cooldown`, `cooldown_until`, `consecutive_failures`, `last_health` từ Redis.

## Tự đăng ký

`POST /api/internal/servers/register`, xử lý theo thứ tự:

1. Rate limit IP → `429 RATE_LIMITED`.
2. Thiếu `Authorization: Bearer` → `401 REGISTRATION_KEY_MISSING`.
3. Không thấy hash → `401 REGISTRATION_KEY_INVALID`.
4. Key đã thu hồi → `401 REGISTRATION_KEY_REVOKED`.
5. Sai game hoặc sai region giới hạn → `403 REGISTRATION_KEY_SCOPE_MISMATCH`.
6. Body sai hoặc `control_url` ngoài CIDR → `400 INVALID_PAYLOAD`.
7. Game không tồn tại → `404 GAME_NOT_FOUND`.
8. Trùng `server_id` của máy chủ `manual`, hoặc máy chủ `auto` thuộc game khác → `409 SERVER_ID_CONFLICT`.
9. Kiểm tra ngược health thất bại hoặc `server_id`/`game_id` không khớp → `422 SERVER_HEALTHCHECK_FAILED`, không lưu.
10. Upsert `source=auto`. Tạo mới → `201`. Đăng ký lại → `200`. Trạng thái mới theo `auto_approve`, trừ khi trạng thái hiện tại là `draining` hoặc `disabled` thì giữ nguyên.
11. Cập nhật cache, publish sự kiện, audit `server.auto_register`, cập nhật `last_used_at` của key.

`control_url` chỉ nhận `http` hoặc `https`, không có userinfo, query, fragment, và path rỗng hoặc `/`.

`POST /api/internal/servers/deregister`: máy chủ `auto` chuyển `offline`; đã offline vẫn `200`; máy chủ `manual` → `409 SERVER_ID_CONFLICT`; không tồn tại → `404 SERVER_NOT_FOUND`. Audit `server.deregister`.

Không tạo endpoint heartbeat.

## Overview và audit

`GET /api/admin/overview` trả số người chờ theo game/mode/region từ `mm:tickets:waiting` và `mm:ticket:{ticket_id}`, số máy chủ theo trạng thái, danh sách cooldown, `matches_created_total`, số game.

`GET /api/admin/audit-logs` lọc theo `actor_type`, `action`, `target_type`, `target_id`, `from`, `to`, phân trang, mới nhất trước.

Phân trang: `page` bắt đầu từ 1, `page_size` mặc định 20, tối đa 100. Response danh sách có `items`, `page`, `page_size`, `total`.

`/readyz` kiểm tra PostgreSQL và Redis.

## Điều kiện hoàn thành

- [x] Seed không ghi đè mật khẩu đã đổi.
- [x] Login, cookie, CSRF, logout và đổi mật khẩu đúng contract.
- [x] CRUD game cập nhật Redis ngay.
- [x] Registration Key chỉ hiện một lần và chỉ lưu hash.
- [x] Chuyển trạng thái máy chủ và tự đăng ký trả đúng mã lỗi.
- [x] Audit không chứa secret.
- [x] Cờ `-healthcheck` thoát đúng mã.
- [x] `go build ./...` thành công.

## Kiểm tra

```sh
go build ./...
```
