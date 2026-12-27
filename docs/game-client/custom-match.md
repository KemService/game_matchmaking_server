# Custom Match

[← Phát triển Game Client](../game-client.md)

Phòng dùng cùng WebSocket với Solo Match, theo [giao thức `mm.v1`](protocol.md). Tên lệnh viết thường dưới đây ứng với lệnh viết hoa trong bảng opcode. Mỗi yêu cầu phòng gửi `game_id`. Khi `AUTH_MODE=enabled`, gửi `token` nếu kết nối chưa xác thực; sau đó gửi `token` để [đổi access token](protocol.md#đổi-access-token). Máy chủ xác thực tài khoản theo game khi tạo phòng, tham gia và lấy danh sách. `custom_match_ready` chỉ xác thực khi mang token mới. Lúc bắt đầu trận, máy chủ xác thực lại mọi người chơi trong phòng; nếu một người không qua (bị ban, access token hết hạn, lỗi User Service) thì mọi người nhận `custom_match_start_failed` và phòng quay về `waiting`. Client dùng các mã thành viên từ sự kiện phòng để chọn mục tiêu thao tác.

Ví dụ tạo phòng công khai:

```json
{"request_id":1,"data":{"game_id":"<game_id>","mode":"duel","public":true}}
```

| Lệnh | Trường trong `data` ngoài `game_id` |
| --- | --- |
| `create_custom_match` | `mode`, `public` mặc định `false`, tùy chọn `region`, `user_data` |
| `list_custom_matches` | `page` mặc định 1, `page_size` mặc định 20, tối đa 100 |
| `join_custom_match` | Một trong hai trường `custom_match_id` hoặc `invite_code`, tùy chọn `user_data` |
| `leave_custom_match`, `rotate_custom_match_code`, `start_custom_match` | `custom_match_id` |
| `kick_custom_match_member`, `remove_custom_match_bot` | `custom_match_id`, `member_id` |
| `change_custom_match_team` | `custom_match_id`, `team` (bắt đầu từ 1) |
| `add_custom_match_bot` | `custom_match_id`, tùy chọn `team`. Máy chủ chọn đội ít thành viên nhất còn chỗ nếu bỏ qua |
| `custom_match_ready` | `custom_match_id`, `ready_id`, `ready` là boolean |
| `custom_match_return` | `custom_match_id`. Gửi khi quay lại màn hình phòng sau trận |

- `user_data` là JSON object, chỉ dùng khi `AUTH_MODE=disabled`: máy chủ gửi nó cho Game Logic Server trong Accept, không gửi cho người chơi khác. Khi bật xác thực trường này bị bỏ qua.
- Response của `list_custom_matches` có `data` gồm `game_id`, `items`, `page`, `page_size` và `total` cho các phòng công khai đang chờ. Phòng riêng cần mã mời. Mã cũ hết hiệu lực khi chủ phòng đổi mã.
- `custom_match_updated` chứa `custom_match_id`, `host_id`, `mode`, `region`, `public`, `state` và toàn bộ `members` với `member_id`, `team`, `is_bot` và `ready`. Thay thế danh sách đang hiển thị bằng danh sách này. Máy chủ gửi lại danh sách cho mọi người còn trong phòng sau mỗi thay đổi.
- `custom_match_invite` gửi riêng cho chủ phòng với `invite_code`. Người bị đá không thể vào lại từ danh sách nhưng có thể dùng mã còn hiệu lực. `custom_match_left` cho biết kết nối đã rời hoặc bị đá.
- `start_custom_match` luôn mở ready check, kể cả với cấu hình cũ tắt ready check.
- Trạng thái `ready` có `ready_id` và `ready_deadline` (Unix mili giây). Mọi người chơi thật, kể cả chủ phòng, phải xác nhận. Hết hạn, từ chối hoặc mất thành viên đưa phòng về `waiting`. Chủ phòng có thể bắt đầu lại.
- Trạng thái `starting` đang cấp máy chủ. `match_found` của phòng có `custom_match_id` thay cho `ticket_id`. Mỗi người nhận `join_token` riêng. Khi cấp máy chủ thất bại, `custom_match_start_failed` báo `error_code` là `CUSTOM_MATCH_ALLOCATION_FAILED` và phòng quay về `waiting`. `CUSTOM_MATCH_ALLOCATION_UNKNOWN` kết thúc phòng vì chưa xác định được Game Logic Server đã nhận trận hay chưa.
- Sau `match_found`, phòng được giữ ở trạng thái `in_match` cho tới khi [Game Server báo hết trận](../game-logic-server/match-end.md). Giữ WebSocket mở. Người thoát trận sớm quay về phòng có hai lựa chọn: `leave_custom_match` để chơi trận khác, hoặc gửi `custom_match_return` rồi chờ trận kết thúc (không cần gửi lại). Các lệnh khác trả `CUSTOM_MATCH_IN_PROGRESS`.
- Từ lúc vào trận, mọi người chơi thật có `away=true`. Khi trận kết thúc, phòng về `waiting`; ai còn `away` phải gửi `custom_match_return` trước `return_by`, nếu không sẽ nhận `custom_match_left` với `reason=not_returned` (vẫn vào lại được). Chủ phòng chỉ bắt đầu được khi không còn ai `away`.
- Phòng `waiting` quá `expires_at` bị giải tán, mọi người nhận `custom_match_left` với `reason=expired`. Hạn tính từ lúc tạo phòng và chỉ đặt lại khi đã vào trận và Game Server báo hết trận. Thời gian ready check và cấp máy chủ không tính; nếu không vào được trận thì đếm tiếp phần còn lại. Vào, rời hay đổi đội không gia hạn.
- `custom_match_updated` có thêm `expires_at`, `return_by` (Unix mili giây, `0` là không có) và `away` của từng thành viên. Máy chủ kiểm tra hạn mỗi 5 giây.
- Một người chơi chỉ có một luồng chờ cho mỗi game. Các lỗi thường gặp gồm `ALREADY_WAITING`, `CUSTOM_MATCH_DISABLED`, `CUSTOM_MATCH_UNAVAILABLE`, `CUSTOM_MATCH_FULL`, `CUSTOM_MATCH_BUSY`, `CUSTOM_MATCH_HOST_REQUIRED`, `CUSTOM_MATCH_TEAM_UNAVAILABLE`, `CUSTOM_MATCH_BOTS_DISABLED`, `CUSTOM_MATCH_START_CONDITIONS_NOT_MET` và `CUSTOM_MATCH_READY_EXPIRED`.
