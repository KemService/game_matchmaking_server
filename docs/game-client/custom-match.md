# Custom Match

[← Phát triển Game Client](../game-client.md)

Phòng dùng cùng WebSocket với Solo Match, theo [giao thức `mm.v1`](protocol.md). Tên lệnh viết thường dưới đây ứng với lệnh viết hoa trong bảng opcode. Mỗi yêu cầu phòng gửi `game_id`. Khi `AUTH_MODE=enabled`, gửi `token` nếu kết nối chưa xác thực. Máy chủ xác thực tài khoản theo game khi tạo phòng, tham gia và lấy danh sách. Client dùng các mã thành viên từ sự kiện phòng để chọn mục tiêu thao tác.

Ví dụ tạo phòng công khai:

```json
{"request_id":1,"data":{"game_id":"<game_id>","mode":"duel","public":true}}
```

| Lệnh | Trường trong `data` ngoài `game_id` |
| --- | --- |
| `create_custom_match` | `mode`, `public` mặc định `false`, tùy chọn `region` |
| `list_custom_matches` | `page` mặc định 1, `page_size` mặc định 20, tối đa 100 |
| `join_custom_match` | Một trong hai trường `custom_match_id` hoặc `invite_code` |
| `leave_custom_match`, `rotate_custom_match_code`, `start_custom_match` | `custom_match_id` |
| `kick_custom_match_member`, `remove_custom_match_bot` | `custom_match_id`, `member_id` |
| `change_custom_match_team` | `custom_match_id`, `team` (bắt đầu từ 1) |
| `add_custom_match_bot` | `custom_match_id`, tùy chọn `team`. Máy chủ chọn đội ít thành viên nhất còn chỗ nếu bỏ qua |
| `custom_match_ready` | `custom_match_id`, `ready_id`, `ready` là boolean |

- Response của `list_custom_matches` có `data` gồm `game_id`, `items`, `page`, `page_size` và `total` cho các phòng công khai đang chờ. Phòng riêng cần mã mời. Mã cũ hết hiệu lực khi chủ phòng đổi mã.
- `custom_match_updated` chứa `custom_match_id`, `host_id`, `mode`, `region`, `public`, `state` và toàn bộ `members` với `member_id`, `team`, `is_bot` và `ready`. Thay thế danh sách đang hiển thị bằng danh sách này. Máy chủ gửi lại danh sách cho mọi người còn trong phòng sau mỗi thay đổi.
- `custom_match_invite` gửi riêng cho chủ phòng với `invite_code`. Người bị đá không thể vào lại từ danh sách nhưng có thể dùng mã còn hiệu lực. `custom_match_left` cho biết kết nối đã rời hoặc bị đá.
- Trạng thái `ready` có `ready_id` và `ready_deadline` (Unix mili giây). Mọi người chơi thật, kể cả chủ phòng, phải xác nhận. Hết hạn, từ chối hoặc mất thành viên đưa phòng về `waiting`. Chủ phòng có thể bắt đầu lại.
- Trạng thái `starting` đang cấp máy chủ. `match_found` của phòng có `custom_match_id` thay cho `ticket_id`. Mỗi người nhận `join_token` riêng. Khi cấp máy chủ thất bại, `custom_match_start_failed` báo `error_code` là `CUSTOM_MATCH_ALLOCATION_FAILED` và phòng quay về `waiting`. `CUSTOM_MATCH_ALLOCATION_UNKNOWN` kết thúc phòng vì chưa xác định được Game Logic Server đã nhận trận hay chưa.
- Một người chơi chỉ có một luồng chờ cho mỗi game. Các lỗi thường gặp gồm `ALREADY_WAITING`, `CUSTOM_MATCH_DISABLED`, `CUSTOM_MATCH_UNAVAILABLE`, `CUSTOM_MATCH_FULL`, `CUSTOM_MATCH_BUSY`, `CUSTOM_MATCH_HOST_REQUIRED`, `CUSTOM_MATCH_TEAM_UNAVAILABLE`, `CUSTOM_MATCH_BOTS_DISABLED`, `CUSTOM_MATCH_START_CONDITIONS_NOT_MET` và `CUSTOM_MATCH_READY_EXPIRED`.
