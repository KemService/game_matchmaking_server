# Giao thức `mm.v1`

[← Phát triển Game Client](../game-client.md)

Tài liệu tham chiếu dây cho Game Client. `mm.v1` dùng chung quy ước với `relay.v1` của Game Relay Server: cùng cấu trúc frame, cùng envelope lệnh và response, cùng opcode Response và Ping/Pong. Client có thể dùng một lớp WebSocket cho cả hai; chỉ khác subprotocol, đường dẫn và bảng opcode. Matchmaking chỉ hỗ trợ WebSocket.

## Frame

Mỗi WebSocket message là một frame **nhị phân**:

```text
offset  size  field
0       1     opcode (u8)
1       2     peer_id (u16, big-endian) — luôn là 0
3       ...   payload
```

## Lệnh từ client

Payload là JSON UTF-8:

```json
{ "request_id": 1, "data": { "game_id": "<game_id>" } }
```

- `request_id` là số nguyên `u32` khác 0. Dùng giá trị mới cho mỗi lệnh.
- `data` là JSON object, bắt buộc, có thể rỗng.
- Trường lạ ở ngoài `data` bị bỏ qua. Trường lạ trong `data` bị từ chối với `INVALID_REQUEST`. Khóa `request_id` hoặc `data` trùng bị từ chối.
- JSON lồng quá 16 cấp bị từ chối.

| Opcode | Lệnh | Trường trong `data` |
|---|---|---|
| `0x40` | `FIND_SOLO_MATCH` | `game_id`, `mode`, `region`, `token`, `user_data` |
| `0x41` | `CANCEL_SOLO_MATCH` | `ticket_id` |
| `0x42` | `CREATE_TEAM_MATCH` | `game_id`, `mode`, `region`, `token`, `user_data` |
| `0x43` | `JOIN_TEAM_MATCH` | `game_id`, `invite_code`, `token`, `user_data` |
| `0x44` | `LEAVE_TEAM_MATCH` | `game_id`, `token` |
| `0x45` | `FIND_TEAM_MATCH` | `game_id`, `token` |
| `0x46` | `CANCEL_TEAM_MATCH` | `game_id`, `token` |
| `0x47` | `TEAM_MATCH_READY` | `game_id`, `ready_id`, `ready`, `token` |
| `0x48` | `ROTATE_TEAM_MATCH_CODE` | `game_id`, `token` |
| `0x49` | `TEAM_MATCH_RETURN` | `game_id`, `token` |
| `0x4A` | `KICK_TEAM_MATCH_MEMBER` | `game_id`, `member_id`, `token` |
| `0x50` | `CREATE_CUSTOM_MATCH` | `game_id`, `mode`, `public`, `region`, `token`, `user_data` |
| `0x51` | `JOIN_CUSTOM_MATCH` | `game_id`, `custom_match_id` hoặc `invite_code`, `token`, `user_data` |
| `0x52` | `LIST_CUSTOM_MATCHES` | `game_id`, `page`, `page_size`, `token` |
| `0x53` | `LEAVE_CUSTOM_MATCH` | `game_id`, `custom_match_id`, `token` |
| `0x54` | `KICK_CUSTOM_MATCH_MEMBER` | `game_id`, `custom_match_id`, `member_id`, `token` |
| `0x55` | `ROTATE_CUSTOM_MATCH_CODE` | `game_id`, `custom_match_id`, `token` |
| `0x56` | `CHANGE_CUSTOM_MATCH_TEAM` | `game_id`, `custom_match_id`, `team`, `token` |
| `0x57` | `ADD_CUSTOM_MATCH_BOT` | `game_id`, `custom_match_id`, `team`, `token` |
| `0x58` | `REMOVE_CUSTOM_MATCH_BOT` | `game_id`, `custom_match_id`, `member_id`, `token` |
| `0x59` | `START_CUSTOM_MATCH` | `game_id`, `custom_match_id`, `token` |
| `0x5A` | `CUSTOM_MATCH_READY` | `game_id`, `custom_match_id`, `ready_id`, `ready`, `token` |
| `0x5B` | `CUSTOM_MATCH_RETURN` | `game_id`, `custom_match_id`, `token` |

`token` bắt buộc khi `AUTH_MODE=enabled` và kết nối chưa xác thực. Trên kết nối đã xác thực, `token` là tùy chọn và dùng để [đổi access token](#đổi-access-token).

## Đổi access token

Sau khi refresh với hệ thống tài khoản, gửi access token mới trong `token` của lệnh bất kỳ ở bảng trên (trừ `CANCEL_SOLO_MATCH`). Server không tự refresh và không nhận refresh token.

- Token mới được xác thực, thay token cũ của kết nối rồi lệnh mới chạy. Bước lấy `user_data` và cấp trận sau đó dùng token mới.
- Token phải thuộc cùng người chơi. Token của người khác, sai hoặc hết hạn trả `INVALID_TOKEN`; lệnh không chạy, kết nối và token cũ được giữ.
- Người chơi bị ban nhận `USER_BANNED` và kết nối bị đóng.
- Mỗi token mới tính vào giới hạn tần suất của người chơi.
- Trong phòng Custom Match, token dùng lúc cấp trận được lưu khi bạn gửi lệnh phòng làm thay đổi phòng, ví dụ `CUSTOM_MATCH_READY`. Refresh sau khi đã ready thì gửi lại `CUSTOM_MATCH_READY` kèm token mới.
- Trong Team Match, token mới đi kèm `TEAM_MATCH_READY`; ngoài lượt ready, dùng `TEAM_MATCH_RETURN` kèm token khi đội không đang tìm trận.

Refresh và gửi token mới trước khi token cũ hết hạn, ví dụ khi còn dưới 5 phút và trước khi bắt đầu hoặc ready.

## Response (`0x06`)

Mỗi lệnh nhận đúng một response:

```json
{
  "request_id": 1,
  "action": "FIND_SOLO_MATCH",
  "success": true,
  "error_code": null,
  "error_message": null,
  "data": null
}
```

- Khi thất bại, `success` là `false`, `data` là `null`, `error_code` và `error_message` có giá trị.
- `data` chỉ có nội dung với `LIST_CUSTOM_MATCHES`.
- `request_id` hoặc `action` là `null` khi server không đọc được.
- Ghép response với lệnh bằng `request_id`. Sự kiện do lệnh gây ra có thể đến trước hoặc sau response.

## Sự kiện từ server

Payload là `{ "data": { … } }`.

| Opcode | Sự kiện | `data` |
|---|---|---|
| `0x60` | `queued` | `ticket_id`, `game_id`, `mode`, `region`, `max_wait_sec`, `queued_at` |
| `0x61` | `canceled` | `ticket_id`, `reason` |
| `0x62` | `match_found` | [Chi tiết](solo-match.md#match_found) |
| `0x63` | `match_failed` | `ticket_id`, `error_code`, `error_message` |
| `0x68` | `team_match_updated` | [Team Match](team-match.md) |
| `0x69` | `team_match_invite` | `invite_code` |
| `0x6A` | `team_match_left` | `reason` (`expired` hoặc `not_returned`; không có khi tự rời) |
| `0x70` | `custom_match_updated` | [Custom Match](custom-match.md) |
| `0x71` | `custom_match_invite` | `custom_match_id`, `invite_code` |
| `0x72` | `custom_match_left` | `custom_match_id`, `reason` |
| `0x73` | `custom_match_start_failed` | `custom_match_id`, `error_code`, `error_message` |

## Ping

`PING` (`0x30`) mang đúng 8 byte nonce, không dùng JSON. Server trả `PONG` (`0x31`) với cùng 8 byte. Server cũng gửi WebSocket ping mỗi 15 giây.

## Lỗi giao thức

| `error_code` | Khi nào |
|---|---|
| `INVALID_FRAME` | Text frame, frame ngắn hơn 3 byte, opcode lạ, `peer_id` khác 0, `PING` sai độ dài |
| `INVALID_REQUEST` | JSON hoặc envelope sai, thiếu trường, sai kiểu, trường lạ trong `data` |
| `UNSUPPORTED_VERSION` | Handshake không đề nghị `mm.v1` (HTTP 400) |

Kết nối vẫn mở sau `INVALID_FRAME` và `INVALID_REQUEST`. Các mã lỗi nghiệp vụ nằm ở [bảng mã lỗi](solo-match.md#mã-lỗi-websocket).
