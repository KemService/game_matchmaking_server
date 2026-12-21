# Cài đặt và vận hành

Tài liệu này hướng dẫn chạy, kiểm tra, build và triển khai `game_matchmaking_server`.

Xem thêm:

- [Tích hợp Game Client](game-client.md)
- [Tích hợp Game Logic Server](game-logic-server.md)
- [Hướng dẫn trang Admin](admin.md)
- [Cấu hình](configuration.md)

## Kiến trúc

`game_matchmaking_server` là máy chủ tìm và ghép trận cho nhiều game. Mỗi game được phân biệt bằng `game_id`, và mỗi game có nhiều chế độ chơi (`mode`) và nhiều khu vực (`region`). Mỗi tổ hợp `(game_id, mode, region)` là một hàng đợi độc lập.

```mermaid
flowchart LR
    client["Game Client"]
    browser["Trình duyệt Admin"]
    usersvc["user_service bên ngoài"]
    gs["Game Logic Server"]

    subgraph cluster [Cụm Docker Compose]
        frontend["frontend<br/>WebSocket /ws/matchmaking"]
        adminweb["admin-web<br/>Nginx + React"]
        adminapi["admin-api"]
        omcore["om-core<br/>Open Match 2"]
        mmf["mmf"]
        director["director"]
        redis[("redis")]
        postgres[("postgres")]
    end

    client --> frontend
    browser --> adminweb
    adminweb --> adminapi
    frontend --> usersvc
    frontend --> omcore
    director --> omcore
    omcore --> mmf
    frontend --> redis
    director --> redis
    adminapi --> redis
    adminapi --> postgres
    director --> gs
    adminapi --> gs
    gs -->|"tự đăng ký"| adminweb
    client -.->|"vào phòng với join_token"| gs
```

Luồng chính:

1. Game Client mở WebSocket tới `frontend` và gửi `find_match`.
2. Khi `AUTH_MODE=enabled`, `frontend` xác thực người chơi với `user_service`.
3. `frontend` tạo ticket trên `om-core`.
4. `director` định kỳ yêu cầu `om-core` gọi `mmf` để ghép các ticket thành lobby.
5. `director` chọn Game Logic Server đang `enabled`, kiểm tra máy chủ còn sống, rồi yêu cầu máy chủ nhận lobby.
6. Game Logic Server tạo phòng và lưu `join_token` của từng người chơi.
7. `frontend` gửi `match_found` cho client, gồm địa chỉ Game Logic Server và `join_token`.
8. Client kết nối tới Game Logic Server bằng giao thức riêng của game và gửi `join_token`.

## Các container

`docker compose up -d` chạy 8 container:

| Container | Vai trò | Cổng mở ra host |
|---|---|---|
| `postgres` | PostgreSQL 16. Lưu tài khoản admin, game, Registration Key, máy chủ game và audit log. | Không |
| `redis` | Redis 7. Lưu ticket của Open Match 2, cache cấu hình, session Admin, rate limit, cooldown và Pub/Sub. | Không |
| `om-core` | Open Match 2. Quản lý ticket và gọi `mmf`. | Không |
| `admin-api` | REST API quản trị `/api/admin/*` và API tự đăng ký `/api/internal/servers/*`. Chạy migration và tạo tài khoản root đầu tiên. | Không |
| `admin-web` | Nginx phục vụ trang Admin và chuyển tiếp `/api/` sang `admin-api`. | `127.0.0.1:8081` |
| `mmf` | Áp dụng luật ghép trận theo cấu hình mode của từng game. | Không |
| `director` | Chạy vòng lặp ghép trận, chọn Game Logic Server, sinh `join_token` và gửi kết quả cho client. | Không |
| `frontend` | WebSocket cho Game Client tại `/ws/matchmaking`. | `8080` |

Cổng của `frontend` đổi bằng `FRONTEND_PORT`. Địa chỉ bind và cổng của `admin-web` đổi bằng `ADMIN_WEB_BIND` và `ADMIN_WEB_PORT`.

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
   - `GAME_SERVER_SECRET`, dùng chung với mọi Game Logic Server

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

## Truy cập

| Dịch vụ | Địa chỉ mặc định |
|---|---|
| Trang Admin | `http://127.0.0.1:8081` |
| Đăng ký tài khoản Admin | `http://127.0.0.1:8081/register` |
| WebSocket cho Game Client | `ws://127.0.0.1:8080/ws/matchmaking` |
| API tự đăng ký của Game Logic Server | `http://127.0.0.1:8081/api/internal/servers/register`, hoặc `http://admin-api:8082/api/internal/servers/register` trong mạng Docker |

Tài khoản đăng nhập đầu tiên lấy từ `ADMIN_INIT_USER` và `ADMIN_INIT_PASSWORD`. Cách dùng trang Admin nằm trong [Hướng dẫn trang Admin](admin.md).

## Dừng cụm

Dừng và xóa container, giữ lại dữ liệu PostgreSQL và Redis:

```sh
docker compose down
```

Hoặc:

```sh
make down
```

Dừng cụm và xóa cả dữ liệu trong volume `pg_data` và `redis_data`:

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
| `make proto` | Sinh code Go từ `proto/user_auth.proto` bằng `scripts/gen-proto.sh` |
| `make up` | Chạy `docker compose up -d --build` |
| `make down` | Chạy `docker compose down` |

## Cấu trúc thư mục

```text
game_matchmaking_server/
├── cmd/
│   ├── admin-api/             # API quản trị và API tự đăng ký
│   ├── director/              # Vòng lặp ghép trận và chọn máy chủ
│   ├── frontend/              # WebSocket cho Game Client
│   └── mmf/                   # Luật ghép trận
├── internal/                  # Package dùng chung của các dịch vụ Go
├── migrations/
│   ├── 001_init.sql           # Schema PostgreSQL
│   └── embed.go               # Nhúng migration vào binary admin-api
├── proto/
│   └── user_auth.proto        # Contract với user_service
├── web/
│   └── admin/                 # Trang Admin: React + TypeScript + Vite + Nginx
├── scripts/
│   └── gen-proto.sh           # Sinh code Go từ proto/
├── docs/                      # Tài liệu hướng dẫn sử dụng
├── .env.example               # Mẫu biến môi trường
├── Dockerfile                 # Build frontend, admin-api, mmf, director
├── docker-compose.yml
├── Makefile
├── LICENSE                    # Apache-2.0
└── README.md
```

## Ghi chú triển khai

- `Dockerfile` dùng `golang:1.26-alpine` cho stage build vì `go.mod` yêu cầu Go 1.26. Runtime dùng `gcr.io/distroless/static-debian12:nonroot`.
- Migration được nhúng vào binary `admin-api` bằng `go:embed`, đồng thời thư mục `migrations/` được copy vào `/app/migrations` của image `admin-api`. Thư mục `migrations/` cũng được mount vào `/docker-entrypoint-initdb.d` của container `postgres`.
- Container `admin-web` chạy Nginx bằng user `nginx`. Binary Nginx có file capability `cap_net_bind_service` để vẫn lắng nghe cổng 80 như compose mẫu, và pid file nằm ở `/tmp/nginx.pid`.
- `OM_CACHE_TICKET_TTL_MS` mặc định là `3600000` (1 giờ). `frontend` đặt `expiration_time` của ticket bằng hiện tại cộng `TICKET_STATE_TTL_SEC` (mặc định 900 giây). `om-core` từ chối `CreateTicket` khi `expiration_time` vượt quá `now + OM_CACHE_TICKET_TTL_MS`, nên giới hạn này phải lớn hơn hoặc bằng `TICKET_STATE_TTL_SEC * 1000`.
- `director` gửi địa chỉ MMF cho `om-core` với `host` dạng `http://mmf`. `om-core` phân tích địa chỉ bằng `url.Parse("<host>:<port>")`; nếu `host` chỉ là `mmf`, `mmf` bị hiểu là scheme và `om-core` báo `Failed to connect to MMF`. Dạng có `http://` khớp với ví dụ trong tài liệu API của Open Match 2 và giữ kết nối gRPC không TLS.
- `mmf` dừng đọc stream request khi đã nhận đủ `num_chunks` chunk. `om-core` không đóng phía gửi của stream sau khi gửi hết chunk, nên nếu MMF chờ EOF thì lời gọi `InvokeMatchmakingFunctions` bị treo tới khi hết thời gian chờ.
- Trong `.env.example`, chú thích của `USER_SERVICE_ADDR` và `REGISTRATION_ALLOWED_CONTROL_CIDRS` được đặt ở dòng phía trên. Docker Compose giữ lại chú thích cùng dòng khi giá trị để trống, khiến `admin-api` nhận giá trị CIDR không hợp lệ và dừng khi khởi động.
- `OM_CORE_IMAGE` mặc định dùng tag `latest`. Khi triển khai production, nên ghim một tag hoặc digest cụ thể.

## Bảo mật khi triển khai

- Cổng Admin mặc định chỉ bind vào `127.0.0.1`. Khi cho phép truy cập từ xa, đặt reverse proxy có TLS hoặc VPN phía trước, và đặt `ADMIN_COOKIE_SECURE=true` khi trang Admin chạy qua HTTPS.
- `postgres`, `redis`, `om-core`, `mmf`, `director` và `admin-api` không publish cổng ra host.
- Đặt TLS ở reverse proxy hoặc load balancer phía trước WebSocket của `frontend`, để Game Client dùng `wss://`.
- Không commit `.env`, mật khẩu, secret hoặc Registration Key.
- `REGISTRATION_ALLOWED_CONTROL_CIDRS` để trống nghĩa là cho phép mọi địa chỉ của `health_url` và `accept_url`. Chỉ để trống trong mạng tin cậy.
- Chỉ đặt `TRUST_PROXY_HEADERS=true` khi `frontend` nằm sau reverse proxy tin cậy.
- Redis dùng chung với `om-core`. Không chạy `FLUSHDB` hoặc `FLUSHALL` trên Redis này.
