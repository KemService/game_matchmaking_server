# Phát triển Game Logic Server

Game Logic Server cung cấp các endpoint để Matchmaking và Admin gọi, đồng thời gọi API đăng ký khi khởi chạy.

## API phải triển khai

Khai báo năm URL trong request đăng ký. Dùng [xác thực Bearer](game-logic-server/authentication.md) cho các lời gọi từ Matchmaking và Admin API.

| Method và URL đăng ký | Bên gọi | Trách nhiệm |
|---|---|---|
| `GET health_url` | Admin API | Báo trạng thái và số liệu của máy chủ |
| `POST accept_url` | Matchmaking | Nhận lobby, tạo phòng và trả địa chỉ kết nối cho client |
| `POST drain_url` | Admin API | Tạm dừng nhận trận mới |
| `POST resume_url` | Admin API | Mở lại nhận trận |
| `GET config_url` và `PATCH config_url` | Admin API | Đọc và cập nhật cấu hình được phép quản trị |

Game có thể khai báo thêm `start_url`, `stop_url` và `reset_url` để bật các [lệnh điều khiển vòng đời](game-logic-server/controls.md#api-điều-khiển-vòng-đời).

## API phải gọi

| Khi nào | API trên Admin API của Matchmaking |
|---|---|
| Khởi chạy | `POST /api/internal/servers/register` |
| Tắt êm | `POST /api/internal/servers/deregister` |

**Lưu `server_id` sau lần đăng ký đầu tiên.** Game Logic Server phải lưu ID trả về vào bộ nhớ bền vững và gửi lại cùng ID trong body của `POST /api/internal/servers/register` mỗi lần khởi động lại. Xem [cách lưu ID và đăng ký lại](game-logic-server/registration.md#lưu-server_id-và-đăng-ký-lại).

## Luồng vào trận

1. Đăng ký Game Logic Server và kiểm tra Health.
2. Khi client tìm được trận, Matchmaking gửi lobby và token của từng thành viên tới Accept.
3. Game Logic Server tạo phòng và trả địa chỉ kết nối. Matchmaking gửi `match_found` đến từng client.
4. Client kết nối và gửi token. Game Logic Server tra token để tìm phòng của người chơi.

## Tài liệu

- [Đăng ký và hủy đăng ký](game-logic-server/registration.md)
- [Health và trạng thái máy chủ](game-logic-server/health.md)
- [Accept và vào phòng](game-logic-server/accept-and-join.md)
- [Điều khiển nhận trận, cấu hình và vòng đời](game-logic-server/controls.md)
- [Xác thực request đến Game Logic Server](game-logic-server/authentication.md)
