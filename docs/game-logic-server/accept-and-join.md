# Accept và vào phòng

[← Phát triển Game Logic Server](../game-logic-server.md)

Matchmaking gửi lobby đến Accept. Game Logic Server tạo phòng và trả địa chỉ để client kết nối.

## Nhận trận bằng `POST <accept_url>`

Gửi `Content-Type: application/json` cùng Bearer token của Game Logic Server.

```json
{
  "match_id": "m1",
  "game_id": "g1",
  "mode": "example",
  "players": [
    {"bot_id":"bot_1","team":1,"is_bot":true,"is_room_master":false,"join_token":"<bot token>"},
    {"player_id":"p1","team":2,"is_bot":false,"is_room_master":true,"join_token":"<player token>"}
  ]
}
```

Mỗi phần tử có đúng một ID. Game Logic Server dùng `is_room_master` để xác định room master. Với Custom Match, trưởng phòng tại thời điểm bắt đầu cấp trận là room master duy nhất. Mỗi thành viên có token riêng. Tính tổng số thành viên từ độ dài mảng. Director dùng khu vực để chọn server và giữ nguyên danh sách khi thử server khác.

### Chấp nhận lobby

Trả HTTP 200 khi đã nhận trận và lưu thông tin để tra phòng bằng token.

```json
{"success":true,"code":"OK","message":"Match accepted","data":{"client_host":"<host>","client_port":7777,"token_ttl_seconds":60}}
```

`client_host` là chuỗi khác rỗng, tối đa 255 ký tự. `client_port` là số nguyên từ 1 đến 65535. `token_ttl_seconds` là số nguyên dương tùy chọn. Nếu bỏ qua, `expires_at` trong `match_found` là null. Nếu cung cấp, Director cộng số giây này vào thời điểm nhận phản hồi.

### Gọi lại cùng `match_id`

Gọi lại với cùng `match_id` phải trả kết quả như lần đầu, gồm cùng `client_host`, `client_port` và `token_ttl_seconds`.

### Từ chối lobby

Khi đầy hoặc ngừng nhận trận, không tạo phòng hay lưu token. Trả HTTP 409 với `SERVER_FULL` hoặc `DRAINING`. Director thử server tiếp theo và không tính lỗi cho server này.

```json
{"success":false,"code":"SERVER_FULL","message":"Server is full","data":null}
```

## Tra phòng bằng `join_token`

1. Khi Matchmaking gửi `POST <accept_url>`, Game Logic Server nhận `match_id` và `join_token` của từng thành viên trong `players`.
2. Game Logic Server tạo phòng và lưu liên kết giữa token và phòng. Chỉ xác nhận Accept sau khi phòng sẵn sàng cho bước vào phòng.
3. Matchmaking gửi `match_found` cho từng Game Client, gồm địa chỉ máy chủ và token của người chơi đó.
4. Client kết nối bằng giao thức của game và gửi token. Game Logic Server tra token để tìm phòng tương ứng. Nếu không tìm được phòng, trả lỗi theo giao thức của game.

`token_ttl_seconds` trong phản hồi Accept là tùy chọn. Matchmaking dùng giá trị đó để tính `expires_at` cho client. Xem [luồng Solo Match phía client](../game-client/solo-match.md).

## Kiểm tra luồng tích hợp

1. Đăng ký máy chủ theo [hướng dẫn đăng ký](registration.md). Xác nhận callback cấp mã trả `204` và máy chủ đã được duyệt, đang online và nhận trận. Có thể dùng Health để kiểm tra vận hành riêng.
2. Mở đủ client cho mode thử nghiệm và gửi `find_solo_match` theo [hướng dẫn Solo Match](../game-client/solo-match.md). Quan sát `queued` trên mỗi kết nối.
3. Xác nhận Game Logic Server nhận `POST <accept_url>`, tạo phòng cho `match_id` và trả địa chỉ kết nối.
4. Trên mỗi client, dùng địa chỉ và token trong `match_found` để kết nối. Xác nhận Game Logic Server tra đúng phòng cho các client trong cùng trận. Khi so sánh kết quả, dùng `match_id` và tránh ghi token vào log.
