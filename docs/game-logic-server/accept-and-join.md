# Accept và vào phòng

[← Phát triển Game Logic Server](../game-logic-server.md)

Matchmaking gửi lobby đến Accept. Game Logic Server tạo phòng và trả địa chỉ để client kết nối.

## Nhận trận bằng `POST <accept_url>`

Gửi `Content-Type: application/json` cùng Bearer token của Game Logic Server.

```json
{
  "match_id": "m1",
  "mode": "duel",
  "players": [
    {"bot_id":"bot_1","team":1,"is_bot":true,"is_room_master":false,"join_token":"<bot token>"},
    {"player_id":"p1","team":2,"is_bot":false,"is_room_master":true,"join_token":"<player token>","user_data":{"mmr":1500}}
  ]
}
```

`mode` là mã mode đã được chọn cho trận. Game Logic Server nhận mode cùng roster khi tạo phòng.

Mỗi thành viên có phiên Game Client dùng `is_bot: false`, `player_id`, `team`, `is_room_master` và `join_token`. Mục do Matchmaking tạo để bù chỗ bot có `is_bot: true`, `bot_id`, `team`, `join_token` và `is_room_master: false`. Đếm hai loại suất từ `players`. Game Logic Server dùng `is_room_master` để xác định Master. Với Custom Match, trưởng phòng ở thời điểm cấp trận là Master duy nhất. Matchmaking chọn server theo game và khu vực, rồi giữ nguyên roster khi thử server khác.

### Dữ liệu người chơi

Người chơi thật có `user_data` (JSON object). Bot không có.

- `AUTH_MODE=enabled`: dữ liệu đọc từ `user_service` lúc người chơi bắt đầu tìm trận (Solo, Team) hoặc lúc bắt đầu trận (Custom); chưa có dữ liệu là `{}`.
- `AUTH_MODE=disabled`: dữ liệu do Game Client gửi, chưa được kiểm chứng. Người chơi Custom Match không gửi thì không có trường này.

Muốn thay đổi dữ liệu, gửi bản mới khi [báo hết trận](match-end.md). Game Logic Server không gọi `user_service` và không cần key của nó. Không ghi `user_data` vào log.

Game Client cũng có thể ghi `user_data` trên hệ thống tài khoản, nên không dùng nó làm nguồn duy nhất để tính thưởng hay tiền trong game.

### Chấp nhận lobby

Trả HTTP 200 khi đã nhận trận và lưu thông tin để tra phòng bằng token.

```json
{"success":true,"error_code":"","error_message":"","data":{"client_host":"<host>","client_port":7777,"token_ttl_seconds":60}}
```

`client_host` là chuỗi khác rỗng, tối đa 255 ký tự. `client_port` là số nguyên từ 1 đến 65535. `token_ttl_seconds` là số nguyên dương tùy chọn. Nếu bỏ qua, `expires_at` trong `match_found` là null. Nếu cung cấp, Director cộng số giây này vào thời điểm nhận phản hồi.

### Gọi lại cùng `match_id`

Gọi lại với cùng `match_id` phải trả kết quả như lần đầu, gồm cùng `client_host`, `client_port` và `token_ttl_seconds`.

### Từ chối lobby

Khi đầy hoặc ngừng nhận trận, không tạo phòng hay lưu token. Trả HTTP 409 với `SERVER_FULL` hoặc `DRAINING`. Director thử server tiếp theo và không tính lỗi cho server này.

```json
{"success":false,"error_code":"SERVER_FULL","error_message":"Server is full","data":null}
```

## Tra phòng bằng `join_token`

1. Game Logic Server nhận `match_id` và roster, rồi tạo phòng và lưu liên kết giữa token của các phiên Game Client với phòng.
2. Matchmaking gửi `match_found` riêng cho từng phiên có ticket, gồm địa chỉ máy chủ và `join_token` của phiên đó.
3. Game Client kết nối và gửi token qua giao thức của Game Logic Server. Với Relay, client gửi `AUTH_JOIN`.

Một tiến trình bot chạy như Game Client dùng cùng luồng tìm trận, nhận token và kết nối. Suất của nó được tính như một người chơi có phiên kết nối (`is_bot: false`). Suất bot do Matchmaking tự thêm chỉ nằm trong roster Accept. Suất này không có ticket để nhận `match_found` và Relay hiện không cho dùng token của nó để mở kết nối.

`token_ttl_seconds` trong phản hồi Accept là tùy chọn. Matchmaking dùng giá trị đó để tính `expires_at` cho client. Xem [luồng Solo Match phía client](../game-client/solo-match.md).

## Kiểm tra luồng tích hợp

1. Đăng ký máy chủ theo [hướng dẫn đăng ký](registration.md). Xác nhận callback cấp mã trả `204` và máy chủ đã được duyệt, đang online và nhận trận. Có thể dùng Health để kiểm tra vận hành riêng.
2. Mở đủ client cho mode thử nghiệm và gửi `find_solo_match` theo [hướng dẫn Solo Match](../game-client/solo-match.md). Quan sát `queued` trên mỗi kết nối.
3. Xác nhận Game Logic Server nhận `POST <accept_url>`, tạo phòng cho `match_id` và trả địa chỉ kết nối.
4. Trên mỗi client, dùng địa chỉ và token trong `match_found` để kết nối. Xác nhận Game Logic Server tra đúng phòng cho các client trong cùng trận. Khi so sánh kết quả, dùng `match_id` và tránh ghi token vào log.
