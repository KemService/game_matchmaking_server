# Phát triển Game Client

Game Client kết nối với Matchmaking qua WebSocket và kết nối với Game Logic Server bằng giao thức của game.

## Luồng tích hợp

1. Mở [kết nối WebSocket](game-client/connection.md) và gửi thông tin xác thực nếu game yêu cầu.
2. Dùng luồng Solo Match, Custom Match hoặc Team Match để nhận `match_found`.
3. Kết nối đến Game Logic Server bằng địa chỉ trong `match_found` và gửi `join_token` để máy chủ tra phòng.

## Tài liệu

- [Kết nối WebSocket](game-client/connection.md)
- [Giao thức `mm.v1`](game-client/protocol.md)
- [Solo Match và vào phòng](game-client/solo-match.md)
- [Tích hợp User Service](game-client/user-service.md)
- [Custom Match](game-client/custom-match.md)
- [Nhập mã mời](game-client/invite-codes.md)
- [Team Match](game-client/team-match.md)
