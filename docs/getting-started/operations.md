# Vận hành và triển khai

[← Cài đặt và vận hành](../getting-started.md)

## Dừng cụm

Dừng và xóa container, giữ lại dữ liệu PostgreSQL và Redis:

```sh
docker compose down
```

Hoặc:

```sh
make down
```

Dừng cụm và xóa cả dữ liệu trong volume `postgres_data` và `redis_store`:

```sh
docker compose down -v
```

Lệnh có `-v` xóa toàn bộ tài khoản admin, game, Registration Key, máy chủ game và audit log.

## Kiểm tra sức khỏe

| Dịch vụ | Endpoint | Kết quả khi bình thường |
|---|---|---|
| `frontend` | `GET http://127.0.0.1:8080/healthz` | `200` với `{"status":"ok"}` |
| `frontend` | `GET http://127.0.0.1:8080/readyz` | `200` khi Redis và cấu hình đã sẵn sàng; `503` khi chưa sẵn sàng |
| `admin-web` | `GET http://127.0.0.1:8081/healthz` | `200` với nội dung `ok` |
| `admin-api` | `GET /healthz`, `GET /readyz` trên cổng nội bộ `8082` | `readyz` kiểm tra PostgreSQL và Redis |
| `mmf` | `GET /healthz`, `GET /readyz` trên cổng nội bộ `9102` | |
| `director` | `GET /healthz`, `GET /readyz` trên cổng nội bộ `9103` | |

Kiểm tra nhanh từ host:

```sh
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/readyz
curl http://127.0.0.1:8081/healthz
docker compose ps
```

Các cổng nội bộ không mở ra host. Có thể xem healthcheck của container bằng `docker compose ps`.

## Build

Build và kiểm tra các dịch vụ Go:

```sh
go build ./...
go vet ./...
```

Build trang Admin:

```sh
cd web/admin
npm ci
npm run build
```

Các lệnh trong `Makefile`:

| Lệnh | Tác dụng |
|---|---|
| `make build` | Build các binary Go vào thư mục `bin/` |
| `make vet` | Chạy `go vet ./...` |
| `make lint` | Chạy `go vet ./...` |
| `make up` | Chạy `docker compose up -d --build` |
| `make down` | Chạy `docker compose down` |

## Ghi chú triển khai

- `Dockerfile` dùng `golang:1.26-alpine` cho stage build vì `go.mod` yêu cầu Go 1.26. Runtime dùng `gcr.io/distroless/static-debian12:nonroot`.
- Migration được nhúng vào binary `admin-api` bằng `go:embed`, đồng thời thư mục `migrations/` được copy vào `/app/migrations` của image `admin-api`. Thư mục `migrations/` cũng được mount vào `/docker-entrypoint-initdb.d` của container `postgres`.
- Container `admin-web` chạy Nginx bằng user `nginx`. Binary Nginx có file capability `cap_net_bind_service` để vẫn lắng nghe cổng 80 như compose mẫu, và pid file nằm ở `/tmp/nginx.pid`.
- `OM_CACHE_TICKET_TTL_MS` mặc định là `3600000` (1 giờ). `frontend` đặt `expiration_time` của ticket bằng hiện tại cộng `TICKET_STATE_TTL_SEC` (mặc định 900 giây). `om-core` từ chối `CreateTicket` khi `expiration_time` vượt quá `now + OM_CACHE_TICKET_TTL_MS`, nên giới hạn này phải lớn hơn hoặc bằng `TICKET_STATE_TTL_SEC * 1000`.
- `director` gửi địa chỉ MMF cho `om-core` với `host` dạng `http://mmf`. `om-core` phân tích địa chỉ bằng `url.Parse("<host>:<port>")`; nếu `host` chỉ là `mmf`, `mmf` bị hiểu là scheme và `om-core` báo `Failed to connect to MMF`. Dạng có `http://` khớp với ví dụ trong tài liệu API của Open Match 2 và giữ kết nối gRPC không TLS.
- `mmf` dừng đọc stream request khi đã nhận đủ `num_chunks` chunk. `om-core` không đóng phía gửi của stream sau khi gửi hết chunk, nên nếu MMF chờ EOF thì lời gọi `InvokeMatchmakingFunctions` bị treo tới khi hết thời gian chờ.
- Trong `.env.example`, chú thích của `USER_SERVICE_SECRET` và `REGISTRATION_ALLOWED_CONTROL_CIDRS` được đặt ở dòng phía trên. Docker Compose giữ lại chú thích cùng dòng khi giá trị để trống, khiến `admin-api` nhận giá trị CIDR không hợp lệ và dừng khi khởi động.
- `OM_CORE_IMAGE` mặc định dùng tag `latest`. Khi triển khai production, nên ghim một tag hoặc digest cụ thể.

## Bảo mật khi triển khai

- Cổng Admin mặc định chỉ bind vào `127.0.0.1`. Khi cho phép truy cập từ xa, đặt reverse proxy có TLS hoặc VPN phía trước, và đặt `ADMIN_COOKIE_SECURE=true` khi trang Admin chạy qua HTTPS.
- `postgres`, `redis`, `om-core`, `mmf`, `director` và `admin-api` không publish cổng ra host.
- Đặt TLS ở reverse proxy hoặc load balancer phía trước WebSocket của `frontend`, để Game Client dùng `wss://`.
- Không commit `.env`, mật khẩu, secret hoặc Registration Key.
- `REGISTRATION_ALLOWED_CONTROL_CIDRS` để trống nghĩa là cho phép mọi địa chỉ của `health_url` và `accept_url`. Chỉ để trống trong mạng tin cậy.
- Chỉ đặt `TRUST_PROXY_HEADERS=true` khi `frontend` nằm sau reverse proxy tin cậy.
- Redis dùng chung với `om-core`. Không chạy `FLUSHDB` hoặc `FLUSHALL` trên Redis này.
