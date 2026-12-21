# Bước 08 — mock-game-server

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 01. API đăng ký của bước 03 cần có để thử tự đăng ký, nhưng logic mock server có thể viết độc lập.

**Mục tiêu:** tạo Game Logic Server giả lập cho dev và E2E: tự đăng ký một lần, phục vụ health và allocate, kiểm tra `join_token` trong RAM.

## Tài liệu tham chiếu

- [docs/IMPLEMENTATION_PLAN.md](../docs/IMPLEMENTATION_PLAN.md), mục 2
- [docs/API_CONTRACTS.md](../docs/API_CONTRACTS.md), mục 3 và 4
- [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md), mục 4.9
- [docs/DESIGN.md](../docs/DESIGN.md), mục 8

## File cần tạo hoặc sửa

| File | Trách nhiệm |
|---|---|
| `cmd/mock-game-server/main.go` | Đọc cấu hình, mở hai HTTP server, tự đăng ký, xử lý `SIGTERM`/`SIGINT`. |
| `internal/mockgs/server.go` | Control API, xác thực secret, đăng ký và deregister. |
| `internal/mockgs/rooms.go` | Phòng và `join_token` trong RAM, `POST /join`, danh sách phòng, đóng phòng, dọn định kỳ. |
| `internal/mockgs/rooms_test.go` | Token hợp lệ, dùng lại, hết hạn, không tồn tại, sai user, allocate idempotent. |

## Cấu hình

| Biến | Mặc định |
|---|---|
| `SERVER_ID` | `mock-gs-01` |
| `GAME_ID` | `game_demo_1v1` |
| `REGION` | `ap-southeast` |
| `CLIENT_HOST` | `127.0.0.1` |
| `CLIENT_PORT` | `7777` |
| `CONTROL_LISTEN_ADDR` | `:9000` |
| `CONTROL_URL` | `http://mock-game-server:9000` |
| `MAX_ROOMS` | `50` |
| `MATCHMAKING_REGISTER_URL` | `http://admin-api:8082` |
| `MM_REGISTRATION_KEY` | rỗng |
| `REGISTER_RETRY_MAX` | `30` |
| `DEREGISTER_ON_SHUTDOWN` | `true` |
| `MOCK_GS_CLIENT_LISTEN_ADDR` | `:7777` |
| `MOCK_GS_FORCE_HEALTH_STATUS` | rỗng |
| `GAME_SERVER_SECRET` | bắt buộc |

## Tự đăng ký

Nếu `MATCHMAKING_REGISTER_URL` và `MM_REGISTRATION_KEY` đều khác rỗng, gọi một lần khi khởi động:

```text
POST {MATCHMAKING_REGISTER_URL}/api/internal/servers/register
Authorization: Bearer $MM_REGISTRATION_KEY
```

Body: `server_id`, `game_id`, `region`, `client_host`, `client_port`, `control_url`, `max_rooms`.

- `201` hoặc `200`: log `server_id` và `status`.
- `422 SERVER_HEALTHCHECK_FAILED` hoặc lỗi mạng: thử lại mỗi 2 giây, tối đa `REGISTER_RETRY_MAX` lần. Hết lượt thì log lỗi và vẫn phục vụ HTTP.
- `401`, `403`, `409`: log lỗi, không thử lại.
- Một trong hai biến rỗng: không tự đăng ký.

Không gửi heartbeat hoặc gia hạn định kỳ.

Mở cổng control trước khi đăng ký, để kiểm tra ngược health từ `admin-api` tới được.

## Control API, cổng 9000

Mọi request phải có `X-Game-Server-Secret` đúng. Sai hoặc thiếu → `401`. So sánh bằng `crypto/subtle.ConstantTimeCompare`.

`GET /internal/health` trả `200`:

```json
{
  "server_id": "mock-gs-01",
  "game_id": "game_demo_1v1",
  "status": "ready",
  "current_rooms": 1,
  "max_rooms": 50,
  "cpu_percent": 0.5
}
```

Nếu `MOCK_GS_FORCE_HEALTH_STATUS` được đặt, `status` lấy giá trị đó.

`POST /internal/rooms/allocate`:

- `current_rooms >= max_rooms` → `409 {"accepted": false, "reason": "server_full"}`.
- Ngược lại tạo phòng trong RAM.
- Lưu mỗi `join_token` của người thật với `expires_at = now + token_ttl_seconds` và `used=false`. Bỏ qua bot.
- Gọi lại cùng `match_id` trả kết quả như lần đầu.
- Thành công: `200 {"accepted": true, "client_host": CLIENT_HOST, "client_port": CLIENT_PORT}`.

## Client API giả lập, cổng 7777

`POST /join`, body `{"join_token":"...","user_id":"u_101"}`. `user_id` tùy chọn.

| Tình huống | Kết quả |
|---|---|
| Token tồn tại, chưa hết hạn, chưa dùng, `user_id` khớp nếu được gửi | Đánh dấu đã dùng, `200 {"ok":true,"match_id","user_id","team","server_id"}` |
| Không tồn tại | `404 {"ok":false,"error":"TOKEN_NOT_FOUND"}` |
| Hết hạn | `410 {"ok":false,"error":"TOKEN_EXPIRED"}` |
| Đã dùng | `409 {"ok":false,"error":"TOKEN_ALREADY_USED"}` |
| `user_id` không khớp | `403 {"ok":false,"error":"USER_MISMATCH"}` |

`GET /rooms`: danh sách phòng và trạng thái token. Chỉ hiện 6 ký tự đầu của token.

`POST /debug/rooms/{match_id}/close`: đóng phòng và giảm `current_rooms`.

Mỗi 10 giây: xóa token hết hạn; đóng phòng không còn ai vào sau `token_ttl_seconds + 30` giây.

## Tắt êm

Nhận `SIGTERM` hoặc `SIGINT`:

- Nếu `DEREGISTER_ON_SHUTDOWN=true` và đã tự đăng ký thành công, gọi `POST {MATCHMAKING_REGISTER_URL}/api/internal/servers/deregister` với `{"server_id": ...}` và cùng Registration Key, timeout 3 giây.
- Dừng HTTP server trong tối đa 5 giây.
- Thoát với mã 0.

## Điều kiện hoàn thành

- [x] Tự đăng ký đúng quy tắc thử lại và không có heartbeat.
- [x] Health và allocate yêu cầu secret.
- [x] Allocate idempotent theo `match_id`.
- [x] `/join` trả đủ các mã lỗi token.
- [x] Log và `/rooms` không in token đầy đủ.
- [x] Tắt êm gọi deregister khi được cấu hình.
- [x] `go build ./...` thành công.

## Kiểm tra

```sh
go build ./...
```
