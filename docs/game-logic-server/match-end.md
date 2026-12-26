# Báo hết trận

[← Phát triển Game Logic Server](../game-logic-server.md)

Gọi API này trên Matchmaking mỗi khi một trận kết thúc, kể cả khi trận bị hủy giữa chừng.

```http
POST /api/internal/servers/match-end
Authorization: Bearer <server_secret>
Content-Type: application/json

{"match_id":"<match_id đã nhận trong Accept>"}
```

| HTTP | `error_code` | Ý nghĩa |
|---|---|---|
| `204` | | Đã ghi nhận. Gọi lại cùng `match_id` cũng trả `204` |
| `400` | `INVALID_PAYLOAD` | Thiếu hoặc sai `match_id` |
| `401` | `SERVER_SECRET_INVALID` | Sai secret |
| `403` | `MATCH_SERVER_MISMATCH` | Trận do máy chủ khác giữ |

Phòng custom match và đội team match bị giữ ở trạng thái đang trong trận cho tới khi API này được gọi. Nếu lỗi mạng hoặc `5xx`, hãy gọi lại đến khi nhận `204`. Matchmaking tự bỏ trạng thái sau 30 ngày. Có thể gọi cho cả trận Solo Match, khi đó API trả `204` và không thay đổi gì.
