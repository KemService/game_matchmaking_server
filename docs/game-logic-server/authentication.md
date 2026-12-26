# Xác thực request đến Game Logic Server

[← Phát triển Game Logic Server](../game-logic-server.md)

## Xác thực các lời gọi tới Game Logic Server

Các request vận hành từ Matchmaking tới Game Logic Server có header:

```http
Authorization: Bearer <server_secret>
```

Giá trị phải trùng mã bí mật đã lưu khi xử lý [API xác thực](registration.md). API xác thực dùng mã xác nhận riêng của lần đăng ký. Nếu thiếu hoặc sai secret, Game Logic Server trả `401`. Nên so sánh secret theo cách không phụ thuộc thời gian.

Matchmaking Server không đi theo redirect khi gọi các endpoint này.

Mọi phản hồi có body của Accept, Health, điều khiển và cấu hình có đủ `success` (boolean), `error_code` và `error_message` (chuỗi), `data` (object hoặc null). Khi thành công, `error_code` là chuỗi rỗng và `error_message` nên để rỗng. Matchmaking xử lý theo `error_code` và HTTP status. Các lỗi trả `success=false` và `data=null`. Chi tiết `data` của điều khiển và cấu hình xem [Điều khiển](controls.md). Dùng 400 `INVALID_REQUEST`, 401 `UNAUTHORIZED`, 500 `INTERNAL_ERROR` hoặc 503 `SERVICE_UNAVAILABLE` tùy nguyên nhân.
