# Chạy local

[← Cài đặt và vận hành](../getting-started.md)

## Yêu cầu

- Docker và Docker Compose v2.
- Go 1.26 hoặc mới hơn, chỉ cần khi build dịch vụ Go ngoài Docker.
- Node.js 24, chỉ cần khi build trang Admin ngoài Docker.
- `make`, nếu muốn dùng các lệnh trong `Makefile`.

## Khởi động

1. Tạo file cấu hình:

   ```sh
   cp .env.example .env
   ```

   Trên Windows PowerShell:

   ```powershell
   Copy-Item .env.example .env
   ```

2. Mở `.env` và đổi các giá trị sau:

   - `POSTGRES_PASSWORD`
   - `REDIS_PASSWORD`
   - `ADMIN_INIT_PASSWORD`, tối thiểu 8 ký tự
   - Nếu bật Auth, cấu hình `USER_SERVICE_URL` và `USER_SERVICE_SECRET` riêng cho User Service.

   Không commit file `.env`.

3. Khởi động cụm và build image:

   ```sh
   docker compose up -d --build
   ```

   Hoặc dùng Makefile:

   ```sh
   make up
   ```

4. Xem trạng thái container:

   ```sh
   docker compose ps
   ```

5. Xem log của một dịch vụ:

   ```sh
   docker compose logs -f director
   ```

Mặc định `AUTH_MODE=disabled`, nên có thể thử tìm trận khi chưa có `user_service`.

Nếu nâng cấp từ bản Compose có container `admin-api` hoặc `admin-web`, chạy `docker compose up -d --build --remove-orphans` để dọn container cũ và chuyển cổng Admin sang `admin`.

## Truy cập

| Dịch vụ | Địa chỉ mặc định |
|---|---|
| Trang Admin | `http://127.0.0.1:8081` |
| Đăng ký tài khoản Admin | `http://127.0.0.1:8081/register` |
| WebSocket cho Game Client | `ws://127.0.0.1:8080/ws/matchmaking` |
| API tự đăng ký của Game Logic Server | `https://<proxy-noi-bo>/api/internal/servers/register` |

Tài khoản đăng nhập đầu tiên lấy từ `ADMIN_INIT_USER` và `ADMIN_INIT_PASSWORD`. Cách dùng trang Admin nằm trong [Hướng dẫn trang Admin](../admin.md).

Đặt proxy TLS nội bộ trước Admin API khi Game Logic Server kết nối từ môi trường phát triển. Dùng HTTPS cho các callback đã đăng ký và cấu hình CA phù hợp cho cả hai phía. Xem [luồng đăng ký và xác thực](../game-logic-server/registration.md).
