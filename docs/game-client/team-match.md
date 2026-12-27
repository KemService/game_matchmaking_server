# Team Match

[← Phát triển Game Client](../game-client.md)

Tạo mode Team Match trên Admin và liên kết với một mode Solo Match đang bật. Mode Solo Match cung cấp ID hàng đợi, kích thước trận và giới hạn chờ. Hàng đợi dùng `region` của phòng Team Match, mặc định theo `DEFAULT_REGION`. Các đội thuộc mode Team Match khác nhau không vào cùng trận.

## Tạo đội và tìm trận

Lệnh và sự kiện theo [giao thức `mm.v1`](protocol.md). Tên lệnh viết thường dưới đây ứng với lệnh viết hoa trong bảng opcode.

Mọi yêu cầu gửi `game_id`. Khi tạo hoặc tham gia đội, gửi `token` nếu bật xác thực và kết nối chưa xác thực. Sau đó gửi `token` để [đổi access token](protocol.md#đổi-access-token). Khi tắt xác thực, có thể gửi MMR dạng số trong `user_data.mmr`. Máy chủ cấp ID thành viên.

```json
{"request_id":1,"data":{"game_id":"<game_id>","mode":"<team_mode_id>"}}
```

| Lệnh | Trường bổ sung và hành vi |
|---|---|
| `create_team_match` | `mode` là ID mode Team Match. Có thể gửi `region`. |
| `join_team_match` | Gửi `invite_code`. Mã dùng được trên các frontend nối cùng Redis. |
| `rotate_team_match_code` | Chỉ trưởng đội. Server trả `team_match_invite` và vô hiệu hóa mã cũ ngay. Thành viên và lượt tìm hiện tại được giữ nguyên. |
| `leave_team_match` | Nếu trưởng đội rời, thành viên vào sớm nhất còn lại trở thành trưởng đội. Mất kết nối cũng làm thành viên rời đội. |
| `find_team_match` | Chỉ trưởng đội. Mở [ready check](#ready-check) cho cả đội. |
| `cancel_team_match` | Bất kỳ thành viên hiện tại nào cũng có thể hủy ready check đang mở, hoặc hủy lượt tìm trước khi Director giữ chỗ. |
| `team_match_ready` | Gửi `ready_id` và `ready` (boolean) để trả lời ready check. |
| `team_match_return` | Gửi khi quay lại màn hình đội sau trận, kể cả khi trận chưa kết thúc. |
| `kick_team_match_member` | Chỉ trưởng đội. Gửi `member_id`. Không dùng được khi đang tìm trận hoặc trong trận. Người bị đá nhận `team_match_left` với `reason=kicked` và vào lại được nếu có mã còn hiệu lực. |

## Ready check

Giống [Custom Match](custom-match.md): trưởng đội bắt đầu, mọi người ready, rồi mới thực hiện.

- `team_match_updated` có `state=ready`, `ready_id` và `ready_deadline` (Unix mili giây).
- Mọi thành viên, kể cả trưởng đội, gửi `team_match_ready` với `ready=true`. Người trả lời cuối cùng làm đội bắt đầu tìm trận; lỗi khi bắt đầu trả trong response của người đó và trong `start_error` của `team_match_updated`.
- `ready=false`, `cancel_team_match`, hết hạn, rời đội hoặc đá thành viên đưa đội về `waiting`.
- `ready_id` cũ hoặc đã hết hạn trả `TEAM_MATCH_READY_EXPIRED`.

## Đồng bộ đội và nhận kết quả

- `team_match_updated` chứa mode, region, `state` (`waiting`, `ready`, `searching`, `in_match`), danh sách thành viên gồm `member_id`, `ready` và `away`, `you_index` và `leader_index` tính từ 0, và trạng thái tìm trận. Trưởng đội nhận mã mời trong bản cập nhật và trong `team_match_invite` khi tạo đội hoặc đổi mã.
- `team_match_left` được gửi cho người rời đội nếu kết nối còn mở. Khi một thành viên rời hoặc mất kết nối trong lúc đội đang xếp hàng, lượt tìm của cả đội bị hủy.
- Mỗi thành viên nhận `queued` và `match_found` của mình. Trường `mode` trong hai sự kiện là mode Solo Match đã liên kết. Mỗi thành viên nhận `join_token` riêng trong `match_found` và dùng token để [vào phòng](solo-match.md#vào-phòng).
- Giữ WebSocket mở trong lúc chơi để giữ đội và mã mời. Khi quay lại màn hình đội, client gửi `team_match_return`. Game Logic Server phải [báo hết trận](../game-logic-server/match-end.md).

## Trong trận và giới hạn giữ đội

- Sau `match_found`, `team_match_updated` có `in_match=true`. Người thoát trận sớm quay về đội có hai lựa chọn: `leave_team_match` để chơi trận khác, hoặc gửi `team_match_return` rồi chờ trận kết thúc (không cần gửi lại). `find_team_match` và `join_team_match` trả `TEAM_MATCH_IN_PROGRESS`.
- Khi trận kết thúc, `in_match=false`. Thành viên chưa gửi `team_match_return` trước `return_by` nhận `team_match_left` với `reason=not_returned`.
- Đội chưa tìm trận quá `expires_at` bị giải tán, mọi người nhận `team_match_left` với `reason=expired`. Hạn tính từ lúc tạo đội và chỉ đặt lại khi đã vào trận và Game Server báo hết trận. Thời gian ready check và tìm trận không tính; hủy hoặc lỗi tìm trận thì đếm tiếp phần còn lại.
- `expires_at` và `return_by` là Unix mili giây, `0` là không có.
