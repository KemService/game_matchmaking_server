# Solo Match và vào phòng

[← Phát triển Game Client](../game-client.md)

1. Mở [kết nối WebSocket](connection.md).
2. Gửi `find_solo_match` và nhận `queued` khi ticket vào hàng đợi.
3. Khi nhận `match_found`, dùng địa chỉ máy chủ và `join_token` để vào phòng. Trong khi chờ, dùng `cancel_solo_match` nếu người chơi hủy tìm.

## Message từ client

### `find_solo_match`

Yêu cầu tìm trận.

Khi `AUTH_MODE=disabled`, client gửi `user_data`:

```json
{
  "type": "find_solo_match",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast",
  "user_data": { "mmr": 1200, "rank": "gold" }
}
```

Khi `AUTH_MODE=enabled`, `find_solo_match` đầu tiên của kết nối gửi `token`:

```json
{
  "type": "find_solo_match",
  "token": "<user_access_token>",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast"
}
```

Các lần `find_solo_match` sau trên cùng kết nối không cần gửi lại `token`.

| Trường | Kiểu | Bắt buộc | Ghi chú |
|---|---|---|---|
| `type` | string | Có | `"find_solo_match"` |
| `game_id` | string | Có | `game_id` của game đã tạo trên trang Admin. Server tự sinh ID này khi tạo game |
| `mode` | string | Có | `mode_id` trong cấu hình mode của game |
| `region` | string | Không | Bỏ trống thì dùng `DEFAULT_REGION`, mặc định `ap-southeast`. Định dạng `^[a-z0-9][a-z0-9-]{0,63}$` |
| `token` | string | Khi `AUTH_MODE=enabled` và kết nối chưa xác thực | Access token của người chơi. Sau khi kết nối đã xác thực, `token` gửi thêm bị bỏ qua |
| `user_data` | object | Khi `AUTH_MODE=disabled` | JSON object chứa dữ liệu tìm trận, có thể gồm `mmr`. Khi `AUTH_MODE=enabled`, trường này bị bỏ qua và `user_data` lấy từ `user_service` |

Các trường khác, ví dụ `user_id` hoặc `mmr` đặt ở cấp ngoài cùng, bị bỏ qua.

Nếu thành công, server trả `queued`.

### `cancel_solo_match`

Hủy ticket đang chờ:

```json
{
  "type": "cancel_solo_match",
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

`max_wait_sec` là giới hạn chờ tại lúc vào hàng đợi, tính bằng giây. Giá trị 0 cho phép chờ không giới hạn. Admin có thể đổi giới hạn cho cả ticket đang chờ. Client dựa vào kết quả hoặc lỗi từ server để kết thúc lượt tìm. `queued_at` là Unix seconds.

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
  "join_token": "<join_token>",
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
| `join_token` | Token vào phòng của người nhận, gồm 43 ký tự base64url |
| `expires_at` | Thời điểm `join_token` hết hạn, dạng Unix seconds. Là `null` khi phản hồi Accept không cung cấp `token_ttl_seconds` |
| `players` | Danh sách người chơi và bot trong lobby. Danh sách này không chứa `join_token` của người khác |

Sau khi gửi `match_found`, Matchmaking Server giữ WebSocket đang hoạt động mở trong cả Solo Match và Custom Match. Client quyết định giữ mở hay chủ động đóng khi chuyển sang Game Logic Server.

### Vào phòng

Client kết nối tới `server_host` và `server_port` bằng giao thức của game, rồi gửi `join_token`. Game Logic Server dùng token để tra phòng của người chơi. Xem [luồng nhận lobby và vào phòng](../game-logic-server/accept-and-join.md).

Tiến trình bot do bạn phát triển có thể mở WebSocket Matchmaking, gửi `find_solo_match` và nhận `match_found` với `join_token` riêng theo cùng contract Game Client. Matchmaking tính phiên đó vào suất người chơi (`is_bot: false`). Khi bật xác thực, tiến trình bot cần access token hợp lệ theo quy tắc của game.

Giao thức giữa Game Client và Game Logic Server sau khi nhận `match_found` do từng game quyết định. Dùng [kịch bản kiểm tra tích hợp](../game-logic-server/accept-and-join.md#kiểm-tra-luồng-tích-hợp) để kiểm tra cả hai phía.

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

Khi từ chối `find_solo_match`, server gửi một frame JSON `type: "error"` với `code` và `message` khác rỗng. Client xử lý theo `code` và có thể hiển thị `message`. Trước khi vào hàng chờ, `ticket_id` là null. `ticket_id` có giá trị khi lỗi liên quan tới một ticket đã vào hàng đợi, ví dụ `QUEUE_TIMEOUT`, `NO_SERVER_AVAILABLE`, `GAME_DISABLED` hoặc `INVALID_MODE`. Nếu một Game Logic Server từ chối nhưng Director đang thử server khác, ticket vẫn đang chờ.

## Mã lỗi WebSocket

| `code` | Khi nào xảy ra | Ticket |
|---|---|---|
| `INVALID_PAYLOAD` | JSON sai, thiếu trường bắt buộc, sai kiểu, `region` sai định dạng hoặc `type` không được hỗ trợ. Khi `AUTH_MODE=enabled`, kết nối chưa xác thực và `find_solo_match` thiếu `token`. Khi `AUTH_MODE=disabled`, thiếu `user_data` hoặc `user_data` không phải JSON object | Không tạo ticket |
| `INVALID_TOKEN` | `user_service` báo token không hợp lệ. Server đóng kết nối với close code `1008` | Không tạo ticket |
| `USER_BANNED` | `user_service` báo tài khoản bị ban. Server đóng kết nối với close code `1008` | Không tạo ticket |
| `ALREADY_IN_QUEUE` | Kết nối đã có ticket, hoặc cùng `game_id` và `user_id` đã có ticket ở kết nối khác | Không tạo ticket mới |
| `GAME_NOT_FOUND` | `game_id` không tồn tại | Không tạo ticket |
| `GAME_DISABLED` | Game đang `disabled` lúc tìm trận, hoặc game bị tắt hay bị xóa khi ticket đang chờ | Hủy ticket nếu đang chờ |
| `INVALID_MODE` | `mode` không tồn tại hoặc đang tắt. Cũng xảy ra khi mode bị tắt lúc ticket đang chờ | Không tạo ticket, hoặc hủy ticket đang chờ |
| `RATE_LIMITED` | Vượt `RATE_LIMIT_IP_PER_MIN` theo IP hoặc `RATE_LIMIT_USER_PER_MIN` theo `user_id` | Không tạo ticket |
| `NO_SERVER_AVAILABLE` | Lobby đã được ghép nhưng không cấp được phòng trên Game Logic Server sau `NO_SERVER_REQUEUE_GRACE_SEC` | Hủy ticket |
| `QUEUE_TIMEOUT` | Ticket chờ quá `max_wait_sec` của mode | Hủy ticket |
| `TICKET_NOT_FOUND` | `cancel_solo_match` khi không có ticket đang chờ hoặc `ticket_id` không khớp | Không thay đổi |
| `INTERNAL_ERROR` | Lỗi từ `user_service`, `om-core`, Redis hoặc thành phần nội bộ | Nếu ticket đã được tạo thì ticket được dọn |

Khi `find_solo_match` nhận lỗi, kết nối vẫn mở, trừ `INVALID_TOKEN` và `USER_BANNED`.
