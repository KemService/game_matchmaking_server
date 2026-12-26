# Team Match

[← Phát triển Game Client](../game-client.md)

Tạo mode Team Match trên Admin và liên kết với một mode Solo Match đang bật. Mode Solo Match cung cấp ID hàng đợi, kích thước trận và giới hạn chờ. Hàng đợi dùng `region` của phòng Team Match, mặc định theo `DEFAULT_REGION`. Các đội thuộc mode Team Match khác nhau không vào cùng trận.

## Tạo đội và tìm trận

Lệnh và sự kiện theo [giao thức `mm.v1`](protocol.md). Tên lệnh viết thường dưới đây ứng với lệnh viết hoa trong bảng opcode.

Mọi yêu cầu gửi `game_id`. Khi tạo hoặc tham gia đội, gửi `token` nếu bật xác thực và kết nối chưa xác thực. Khi tắt xác thực, có thể gửi MMR dạng số trong `user_data.mmr`. Máy chủ cấp ID thành viên.

```json
{"request_id":1,"data":{"game_id":"<game_id>","mode":"<team_mode_id>"}}
```

| Lệnh | Trường bổ sung và hành vi |
|---|---|
| `create_team_match` | `mode` là ID mode Team Match. Có thể gửi `region`. |
| `join_team_match` | Gửi `invite_code`. Mã dùng được trên các frontend nối cùng Redis. |
| `rotate_team_match_code` | Chỉ trưởng đội. Server trả `team_match_invite` và vô hiệu hóa mã cũ ngay. Thành viên và lượt tìm hiện tại được giữ nguyên. |
| `leave_team_match` | Nếu trưởng đội rời, thành viên vào sớm nhất còn lại trở thành trưởng đội. Mất kết nối cũng làm thành viên rời đội. |
| `find_team_match` | Chỉ trưởng đội. Bắt đầu một lượt tìm trận cho cả đội. |
| `cancel_team_match` | Bất kỳ thành viên hiện tại nào cũng có thể hủy lượt tìm trước khi Director giữ chỗ. |
| `team_match_ready` | Gửi khi quay lại màn hình đội sau trận. Mọi thành viên hiện tại phải sẵn sàng trước lượt tìm tiếp theo. |

## Đồng bộ đội và nhận kết quả

- `team_match_updated` chứa mode, region, danh sách thành viên cùng trạng thái sẵn sàng, `you_index` và `leader_index` tính từ 0, và trạng thái tìm trận. Trưởng đội nhận mã mời trong bản cập nhật và trong `team_match_invite` khi tạo đội hoặc đổi mã.
- `team_match_left` được gửi cho người rời đội nếu kết nối còn mở. Khi một thành viên rời hoặc mất kết nối trong lúc đội đang xếp hàng, lượt tìm của cả đội bị hủy.
- Mỗi thành viên nhận `queued` và `match_found` của mình. Trường `mode` trong hai sự kiện là mode Solo Match đã liên kết. Mỗi thành viên nhận `join_token` riêng trong `match_found` và dùng token để [vào phòng](solo-match.md#vào-phòng).
- Giữ WebSocket mở trong lúc chơi để giữ đội và mã mời. Khi quay lại màn hình đội, client gửi `team_match_ready`. Game Logic Server không cần gửi callback cho bước này.
