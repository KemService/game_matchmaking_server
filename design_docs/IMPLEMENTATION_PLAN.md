# Implementation Plan — game_matchmaking_server

Lộ trình dành cho coding agent triển khai repo `KemNetServices/game_matchmaking_server` từ đầu. Đọc trước `docs/DESIGN.md`, `docs/API_CONTRACTS.md`, `docs/DATABASE_AND_CONFIG.md`.

## Nguyên tắc làm việc

- Làm tuần tự theo các bước của Phase 1; sau mỗi bước chạy `go build ./...` và `go test ./...`.
- Không tự đổi tên trường, endpoint, mã lỗi, tên key Redis đã đặc tả. Nếu phát hiện mâu thuẫn giữa các tài liệu, ưu tiên `API_CONTRACTS.md` và `DATABASE_AND_CONFIG.md`, và ghi lại quyết định trong `README.md` mục "Ghi chú triển khai".
- Không hardcode secret; mọi cấu hình qua biến môi trường.
- Không thêm cơ chế gia hạn định kỳ/heartbeat định kỳ từ Game Logic Server.
- Chỉ báo Phase 1 hoàn thành khi **toàn bộ** checklist nghiệm thu ở mục 3 đạt, kèm log/bằng chứng chạy thật.

---

## 1. Phase 1 (MVP) — chạy end-to-end bằng `docker compose up`

### Bước 0. Khởi tạo repo

- `go mod init github.com/KemNetServices/game_matchmaking_server` (Go ≥ 1.24).
- Thêm `LICENSE` (Apache-2.0), `.gitignore` (Go + Node), `.dockerignore`, `README.md` khung, copy bộ tài liệu này vào `docs/`, `.env.example`, `proto/user_auth.proto`.
- Thư viện gợi ý: `github.com/coder/websocket` (WebSocket), `github.com/jackc/pgx/v5` (PostgreSQL), `github.com/redis/go-redis/v9` (Redis), `google.golang.org/grpc`, `google.golang.org/protobuf`, `github.com/oklog/ulid/v2` (ULID), `golang.org/x/crypto/argon2`, `github.com/googleforgames/open-match2/v2` (protobuf của Open Match 2). Router HTTP dùng `net/http` của thư viện chuẩn.

### Bước 1. Package dùng chung

- `internal/config`: đọc biến môi trường, giá trị mặc định đúng `DATABASE_AND_CONFIG.md` mục 4, kiểm tra biến bắt buộc, báo lỗi rõ ràng khi thiếu.
- `internal/logging` (slog JSON), `internal/ids` (ULID, token ngẫu nhiên, Registration Key), `internal/httpx` (envelope lỗi, middleware).
- Sinh code protobuf: `proto/user_auth.proto` → `internal/userauthpb`; proto của Open Match 2 → `internal/ompb` (hoặc import `github.com/googleforgames/open-match2/v2/pkg/pb`). `scripts/gen-proto.sh` + `make proto`.

### Bước 2. PostgreSQL & Redis

- `migrations/001_init.sql` đúng `DATABASE_AND_CONFIG.md` mục 1.
- `internal/storage/postgres`: kết nối, migration runner (bảng `schema_migrations`, advisory lock, embed file SQL), repository cho 5 bảng.
- `internal/storage/redisstore`: client (username/password), cache cấu hình, publish/subscribe `mm:events:config.changed`, khóa user, rate limit, cooldown, session.
- Unit test cho migration idempotent (chạy 2 lần) và cho các thao tác Redis (có thể dùng `miniredis` hoặc Redis trong Docker).

### Bước 3. `admin-api`

Theo `API_CONTRACTS.md` mục 4 và 5:

1. Seed `super_admin` từ `ADMIN_INIT_USER`/`ADMIN_INIT_PASSWORD`.
2. Auth: login/logout/me/change-password, cookie, CSRF header, giới hạn đăng nhập sai.
3. Games CRUD + validate `modes_json` + đồng bộ Redis + audit.
4. Registration Keys: tạo (trả key một lần), liệt kê, thu hồi.
5. Game Servers: CRUD thủ công, approve, ping, chuyển trạng thái hợp lệ.
6. Internal: `POST /api/internal/servers/register` (xác minh key, kiểm tra ngược health, upsert), `POST /api/internal/servers/deregister`.
7. Overview, Audit Logs.
8. `/healthz`, `/readyz`, cờ `-healthcheck`.
9. Khi khởi động: nạp toàn bộ game + máy chủ vào Redis, publish `{"entity":"all"}`.

### Bước 4. `admin-web` (React + TypeScript + Vite + Nginx)

- `web/admin/Dockerfile` multi-stage: build Vite → copy `dist` vào `nginx:1.27-alpine`.
- `web/admin/nginx.conf`:

```nginx
server {
    listen 80;
    server_name _;
    root /usr/share/nginx/html;
    index index.html;

    location = /healthz {
        access_log off;
        return 200 "ok\n";
    }

    location /api/ {
        proxy_pass http://admin-api:8082;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 30s;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }
}
```

- Các trang theo `DESIGN.md` mục 9. API client luôn gửi `credentials: "same-origin"` và `X-Requested-With: XMLHttpRequest`; `401` → chuyển `/login`.
- Form mode kiểm tra phía client theo schema (số nguyên, khoảng giá trị, `max_mmr_range >= initial_mmr_range`) và hiển thị lỗi từ API.

### Bước 5. `mmf`

- gRPC server `open_match2.MatchMakingFunctionService`, gom chunk, đọc cấu hình mode từ cache Redis.
- Cài đặt thuật toán ở `DATABASE_AND_CONFIG.md` mục 2.3, trả roster theo đội và extension `mm.result`.
- Unit test: 1v1 ghép đúng MMR; chưa đủ người thì không ghép; nới MMR theo thời gian chờ; 2v2 chia đội cân bằng; bot fill khi quá `max_wait_sec`; không ghép khác `region`; mode tắt thì không ghép.

### Bước 6. `director`

- Vòng lặp mỗi `DIRECTOR_INTERVAL_MS`, dùng `mm:director:cycle_lock`.
- Xác định các `(game_id, mode, region)` từ `mm:queues:active`, gọi `InvokeMatchmakingFunctions`.
- `internal/allocator`: lấy máy chủ `enabled` của `(game_id, region)` từ `mm:cfg:servers`, bỏ máy chủ cooldown, sắp theo `server_id`, gọi liveness `GET /internal/health` theo yêu cầu, rồi gọi `POST /internal/rooms/accept`, cooldown, đếm lỗi liên tiếp, tự offline máy chủ `auto` và `manual` khi đạt ngưỡng.
- Sinh `match_id`, `join_token`; gọi `POST /internal/rooms/accept`; publish kết quả lên `mm:match:result:{ticket_id}`.
- Xử lý không có máy chủ (kích hoạt lại + grace), `QUEUE_TIMEOUT`, game/mode bị tắt (mục 2.4 của `DATABASE_AND_CONFIG.md`).

### Bước 7. `frontend`

- WebSocket `/ws/matchmaking` theo `API_CONTRACTS.md` mục 1.
- `internal/auth/userauth`: interface + `GrpcUserAuthClient` + `HTTPUserAuthClient` (chọn theo `USER_SERVICE_PROTOCOL` khi `AUTH_MODE=enabled`).
- Tạo + kích hoạt ticket trên `om-core`, lưu trạng thái Redis, khóa 1 ticket/user, rate limit.
- Subscribe kết quả, đẩy `match_found`/`error`/`canceled`; hủy ticket khi đóng kết nối.

### Bước 8. `cmd/mock-game-server`

Đặc tả ở mục 2 bên dưới.

### Bước 9. Docker

- `Dockerfile` gốc (Go) với các target `frontend`, `admin-api`, `mmf`, `director`, `mock-game-server`; stage build `golang:1.24-alpine` (hoặc mới hơn), stage chạy `gcr.io/distroless/static-debian12:nonroot` hoặc `alpine` với user không phải root. Copy `migrations/` vào image `admin-api`.
- `docker-compose.yml` đúng `DESIGN.md` mục 12; `.env.example` đúng mẫu.
- `scripts/e2e.sh`: `docker compose --profile dev up -d --build`, chờ healthy, chạy test E2E, in kết quả, `docker compose --profile dev down -v`.

---

## 2. Đặc tả `cmd/mock-game-server`

Game Logic Server giả lập, chỉ dùng cho dev và E2E.

### 2.1. Khởi động

1. Đọc biến môi trường (mục 4.9 của `DATABASE_AND_CONFIG.md`).
2. Mở cổng control (`CONTROL_LISTEN_ADDR`) và cổng client giả lập (`MOCK_GS_CLIENT_LISTEN_ADDR`).
3. Nếu `MATCHMAKING_REGISTER_URL` và `MM_REGISTRATION_KEY` đều khác rỗng: gọi `POST {MATCHMAKING_REGISTER_URL}/api/internal/servers/register` với `Authorization: Bearer $MM_REGISTRATION_KEY` và body `{server_id, game_id, region, health_url, accept_url}`.
   - `201`/`200` → log `server_id` và `status`.
   - `422 SERVER_HEALTHCHECK_FAILED` hoặc lỗi mạng → thử lại mỗi 2s, tối đa `REGISTER_RETRY_MAX` lần, sau đó log lỗi (vẫn tiếp tục phục vụ để test có thể đăng ký thủ công).
   - `401`/`403`/`409` → log lỗi, không thử lại.
4. **Không** gửi bất kỳ heartbeat hay gia hạn định kỳ nào.

### 2.2. Control API (cổng 9000)

- `GET /internal/health`: kiểm tra `X-Game-Server-Secret` (sai → `401`). Trả `200`:

```json
{ "alive": true }
```

Nếu `MOCK_GS_FORCE_HEALTH_STATUS` được đặt là `dead` thì trả `{"alive": false}`.

- `POST /internal/rooms/accept`: kiểm tra secret; nhận dữ liệu lobby gồm `match_id`, `game_id`, `mode`, `region`, `player_count` và `players` cùng `join_token`. Nếu số phòng đã đạt `MAX_ROOMS` → từ chối với `{"accepted": false, "error_code": "SERVER_FULL", "reason": "server_full"}`, không tạo phòng và không lưu `join_token`. Ngược lại tạo phòng trong RAM, lưu mỗi `join_token` (bỏ qua bot) với thời hạn do mock tự chọn, `used=false`. Gọi lại cùng `match_id` → trả kết quả cũ, gồm cùng `client_host`, `client_port` và `token_ttl_seconds`. Khi chấp nhận, trả `200 {"accepted": true, "client_host": CLIENT_HOST, "client_port": CLIENT_PORT, "token_ttl_seconds": 60}`.

### 2.3. Client API giả lập (cổng 7777)

- `POST /join` với body `{ "join_token": "...", "user_id": "u_101" }` (`user_id` tùy chọn).
  - Hợp lệ (tồn tại, chưa hết hạn, chưa dùng, `user_id` khớp nếu có gửi) → đánh dấu đã dùng, `200`:

```json
{ "ok": true, "match_id": "m_...", "user_id": "u_101", "team": 1, "server_id": "mock-gs-01" }
```

  - Không tồn tại → `404 {"ok": false, "error": "TOKEN_NOT_FOUND"}`.
  - Hết hạn → `410 {"ok": false, "error": "TOKEN_EXPIRED"}`.
  - Đã dùng → `409 {"ok": false, "error": "TOKEN_ALREADY_USED"}`.
  - `user_id` không khớp → `403 {"ok": false, "error": "USER_MISMATCH"}`.
- `GET /rooms`: danh sách phòng và trạng thái token (không in token đầy đủ, chỉ 6 ký tự đầu) để debug.
- `POST /debug/rooms/{match_id}/close`: đóng phòng, giảm `current_rooms` (để test).
- Dọn định kỳ (mỗi 10s): xóa token hết hạn; đóng phòng không còn ai vào sau `token_ttl_seconds + 30`s.

### 2.4. Tắt êm

Nhận `SIGTERM`/`SIGINT`: nếu `DEREGISTER_ON_SHUTDOWN=true` và đã tự đăng ký thành công → gọi `POST {MATCHMAKING_REGISTER_URL}/api/internal/servers/deregister` với `{"server_id": ...}` (timeout 3s), rồi dừng HTTP server trong tối đa 5s và thoát 0.

---

## 3. Checklist nghiệm thu E2E cho Phase 1

Môi trường: `cp .env.example .env`, điền secret, `docker compose --profile dev up -d --build`. Test tự động trong `test/e2e` (build tag `e2e`) hoặc `scripts/e2e.sh`, dùng HTTP client cho Admin API (qua `http://127.0.0.1:8081`) và WebSocket client cho `ws://127.0.0.1:8080/ws/matchmaking`, `AUTH_MODE=disabled`.

### 3.1. Hạ tầng

- [ ] E2E-01: `docker compose up -d` khởi động đủ 8 container; `postgres`, `redis`, `admin-api` healthy; `curl http://127.0.0.1:8080/healthz` và `curl http://127.0.0.1:8081/healthz` trả 200.
- [ ] E2E-02: Migration chạy được và chạy lại an toàn (`docker compose restart admin-api` không lỗi); có đủ 5 bảng.
- [ ] E2E-03: Tài khoản `super_admin` được seed; đăng nhập lại sau restart vẫn dùng mật khẩu đã đổi (seed không ghi đè).
- [ ] E2E-04: `om-core` kết nối được Redis có mật khẩu (log không có lỗi AUTH).

### 3.2. Admin Auth

- [ ] E2E-05: `POST /api/admin/auth/login` đúng → `200`, cookie có `HttpOnly` và `SameSite=Strict`; `GET /auth/me` trả user.
- [ ] E2E-06: Sai mật khẩu → `401 INVALID_CREDENTIALS`; sai quá `ADMIN_LOGIN_MAX_FAILURES` lần → `429 RATE_LIMITED`.
- [ ] E2E-07: Gọi API khi chưa đăng nhập → `401 UNAUTHENTICATED`; `POST` thiếu `X-Requested-With` → `403 CSRF_HEADER_MISSING`.
- [ ] E2E-08: Logout → `204`, cookie cũ không dùng được nữa. Đổi mật khẩu → `204`, đăng nhập bằng mật khẩu mới thành công.

### 3.3. Quản lý game & cập nhật nóng

- [ ] E2E-09: Tạo game `game_demo_1v1` với mode `duel` (ví dụ trong `DATABASE_AND_CONFIG.md`) → `201`; `game_id` trùng → `409`; mode sai (`max_mmr_range < initial_mmr_range`) → `400 VALIDATION_ERROR`.
- [ ] E2E-10: Sửa mode qua `PUT` → key `mm:cfg:game:game_demo_1v1` trên Redis được cập nhật ngay, không cần restart service nào.
- [ ] E2E-11: Tắt game (`status=disabled`) → client `find_match` nhận `GAME_DISABLED`; bật lại → tìm trận được. Game không tồn tại → `GAME_NOT_FOUND`; mode không tồn tại → `INVALID_MODE`.

### 3.4. Registration Key & đăng ký máy chủ

- [ ] E2E-12: Tạo Registration Key cho `game_demo_1v1` (`auto_approve=true`) → `201` có `key` bắt đầu bằng `mm_reg_`; danh sách key không chứa `key`; DB chỉ có `key_hash`.
- [ ] E2E-13: Khởi động `mock-game-server` với key → tự đăng ký, `game_servers` có bản ghi `source=auto`, `status=enabled`; audit có `server.auto_register`.
- [ ] E2E-14: Đăng ký với key sai → `401 REGISTRATION_KEY_INVALID`; key đã thu hồi → `401 REGISTRATION_KEY_REVOKED`; key của game khác → `403 REGISTRATION_KEY_SCOPE_MISMATCH`; thiếu header → `401 REGISTRATION_KEY_MISSING`.
- [ ] E2E-15: Đăng ký với `health_url` không truy cập được, hoặc health trả `alive` khác `true` → `422 SERVER_HEALTHCHECK_FAILED`, không tạo bản ghi.
- [ ] E2E-16: Key `auto_approve=false` → máy chủ vào `pending`, không được chọn để cấp phòng; `POST .../approve` → `enabled`; approve lần hai → `409 INVALID_STATUS_TRANSITION`.
- [ ] E2E-17: Thêm máy chủ thủ công qua Admin → `source=manual`; tự đăng ký trùng `server_id` của máy chủ manual → `409 SERVER_ID_CONFLICT`.
- [ ] E2E-18: `POST /api/admin/servers/{id}/ping` trả `health.ok=true` khi mock server chạy; dừng mock server → ping trả `health.ok=false`.
- [ ] E2E-19: `docker compose stop mock-game-server` (gửi `SIGTERM`) với `DEREGISTER_ON_SHUTDOWN=true` → máy chủ `auto` chuyển `offline`. Khởi động lại → tự đăng ký lại, về `enabled`.
- [ ] E2E-20: Tắt đột ngột mock server (`docker kill`, không deregister). Tạo liên tục các lobby: sau `SERVER_OFFLINE_FAILURE_THRESHOLD` lần health lỗi liên tiếp, máy chủ `auto` chuyển `offline` và có audit `server.auto_offline`; giữa các lần lỗi máy chủ có cooldown (xuất hiện trong `cooldown_servers` của overview). Máy chủ `manual` trong cùng tình huống cũng chuyển `offline`. Ping thành công hoặc Admin đổi trạng thái đưa máy chủ `manual` đang `offline` về `enabled`.

### 3.5. Tìm trận & vào phòng

- [ ] E2E-21: Hai client kết nối WebSocket, gửi `find_match` với `user_data` có `mmr` lần lượt 1000 và 1050 → mỗi client nhận `queued` có `ticket_id`.
- [ ] E2E-22: Trong vài giây, cả hai nhận `match_found` cùng `match_id`, `server_id=mock-gs-01`, `join_token` khác nhau, `expires_at` khoảng 60s sau, `team` lần lượt 1 và 2.
- [ ] E2E-23: Mỗi client gọi `POST http://127.0.0.1:7777/join` với `join_token` của mình → `200 ok=true`. Gọi lại cùng token → `409 TOKEN_ALREADY_USED`. Token bịa → `404 TOKEN_NOT_FOUND`.
- [ ] E2E-24: `join_token` quá thời hạn do mock game server chọn mới dùng → `410 TOKEN_EXPIRED`. `expires_at` trong `match_found` khớp với `token_ttl_seconds` mà mock trả về; nếu mock không trả `token_ttl_seconds` thì `expires_at` là `null`.
- [ ] E2E-25: Khi `AUTH_MODE=enabled`, token không hợp lệ → `INVALID_TOKEN` và đóng kết nối; tài khoản bị ban → `USER_BANNED` và đóng kết nối; payload thiếu `game_id` → `INVALID_PAYLOAD`. Khi `AUTH_MODE=disabled`, `find_match` thiếu `user_data` → `INVALID_PAYLOAD`.
- [ ] E2E-26: Cùng `user_id` gửi `find_match` lần hai trên kết nối khác → `ALREADY_IN_QUEUE`. Sau khi hủy ticket đầu, tìm lại được.
- [ ] E2E-27: `cancel_match` → `canceled` với `reason=client_cancel`; sau đó người chơi khác tìm trận không bị ghép với người đã hủy.
- [ ] E2E-28: Client đóng kết nối khi đang chờ → ticket bị hủy; client khác cùng `user_id` tìm trận được ngay (khóa đã được giải phóng).
- [ ] E2E-29: Một client chờ một mình quá `max_wait_sec` (mode không bot fill) → nhận `error` `QUEUE_TIMEOUT`.
- [ ] E2E-30: Không có máy chủ `enabled` nào cho game/region: hai client được ghép nhưng không cấp được phòng → sau `NO_SERVER_REQUEUE_GRACE_SEC` nhận `NO_SERVER_AVAILABLE`.
- [ ] E2E-31: Gửi `find_match` vượt `RATE_LIMIT_USER_PER_MIN` → `RATE_LIMITED`.
- [ ] E2E-32: Hai game khác nhau (`game_demo_1v1`, `game_demo_2`) hoặc hai region khác nhau: người chơi không bị ghép chéo.
- [ ] E2E-33: MMR lệch lớn (ví dụ 1000 và 1500, `initial_mmr_range=100`): chưa ghép ngay; sau khi nới tới mức đủ thì ghép (hoặc `QUEUE_TIMEOUT` nếu vượt `max_mmr_range`).
- [ ] E2E-34: Mode 2v2 (`team_count=2`, `players_per_team=2`): 4 client → một `match_found` chung, mỗi đội 2 người.

### 3.6. Giám sát & audit

- [ ] E2E-35: `GET /api/admin/overview` phản ánh số người đang chờ và trạng thái máy chủ.
- [ ] E2E-36: `GET /api/admin/audit-logs` có các hành động tạo game, tạo key, tự đăng ký, đăng nhập; không có mật khẩu/key trong `diff`.

### 3.7. Chất lượng repo

- [ ] E2E-37: `go vet ./...`, `go test ./...`, build `web/admin` (`npm run build`) đều thành công.
- [ ] E2E-38: `README.md` hướng dẫn chạy được từ đầu; `.env.example` đầy đủ; có `LICENSE` Apache-2.0.
- [ ] E2E-39: Không có secret thật trong repo; không có endpoint gia hạn/heartbeat định kỳ cho Game Logic Server.

---

## 4. Phase 2 — Gia cố production & mở rộng

Làm sau khi Phase 1 được nghiệm thu.

1. **Ready Check:** khi mode bật `ready_check_enabled`, sau khi MMF ghép xong, `frontend` gửi `ready_check` tới các client, chờ `ready_accept` trong `ready_check_timeout_sec`. Tất cả chấp nhận → cấp phòng. Có người từ chối/không phản hồi → người đó bị hủy (và phạt ở mục 3), những người còn lại được đưa lại hàng đợi giữ nguyên `queued_at`.
2. **Party/Squad:** ticket đại diện cho nhóm; thêm message `party_*`, lưu thành viên party, MMF không tách party giữa các đội; `VerifyPlayer` cho từng thành viên hoặc tin trưởng nhóm kèm danh sách đã xác thực.
3. **Dodge penalty:** đọc `attributes["penalty_until"]` từ `user_service`, thêm mã lỗi `PLAYER_PENALIZED`; ghi nhận hành vi bỏ trận qua API của `user_service` (cần thống nhất contract với `user_service`).
4. **Metrics:** `/metrics` Prometheus cho `frontend`, `admin-api`, `mmf`, `director` (số kết nối, ticket tạo/hủy, thời gian chờ, số match, tỷ lệ lỗi health/allocate, số máy chủ cooldown/offline).
5. **Grafana dashboard:** thời gian chờ trung bình/p95 theo game/mode, số người chờ, tỷ lệ thành công, tình trạng máy chủ game.
6. **Quản lý tài khoản Admin:** CRUD admin user, phân quyền chi tiết hơn, 2FA tùy chọn.
7. **Nhiều region MMF/Director:** tách director theo game/region; kiểm tra khóa chu kỳ khi chạy nhiều instance.
8. **Triển khai nhiều node (Kubernetes/Swarm):**
   - `frontend`: nhiều replica sau LB hỗ trợ WebSocket (không cần sticky session vì kết quả đi qua Pub/Sub theo `ticket_id`).
   - `om-core`: nhiều replica sau gRPC load balancing.
   - `mmf`: nhiều replica.
   - `director`: nhiều replica, khóa chu kỳ trên Redis bảo đảm chỉ một instance chạy mỗi chu kỳ.
   - Redis: Sentinel hoặc dịch vụ Redis managed; PostgreSQL: managed + backup định kỳ; cân nhắc tách Redis riêng cho Open Match 2 khi tải lớn.
   - TLS ở Ingress; `ADMIN_COOKIE_SECURE=true`; giới hạn `/api/internal/*` chỉ cho mạng nội bộ.
9. **Bảo mật bổ sung:** Registration Key theo từng region bắt buộc ở production, mTLS giữa `director` và Game Logic Server, `GAME_SERVER_SECRET` riêng cho từng game.
