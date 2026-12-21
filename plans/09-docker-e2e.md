# Bước 09 — Docker, README và nghiệm thu E2E

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 03 đến bước 08.

**Mục tiêu:** đóng gói toàn bộ cụm bằng Docker Compose, hoàn thiện hướng dẫn chạy, và kiểm tra Phase 1 theo checklist E2E-01 đến E2E-39.

## Tài liệu tham chiếu

- [docs/DESIGN.md](../docs/DESIGN.md), mục 10, 12 và 14
- [docs/IMPLEMENTATION_PLAN.md](../docs/IMPLEMENTATION_PLAN.md), bước 9 và mục 3
- [.env.example](../.env.example)

## File cần tạo hoặc sửa

| File | Trách nhiệm |
|---|---|
| `Dockerfile` | Multi-stage. Build bằng `golang:1.24-alpine` hoặc mới hơn. Target runtime: `frontend`, `admin-api`, `mmf`, `director`, `mock-game-server`. Runtime là `gcr.io/distroless/static-debian12:nonroot` hoặc Alpine với user không phải root. Image `admin-api` chứa `migrations/`. Binary hỗ trợ `-healthcheck`. |
| `docker-compose.yml` | Theo DESIGN mục 12. |
| `.dockerignore` | Kiểm tra lại để build context không chứa `.env`, `node_modules`, kết quả build. |
| `.env.example` | Đối chiếu với DATABASE_AND_CONFIG mục 4. Chỉ bổ sung biến còn thiếu; không đưa secret thật. |
| `README.md` | Hướng dẫn chạy từ đầu và mục "Ghi chú triển khai" nếu có quyết định khác tài liệu. |
| `scripts/e2e.sh` | Khởi động profile `dev`, chờ healthy, chạy test E2E, in kết quả, dọn môi trường. |
| `test/e2e/` | Test Go với build tag `e2e`, phủ checklist. |
| `Makefile` | `up`, `down`, `dev`, `e2e` gọi Docker Compose và script E2E. |

## Docker Compose

Service:

| Service | Cổng ra host |
|---|---|
| `postgres` | không |
| `redis` | không |
| `om-core` | không |
| `admin-api` | không |
| `admin-web` | `${ADMIN_WEB_BIND:-127.0.0.1}:${ADMIN_WEB_PORT:-8081}` |
| `mmf` | không |
| `director` | không |
| `frontend` | `${FRONTEND_PORT:-8080}` |
| `mock-game-server`, profile `dev` | `127.0.0.1:9000`, `127.0.0.1:7777` |

Điểm cần giữ:

- Image om-core: `${OM_CORE_IMAGE:-us-docker.pkg.dev/open-match-public-images/open-match2/om-core:latest}`.
- om-core dùng gRPC cổng `50581`, biến `OM_REDIS_WRITE_HOST`, `OM_REDIS_READ_HOST` và mật khẩu Redis.
- Redis chạy `--appendonly yes --requirepass`.
- PostgreSQL mount `./migrations` vào `/docker-entrypoint-initdb.d`.
- `admin-api` có healthcheck bằng `/app/admin-api -healthcheck`.
- `admin-web` chờ `admin-api` healthy.
- Biến môi trường truyền đúng như compose mẫu trong DESIGN.

## README

Ghi các nội dung:

- Yêu cầu Docker và Docker Compose v2.
- `cp .env.example .env`, đổi mật khẩu và secret.
- `docker compose up -d`.
- `docker compose --profile dev up -d` để chạy kèm mock-game-server.
- Trang Admin: `http://127.0.0.1:8081`, tài khoản lấy từ `ADMIN_INIT_USER` và `ADMIN_INIT_PASSWORD`.
- WebSocket: `ws://127.0.0.1:8080/ws/matchmaking`.
- `AUTH_MODE=mock` và ví dụ token `mock:u_101:1000`.
- Cách tạo game và Registration Key trên Admin, rồi điền `MOCK_GS_REGISTRATION_KEY`.
- Hướng dẫn tích hợp Game Logic Server: `/internal/health`, `/internal/rooms/allocate`, register và deregister.
- License Apache-2.0.

## E2E

Chuẩn bị: copy `.env.example` thành `.env`, điền secret, chạy `docker compose --profile dev up -d --build`. Admin API gọi qua `http://127.0.0.1:8081`. WebSocket dùng `ws://127.0.0.1:8080/ws/matchmaking`. `AUTH_MODE=mock`.

`scripts/e2e.sh`:

```sh
docker compose --profile dev up -d --build
# chờ healthy
go test -tags=e2e ./test/e2e/...
docker compose --profile dev down -v
```

Trên Windows, script có thể là bản PowerShell tương đương nếu môi trường không chạy được shell script; khi đó ghi cách chạy trong README.

### Hạ tầng

- [x] E2E-01: đủ 8 container khi chạy không kèm profile dev; `postgres`, `redis`, `admin-api` healthy; `/healthz` của cổng 8080 và 8081 trả 200.
- [x] E2E-02: restart `admin-api` không lỗi migration; có đủ 5 bảng.
- [x] E2E-03: seed `super_admin`; mật khẩu đã đổi vẫn dùng được sau restart.
- [x] E2E-04: log `om-core` không có lỗi AUTH với Redis.

### Admin Auth

- [x] E2E-05: login đúng trả 200, cookie `HttpOnly` và `SameSite=Strict`; `/auth/me` trả user.
- [x] E2E-06: sai mật khẩu → `401 INVALID_CREDENTIALS`; sai quá giới hạn → `429 RATE_LIMITED`.
- [x] E2E-07: chưa đăng nhập → `401 UNAUTHENTICATED`; POST thiếu `X-Requested-With` → `403 CSRF_HEADER_MISSING`.
- [x] E2E-08: logout → 204, cookie cũ hết hiệu lực; đổi mật khẩu → 204, đăng nhập bằng mật khẩu mới.

### Game và cập nhật nóng

- [x] E2E-09: tạo `game_demo_1v1` với mode `duel` → 201; trùng → 409; mode sai → `400 VALIDATION_ERROR`.
- [x] E2E-10: sửa mode cập nhật `mm:cfg:game:game_demo_1v1` ngay.
- [x] E2E-11: game disabled → `GAME_DISABLED`; game không tồn tại → `GAME_NOT_FOUND`; mode không tồn tại → `INVALID_MODE`.

### Registration Key và máy chủ

- [x] E2E-12: tạo key → 201, `key` bắt đầu bằng `mm_reg_`; danh sách không có `key`; DB chỉ có hash.
- [x] E2E-13: mock server tự đăng ký, `source=auto`, `status=enabled`; audit `server.auto_register`.
- [x] E2E-14: key sai, key thu hồi, key khác game, thiếu header trả đúng mã lỗi.
- [x] E2E-15: health kiểm tra ngược thất bại → `422 SERVER_HEALTHCHECK_FAILED`, không tạo bản ghi.
- [x] E2E-16: key `auto_approve=false` → `pending`; approve → `enabled`; approve lần hai → `409 INVALID_STATUS_TRANSITION`.
- [x] E2E-17: máy chủ thủ công có `source=manual`; tự đăng ký trùng id đó → `409 SERVER_ID_CONFLICT`.
- [x] E2E-18: ping trả `health.ok=true` khi mock chạy, `false` khi mock dừng.
- [x] E2E-19: dừng êm mock server → `offline`; khởi động lại → đăng ký lại và về `enabled`.
- [x] E2E-20: `docker kill` mock server; sau đủ số lần health lỗi liên tiếp, máy chủ auto thành `offline`, có audit `server.auto_offline`, có cooldown. Máy chủ manual chỉ cooldown.

### Tìm trận

- [x] E2E-21: hai client `mock:u_101:1000` và `mock:u_204:1050` nhận `queued`.
- [x] E2E-22: cả hai nhận `match_found` cùng `match_id`, `server_id=mock-gs-01`, `join_token` khác nhau, hạn khoảng 60 giây, team 1 và 2.
- [x] E2E-23: `/join` thành công; dùng lại → `409 TOKEN_ALREADY_USED`; token bịa → `404 TOKEN_NOT_FOUND`.
- [x] E2E-24: token quá hạn → `410 TOKEN_EXPIRED`.
- [x] E2E-25: `mock:invalid` → `INVALID_TOKEN`; `mock:banned:u_9` → `USER_BANNED`; thiếu `game_id` → `INVALID_PAYLOAD`.
- [x] E2E-26: cùng user tìm trận lần hai → `ALREADY_IN_QUEUE`; sau khi hủy thì tìm lại được.
- [x] E2E-27: `cancel_match` → `canceled`, `reason=client_cancel`; người đã hủy không bị ghép.
- [x] E2E-28: đóng kết nối khi đang chờ thì hủy ticket và giải phóng khóa.
- [x] E2E-29: chờ một mình quá `max_wait_sec`, mode không bot fill → `QUEUE_TIMEOUT`.
- [x] E2E-30: không có máy chủ enabled → sau grace nhận `NO_SERVER_AVAILABLE`.
- [x] E2E-31: vượt `RATE_LIMIT_USER_PER_MIN` → `RATE_LIMITED`.
- [x] E2E-32: khác game hoặc khác region thì không ghép chéo.
- [x] E2E-33: MMR 1000 và 1500 với `initial_mmr_range=100` chưa ghép ngay; ghép sau khi nới đủ, hoặc `QUEUE_TIMEOUT` nếu vượt `max_mmr_range`.
- [x] E2E-34: mode 2v2, 4 client nhận cùng match, mỗi đội 2 người.

### Giám sát và chất lượng

- [x] E2E-35: overview phản ánh người chờ và trạng thái máy chủ.
- [x] E2E-36: audit có tạo game, tạo key, tự đăng ký, đăng nhập; `diff` không chứa mật khẩu hoặc key.
- [x] E2E-37: `go vet ./...`, `go test ./...`, `npm run build` của `web/admin` thành công.
- [x] E2E-38: README hướng dẫn chạy được; `.env.example` đầy đủ; LICENSE Apache-2.0.
- [x] E2E-39: không có secret thật trong repo; không có endpoint heartbeat định kỳ cho Game Logic Server.

## Bảo mật khi đóng gói

- Container chạy bằng user không phải root.
- `postgres`, `redis`, `om-core`, `mmf`, `director`, `admin-api` không publish cổng ra host.
- `.env` không được commit.

## Điều kiện hoàn thành

- [x] `docker compose up -d --build` khởi động cụm.
- [x] Profile `dev` chạy mock-game-server.
- [x] README đủ hướng dẫn vận hành và tích hợp.
- [x] Toàn bộ E2E-01 đến E2E-39 đạt, có log kết quả.
- [x] Phase 1 chỉ được báo hoàn thành khi checklist trên đạt.

## Kiểm tra

```sh
go vet ./...
go test ./...
docker compose --profile dev up -d --build
go test -tags=e2e ./test/e2e/...
```

Trong `web/admin`:

```sh
npm run build
```
