# Xác thực request đến Game Logic Server

[← Phát triển Game Logic Server](../game-logic-server.md)

## Xác thực các lời gọi tới Game Logic Server

Các request vận hành từ Matchmaking tới Game Logic Server có header:

```http
Authorization: Bearer <server_secret>
```

Giá trị phải trùng mã bí mật đã lưu khi xử lý [API xác thực](registration.md). API xác thực dùng mã xác nhận riêng của lần đăng ký. Nếu thiếu hoặc sai secret, Game Logic Server trả `401`. Nên so sánh secret theo cách không phụ thuộc thời gian.

Matchmaking Server không đi theo redirect khi gọi các endpoint này.

Mỗi phản hồi có `success` (boolean), `code` và `message` (chuỗi), `data` (object hoặc null). Matchmaking xử lý theo mã và HTTP status. Các lỗi trả `success=false` và `data=null`. Dùng 400 `INVALID_REQUEST`, 401 `UNAUTHORIZED`, 500 `INTERNAL_ERROR` hoặc 503 `SERVICE_UNAVAILABLE` tùy nguyên nhân.
