# game_matchmaking_server

Matchmaking Server dùng chung cho nhiều game, dựa trên Open Match 2. Repo gồm các dịch vụ Go `frontend`, `admin-api`, `mmf`, `director`, `mock-game-server` và trang web Admin.

Mã nguồn được phát hành theo giấy phép [Apache-2.0](LICENSE).

## Tài liệu

- Thiết kế: [docs/DESIGN.md](docs/DESIGN.md)
- Hợp đồng API: [docs/API_CONTRACTS.md](docs/API_CONTRACTS.md)
- Cơ sở dữ liệu và cấu hình: [docs/DATABASE_AND_CONFIG.md](docs/DATABASE_AND_CONFIG.md)
- Lộ trình triển khai: [docs/IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md)
- Kế hoạch theo từng bước: [plans/README.md](plans/README.md)
- Mẫu biến môi trường: [.env.example](.env.example)

## Yêu cầu

- Docker và Docker Compose v2
- Go 1.26 hoặc mới hơn (chỉ cần khi build hoặc chạy test ngoài Docker)
- Node.js 24 (chỉ cần khi build trang Admin ngoài Docker)
- `make` để dùng các lệnh chung trong `Makefile` (tùy chọn)

## Chạy bằng Docker Compose

1. Tạo file cấu hình từ mẫu:

   ```sh
   cp .env.example .env
   ```

   Trên Windows PowerShell: `Copy-Item .env.example .env`.

2. Đổi các mật khẩu và secret trong `.env`: `POSTGRES_PASSWORD`, `REDIS_PASSWORD`, `ADMIN_INIT_PASSWORD` (tối thiểu 8 ký tự) và `GAME_SERVER_SECRET`. Không commit file `.env`.

3. Khởi động cụm:

   ```sh
   docker compose up -d
   ```

   Lệnh này chạy 8 container: `postgres`, `redis`, `om-core`, `admin-api`, `admin-web`, `mmf`, `director`, `frontend`.

4. Chạy kèm Game Logic Server giả lập để thử nghiệm:

   ```sh
   docker compose --profile dev up -d
   ```

5. Dừng cụm:

   ```sh
   docker compose --profile dev down
   ```

   Thêm `-v` nếu muốn xóa cả dữ liệu PostgreSQL và Redis.

Kiểm tra nhanh:

```sh
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8081/healthz
docker compose ps
```

### Trang Admin

- Địa chỉ: `http://127.0.0.1:8081`. Cổng này chỉ bind vào `127.0.0.1`; khi triển khai thật, đặt reverse proxy có TLS hoặc VPN phía trước.
- Tài khoản đăng nhập đầu tiên lấy từ `ADMIN_INIT_USER` và `ADMIN_INIT_PASSWORD`. Tài khoản chỉ được tạo khi bảng `admin_users` còn trống, nên đổi `ADMIN_INIT_PASSWORD` về sau không ghi đè mật khẩu đã đổi trên trang Admin.

### WebSocket cho Game Client

- Địa chỉ: `ws://127.0.0.1:8080/ws/matchmaking`.
- Khi `AUTH_MODE=mock`, token người chơi có dạng `mock:<user_id>:<mmr>`, ví dụ `mock:u_101:1000`. Token `mock:invalid` bị từ chối với `INVALID_TOKEN`, token `mock:banned:<user_id>` bị từ chối với `USER_BANNED`.
- Ví dụ message tìm trận:

  ```json
  {"type":"find_match","token":"mock:u_101:1000","game_id":"game_demo_1v1","mode":"duel","region":"ap-southeast"}
  ```

- Khi dùng hệ thống tài khoản thật, đặt `AUTH_MODE=grpc` và `USER_SERVICE_ADDR`.

### Chạy mock-game-server với tự đăng ký

`mock-game-server` chỉ tự đăng ký khi có Registration Key.

1. Đăng nhập trang Admin, tạo game `game_demo_1v1` với mode `duel` (ví dụ `modes_json` trong [docs/DATABASE_AND_CONFIG.md](docs/DATABASE_AND_CONFIG.md)).
2. Trong tab Registration Keys của game, tạo key với `auto_approve=true` và sao chép key. Key chỉ hiển thị một lần.
3. Điền key vào `MOCK_GS_REGISTRATION_KEY` trong `.env`.
4. Tạo lại container mock:

   ```sh
   docker compose --profile dev up -d --force-recreate mock-game-server
   ```

5. Máy chủ `mock-gs-01` xuất hiện ở trang Máy chủ game với `source=auto` và `status=enabled`.

Cổng của mock server trên host: control `127.0.0.1:9000`, client giả lập `127.0.0.1:7777` (`POST /join` để kiểm tra `join_token`).

## Tích hợp Game Logic Server

Game Logic Server tự cung cấp hai endpoint trên `control_url`, trong mạng nội bộ. Mọi request tới hai endpoint này phải có header `X-Game-Server-Secret: <GAME_SERVER_SECRET>`; sai hoặc thiếu secret thì trả `401`.

### `GET /internal/health`

Trả `200` với JSON:

```json
{
  "server_id": "mock-gs-01",
  "game_id": "game_demo_1v1",
  "status": "ready",
  "current_rooms": 1,
  "max_rooms": 50,
  "cpu_percent": 0.5
}
```

`server_id` phải trùng với `server_id` đã đăng ký. Chỉ `status` bằng `"ready"` mới được chọn để cấp phòng.

### `POST /internal/rooms/allocate`

Request gồm `match_id`, `game_id`, `mode`, `region`, `players[{user_id, team, join_token, is_bot}]` và `token_ttl_seconds`. Game Logic Server tạo phòng, lưu mỗi `join_token` trong RAM cùng thời hạn, và trả:

```json
{"accepted": true, "client_host": "127.0.0.1", "client_port": 7777}
```

Khi đầy phòng, trả `409` với `{"accepted": false, "reason": "server_full"}`. Gọi lại cùng `match_id` phải trả kết quả như lần đầu. Khi người chơi vào phòng, kiểm tra `join_token` còn tồn tại, chưa hết hạn, chưa dùng và khớp `user_id` nếu có, rồi đánh dấu đã dùng.

### Tự đăng ký: `POST /api/internal/servers/register`

Gọi một lần khi khởi động, tới `http://admin-api:8082` trong mạng nội bộ hoặc qua `http://127.0.0.1:8081`:

```http
POST /api/internal/servers/register
Authorization: Bearer mm_reg_<Registration Key>
Content-Type: application/json

{
  "server_id": "gs-sg-01",
  "game_id": "game_demo_1v1",
  "region": "ap-southeast",
  "client_host": "203.0.113.10",
  "client_port": 7777,
  "control_url": "http://gs-sg-01:9000",
  "max_rooms": 50
}
```

`admin-api` gọi ngược `GET <control_url>/internal/health` một lần để xác nhận máy chủ truy cập được. Tạo mới trả `201`; đăng ký lại cùng `server_id` trả `200`.

### Hủy đăng ký khi tắt êm: `POST /api/internal/servers/deregister`

```http
POST /api/internal/servers/deregister
Authorization: Bearer mm_reg_<Registration Key>
Content-Type: application/json

{"server_id": "gs-sg-01"}
```

Máy chủ `auto` chuyển sang `offline`.

Game Logic Server không gửi heartbeat hay gia hạn định kỳ. Hệ thống phát hiện máy chủ chết bằng cách kiểm tra `GET /internal/health` khi cần cấp phòng: máy chủ lỗi bị cooldown, và máy chủ `auto` lỗi liên tiếp đủ `SERVER_OFFLINE_FAILURE_THRESHOLD` lần chuyển sang `offline`.

Chi tiết đầy đủ nằm trong [docs/API_CONTRACTS.md](docs/API_CONTRACTS.md), mục 3 và 4.

Ngoài tự đăng ký, Admin có thể thêm máy chủ thủ công trên trang Máy chủ game (`source=manual`).

## Kiểm thử

```sh
go build ./...
go vet ./...
go test ./...
```

Build trang Admin:

```sh
cd web/admin
npm ci
npm run build
```

### Nghiệm thu E2E

Bộ test trong `test/e2e` (build tag `e2e`) kiểm tra checklist E2E-01 đến E2E-39 của Phase 1 trên cụm Docker Compose thật.

Linux, macOS hoặc Git Bash:

```sh
sh scripts/e2e.sh
```

Windows PowerShell:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/e2e.ps1
```

Hoặc dùng `make e2e`.

Script tạo file cấu hình tạm từ `.env.example` với mật khẩu sinh ngẫu nhiên, khởi động cụm với profile `dev` trong Compose project riêng `game_matchmaking_server_e2e`, chờ các service healthy, chạy `go test -tags=e2e ./test/e2e/...`, in kết quả từng mục, ghi log vào `e2e-results.log`, rồi dừng cụm và xóa volume của project E2E. File `.env` và dữ liệu của cụm chạy thông thường không bị thay đổi. Các cổng 8080, 8081, 9000 và 7777 phải còn trống khi chạy E2E.

## Lệnh build

```sh
go build ./...
make build
make test
make vet
make up
make dev
make down
make e2e
```

## Ghi chú triển khai

- `Dockerfile` dùng `golang:1.26-alpine` cho stage build vì `go.mod` yêu cầu Go 1.26. Runtime dùng `gcr.io/distroless/static-debian12:nonroot`.
- Migration được nhúng vào binary `admin-api` bằng `go:embed`, đồng thời thư mục `migrations/` được copy vào `/app/migrations` của image `admin-api`.
- Container `admin-web` chạy Nginx bằng user `nginx`. Binary Nginx có file capability `cap_net_bind_service` để vẫn lắng nghe cổng 80 như compose mẫu, và pid file nằm ở `/tmp/nginx.pid`.
- `OM_CACHE_TICKET_TTL_MS` mặc định là `3600000` (1 giờ), khác giá trị `600000` trong tài liệu. `frontend` đặt `expiration_time` của ticket bằng hiện tại cộng `TICKET_STATE_TTL_SEC` (mặc định 900 giây). `om-core` từ chối `CreateTicket` khi `expiration_time` vượt quá `now + OM_CACHE_TICKET_TTL_MS`, nên giới hạn này phải lớn hơn hoặc bằng `TICKET_STATE_TTL_SEC * 1000`.
- `director` gửi địa chỉ MMF cho `om-core` với `host` dạng `http://mmf`. `om-core` phân tích địa chỉ bằng `url.Parse("<host>:<port>")`; nếu `host` chỉ là `mmf` như mô tả trong `docs/DESIGN.md` mục 13, `mmf` bị hiểu là scheme và `om-core` báo `Failed to connect to MMF`. Dạng có `http://` khớp với ví dụ trong tài liệu API của Open Match 2 và giữ kết nối gRPC không TLS.
- `mmf` dừng đọc stream request khi đã nhận đủ `num_chunks` chunk. `om-core` không đóng phía gửi của stream sau khi gửi hết chunk, nên nếu MMF chờ EOF thì lời gọi `InvokeMatchmakingFunctions` bị treo tới khi hết thời gian chờ.
- Trong `.env.example`, chú thích của `USER_SERVICE_ADDR` và `REGISTRATION_ALLOWED_CONTROL_CIDRS` được đặt ở dòng phía trên. Docker Compose giữ lại chú thích cùng dòng khi giá trị để trống, khiến `admin-api` nhận giá trị CIDR không hợp lệ và dừng khi khởi động.
- `mock-game-server` dọn phòng và token hết hạn trong RAM mỗi 10 giây. Việc này chỉ diễn ra nội bộ, không gọi tới matchmaking server.

## Giấy phép

Apache-2.0. Xem [LICENSE](LICENSE).
