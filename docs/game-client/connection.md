# Kết nối WebSocket

[← Phát triển Game Client](../game-client.md)

## Kết nối

- URL khi chạy local: `ws://127.0.0.1:8080/ws/matchmaking`.
- Khi triển khai sau TLS: `wss://<host>/ws/matchmaking`.
- Cổng lấy từ `FRONTEND_PORT`, mặc định `8080`.
- Subprotocol bắt buộc: `mm.v1`. Thiếu subprotocol, handshake trả HTTP 400 với `UNSUPPORTED_VERSION`.
- Chỉ dùng binary frame theo [giao thức `mm.v1`](protocol.md).
- Mỗi kết nối có tối đa một ticket đang hoạt động.
- Tên trường JSON dùng `snake_case`.

Giới hạn của kết nối:

| Tình huống | Hành vi |
|---|---|
| Frame lớn hơn `WS_MAX_MESSAGE_BYTES`, mặc định 4096 byte | Server đóng kết nối với close code `1009` |
| Kết nối chưa có ticket và không gửi lệnh hợp lệ trong `WS_IDLE_TIMEOUT_SEC`, mặc định 30 giây | Server đóng kết nối với close code `1008` |
| `AUTH_MODE=enabled` và kết nối chưa xác thực trong `WS_IDLE_TIMEOUT_SEC` giây kể từ lúc kết nối | Server đóng kết nối với close code `1008`. Trong thời gian này, `PING` và `CANCEL_SOLO_MATCH` vẫn được xử lý nhưng không đặt lại idle timeout |
| `WS_ALLOWED_ORIGINS` khác `*` | Server kiểm tra header `Origin` khi handshake |
| `frontend` tắt êm | Server đóng kết nối với close code `1001` và hủy các ticket đang chờ |

Server gửi WebSocket ping ở tầng giao thức mỗi 15 giây. Thư viện WebSocket của client thường tự trả pong. Ngoài ra client có thể gửi frame `PING`.

Khi `AUTH_MODE=disabled`, kết nối được chấp nhận mà không cần xác thực. Server sinh `user_id` dạng `anon_` + ULID cho mỗi kết nối.

## Đóng kết nối

Nếu client đóng kết nối hoặc mất mạng khi ticket còn đang chờ, `frontend` hủy ticket đó và giải phóng chỗ trong hàng đợi của người chơi.

Mỗi cặp `(game_id, user_id)` chỉ có một ticket đang hoạt động.
