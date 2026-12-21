# API Contracts — game_matchmaking_server

Tài liệu này đặc tả **chính xác ở mức wire** mọi giao tiếp giữa các thành phần, để coding agent không phải tự đoán tên trường, mã HTTP hay mã lỗi. Mọi ví dụ dùng `game_id = "game_demo_1v1"`, `mode = "duel"`, `region = "ap-southeast"`.

## Mục lục

0. [Quy ước chung](#0-quy-ước-chung)
1. [Game Client ↔ frontend (WebSocket)](#1-game-client--frontend-websocket)
2. [frontend → user_service (gRPC)](#2-frontend--user_service-grpc)
3. [director / admin-api → Game Logic Server (HTTP/JSON)](#3-director--admin-api--game-logic-server-httpjson)
4. [Game Logic Server → admin-api: tự đăng ký (HTTP/JSON)](#4-game-logic-server--admin-api-tự-đăng-ký-httpjson)
5. [Admin Web ↔ admin-api (REST /api/admin/*)](#5-admin-web--admin-api-rest-apiadmin)
6. [Health endpoint của các service](#6-health-endpoint-của-các-service)

---

## 0. Quy ước chung

- JSON dùng `snake_case` cho tên trường. Thời gian dạng chuỗi là RFC 3339 UTC (`"2026-12-21T04:00:00Z"`); thời gian dạng số là Unix seconds (`expires_at`).
- Mọi HTTP API trả lỗi theo **một định dạng duy nhất**:

```json
{
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "client_port must be between 1 and 65535",
    "details": { "field": "client_port" }
  }
}
```

`details` là tùy chọn. `message` dành cho người đọc/log, client chỉ dựa vào `code`.
- Mọi response thành công trả JSON, trừ `204 No Content`.
- Định dạng định danh:
  - `game_id`, `mode`: `^[a-z0-9][a-z0-9_-]{1,63}$`
  - `region`: `^[a-z0-9][a-z0-9-]{0,63}$`
  - `server_id`: `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`
  - `ticket_id` (public, trả cho client): `tkt_` + ULID, ví dụ `tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW`
  - `match_id`: `m_` + ULID
  - `join_token`: 43 ký tự base64url (không padding)
  - Registration Key: `mm_reg_` + 43 ký tự base64url

---

## 1. Game Client ↔ frontend (WebSocket)

### 1.1. Kết nối

- URL: `wss://<host>/ws/matchmaking` (dev: `ws://localhost:8080/ws/matchmaking`).
- Chỉ dùng **text frame**, mỗi frame là một JSON object có trường `type`.
- Mỗi kết nối phục vụ **tối đa một ticket đang hoạt động**.
- Nếu `WS_ALLOWED_ORIGINS` khác `*`, `frontend` kiểm tra header `Origin` khi handshake.
- Client IP: nếu `TRUST_PROXY_HEADERS=true` thì lấy phần tử đầu của `X-Forwarded-For`, ngược lại lấy địa chỉ TCP.
- Kết nối không gửi message hợp lệ nào trong `WS_IDLE_TIMEOUT_SEC` giây (khi chưa có ticket) → server đóng kết nối với close code `1008`.
- Frame lớn hơn `WS_MAX_MESSAGE_BYTES` → server đóng kết nối với close code `1009`.
- Server gửi WebSocket ping định kỳ mỗi 20s; client trả pong ở tầng giao thức (thư viện tự làm). Ngoài ra có `ping`/`pong` ở tầng JSON.

### 1.2. Client → Server

#### `find_match`

```json
{
  "type": "find_match",
  "token": "<user_access_token>",
  "game_id": "game_demo_1v1",
  "mode": "duel",
  "region": "ap-southeast"
}
```

| Trường | Kiểu | Bắt buộc | Ghi chú |
|---|---|---|---|
| `type` | string | Có | `"find_match"` |
| `token` | string | Có | Access token của người chơi, chuyển nguyên văn sang `user_service`. |
| `game_id` | string | Có | |
| `mode` | string | Có | `mode_id` trong cấu hình game. |
| `region` | string | Không | Bỏ trống → `DEFAULT_REGION`. |

Mọi trường khác (ví dụ `user_id`, `mmr`) bị **bỏ qua**.

Thứ tự xử lý (dừng ở lỗi đầu tiên):

1. JSON sai / thiếu trường / sai định dạng → `INVALID_PAYLOAD`.
2. Rate limit IP → `RATE_LIMITED`.
3. Kết nối này đã có ticket đang hoạt động → `ALREADY_IN_QUEUE`.
4. Gọi `VerifyPlayer`: `valid=false` → `INVALID_TOKEN`; `is_banned=true` → `USER_BANNED`; lỗi gRPC/timeout → `INTERNAL_ERROR`.
5. Rate limit `user_id` → `RATE_LIMITED`.
6. `game_id` không tồn tại → `GAME_NOT_FOUND`; game `disabled` → `GAME_DISABLED`.
7. `mode` không có trong game hoặc `enabled=false` → `INVALID_MODE`; `region` sai định dạng → `INVALID_PAYLOAD`.
8. `SET mm:user_ticket:{game_id}:{user_id} NX` thất bại (đã có ticket ở kết nối khác) → `ALREADY_IN_QUEUE`.
9. `CreateTicket` + `ActivateTickets` trên `om-core`, lưu trạng thái ticket, trả `queued`.

Khi trả `error` cho `find_match`, kết nối **vẫn mở**.

#### `cancel_match`

```json
{
  "type": "cancel_match",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW"
}
```

- `ticket_id` tùy chọn; nếu có thì PHẢI trùng ticket của kết nối này.
- Ticket đang `queued` → `DeactivateTickets`, xóa khóa user và trạng thái → trả `canceled` với `reason="client_cancel"`.
- Không có ticket đang hoạt động, hoặc `ticket_id` không khớp → `error` `TICKET_NOT_FOUND`.
- Ticket đã `matched` (đã gửi `match_found`) → `error` `TICKET_NOT_FOUND` (không thể hủy sau khi đã có phòng).

#### `ping`

```json
{ "type": "ping" }
```

### 1.3. Server → Client

#### `queued`

```json
{
  "type": "queued",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "game_id": "game_demo_1v1",
  "mode": "duel",
  "region": "ap-southeast",
  "max_wait_sec": 60,
  "queued_at": 1797825600
}
```

#### `match_found`

```json
{
  "type": "match_found",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "match_id": "m_01JFG8W0ABCDEF0123456789AB",
  "game_id": "game_demo_1v1",
  "mode": "duel",
  "region": "ap-southeast",
  "server_id": "mock-gs-01",
  "server_host": "127.0.0.1",
  "server_port": 7777,
  "team": 1,
  "join_token": "<single_use_token>",
  "expires_at": 1797825660,
  "players": [
    { "user_id": "u_101", "team": 1, "is_bot": false },
    { "user_id": "u_204", "team": 2, "is_bot": false }
  ]
}
```

- `server_host`/`server_port`: lấy từ response `allocate` của Game Logic Server nếu có, nếu không lấy `client_host`/`client_port` đã đăng ký.
- `team`: đội của **người nhận** (đánh số từ 1).
- `expires_at`: thời điểm `join_token` hết hạn.
- `players`: danh sách người trong lobby (không chứa `join_token` của người khác).
- Sau khi gửi `match_found`, server giữ kết nối mở; client tự đóng khi chuyển sang Game Logic Server.

#### `canceled`

```json
{
  "type": "canceled",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "reason": "client_cancel"
}
```

`reason`: `"client_cancel"`.

#### `pong`

```json
{ "type": "pong", "server_time": 1797825600 }
```

#### `error`

```json
{
  "type": "error",
  "code": "ALREADY_IN_QUEUE",
  "message": "user already has an active ticket for this game",
  "ticket_id": null
}
```

`ticket_id` có giá trị khi lỗi liên quan tới một ticket đã vào hàng đợi (`QUEUE_TIMEOUT`, `NO_SERVER_AVAILABLE`, `GAME_DISABLED`, `TICKET_NOT_FOUND`).

### 1.4. Bảng mã lỗi WebSocket

| `code` | Khi nào | Ticket có bị hủy không |
|---|---|---|
| `INVALID_PAYLOAD` | JSON sai, thiếu trường bắt buộc, sai kiểu, `region` sai định dạng, `type` không hỗ trợ | Không tạo ticket |
| `INVALID_TOKEN` | `VerifyPlayer` trả `valid=false` | Không tạo ticket |
| `USER_BANNED` | `VerifyPlayer` trả `is_banned=true` | Không tạo ticket |
| `ALREADY_IN_QUEUE` | Kết nối đã có ticket, hoặc `(game_id, user_id)` đã có ticket ở kết nối khác | Không tạo ticket mới |
| `GAME_NOT_FOUND` | `game_id` không tồn tại | Không tạo ticket |
| `GAME_DISABLED` | Game đang `disabled` lúc tìm trận; hoặc game bị tắt khi ticket đang chờ (director hủy ticket) | Hủy nếu đang chờ |
| `INVALID_MODE` | `mode` không tồn tại hoặc `enabled=false` | Không tạo ticket |
| `RATE_LIMITED` | Vượt giới hạn theo IP hoặc `user_id` | Không tạo ticket |
| `NO_SERVER_AVAILABLE` | Lobby đã ghép nhưng không cấp được phòng sau `NO_SERVER_REQUEUE_GRACE_SEC` | Có |
| `QUEUE_TIMEOUT` | Ticket chờ quá `max_wait_sec` của mode | Có |
| `TICKET_NOT_FOUND` | `cancel_match` khi không có ticket đang chờ hoặc `ticket_id` không khớp | Không |
| `INTERNAL_ERROR` | Lỗi `user_service`, `om-core`, Redis... | Tùy; nếu đã tạo ticket thì dọn dẹp |

### 1.5. Đóng kết nối

- Client đóng kết nối (hoặc mất mạng) khi ticket còn `queued` → `frontend` coi như hủy: `DeactivateTickets`, xóa khóa user, xóa trạng thái ticket.
- `frontend` tắt êm (`SIGTERM`): gửi close code `1012` (Service Restart) cho các kết nối và hủy các ticket đang chờ của mình.

---

## 2. frontend → user_service (gRPC)

Định nghĩa đầy đủ ở `proto/user_auth.proto` (`package kem.user.v1`).

```protobuf
service UserAuthService {
  rpc VerifyPlayer(VerifyPlayerRequest) returns (VerifyPlayerResponse);
}

message VerifyPlayerRequest {
  string access_token = 1;
  string game_id = 2;
}

message VerifyPlayerResponse {
  bool valid = 1;
  string user_id = 2;
  bool is_banned = 3;
  double mmr = 4;
  map<string, string> attributes = 5;
}
```

Quy tắc phía `frontend`:

| Tình huống | Kết quả |
|---|---|
| gRPC OK, `valid=false` | `INVALID_TOKEN` |
| gRPC OK, `valid=true`, `is_banned=true` | `USER_BANNED` |
| gRPC OK, `valid=true`, `user_id` rỗng | `INTERNAL_ERROR` (log cảnh báo) |
| gRPC status `Unauthenticated` | `INVALID_TOKEN` |
| gRPC status khác, hoặc quá `USER_SERVICE_TIMEOUT_MS` | `INTERNAL_ERROR` |
| `mmr` = 0 và user_service không dùng MMR | Dùng nguyên giá trị 0 |

`attributes` được giữ lại trong bộ nhớ ticket để dùng ở Phase 2 (role, penalty...), Phase 1 không bắt buộc dùng.

### 2.1. `MockUserAuthClient` (`AUTH_MODE=mock`)

Dùng cùng interface `UserAuthClient` như client gRPC, không gọi mạng. Quy tắc phân tích `access_token`:

| Định dạng token | Kết quả |
|---|---|
| `mock:<user_id>:<mmr>` | `valid=true`, `user_id=<user_id>`, `mmr=<mmr>`, `is_banned=false`. Ví dụ `mock:u_101:1200`, `mock:player-7:987.5`. |
| `mock:<user_id>` | `valid=true`, `mmr = MOCK_AUTH_DEFAULT_MMR` (mặc định 1000). |
| `mock:banned:<user_id>` | `valid=true`, `user_id=<user_id>`, `is_banned=true`, `mmr=0`. |
| `mock:banned:<user_id>:<mmr>` | Như trên, với `mmr` chỉ định. |
| `mock:invalid` hoặc bất kỳ chuỗi nào khác | `valid=false`. |
| `<user_id>` không khớp `^[A-Za-z0-9_.-]{1,64}$`, hoặc `<mmr>` không phải số hữu hạn | `valid=false`. |

Lưu ý: `user_id` không được chứa dấu `:`. `user_id = "banned"` là hợp lệ trong dạng `mock:banned:banned`.

Khi `AUTH_MODE=grpc`: `USER_SERVICE_ADDR` bắt buộc; `USER_SERVICE_TLS=false` dùng kết nối plaintext (mạng nội bộ), `true` dùng TLS hệ thống.

---

## 3. director / admin-api → Game Logic Server (HTTP/JSON)

Game Logic Server PHẢI phục vụ 2 endpoint trên `control_url` (mạng nội bộ). Mọi request đều có header:

```http
X-Game-Server-Secret: <GAME_SERVER_SECRET>
```

Sai hoặc thiếu secret → Game Logic Server trả `401`.

### 3.1. `GET /internal/health`

Dùng bởi: `director` (khi chọn máy chủ), `admin-api` (kiểm tra ngược khi tự đăng ký, và nút Ping trên Admin). Timeout `HEALTHCHECK_TIMEOUT_MS` (mặc định 1500ms).

Response `200 OK`:

```json
{
  "server_id": "mock-gs-01",
  "game_id": "game_demo_1v1",
  "status": "ready",
  "current_rooms": 14,
  "max_rooms": 50,
  "cpu_percent": 38.5
}
```

| Trường | Kiểu | Bắt buộc | Ghi chú |
|---|---|---|---|
| `server_id` | string | Có | Phải trùng `server_id` đã đăng ký. |
| `game_id` | string | Không | Nếu có, phải trùng `game_id` đăng ký. |
| `status` | string | Có | `"ready"`, `"overloaded"` hoặc `"draining"`. Chỉ `"ready"` được chọn. |
| `current_rooms` | integer | Có | Số phòng đang chạy. |
| `max_rooms` | integer | Có | |
| `cpu_percent` | number | Không | Chỉ để hiển thị. |

Coi là **lỗi** (với `director`): timeout, lỗi kết nối, HTTP khác 200, JSON không hợp lệ, thiếu trường bắt buộc, `server_id` không khớp, `status != "ready"`, hoặc `current_rooms >= max_rooms`.

### 3.2. `POST /internal/rooms/allocate`

Dùng bởi `director`. Timeout `ALLOCATE_TIMEOUT_MS` (mặc định 3000ms).

Request:

```json
{
  "match_id": "m_01JFG8W0ABCDEF0123456789AB",
  "game_id": "game_demo_1v1",
  "mode": "duel",
  "region": "ap-southeast",
  "players": [
    { "user_id": "u_101", "team": 1, "join_token": "<token_a>", "is_bot": false },
    { "user_id": "u_204", "team": 2, "join_token": "<token_b>", "is_bot": false }
  ],
  "token_ttl_seconds": 60
}
```

| Trường | Kiểu | Ghi chú |
|---|---|---|
| `match_id` | string | Duy nhất. Gọi lại với cùng `match_id` PHẢI trả kết quả như lần đầu (idempotent). |
| `players[].team` | integer | Từ 1 đến `team_count`. |
| `players[].join_token` | string | Rỗng khi `is_bot=true`. |
| `players[].is_bot` | boolean | Phase 1 chỉ `true` khi mode bật `allow_bot_fill`. |
| `token_ttl_seconds` | integer | Mặc định 60. |

Response `200 OK` — chấp nhận:

```json
{
  "accepted": true,
  "client_host": "127.0.0.1",
  "client_port": 7777
}
```

`client_host`/`client_port` tùy chọn; nếu thiếu, `director` dùng giá trị đã đăng ký.

Response `200 OK` hoặc `409`/`503` — từ chối:

```json
{
  "accepted": false,
  "reason": "server_full"
}
```

`reason`: `"server_full"`, `"draining"`, `"internal_error"`.

Xử lý phía `director`: từ chối hoặc lỗi/timeout → tính là một lần lỗi của máy chủ (cooldown + tăng bộ đếm lỗi như health lỗi), rồi thử máy chủ ứng viên kế tiếp. Nếu `allocate` timeout, phòng có thể đã được tạo nhưng không ai vào; Game Logic Server NÊN tự dọn phòng không có ai vào sau `token_ttl_seconds` + 30s.

---

## 4. Game Logic Server → admin-api: tự đăng ký (HTTP/JSON)

Gọi tới `http://admin-api:8082` (trong mạng nội bộ) hoặc qua `admin-web` (`http://127.0.0.1:8081`), vì `admin-web` proxy cả `/api/internal/*`.

Lỗi của nhóm endpoint này dùng định dạng ở mục 0, với các `code`: `INVALID_PAYLOAD` (400), `REGISTRATION_KEY_MISSING` (401), `REGISTRATION_KEY_INVALID` (401), `REGISTRATION_KEY_REVOKED` (401), `REGISTRATION_KEY_SCOPE_MISMATCH` (403), `GAME_NOT_FOUND` (404), `SERVER_NOT_FOUND` (404), `SERVER_ID_CONFLICT` (409), `SERVER_HEALTHCHECK_FAILED` (422), `RATE_LIMITED` (429), `INTERNAL_ERROR` (500).

### 4.1. `POST /api/internal/servers/register`

Header:

```http
Authorization: Bearer mm_reg_<43 ký tự>
Content-Type: application/json
```

Request:

```json
{
  "server_id": "mock-gs-01",
  "game_id": "game_demo_1v1",
  "region": "ap-southeast",
  "client_host": "127.0.0.1",
  "client_port": 7777,
  "control_url": "http://mock-game-server:9000",
  "max_rooms": 50,
  "metadata": { "version": "1.0.0" }
}
```

| Trường | Kiểu | Bắt buộc | Ràng buộc |
|---|---|---|---|
| `server_id` | string | Có | Định dạng `server_id` ở mục 0. Nên ổn định qua các lần khởi động lại (ví dụ theo tên StatefulSet/hostname). |
| `game_id` | string | Có | Phải trùng phạm vi của key. |
| `region` | string | Không | Mặc định `DEFAULT_REGION`; nếu key giới hạn region thì phải trùng. |
| `client_host` | string | Có | IP hoặc hostname client dùng để vào phòng, 1–255 ký tự. |
| `client_port` | integer | Có | 1–65535. |
| `control_url` | string | Có | `http://` hoặc `https://`, không có path (hoặc chỉ `/`), không userinfo/query/fragment. |
| `max_rooms` | integer | Có | ≥ 1. |
| `metadata` | object | Không | JSON object tùy ý, lưu và hiển thị trên Admin. |

Xử lý:

1. Rate limit theo IP (`REGISTRATION_RATE_LIMIT_IP_PER_MIN`) → `429 RATE_LIMITED`.
2. Thiếu header → `401 REGISTRATION_KEY_MISSING`; không tìm thấy hash → `401 REGISTRATION_KEY_INVALID`; đã thu hồi → `401 REGISTRATION_KEY_REVOKED`.
3. Key thuộc game khác, hoặc key giới hạn region khác → `403 REGISTRATION_KEY_SCOPE_MISMATCH`.
4. Validate body → `400 INVALID_PAYLOAD`; `control_url` vi phạm `REGISTRATION_ALLOWED_CONTROL_CIDRS` → `400 INVALID_PAYLOAD`.
5. Game không tồn tại → `404 GAME_NOT_FOUND`.
6. `server_id` đã tồn tại với `source=manual` → `409 SERVER_ID_CONFLICT`.
7. `server_id` đã tồn tại với `source=auto` nhưng thuộc `game_id` khác → `409 SERVER_ID_CONFLICT`.
8. Kiểm tra ngược `GET <control_url>/internal/health` (kèm `X-Game-Server-Secret`, không theo redirect). Lỗi, hoặc `server_id` trong response khác request, hoặc `game_id` có trong response nhưng khác request → `422 SERVER_HEALTHCHECK_FAILED` với `details.reason`.
9. Upsert bản ghi `source=auto`:
   - Tạo mới: `status = enabled` nếu key `auto_approve=true`, ngược lại `pending` → `201 Created`.
   - Đăng ký lại `server_id` đã có (`auto`, cùng game): cập nhật `region`, `client_host`, `client_port`, `control_url`, `max_rooms`, `metadata`, `registration_key_id`, `last_registered_at`; trạng thái mới = `enabled`/`pending` theo key, **trừ khi** trạng thái hiện tại là `draining` hoặc `disabled` (Admin chủ động đặt) thì giữ nguyên → `200 OK`.
10. Cập nhật cache Redis, publish `mm:events:config.changed`, ghi audit `server.auto_register`.

Response `201`/`200`:

```json
{
  "server_id": "mock-gs-01",
  "game_id": "game_demo_1v1",
  "region": "ap-southeast",
  "source": "auto",
  "status": "enabled",
  "registered_at": "2026-12-21T04:10:00Z"
}
```

Nếu `status = "pending"`, máy chủ game vẫn chạy bình thường nhưng chưa nhận lobby cho tới khi Admin duyệt; không cần gọi lại register.

### 4.2. `POST /api/internal/servers/deregister`

Tùy chọn, gọi khi tắt êm. Header `Authorization: Bearer <Registration Key>` như trên.

Request:

```json
{ "server_id": "mock-gs-01" }
```

Response `200 OK`:

```json
{ "server_id": "mock-gs-01", "status": "offline" }
```

Quy tắc:

- Key phải hợp lệ, chưa thu hồi, và thuộc đúng `game_id` của máy chủ (và đúng region nếu key giới hạn) → nếu không `403 REGISTRATION_KEY_SCOPE_MISMATCH`.
- `server_id` không tồn tại → `404 SERVER_NOT_FOUND`.
- Máy chủ `source=manual` → `409 SERVER_ID_CONFLICT`.
- Đã `offline` → `200` (idempotent).
- Ghi audit `server.deregister`.

Không có endpoint gia hạn/heartbeat từ Game Logic Server.

---

## 5. Admin Web ↔ admin-api (REST /api/admin/*)

### 5.1. Quy ước

- Base path `/api/admin`, truy cập qua `admin-web` (cùng origin với SPA).
- Xác thực bằng cookie session `mm_admin_session`. SPA gọi `fetch(url, { credentials: "same-origin", headers: { "X-Requested-With": "XMLHttpRequest" } })`.
- Mọi request `POST`, `PUT`, `PATCH`, `DELETE` (kể cả login) PHẢI có header `X-Requested-With: XMLHttpRequest`; thiếu → `403 CSRF_HEADER_MISSING`.
- Chưa đăng nhập / session hết hạn → `401 UNAUTHENTICATED`.
- Không đủ quyền → `403 FORBIDDEN`.
- Phân trang: query `page` (bắt đầu từ 1, mặc định 1), `page_size` (mặc định 20, tối đa 100). Response danh sách:

```json
{ "items": [], "page": 1, "page_size": 20, "total": 0 }
```

Mã lỗi chung: `INVALID_JSON` (400), `VALIDATION_ERROR` (400), `UNAUTHENTICATED` (401), `INVALID_CREDENTIALS` (401), `CSRF_HEADER_MISSING` (403), `FORBIDDEN` (403), `NOT_FOUND` (404), `CONFLICT` (409), `INVALID_STATUS_TRANSITION` (409), `RATE_LIMITED` (429), `INTERNAL_ERROR` (500).

### 5.2. Kiểu dữ liệu dùng chung

```json
// AdminUser
{
  "id": "6f1c2a8e-3b4d-4e5f-8a9b-0c1d2e3f4a5b",
  "username": "admin",
  "role": "super_admin",
  "is_active": true,
  "created_at": "2026-12-21T04:00:00Z",
  "last_login_at": "2026-12-21T04:05:00Z"
}

// Mode (phần tử của modes)
{
  "mode_id": "duel",
  "display_name": "Duel 1v1",
  "enabled": true,
  "team_count": 2,
  "players_per_team": 1,
  "initial_mmr_range": 100,
  "expand_step": 50,
  "expand_interval_sec": 10,
  "max_mmr_range": 600,
  "max_wait_sec": 60,
  "allow_bot_fill": false,
  "ready_check_enabled": false,
  "ready_check_timeout_sec": 15
}

// Game
{
  "game_id": "game_demo_1v1",
  "name": "Demo Duel",
  "description": "",
  "status": "enabled",
  "modes": [ { "...": "Mode" } ],
  "created_at": "2026-12-21T04:00:00Z",
  "updated_at": "2026-12-21T04:00:00Z"
}

// RegistrationKey
{
  "id": "0b7e5a52-6c1f-4a0e-9f3d-2b8c7d6e5f4a",
  "game_id": "game_demo_1v1",
  "name": "sg cluster",
  "region": null,
  "key_prefix": "mm_reg_AbCdEfGh",
  "key_last4": "9xYz",
  "auto_approve": true,
  "created_by": "admin",
  "created_at": "2026-12-21T04:00:00Z",
  "last_used_at": null,
  "revoked_at": null
}

// HealthResult
{
  "ok": true,
  "checked_at": "2026-12-21T04:10:00Z",
  "latency_ms": 4,
  "http_status": 200,
  "status": "ready",
  "current_rooms": 0,
  "max_rooms": 50,
  "cpu_percent": 1.2,
  "error": null
}

// GameServer
{
  "server_id": "mock-gs-01",
  "game_id": "game_demo_1v1",
  "region": "ap-southeast",
  "source": "auto",
  "client_host": "127.0.0.1",
  "client_port": 7777,
  "control_url": "http://mock-game-server:9000",
  "max_rooms": 50,
  "status": "enabled",
  "metadata": {},
  "registration_key_id": "0b7e5a52-6c1f-4a0e-9f3d-2b8c7d6e5f4a",
  "in_cooldown": false,
  "cooldown_until": null,
  "consecutive_failures": 0,
  "last_health": { "...": "HealthResult hoặc null" },
  "last_registered_at": "2026-12-21T04:10:00Z",
  "created_at": "2026-12-21T04:10:00Z",
  "updated_at": "2026-12-21T04:10:00Z"
}
```

`in_cooldown`, `cooldown_until`, `consecutive_failures`, `last_health` được lấy từ Redis khi trả response (không lưu trong PostgreSQL).

### 5.3. Xác thực

#### `POST /api/admin/auth/login`

Request: `{ "username": "admin", "password": "..." }`

- Thành công `200`: body `AdminUser`, header `Set-Cookie: mm_admin_session=<random 32 byte base64url>; Path=/api/admin; HttpOnly; SameSite=Strict; Max-Age=<ADMIN_SESSION_TTL_MIN*60>` (+ `Secure` nếu `ADMIN_COOKIE_SECURE=true`).
- Sai username/password hoặc tài khoản `is_active=false` → `401 INVALID_CREDENTIALS` (cùng thông báo để không lộ username tồn tại).
- Vượt `ADMIN_LOGIN_MAX_FAILURES` lần sai trong `ADMIN_LOGIN_WINDOW_SEC` → `429 RATE_LIMITED`.
- Audit: `auth.login` (thành công) hoặc `auth.login_failed`.

#### `POST /api/admin/auth/logout`

Xóa session trong Redis, trả `Set-Cookie` xóa cookie (`Max-Age=0`), `204 No Content`. Không có session → vẫn `204`.

#### `GET /api/admin/auth/me`

`200` `AdminUser` hoặc `401 UNAUTHENTICATED`.

#### `POST /api/admin/auth/change-password`

Request: `{ "current_password": "...", "new_password": "..." }` (`new_password` dài 8–128 ký tự).

- `204 No Content`; các session khác của cùng tài khoản bị xóa, session hiện tại giữ nguyên.
- Sai `current_password` → `401 INVALID_CREDENTIALS`.
- Audit: `auth.change_password`.

### 5.4. Games

| Method & path | Mô tả | Thành công |
|---|---|---|
| `GET /api/admin/games?status=&q=&page=&page_size=` | Danh sách game. `status` lọc `enabled`/`disabled`; `q` tìm theo `game_id` hoặc `name`. | `200` danh sách `Game` |
| `POST /api/admin/games` | Tạo game | `201` `Game` |
| `GET /api/admin/games/{game_id}` | Chi tiết | `200` `Game` / `404 NOT_FOUND` |
| `PUT /api/admin/games/{game_id}` | Thay toàn bộ `name`, `description`, `status`, `modes` | `200` `Game` |
| `DELETE /api/admin/games/{game_id}` | Xóa game (kéo theo Registration Key và máy chủ của game) | `204` |

`POST /api/admin/games` request:

```json
{
  "game_id": "game_demo_1v1",
  "name": "Demo Duel",
  "description": "",
  "status": "enabled",
  "modes": [
    {
      "mode_id": "duel",
      "display_name": "Duel 1v1",
      "enabled": true,
      "team_count": 2,
      "players_per_team": 1,
      "initial_mmr_range": 100,
      "expand_step": 50,
      "expand_interval_sec": 10,
      "max_mmr_range": 600,
      "max_wait_sec": 60,
      "allow_bot_fill": false,
      "ready_check_enabled": false,
      "ready_check_timeout_sec": 15
    }
  ]
}
```

- `status` tùy chọn, mặc định `enabled`. `description` tùy chọn. `modes` bắt buộc, ít nhất 1 phần tử.
- Validate theo JSON Schema ở `DATABASE_AND_CONFIG.md` mục 2; sai → `400 VALIDATION_ERROR` với `details.field` (ví dụ `"modes[0].team_count"`).
- `game_id` đã tồn tại → `409 CONFLICT`.

`PUT /api/admin/games/{game_id}` request: giống trên nhưng **không có** `game_id` (lấy từ path; nếu body có `game_id` khác path → `400 VALIDATION_ERROR`). `status` bắt buộc.

`DELETE`: `409 CONFLICT` nếu còn máy chủ của game đang có trạng thái `enabled` (Admin phải chuyển các máy chủ sang `disabled` hoặc xóa trước).

Sau mọi thay đổi thành công: cập nhật cache Redis + publish `mm:events:config.changed` + audit (`game.create`, `game.update`, `game.delete`).

### 5.5. Registration Keys

| Method & path | Mô tả | Thành công |
|---|---|---|
| `GET /api/admin/games/{game_id}/registration-keys` | Danh sách key của game (kể cả đã thu hồi), mới nhất trước | `200` `{ "items": [RegistrationKey] }` |
| `POST /api/admin/games/{game_id}/registration-keys` | Tạo key | `201` `RegistrationKey` + `key` |
| `DELETE /api/admin/registration-keys/{key_id}` | Thu hồi key (đặt `revoked_at`) | `204` |

`POST` request:

```json
{ "name": "sg cluster", "region": null, "auto_approve": true }
```

- `name`: tùy chọn, 0–100 ký tự. `region`: tùy chọn, `null` = mọi region. `auto_approve`: tùy chọn, mặc định `true` (`false` = máy chủ tự đăng ký vào `pending`).

Response `201` — **lần duy nhất** có trường `key`:

```json
{
  "id": "0b7e5a52-6c1f-4a0e-9f3d-2b8c7d6e5f4a",
  "game_id": "game_demo_1v1",
  "name": "sg cluster",
  "region": null,
  "key_prefix": "mm_reg_AbCdEfGh",
  "key_last4": "9xYz",
  "auto_approve": true,
  "created_by": "admin",
  "created_at": "2026-12-21T04:00:00Z",
  "last_used_at": null,
  "revoked_at": null,
  "key": "mm_reg_<43 ký tự chỉ hiện một lần>"
}
```

`DELETE` thu hồi: key đã thu hồi → `204` (idempotent); `key_id` không tồn tại → `404 NOT_FOUND`. Máy chủ đã đăng ký bằng key đó **không** bị đổi trạng thái. Audit: `registration_key.create`, `registration_key.revoke`.

### 5.6. Game Servers

| Method & path | Mô tả | Thành công |
|---|---|---|
| `GET /api/admin/servers?game_id=&region=&status=&source=&page=&page_size=` | Danh sách máy chủ | `200` danh sách `GameServer` |
| `POST /api/admin/servers` | Đăng ký thủ công (`source=manual`) | `201` `GameServer` |
| `GET /api/admin/servers/{server_id}` | Chi tiết | `200` `GameServer` |
| `PATCH /api/admin/servers/{server_id}` | Sửa thông tin và/hoặc trạng thái | `200` `GameServer` |
| `POST /api/admin/servers/{server_id}/approve` | Duyệt máy chủ `pending` → `enabled` | `200` `GameServer` |
| `POST /api/admin/servers/{server_id}/ping` | Kiểm tra health ngay | `200` `{ "server": GameServer, "health": HealthResult }` |
| `DELETE /api/admin/servers/{server_id}` | Xóa | `204` |

`POST /api/admin/servers` request:

```json
{
  "server_id": "gs-sg-manual-01",
  "game_id": "game_demo_1v1",
  "region": "ap-southeast",
  "client_host": "10.0.1.20",
  "client_port": 7777,
  "control_url": "http://10.0.1.20:9000",
  "max_rooms": 50,
  "status": "enabled",
  "metadata": {}
}
```

- `status` tùy chọn: `enabled` (mặc định) hoặc `disabled`. `region` tùy chọn (mặc định `DEFAULT_REGION`).
- `server_id` đã tồn tại → `409 CONFLICT`; `game_id` không tồn tại → `404 NOT_FOUND`.
- Không gọi kiểm tra ngược khi thêm thủ công; Admin dùng nút Ping để kiểm tra.

`PATCH /api/admin/servers/{server_id}` request (mọi trường tùy chọn, ít nhất một trường):

```json
{
  "region": "ap-southeast",
  "client_host": "10.0.1.21",
  "client_port": 7778,
  "control_url": "http://10.0.1.21:9000",
  "max_rooms": 60,
  "status": "draining",
  "metadata": {}
}
```

- `status` cho phép: `enabled`, `draining`, `disabled`.
- Chuyển không hợp lệ (ví dụ từ `pending` sang `enabled` bằng PATCH, hoặc đặt `pending`/`offline`) → `409 INVALID_STATUS_TRANSITION`. Xem bảng chuyển trạng thái ở `DESIGN.md` mục 7.5.
- Không cho đổi `game_id` và `source`.

`POST .../approve`: chỉ khi `status=pending`, nếu không → `409 INVALID_STATUS_TRANSITION`. Audit `server.approve`.

`POST .../ping`: `admin-api` gọi `GET <control_url>/internal/health`. Luôn trả `200` với kết quả trong `health` (kể cả khi health thất bại, khi đó `health.ok=false` và `health.error` mô tả lỗi). Lưu `HealthResult` vào `mm:server:health:{server_id}`. Nếu health OK và máy chủ `source=auto` đang `offline` → chuyển về `enabled`. Ping thành công xóa cooldown và bộ đếm lỗi liên tiếp. Audit `server.ping`.

`DELETE`: xóa bản ghi, xóa khóa Redis liên quan, cập nhật cache. Audit `server.delete`.

### 5.7. Overview

#### `GET /api/admin/overview`

```json
{
  "generated_at": "2026-12-21T04:10:00Z",
  "queued_players_total": 3,
  "queues": [
    { "game_id": "game_demo_1v1", "mode": "duel", "region": "ap-southeast", "queued_players": 3, "oldest_wait_sec": 12 }
  ],
  "servers": {
    "total": 2,
    "by_status": { "enabled": 1, "draining": 0, "disabled": 0, "pending": 1, "offline": 0 },
    "in_cooldown": 0
  },
  "cooldown_servers": [
    { "server_id": "mock-gs-02", "game_id": "game_demo_1v1", "cooldown_until": "2026-12-21T04:10:20Z" }
  ],
  "matches_created_total": 42,
  "games": { "total": 1, "enabled": 1, "disabled": 0 }
}
```

Số người chờ được tính từ Redis (`mm:tickets:waiting` và `mm:ticket:{ticket_id}`, xem `DATABASE_AND_CONFIG.md` mục 3).

### 5.8. Audit Logs

#### `GET /api/admin/audit-logs?actor_type=&action=&target_type=&target_id=&from=&to=&page=&page_size=`

- `from`, `to`: RFC 3339. Sắp xếp mới nhất trước.

```json
{
  "items": [
    {
      "id": 101,
      "actor_type": "admin",
      "admin_id": "6f1c2a8e-3b4d-4e5f-8a9b-0c1d2e3f4a5b",
      "actor_name": "admin",
      "action": "server.update",
      "target_type": "server",
      "target_id": "mock-gs-01",
      "diff": { "before": { "status": "enabled" }, "after": { "status": "draining" } },
      "ip_address": "172.18.0.5",
      "created_at": "2026-12-21T04:10:00Z"
    }
  ],
  "page": 1,
  "page_size": 20,
  "total": 1
}
```

Giá trị `action`: `auth.login`, `auth.login_failed`, `auth.logout`, `auth.change_password`, `game.create`, `game.update`, `game.delete`, `registration_key.create`, `registration_key.revoke`, `server.create`, `server.update`, `server.delete`, `server.approve`, `server.ping`, `server.auto_register`, `server.deregister`, `server.auto_offline`.

`actor_type`: `admin`, `game_server`, `system`. `target_type`: `admin_user`, `game`, `registration_key`, `server`.

`diff` không bao giờ chứa mật khẩu, hash mật khẩu, key hay hash key.

---

## 6. Health endpoint của các service

| Service | Endpoint | Ý nghĩa |
|---|---|---|
| `frontend` | `GET /healthz` | Tiến trình sống → `200 {"status":"ok"}` |
| `frontend` | `GET /readyz` | Redis + cấu hình đã nạp → `200`, nếu không `503` |
| `admin-api` | `GET /healthz`, `GET /readyz` | `readyz` kiểm tra PostgreSQL + Redis |
| `mmf` | `GET /healthz`, `GET /readyz` trên `MMF_HTTP_ADDR` | |
| `director` | `GET /healthz`, `GET /readyz` trên `DIRECTOR_HTTP_ADDR` | |
| `admin-web` | `GET /healthz` | Nginx trả `200 ok` |

Các endpoint này chỉ dùng nội bộ, không cần xác thực.
