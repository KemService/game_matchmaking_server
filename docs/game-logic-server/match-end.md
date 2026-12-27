# Báo hết trận

[← Phát triển Game Logic Server](../game-logic-server.md)

Gọi API này trên Matchmaking mỗi khi một trận kết thúc, kể cả khi trận bị hủy giữa chừng.

```http
POST /api/internal/servers/match-end
Authorization: Bearer <server_secret>
Content-Type: application/json

{"match_id":"<match_id đã nhận trong Accept>","user_ids":["<player_id 1>","<player_id 2>"],"user_data":[{"mmr":1510},{"mmr":1490}]}
```

`user_ids` và `user_data` là hai dãy ghép theo vị trí: `user_data[i]` là dữ liệu mới của `user_ids[i]`. `user_id` là `player_id` trong Accept. Dữ liệu ghi đè toàn bộ `user_data` cũ, nên gửi đủ cả những trường không đổi. Bỏ cả hai dãy khi không cần ghi, ví dụ trận bị hủy. Body tối đa 40 MB.

| HTTP | `error_code` | Ý nghĩa |
|---|---|---|
| `204` | | Đã ghi nhận. Gọi lại cùng `match_id` cũng trả `204` |
| `400` | `INVALID_PAYLOAD` | Thiếu hoặc sai `match_id`, hai dãy khác độ dài, `user_id` rỗng hoặc lặp, `user_data` không phải object. Trận chưa được đánh dấu kết thúc: sửa rồi gửi lại |
| `401` | `SERVER_SECRET_INVALID` | Sai secret |
| `403` | `MATCH_SERVER_MISMATCH` | Trận do máy chủ khác giữ |

Phòng custom match và đội team match bị giữ ở trạng thái đang trong trận cho tới khi API này được gọi. Nếu lỗi mạng hoặc `5xx`, hãy gọi lại đến khi nhận `204`. Matchmaking tự bỏ trạng thái sau 30 ngày. Gọi cho cả trận Solo Match để ghi `user_data` của người chơi.

## Ghi `user_data`

Khi `AUTH_MODE=enabled`, Matchmaking ghi dữ liệu sang `user_service` rồi mới trả `204`.

- `204` nghĩa là đã ghi nhận hết trận, **không** bảo đảm dữ liệu đã được ghi. Ghi lỗi thì dữ liệu bị bỏ và chỉ có trong log của `admin`.
- Matchmaking ghi kèm `version` đọc đầu trận. Nếu dữ liệu đã bị sửa trong lúc trận diễn ra (người chơi, dịch vụ khác, hoặc một trận khác kết thúc trước) thì bản mới bị bỏ.
- Chỉ lần gọi đầu tiên của một `match_id` được ghi. Gọi lại không ghi thêm.
- `user_id` không thuộc trận bị bỏ qua.
- Khi `AUTH_MODE=disabled` không ghi gì.
