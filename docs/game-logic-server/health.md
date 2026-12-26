# Health và trạng thái máy chủ

[← Phát triển Game Logic Server](../game-logic-server.md)

Áp dụng [xác thực request](authentication.md) cho Health.

## Kiểm tra trạng thái bằng `GET <health_url>`

Không gửi body. Khi Admin bấm Ping hay Ping All, trả HTTP 200 với JSON như sau.

```json
{"success":true,"error_code":"","error_message":"","data":{"active_matches":12,"player_count":48,"bot_count":16,"max_matches":50,"max_players":200,"max_bots":80,"status":"READY"}}
```

Phản hồi Health của Game Logic Server không có trường `latency_ms`. Với lần kiểm tra thành công, Matchmaking tự đo độ trễ từ khi bắt đầu gọi HTTP đến khi đọc xong nội dung phản hồi. Admin hiển thị giá trị đo này theo mili giây.

Ba số nguyên không âm bắt buộc `active_matches`, `player_count`, `bot_count` lần lượt đếm trận đang chạy, người thật và bot. Ba trường tùy chọn độc lập `max_matches`, `max_players`, `max_bots` là giới hạn tương ứng trên toàn máy chủ (số nguyên không âm). Có thể bỏ qua giới hạn chưa biết. Giá trị 0 được giữ nguyên. Trạng thái `READY`, `FULL` hoặc `DRAINING` đều hợp lệ. Các chỉ số chỉ dùng giám sát. Director gọi thẳng Accept khi phân trận. HTTP khác 200, timeout hoặc phản hồi sai cấu trúc khiến kiểm tra thất bại.

## Phát hiện máy chủ chết

Game Logic Server không gửi heartbeat. Hệ thống biết máy chủ không còn dùng được qua các lần kiểm tra khi cần cấp phòng:

1. Khi cần cấp phòng, `director` chọn các máy chủ `is_online=true`, `unresponsive=false`, đã duyệt và không tạm dừng cùng `game_id` và `region`, bỏ máy chủ đang cooldown, rồi thử theo thứ tự `server_id`.
2. `director` xác nhận quyền nhận trận trong PostgreSQL trước khi gọi `POST <accept_url>`. Nếu máy chủ trả `SERVER_FULL` hoặc `DRAINING`, Director thử máy chủ tiếp theo mà không phạt. Khi hết thời gian chờ, Director ghi nhận lỗi rồi thử máy chủ tiếp theo với cùng `match_id` nếu còn thời gian. Máy chủ đã nhận trận nhưng mất phản hồi cần tự dọn trận không có người tham gia.
3. Nếu Accept thất bại và thuộc nhóm lỗi tính cooldown, máy chủ bị đặt cooldown trong `SERVER_COOLDOWN_SEC` giây, mặc định 20 giây, và bộ đếm lỗi liên tiếp tăng thêm 1. Trong thời gian cooldown, máy chủ bị bỏ qua. Lỗi kết nối hoặc hết thời gian chờ chỉ bật `unresponsive`.
4. Khi máy chủ đang `online` lỗi liên tiếp đủ `SERVER_OFFLINE_FAILURE_THRESHOLD` lần, mặc định 3, trạng thái chuyển sang `offline`.
5. Máy chủ tắt êm và gọi hủy đăng ký cũng chuyển sang `offline`.

Bộ đếm lỗi liên tiếp về 0 khi máy chủ chấp nhận lobby, khi tài khoản có quyền ghi Ping thành công trên trang Game Servers hoặc khi máy chủ báo đã bật qua `/online`.

## Trạng thái máy chủ

Lần xác thực thành công đầu tiên đưa máy chủ lên online. Sau khi khởi động lại, máy chủ gọi `POST /api/internal/servers/online` bằng mã đã lưu. Ping và Start không tự đổi trạng thái. Stop và Reset thành công chuyển máy chủ sang offline. Sau Reset, tiến trình mới dùng lại mã đã lưu để báo đã bật. Máy chủ online cần được duyệt và không bị tạm dừng để được xét phân trận. Cooldown là trạng thái tạm trên Redis. Cờ `unresponsive` được lưu trong PostgreSQL và chặn cấp trận đến khi Ping thủ công của tài khoản có quyền ghi thành công hoặc Game Server báo `/online` hợp lệ. Khi cờ bật, Admin hiển thị `unresponsive_since` — thời điểm lần đầu máy chủ vào trạng thái này cho đến khi recover.
