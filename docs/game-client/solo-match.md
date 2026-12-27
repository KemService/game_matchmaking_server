# Solo Match và vào phòng

[← Phát triển Game Client](../game-client.md)

1. Mở [kết nối WebSocket](connection.md).
2. Gửi `FIND_SOLO_MATCH` và nhận `queued` khi ticket vào hàng đợi.
3. Khi nhận `match_found`, dùng địa chỉ máy chủ và `join_token` để vào phòng. Trong khi chờ, dùng `CANCEL_SOLO_MATCH` nếu người chơi hủy tìm.

## Lệnh từ client

Frame, opcode và envelope theo [giao thức `mm.v1`](protocol.md). Ví dụ dưới đây là payload JSON của frame.

### `FIND_SOLO_MATCH` (`0x40`)

Yêu cầu tìm trận.

Khi `AUTH_MODE=disabled`, client gửi `user_data`:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "region": "ap-southeast",
    "user_data": { "mmr": 1200, "rank": "gold" }
  }
}
```

Khi `AUTH_MODE=enabled`, `FIND_SOLO_MATCH` đầu tiên của kết nối gửi `token`:

```json
{
  "request_id": 1,
  "data": {
    "token": "<user_access_token>",
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "region": "ap-southeast"
  }
}
```

Các lần `FIND_SOLO_MATCH` sau trên cùng kết nối không cần gửi lại `token`.

| Trường trong `data` | Kiểu | Bắt buộc | Ghi chú |
|---|---|---|---|
| `game_id` | string | Có | `game_id` của game đã tạo trên trang Admin. Server tự sinh ID này khi tạo game |
| `mode` | string | Có | `mode_id` trong cấu hình mode của game |
| `region` | string | Không | Bỏ trống thì dùng `DEFAULT_REGION`, mặc định `ap-southeast`. Định dạng `^[a-z0-9][a-z0-9-]{0,63}$` |
| `token` | string | Khi `AUTH_MODE=enabled` và kết nối chưa xác thực | Access token của người chơi. Sau khi kết nối đã xác thực, gửi `token` để [đổi access token](protocol.md#đổi-access-token) |
| `user_data` | object | Khi `AUTH_MODE=disabled` | JSON object chứa dữ liệu tìm trận, có thể gồm `mmr`. Khi `AUTH_MODE=enabled`, trường này bị bỏ qua và `user_data` lấy từ `user_service` |

Trường khác trong `data`, ví dụ `user_id` hoặc `mmr`, bị từ chối với `INVALID_REQUEST`.

Nếu thành công, server gửi sự kiện `queued` và response `success: true`.

### `CANCEL_SOLO_MATCH` (`0x41`)

Hủy ticket đang chờ:

```json
{
  "request_id": 2,
  "data": { "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW" }
}
```

`ticket_id` là tùy chọn. Nếu có, giá trị phải trùng ticket của kết nối này.

- Ticket đang chờ: server gửi sự kiện `canceled` với `reason` là `"client_cancel"`.
- Không có ticket đang chờ, `ticket_id` không khớp, hoặc ticket đã nhận `match_found`: response lỗi `TICKET_NOT_FOUND`.

## Sự kiện từ server

Ví dụ dưới đây là phần `data` của sự kiện.

### `queued`

Ticket đã vào hàng đợi:

```json
{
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
| `team` | Đội của người nhận sự kiện, đánh số từ 1 |
| `join_token` | Token vào phòng của người nhận, gồm 43 ký tự base64url |
| `expires_at` | Thời điểm `join_token` hết hạn, dạng Unix seconds. Là `null` khi phản hồi Accept không cung cấp `token_ttl_seconds` |
| `players` | Danh sách người chơi và bot trong lobby. Danh sách này không chứa `join_token` của người khác |

Sau khi gửi `match_found`, Matchmaking Server giữ WebSocket đang hoạt động mở trong cả Solo Match và Custom Match. Client quyết định giữ mở hay chủ động đóng khi chuyển sang Game Logic Server.

### Vào phòng

Client kết nối tới `server_host` và `server_port` bằng giao thức của game, rồi gửi `join_token`. Game Logic Server dùng token để tra phòng của người chơi. Xem [luồng nhận lobby và vào phòng](../game-logic-server/accept-and-join.md).

Tiến trình bot do bạn phát triển có thể mở WebSocket Matchmaking, gửi `FIND_SOLO_MATCH` và nhận `match_found` với `join_token` riêng theo cùng contract Game Client. Matchmaking tính phiên đó vào suất người chơi (`is_bot: false`). Khi bật xác thực, tiến trình bot cần access token hợp lệ theo quy tắc của game.

Giao thức giữa Game Client và Game Logic Server sau khi nhận `match_found` do từng game quyết định. Dùng [kịch bản kiểm tra tích hợp](../game-logic-server/accept-and-join.md#kiểm-tra-luồng-tích-hợp) để kiểm tra cả hai phía.

### `canceled`

```json
{
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "reason": "client_cancel"
}
```

### `match_failed`

Ticket đang chờ kết thúc vì lỗi:

```json
{
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "error_code": "QUEUE_TIMEOUT",
  "error_message": "<message>"
}
```

Lệnh bị từ chối trả lỗi trong [response](protocol.md#response-0x06). `match_failed` dành cho lỗi xảy ra sau khi ticket đã vào hàng đợi, ví dụ `QUEUE_TIMEOUT`, `NO_SERVER_AVAILABLE`, `GAME_DISABLED` hoặc `INVALID_MODE`. Nếu một Game Logic Server từ chối nhưng Director đang thử server khác, ticket vẫn đang chờ. Client xử lý theo `error_code` và có thể hiển thị `error_message`.

## Mã lỗi WebSocket

| `error_code` | Khi nào xảy ra | Ticket |
|---|---|---|
| `INVALID_REQUEST` | JSON sai, thiếu trường bắt buộc, sai kiểu, trường lạ trong `data` hoặc `region` sai định dạng. Khi `AUTH_MODE=enabled`, kết nối chưa xác thực và `FIND_SOLO_MATCH` thiếu `token`. Khi `AUTH_MODE=disabled`, thiếu `user_data` hoặc `user_data` không phải JSON object | Không tạo ticket |
| `INVALID_TOKEN` | `user_service` báo token không hợp lệ. Nếu kết nối chưa xác thực, server đóng kết nối với close code `1008`; nếu đã xác thực, kết nối được giữ | Không tạo ticket |
| `USER_BANNED` | `user_service` báo tài khoản bị ban. Server đóng kết nối với close code `1008` | Không tạo ticket |
| `ALREADY_IN_QUEUE` | Kết nối đã có ticket, hoặc cùng `game_id` và `user_id` đã có ticket ở kết nối khác | Không tạo ticket mới |
| `GAME_NOT_FOUND` | `game_id` không tồn tại | Không tạo ticket |
| `GAME_DISABLED` | Game đang `disabled` lúc tìm trận, hoặc game bị tắt hay bị xóa khi ticket đang chờ | Hủy ticket nếu đang chờ |
| `INVALID_MODE` | `mode` không tồn tại hoặc đang tắt. Cũng xảy ra khi mode bị tắt lúc ticket đang chờ | Không tạo ticket, hoặc hủy ticket đang chờ |
| `RATE_LIMITED` | Vượt `RATE_LIMIT_IP_PER_MIN` theo IP hoặc `RATE_LIMIT_USER_PER_MIN` theo `user_id` | Không tạo ticket |
| `NO_SERVER_AVAILABLE` | Lobby đã được ghép nhưng không cấp được phòng trên Game Logic Server sau `NO_SERVER_REQUEUE_GRACE_SEC` | Hủy ticket |
| `QUEUE_TIMEOUT` | Ticket chờ quá `max_wait_sec` của mode | Hủy ticket |
| `TICKET_NOT_FOUND` | `CANCEL_SOLO_MATCH` khi không có ticket đang chờ hoặc `ticket_id` không khớp | Không thay đổi |
| `INTERNAL_ERROR` | Lỗi từ `user_service`, `om-core`, Redis hoặc thành phần nội bộ | Nếu ticket đã được tạo thì ticket được dọn |

Khi `FIND_SOLO_MATCH` nhận lỗi, kết nối vẫn mở, trừ `USER_BANNED` và `INVALID_TOKEN` khi kết nối chưa xác thực.
