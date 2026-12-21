# game_matchmaking_server

Matchmaking Server dùng chung cho nhiều game, dựa trên Open Match 2. Repo gồm các dịch vụ Go `frontend`, `admin-api`, `mmf`, `director` và trang web Admin.

Mã nguồn được phát hành theo giấy phép [Apache-2.0](LICENSE).

## Tài liệu

- Thiết kế: [docs/DESIGN.md](docs/DESIGN.md)
- Hợp đồng API: [docs/API_CONTRACTS.md](docs/API_CONTRACTS.md)
- Cơ sở dữ liệu và cấu hình: [docs/DATABASE_AND_CONFIG.md](docs/DATABASE_AND_CONFIG.md)
- Lộ trình triển khai: [docs/IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md)
- Mẫu biến môi trường: [.env.example](.env.example)

## Yêu cầu

- Docker và Docker Compose v2
- Go 1.26 hoặc mới hơn (chỉ cần khi build ngoài Docker)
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

4. Dừng cụm:

   ```sh
   docker compose down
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
- Tài khoản đầu tiên là root (`super_admin`), có quyền read và write. Người khác đăng ký tài khoản admin tại `http://127.0.0.1:8081/register`. Tài khoản mới ở trạng thái chờ duyệt và chỉ thấy thông báo "Tài khoản của bạn đang chờ duyệt" cho tới khi root duyệt.
- Root quản lý tài khoản tại trang "Danh sách tài khoản" và "Tài khoản chờ duyệt": duyệt, từ chối (xóa tài khoản chờ duyệt), phân quyền Read hoặc Read + Write, disable và bật lại tài khoản admin. Tài khoản chỉ có Read xem được dữ liệu và không thay đổi được dữ liệu.

### WebSocket cho Game Client

- Địa chỉ: `ws://127.0.0.1:8080/ws/matchmaking`.
- `AUTH_MODE=disabled` (mặc định): không xác thực. Client gửi `user_data` trong `find_match`, và server tự sinh `user_id` cho mỗi kết nối.

  ```json
  {"type":"find_match","game_id":"game_demo_1v1","mode":"duel","region":"ap-southeast","user_data":{"mmr":1000}}
  ```

- `AUTH_MODE=enabled`: xác thực với `user_service`. `find_match` đầu tiên của kết nối gửi `token`; các lần sau không cần gửi lại. Token không hợp lệ hoặc tài khoản bị ban thì server trả `INVALID_TOKEN` hoặc `USER_BANNED` và đóng kết nối.

  ```json
  {"type":"find_match","token":"<user_access_token>","game_id":"game_demo_1v1","mode":"duel","region":"ap-southeast"}
  ```

- `USER_SERVICE_PROTOCOL` chọn cách gọi `user_service`: `grpc` gọi `VerifyPlayer` tại `USER_SERVICE_ADDR`; `http` gọi `POST <USER_SERVICE_URL>/internal/users/authenticate`. Cả hai nhận `access_token` và `game_code` của game, rồi trả `valid`, `user_id`, `is_banned` và `user_data`.

## Tích hợp Game Logic Server

Game Logic Server tự cung cấp hai endpoint trong mạng nội bộ. `health_url` là URL đầy đủ nhận `GET` để kiểm tra máy chủ còn sống; `accept_url` là URL đầy đủ nhận `POST` để máy chủ nhận lobby. Hai URL này có thể dùng bất kỳ đường dẫn nào. Các đường dẫn `/internal/health` và `/internal/rooms/accept` dưới đây là đường dẫn mặc định của mock-game-server. Mọi request tới hai endpoint này phải có header `X-Game-Server-Secret: <GAME_SERVER_SECRET>`; sai hoặc thiếu secret thì trả `401`.

### `GET /internal/health`

Chỉ kiểm tra máy chủ còn sống. Khi còn sống, trả `200` với JSON:

```json
{"alive": true}
```

Không trả lời, timeout, lỗi kết nối, HTTP khác `200`, JSON không hợp lệ hoặc `alive` khác `true` thì máy chủ bị coi là không còn sống.

### `POST /internal/rooms/accept`

Hỏi Game Logic Server có nhận lobby hay không. Request gồm `match_id`, `game_id`, `mode`, `region`, `player_count` và `players[{user_id, team, join_token, is_bot}]`. Request không chứa `token_ttl_seconds`. Khi chấp nhận, Game Logic Server tạo phòng, tự chọn thời hạn và lưu mỗi `join_token` trong RAM theo thời hạn đó, rồi trả:

```json
{"accepted": true, "client_host": "127.0.0.1", "client_port": 7777, "token_ttl_seconds": 60}
```

`client_host` và `client_port` là bắt buộc khi chấp nhận, và được gửi cho client dưới dạng `server_host` và `server_port` trong `match_found`. `token_ttl_seconds` là tùy chọn; thiếu hoặc không hợp lệ nghĩa là `join_token` không giới hạn thời hạn, khi đó `expires_at` của `match_found` là `null`.

Khi từ chối, Game Logic Server không tạo phòng và không lưu `join_token`, và trả `accepted: false` kèm `error_code` và `reason`:

```json
{"accepted": false, "error_code": "SERVER_FULL", "reason": "server_full"}
```

- `SERVER_FULL` hoặc `DRAINING`: director thử máy chủ tiếp theo, không đặt cooldown và không tăng bộ đếm lỗi.
- `INTERNAL_ERROR`, thiếu `error_code`, hoặc mã không thuộc danh sách: coi máy chủ đã chết, đặt cooldown và tăng bộ đếm lỗi liên tiếp.

Gọi lại cùng `match_id` phải trả kết quả như lần đầu, gồm cùng `client_host`, `client_port` và `token_ttl_seconds`. Khi người chơi vào phòng, kiểm tra `join_token` còn tồn tại, chưa hết hạn, chưa dùng và khớp `user_id` nếu có, rồi đánh dấu đã dùng.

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
  "health_url": "http://gs-sg-01:9000/internal/health",
  "accept_url": "http://gs-sg-01:9000/internal/rooms/accept"
}
```

`admin-api` gọi ngược `GET <health_url>` một lần để xác nhận máy chủ còn sống. Tạo mới trả `201`; đăng ký lại cùng `server_id` trả `200`.

Mỗi `health_url` chỉ được thuộc một máy chủ, và mỗi `accept_url` chỉ được thuộc một máy chủ, trên toàn bộ danh sách máy chủ. Hai URL cùng loại chỉ khác dấu `/` cuối hoặc chữ hoa/thường được coi là trùng. Tạo thủ công, sửa hoặc tự đăng ký với URL đã thuộc máy chủ khác trả `409 CONFLICT` với `details.field` là `health_url` hoặc `accept_url`. Đăng ký lại cùng `server_id` với URL của chính nó vẫn thành công.

Khi Admin tạo game, server tự sinh `game_id` dạng `game_` + ULID viết thường. Khi Admin thêm máy chủ thủ công, server tự sinh `server_id` dạng `srv_` + ULID viết thường. Hai ID này không sửa được. Máy chủ tự đăng ký vẫn gửi `server_id` của chính nó để đăng ký lại nhận ra cùng máy chủ.

### Hủy đăng ký khi tắt êm: `POST /api/internal/servers/deregister`

```http
POST /api/internal/servers/deregister
Authorization: Bearer mm_reg_<Registration Key>
Content-Type: application/json

{"server_id": "gs-sg-01"}
```

Máy chủ `auto` chuyển sang `offline`.

Game Logic Server không gửi heartbeat hay gia hạn định kỳ. Hệ thống phát hiện máy chủ chết bằng cách kiểm tra `GET /internal/health` và kết quả của `POST /internal/rooms/accept` khi cần cấp phòng: máy chủ lỗi bị cooldown, và máy chủ `auto` hoặc `manual` lỗi liên tiếp đủ `SERVER_OFFLINE_FAILURE_THRESHOLD` lần chuyển sang `offline`. Máy chủ đang `offline` trở lại `enabled` khi Admin bấm Ping và máy chủ còn sống, hoặc khi Admin đổi trạng thái sang `enabled`. Máy chủ `auto` còn trở lại khi tự đăng ký lại.

Chi tiết đầy đủ nằm trong [docs/API_CONTRACTS.md](docs/API_CONTRACTS.md), mục 3 và 4.

Ngoài tự đăng ký, Admin có thể thêm máy chủ thủ công trên trang Máy chủ game (`source=manual`).

## Kiểm tra build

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

## Lệnh build

```sh
go build ./...
make build
make vet
make up
make down
```

## Ghi chú triển khai

- `Dockerfile` dùng `golang:1.26-alpine` cho stage build vì `go.mod` yêu cầu Go 1.26. Runtime dùng `gcr.io/distroless/static-debian12:nonroot`.
- Migration được nhúng vào binary `admin-api` bằng `go:embed`, đồng thời thư mục `migrations/` được copy vào `/app/migrations` của image `admin-api`.
- Container `admin-web` chạy Nginx bằng user `nginx`. Binary Nginx có file capability `cap_net_bind_service` để vẫn lắng nghe cổng 80 như compose mẫu, và pid file nằm ở `/tmp/nginx.pid`.
- `OM_CACHE_TICKET_TTL_MS` mặc định là `3600000` (1 giờ), khác giá trị `600000` trong tài liệu. `frontend` đặt `expiration_time` của ticket bằng hiện tại cộng `TICKET_STATE_TTL_SEC` (mặc định 900 giây). `om-core` từ chối `CreateTicket` khi `expiration_time` vượt quá `now + OM_CACHE_TICKET_TTL_MS`, nên giới hạn này phải lớn hơn hoặc bằng `TICKET_STATE_TTL_SEC * 1000`.
- `director` gửi địa chỉ MMF cho `om-core` với `host` dạng `http://mmf`. `om-core` phân tích địa chỉ bằng `url.Parse("<host>:<port>")`; nếu `host` chỉ là `mmf` như mô tả trong `docs/DESIGN.md` mục 13, `mmf` bị hiểu là scheme và `om-core` báo `Failed to connect to MMF`. Dạng có `http://` khớp với ví dụ trong tài liệu API của Open Match 2 và giữ kết nối gRPC không TLS.
- `mmf` dừng đọc stream request khi đã nhận đủ `num_chunks` chunk. `om-core` không đóng phía gửi của stream sau khi gửi hết chunk, nên nếu MMF chờ EOF thì lời gọi `InvokeMatchmakingFunctions` bị treo tới khi hết thời gian chờ.
- Trong `.env.example`, chú thích của `USER_SERVICE_ADDR` và `REGISTRATION_ALLOWED_CONTROL_CIDRS` được đặt ở dòng phía trên. Docker Compose giữ lại chú thích cùng dòng khi giá trị để trống, khiến `admin-api` nhận giá trị CIDR không hợp lệ và dừng khi khởi động.

## Giấy phép

Apache-2.0. Xem [LICENSE](LICENSE).
