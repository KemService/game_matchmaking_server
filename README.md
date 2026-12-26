# game_matchmaking_server

Matchmaking Server dùng chung cho nhiều game, dựa trên Open Match 2. Repo gồm các dịch vụ Go `frontend`, `admin`, `mmf` và `director`. Dịch vụ `admin` phục vụ cả trang Admin và API.

Game Client kết nối tới `frontend` qua WebSocket để tìm trận. Khi có trận, client nhận địa chỉ Game Logic Server và một `join_token` để vào phòng. Quản trị viên quản lý game, Registration Key và Game Logic Server trên trang Admin.

Mã nguồn được phát hành theo giấy phép [Apache-2.0](LICENSE).

## Yêu cầu

- Docker và Docker Compose v2
- Go 1.26 hoặc mới hơn (chỉ cần khi build ngoài Docker)
- Node.js 24 (chỉ cần khi build trang Admin ngoài Docker)
- `make` để dùng các lệnh chung trong `Makefile` (tùy chọn)

## Chạy nhanh

1. Tạo file cấu hình từ mẫu:

   ```sh
   cp .env.example .env
   ```

   Trên Windows PowerShell: `Copy-Item .env.example .env`.

2. Đổi các mật khẩu và secret trong `.env`: `POSTGRES_PASSWORD`, `REDIS_PASSWORD`, và `ADMIN_INIT_PASSWORD` (tối thiểu 8 ký tự). Không commit file `.env`.

3. Khởi động cụm:

   ```sh
   docker compose up -d --build
   ```

4. Kiểm tra dịch vụ:

   ```sh
   curl http://127.0.0.1:8080/healthz
   curl http://127.0.0.1:8081/healthz
   docker compose ps
   ```

5. Mở trang Admin tại `http://127.0.0.1:8081` và đăng nhập bằng `ADMIN_INIT_USER` và `ADMIN_INIT_PASSWORD`.

Hướng dẫn chi tiết về vận hành, dừng cụm và build nằm trong [Cài đặt và vận hành](docs/getting-started.md).

## Tài liệu

- [Cài đặt và vận hành](docs/getting-started.md): kiến trúc, các container, khởi động bằng Docker Compose, kiểm tra sức khỏe, build và ghi chú triển khai.
- [Mở rộng và triển khai nhiều máy](docs/scaling.md): nhiều instance, nhiều máy, Kubernetes, dung lượng và sự cố.
- [Tích hợp Game Client](docs/game-client.md): giao thức WebSocket, message tìm trận, kết quả ghép trận, mã lỗi và tích hợp `user_service`.
- [Tích hợp Game Logic Server](docs/game-logic-server.md): endpoint health và accept, tự đăng ký, hủy đăng ký, `join_token` và phát hiện máy chủ chết.
- [Hướng dẫn trang Admin](docs/admin.md): tài khoản quản trị, game và mode, Registration Key, máy chủ game, tổng quan và audit log.
- [Cấu hình](docs/configuration.md): biến môi trường, dữ liệu trong PostgreSQL, cấu hình mode và cập nhật cấu hình nóng.
- [Mẫu biến môi trường](.env.example): giá trị mẫu để tạo file `.env`.

## Giấy phép

Apache-2.0. Xem [LICENSE](LICENSE).
