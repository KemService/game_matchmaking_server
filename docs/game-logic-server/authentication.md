# Xác thực request đến Game Logic Server

[← Phát triển Game Logic Server](../game-logic-server.md)

## Xác thực các lời gọi tới Game Logic Server

Mọi request từ Matchmaking Server tới các endpoint của Game Logic Server có header:

```http
Authorization: Bearer <GAME_SERVER_SECRET>
```

Giá trị phải trùng `GAME_SERVER_SECRET` trong `.env`. Nếu thiếu hoặc sai secret, Game Logic Server trả `401`. Nên so sánh secret theo cách không phụ thuộc thời gian.

Matchmaking Server không đi theo redirect khi gọi các endpoint này.

Mỗi phản hồi có `success` (boolean), `code` và `message` (chuỗi), `data` (object hoặc null). Matchmaking xử lý theo mã và HTTP status. Các lỗi trả `success=false` và `data=null`. Dùng 400 `INVALID_REQUEST`, 401 `UNAUTHORIZED`, 500 `INTERNAL_ERROR` hoặc 503 `SERVICE_UNAVAILABLE` tùy nguyên nhân.
