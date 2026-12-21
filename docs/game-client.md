# Tích hợp Game Client

Game Client dùng WebSocket để yêu cầu tìm trận, hủy tìm trận và nhận kết quả. Khi tìm được trận, client nhận địa chỉ của Game Logic Server cùng `join_token`, rồi kết nối tới Game Logic Server bằng giao thức riêng của game.

## Kết nối

- URL khi chạy local: `ws://127.0.0.1:8080/ws/matchmaking`.
- Khi triển khai sau TLS: `wss://<host>/ws/matchmaking`.
- Cổng lấy từ `FRONTEND_PORT`, mặc định `8080`.
- Chỉ dùng text frame. Mỗi frame là một JSON object có trường `type`.
- Mỗi kết nối có tối đa một ticket đang hoạt động.
- Tên trường JSON dùng `snake_case`.

Giới hạn của kết nối:

| Tình huống | Hành vi |
|---|---|
| Frame lớn hơn `WS_MAX_MESSAGE_BYTES`, mặc định 4096 byte | Server đóng kết nối với close code `1009` |
| Kết nối chưa có ticket và không gửi message hợp lệ trong `WS_IDLE_TIMEOUT_SEC`, mặc định 30 giây | Server đóng kết nối với close code `1008` |
| `AUTH_MODE=enabled` và kết nối chưa xác thực trong `WS_IDLE_TIMEOUT_SEC` giây kể từ lúc kết nối | Server đóng kết nối với close code `1008`. Trong thời gian này, `ping` và `cancel_match` vẫn được xử lý nhưng không đặt lại idle timeout |
| `WS_ALLOWED_ORIGINS` khác `*` | Server kiểm tra header `Origin` khi handshake |
| `frontend` tắt êm | Server đóng kết nối với close code `1012` và hủy các ticket đang chờ |

Server gửi WebSocket ping ở tầng giao thức mỗi 20 giây. Thư viện WebSocket của client thường tự trả pong. Ngoài ra client có thể gửi message JSON `ping`.

Khi `AUTH_MODE=disabled`, kết nối được chấp nhận mà không cần xác thực. Server sinh `user_id` dạng `anon_` + ULID cho mỗi kết nối.

## Message từ client

### `find_match`

Yêu cầu tìm trận.

Khi `AUTH_MODE=disabled`, client gửi `user_data`:

```json
{
  "type": "find_match",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast",
  "user_data": { "mmr": 1200, "rank": "gold" }
}
```

Khi `AUTH_MODE=enabled`, `find_match` đầu tiên của kết nối gửi `token`:

```json
{
  "type": "find_match",
  "token": "<user_access_token>",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast"
}
```

Các lần `find_match` sau trên cùng kết nối không cần gửi lại `token`.

| Trường | Kiểu | Bắt buộc | Ghi chú |
|---|---|---|---|
| `type` | string | Có | `"find_match"` |
| `game_id` | string | Có | `game_id` của game đã tạo trên trang Admin. Server tự sinh ID này khi tạo game |
| `mode` | string | Có | `mode_id` trong cấu hình mode của game |
| `region` | string | Không | Bỏ trống thì dùng `DEFAULT_REGION`, mặc định `ap-southeast`. Định dạng `^[a-z0-9][a-z0-9-]{0,63}$` |
| `token` | string | Khi `AUTH_MODE=enabled` và kết nối chưa xác thực | Access token của người chơi. Sau khi kết nối đã xác thực, `token` gửi thêm bị bỏ qua |
| `user_data` | object | Khi `AUTH_MODE=disabled` | JSON object chứa dữ liệu tìm trận, có thể gồm `mmr`. Khi `AUTH_MODE=enabled`, trường này bị bỏ qua và `user_data` lấy từ `user_service` |

Các trường khác, ví dụ `user_id` hoặc `mmr` đặt ở cấp ngoài cùng, bị bỏ qua.

Nếu thành công, server trả `queued`.

### `cancel_match`

Hủy ticket đang chờ:

```json
{
  "type": "cancel_match",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW"
}
```

`ticket_id` là tùy chọn. Nếu có, giá trị phải trùng ticket của kết nối này.

- Ticket đang chờ: server trả `canceled` với `reason` là `"client_cancel"`.
- Không có ticket đang chờ, `ticket_id` không khớp, hoặc ticket đã nhận `match_found`: server trả lỗi `TICKET_NOT_FOUND`.

### `ping`

```json
{ "type": "ping" }
```

Server trả `pong`.

## Message từ server

### `queued`

Ticket đã vào hàng đợi:

```json
{
  "type": "queued",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast",
  "max_wait_sec": 60,
  "queued_at": 1797825600
}
```

`max_wait_sec` là thời gian chờ tối đa của mode. `queued_at` là Unix seconds.

### `match_found`

Đã tìm được trận và Game Logic Server đã nhận lobby:

```json
{
  "type": "match_found",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "match_id": "m_01JFG8W0ABCDEF0123456789AB",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast",
  "server_id": "gs-sg-01",
  "server_host": "127.0.0.1",
  "server_port": 7777,
  "team": 1,
  "join_token": "<single_use_token>",
  "expires_at": 1797825660,
  "players": [
    { "user_id": "u_101", "team": 1, "is_bot": false },
    { "user_id": "u_204", "team": 2, "is_bot": false }
  ]
}
```

| Trường | Ý nghĩa |
|---|---|
| `match_id` | Định danh trận, dạng `m_` + ULID |
| `server_id` | Game Logic Server đã nhận lobby |
| `server_host`, `server_port` | Địa chỉ client dùng để kết nối tới Game Logic Server. Giá trị lấy từ `client_host` và `client_port` mà Game Logic Server trả về khi nhận lobby |
| `team` | Đội của người nhận message, đánh số từ 1 |
| `join_token` | Token dùng một lần của người nhận, gồm 43 ký tự base64url |
| `expires_at` | Thời điểm `join_token` hết hạn, dạng Unix seconds. Là `null` khi Game Logic Server không giới hạn thời hạn của token |
| `players` | Danh sách người chơi và bot trong lobby. Danh sách này không chứa `join_token` của người khác |

Sau khi gửi `match_found`, server giữ kết nối WebSocket mở. Client tự đóng kết nối khi chuyển sang Game Logic Server.

### Vào phòng

Client kết nối tới `server_host` và `server_port` bằng giao thức của game, rồi gửi `join_token`. Game Logic Server kiểm tra token trong bộ nhớ của nó: token tồn tại, chưa hết hạn, chưa được dùng, và khớp `user_id` nếu giao thức của game có gửi `user_id`. Token hợp lệ thì người chơi được vào phòng và token được đánh dấu đã dùng.

Giao thức giữa Game Client và Game Logic Server sau khi nhận `match_found` do từng game quyết định.

### `canceled`

```json
{
  "type": "canceled",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "reason": "client_cancel"
}
```

### `pong`

```json
{ "type": "pong", "server_time": 1797825600 }
```

`server_time` là Unix seconds.

### `error`

```json
{
  "type": "error",
  "code": "ALREADY_IN_QUEUE",
  "message": "user already has an active ticket for this game",
  "ticket_id": null
}
```

Client xử lý lỗi dựa vào `code`. `message` dành cho người đọc và log. `ticket_id` có giá trị khi lỗi liên quan tới một ticket đã vào hàng đợi, gồm `QUEUE_TIMEOUT`, `NO_SERVER_AVAILABLE`, `GAME_DISABLED` và `TICKET_NOT_FOUND`.

## Mã lỗi WebSocket

| `code` | Khi nào xảy ra | Ticket |
|---|---|---|
| `INVALID_PAYLOAD` | JSON sai, thiếu trường bắt buộc, sai kiểu, `region` sai định dạng hoặc `type` không được hỗ trợ. Khi `AUTH_MODE=enabled`, kết nối chưa xác thực và `find_match` thiếu `token`. Khi `AUTH_MODE=disabled`, thiếu `user_data` hoặc `user_data` không phải JSON object | Không tạo ticket |
| `INVALID_TOKEN` | `user_service` báo token không hợp lệ. Server đóng kết nối với close code `1008` | Không tạo ticket |
| `USER_BANNED` | `user_service` báo tài khoản bị ban. Server đóng kết nối với close code `1008` | Không tạo ticket |
| `ALREADY_IN_QUEUE` | Kết nối đã có ticket, hoặc cùng `game_id` và `user_id` đã có ticket ở kết nối khác | Không tạo ticket mới |
| `GAME_NOT_FOUND` | `game_id` không tồn tại | Không tạo ticket |
| `GAME_DISABLED` | Game đang `disabled` lúc tìm trận, hoặc game bị tắt hay bị xóa khi ticket đang chờ | Hủy ticket nếu đang chờ |
| `INVALID_MODE` | `mode` không tồn tại hoặc đang tắt. Cũng xảy ra khi mode bị tắt lúc ticket đang chờ | Không tạo ticket, hoặc hủy ticket đang chờ |
| `RATE_LIMITED` | Vượt `RATE_LIMIT_IP_PER_MIN` theo IP hoặc `RATE_LIMIT_USER_PER_MIN` theo `user_id` | Không tạo ticket |
| `NO_SERVER_AVAILABLE` | Lobby đã được ghép nhưng không cấp được phòng trên Game Logic Server sau `NO_SERVER_REQUEUE_GRACE_SEC` | Hủy ticket |
| `QUEUE_TIMEOUT` | Ticket chờ quá `max_wait_sec` của mode | Hủy ticket |
| `TICKET_NOT_FOUND` | `cancel_match` khi không có ticket đang chờ hoặc `ticket_id` không khớp | Không thay đổi |
| `INTERNAL_ERROR` | Lỗi từ `user_service`, `om-core`, Redis hoặc thành phần nội bộ | Nếu ticket đã được tạo thì ticket được dọn |

Khi `find_match` nhận lỗi, kết nối vẫn mở, trừ `INVALID_TOKEN` và `USER_BANNED`.

## Đóng kết nối

Nếu client đóng kết nối hoặc mất mạng khi ticket còn đang chờ, `frontend` hủy ticket đó và giải phóng chỗ trong hàng đợi của người chơi.

Mỗi cặp `(game_id, user_id)` chỉ có một ticket đang hoạt động.

## Tích hợp `user_service`

`user_service` là hệ thống tài khoản bên ngoài repo này. `frontend` chỉ gọi `user_service` khi `AUTH_MODE=enabled`. Mỗi lần `find_match`, `frontend` gọi một lần để xác thực người chơi và lấy `user_data`.

Request gửi `access_token` lấy từ `token` của client và `game_code` của game. `game_code` được cấu hình trên trang Admin cho từng game.

Mỗi lời gọi tới `user_service` gửi `GAME_SERVER_SECRET` trong header `X-Game-Server-Secret`. Với gRPC, header này nằm trong metadata và tên key là `x-game-server-secret`. Khi `AUTH_MODE=enabled`, `frontend` yêu cầu `GAME_SERVER_SECRET` phải được đặt.

`USER_SERVICE_PROTOCOL` chọn giao thức: `grpc` hoặc `http`. Timeout của lời gọi là `USER_SERVICE_TIMEOUT_MS`, mặc định 2000 ms.

### gRPC

Đặt `USER_SERVICE_PROTOCOL=grpc` và `USER_SERVICE_ADDR`, ví dụ `user-service:9090`. `USER_SERVICE_TLS=false` dùng kết nối không TLS trong mạng nội bộ; `true` dùng TLS.

Định nghĩa nằm trong [`proto/user_auth.proto`](../proto/user_auth.proto), package `kem.user.v1`:

```protobuf
service UserAuthService {
  rpc VerifyPlayer(VerifyPlayerRequest) returns (VerifyPlayerResponse);
}

message VerifyPlayerRequest {
  string access_token = 1;
  string game_code = 2;
}

message VerifyPlayerResponse {
  bool valid = 1;
  string user_id = 2;
  bool is_banned = 3;
  string user_data = 4;
}
```

`user_data` là chuỗi chứa JSON object, ví dụ `{"mmr": 1200, "rank": "gold"}`.

### HTTP

Đặt `USER_SERVICE_PROTOCOL=http` và `USER_SERVICE_URL`, là URL gốc của `user_service`, ví dụ `http://user-service:8080`.

```http
POST <USER_SERVICE_URL>/internal/users/authenticate
X-Game-Server-Secret: <GAME_SERVER_SECRET>
Content-Type: application/json

{ "access_token": "<user_access_token>", "game_code": "demo_duel" }
```

Response `200`:

```json
{
  "valid": true,
  "user_id": "u_101",
  "is_banned": false,
  "user_data": { "mmr": 1200, "rank": "gold" }
}
```

Với HTTP, `user_data` là JSON object. `frontend` không đi theo redirect và giới hạn body phản hồi ở 64 KiB.

### Cách `frontend` xử lý kết quả

| Kết quả từ `user_service` | Phản hồi cho Game Client |
|---|---|
| `valid=false` | `INVALID_TOKEN`, đóng kết nối với close code `1008` |
| `valid=true` và `is_banned=true` | `USER_BANNED`, đóng kết nối với close code `1008` |
| `valid=true` nhưng `user_id` rỗng | `INTERNAL_ERROR`, giữ kết nối |
| gRPC status `Unauthenticated`, hoặc HTTP `401` | `INVALID_TOKEN`, đóng kết nối với close code `1008` |
| gRPC status lỗi khác, HTTP khác `200`, phản hồi không hợp lệ, lỗi kết nối hoặc quá thời gian chờ | `INTERNAL_ERROR`, giữ kết nối |
| `user_data` thiếu `mmr`, không phải JSON object, hoặc `mmr` không phải số hữu hạn | MMR dùng để ghép trận bằng 0 |

Khi xác thực thành công, `user_id` và `user_data` lấy từ `user_service`. Dữ liệu danh tính do client gửi lên không được dùng.

MMF đọc `mmr` từ `user_data` để ghép những người chơi có MMR gần nhau. Khoảng MMR được chấp nhận tăng dần theo thời gian chờ, theo cấu hình mode trên trang Admin.
