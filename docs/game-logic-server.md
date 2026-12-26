# Phát triển Game Logic Server

Game Logic Server cung cấp các endpoint để Matchmaking và Admin gọi, đồng thời gọi API của Matchmaking để đăng ký lần đầu và báo trạng thái khi bật hoặc tắt.

## API phải triển khai

Khai báo năm URL HTTPS trong request đăng ký. API xác thực có đường dẫn cố định trên cùng origin với `health_url`. Dùng [xác thực Bearer](game-logic-server/authentication.md) cho các lời gọi từ Matchmaking và Admin API.

| Method và URL đăng ký | Bên gọi | Trách nhiệm |
|---|---|---|
| `POST /api/internal/matchmaking/verify` | Matchmaking | Đối chiếu mã xác nhận, lưu mã bí mật và trả `204` |
| `GET health_url` | Admin API | Báo trạng thái và số liệu của máy chủ |
| `POST accept_url` | Matchmaking | Nhận lobby, tạo phòng và trả địa chỉ kết nối cho client |
| `POST drain_url` | Admin API | Tạm dừng nhận trận mới |
| `POST resume_url` | Admin API | Mở lại nhận trận |
| `GET config_url` và `PATCH config_url` | Admin API | Đọc và cập nhật cấu hình được phép quản trị |

Game có thể khai báo thêm `start_url`, `stop_url` và `reset_url` để bật các [lệnh điều khiển vòng đời](game-logic-server/controls.md#api-điều-khiển-vòng-đời).

## API phải gọi

| Khi nào | API trên Admin API của Matchmaking |
|---|---|
| Đăng ký lần đầu | `POST /api/internal/servers/register` |
| Khởi động lại | `POST /api/internal/servers/online` |
| Tắt tạm thời | `POST /api/internal/servers/offline` |
| Hủy đăng ký | `POST /api/internal/servers/deregister` |
| Trận kết thúc | `POST /api/internal/servers/match-end` |

**Lưu thông tin xác thực bền vững.** Tạo mã xác nhận trước khi đăng ký và lưu mã bí mật nhận được từ API xác thực. Khi khởi động lại, dùng mã bí mật gọi `/online`. Matchmaking giữ `server_id` nội bộ. Xem [hợp đồng đăng ký và xác thực](game-logic-server/registration.md).

## Luồng vào trận

1. Đăng ký và xác thực Game Logic Server trước khi nhận trận.
2. Khi client tìm được trận, Matchmaking gửi lobby và token của từng thành viên tới Accept.
3. Game Logic Server tạo phòng và trả địa chỉ kết nối. Matchmaking gửi `match_found` đến từng client.
4. Client kết nối và gửi token. Game Logic Server tra token để tìm phòng của người chơi.

## Tài liệu

- [Đăng ký, xác thực, báo bật và hủy đăng ký](game-logic-server/registration.md)
- [Health và trạng thái máy chủ](game-logic-server/health.md)
- [Accept và vào phòng](game-logic-server/accept-and-join.md)
- [Báo hết trận](game-logic-server/match-end.md)
- [Điều khiển nhận trận, cấu hình và vòng đời](game-logic-server/controls.md)
- [Xác thực request đến Game Logic Server](game-logic-server/authentication.md)
