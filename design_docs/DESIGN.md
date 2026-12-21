# game_matchmaking_server — Tài liệu Thiết kế (DESIGN)

> Bộ tài liệu triển khai cho repo **KemNetServices/game_matchmaking_server**. Tài liệu này mô tả **cái gì** cần xây và **vì sao**.
> Các tài liệu đi kèm:
>
> | File | Nội dung |
> |---|---|
> | `docs/DESIGN.md` | Tổng quan, kiến trúc, luồng hoạt động, đăng ký máy chủ game, bảo mật, cấu trúc repo, Docker Compose (file này). |
> | `docs/API_CONTRACTS.md` | Contract chi tiết ở mức wire: WebSocket, gRPC `user_service`, HTTP nội bộ với Game Logic Server, REST Admin API, mã lỗi. |
> | `docs/DATABASE_AND_CONFIG.md` | Migration PostgreSQL, JSON Schema của `modes_json`, thuật toán MMF, keyspace Redis, bảng biến môi trường. |
> | `docs/IMPLEMENTATION_PLAN.md` | Lộ trình theo phase cho coding agent, đặc tả `mock-game-server`, checklist nghiệm thu E2E. |
> | `proto/user_auth.proto` | File Proto3 sẵn sàng compile cho `kem.user.v1.UserAuthService`. |
> | `.env.example` | Mẫu biến môi trường, copy thành `.env` rồi chạy `docker compose up -d`. |
>
> **Quy ước ngôn từ:** "PHẢI" = bắt buộc, "NÊN" = khuyến nghị, "CÓ THỂ" = tùy chọn.
> **Thứ tự ưu tiên khi có mâu thuẫn:** `API_CONTRACTS.md` và `DATABASE_AND_CONFIG.md` (đặc tả chi tiết) > `DESIGN.md` (tổng quan) > bản thiết kế canvas cũ.

---

## Mục lục

1. [Tổng quan & mục tiêu](#1-tổng-quan--mục-tiêu)
2. [Các quyết định kỹ thuật đã chốt](#2-các-quyết-định-kỹ-thuật-đã-chốt)
3. [Kiến trúc tổng thể](#3-kiến-trúc-tổng-thể)
4. [Các container](#4-các-container)
5. [Luồng ghép trận & xác thực vào phòng bằng join_token](#5-luồng-ghép-trận--xác-thực-vào-phòng-bằng-join_token)
6. [Thiết kế đa game (multi-game) & cập nhật nóng](#6-thiết-kế-đa-game-multi-game--cập-nhật-nóng)
7. [Đăng ký máy chủ Game Logic Server (thủ công + tự động)](#7-đăng-ký-máy-chủ-game-logic-server-thủ-công--tự-động)
8. [Ủy quyền vào phòng bằng join_token](#8-ủy-quyền-vào-phòng-bằng-join_token)
9. [Trang web Admin](#9-trang-web-admin)
10. [Bảo mật & chống lạm dụng (checklist)](#10-bảo-mật--chống-lạm-dụng-checklist)
11. [Cấu trúc monorepo](#11-cấu-trúc-monorepo)
12. [`docker-compose.yml` tham chiếu đầy đủ](#12-docker-composeyml-tham-chiếu-đầy-đủ)
13. [Ghi chú về Open Match 2](#13-ghi-chú-về-open-match-2)
14. [Giấy phép & định hướng Public](#14-giấy-phép--định-hướng-public)

---

## 1. Tổng quan & mục tiêu

`game_matchmaking_server` là máy chủ **tìm và ghép trận (matchmaking) đa game**, viết bằng **Go**, dùng **Open Match 2** (`om-core`) làm lõi quản lý hàng đợi ticket, **Redis** cho trạng thái nóng và **PostgreSQL** cho cấu hình bền vững, đóng gói bằng **Docker Compose**.

Mục tiêu:

- **Đa game trên một cụm:** phục vụ đồng thời nhiều game, phân biệt bằng `game_id`; mỗi game có nhiều chế độ chơi (`mode`) và nhiều khu vực (`region`).
- **Tự host, cấu hình qua `.env`:** người dùng (kể cả bên ngoài KemNetServices) clone repo Public về, copy `.env.example` → `.env`, chỉnh thông số và chạy `docker compose up -d` là có cả cụm chạy được, kèm `AUTH_MODE=disabled` để thử ngay khi chưa có `user_service`.
- **Trang web Admin:** quản trị viên đăng nhập, quản lý danh sách game/mode, Registration Key và danh sách máy chủ Game Logic Server.
- **Đăng ký máy chủ game linh hoạt:** Admin thêm thủ công **hoặc** máy chủ game tự đăng ký một lần khi khởi động.
- **An toàn khi vào phòng:** mỗi người chơi nhận một `join_token` dùng một lần, hạn 60 giây, Game Logic Server kiểm tra ngay trong RAM.
- **Mở rộng ngang:** mọi service xử lý đều stateless; trạng thái nằm ở Redis/PostgreSQL.

Ngoài phạm vi của repo này: logic gameplay, giao thức Client ↔ Game Logic Server sau khi vào phòng (UDP/TCP/WebSocket tùy game), và bản thân `user_service` (hệ thống tài khoản có sẵn, bên ngoài).

---

## 2. Các quyết định kỹ thuật đã chốt

| Hạng mục | Quyết định |
|---|---|
| Repository | `KemNetServices/game_matchmaking_server`, định hướng **Public**, license khuyến nghị **Apache-2.0** (cùng license với Open Match 2). |
| Ngôn ngữ backend | Go (monorepo, một `go.mod`, build ra 4 binary: `frontend`, `admin-api`, `mmf`, `director`, cộng `mock-game-server` cho dev/E2E). |
| Trang Admin | React + TypeScript + Vite (SPA), chạy trong container `admin-web` (Nginx) **tách riêng** với `admin-api` (Go REST API). Web chỉ gọi API rồi hiển thị dữ liệu. |
| Client ↔ Frontend | **WebSocket** (`WSS /ws/matchmaking`, JSON text frame). Server đẩy `match_found` ngay khi có phòng; phát hiện client rớt mạng qua việc đóng kết nối để hủy ticket. |
| Client ↔ Game Logic Server | Không thuộc phạm vi matchmaking; game tự chọn UDP/TCP/WebSocket. |
| Lõi ghép trận | Open Match 2 `om-core` (stateless, lưu ticket trong Redis). |
| Xác thực người chơi | Khi `AUTH_MODE=enabled`, `frontend` gọi **trực tiếp** `user_service` qua gRPC `UserAuthService.VerifyPlayer` hoặc HTTP `POST /internal/users/authenticate`, chọn bằng `USER_SERVICE_PROTOCOL`, để xác thực và lấy `user_data`. Khi `AUTH_MODE=disabled`, không xác thực và `user_data` lấy từ client. |
| Lưu trữ | PostgreSQL = nguồn dữ liệu gốc cho cấu hình (Admin, game, key, máy chủ game, audit). Redis = cache cấu hình, Pub/Sub, khóa, session, cooldown, ticket của Open Match 2. |
| Đăng ký máy chủ game | Song song: `source=manual` (Admin thêm trên web) và `source=auto` (máy chủ game tự đăng ký **1 lần** lúc khởi động bằng Registration Key theo từng game + kiểm tra ngược `GET <health_url>`). **Không có gia hạn định kỳ / heartbeat định kỳ từ máy chủ game.** |
| Phát hiện máy chủ game chết | Director kiểm tra `GET /internal/health` **theo yêu cầu** (khi chọn máy chủ cho một lobby, timeout 1–2s). Máy chủ không còn sống hoặc lỗi khi nhận lobby bị đưa vào cooldown trên Redis 15–30s; máy chủ `auto` hoặc `manual` lỗi liên tiếp `N` lần (mặc định 3) bị đánh dấu `offline`. |
| Vào phòng | `join_token` dùng một lần, TTL 60s, Director sinh và giao trước cho Game Logic Server; Game Logic Server kiểm tra trong RAM. |
| Giao kết quả cho client | Director publish kết quả lên Redis Pub/Sub; `frontend` đang giữ kết nối WebSocket của người chơi sẽ đẩy `match_found` (hoặc `error`) về client. |

---

## 3. Kiến trúc tổng thể

```mermaid
flowchart LR
    client["Game Client<br/>(Unity / Mobile / PC / WebGL)"]
    browser["Admin Browser<br/>(trình duyệt quản trị)"]
    lb["Nginx / Load Balancer<br/>(TLS, tách domain)"]

    subgraph edge["Tầng biên"]
        frontend["frontend (Go)<br/>WSS /ws/matchmaking"]
        adminweb["admin-web<br/>(Nginx + React/TS/Vite SPA)"]
        adminapi["admin-api (Go)<br/>REST /api/admin/* + /api/internal/*"]
    end

    usersvc["user_service<br/>(bên ngoài, gRPC hoặc HTTP)<br/>Không gọi khi AUTH_MODE=disabled"]

    subgraph core["Mạng nội bộ"]
        omcore["om-core<br/>(Open Match 2, gRPC :50581)"]
        mmf["mmf (Go)<br/>gRPC MatchMakingFunctionService :50502"]
        director["director (Go)<br/>vòng lặp ghép trận + chọn máy chủ"]
        redis[("redis<br/>ticket OM2, cache, lock,<br/>session, Pub/Sub")]
        postgres[("postgres<br/>admin_users, games,<br/>registration_keys, game_servers,<br/>audit_logs")]
    end

    gs["Game Logic Server(s)<br/>(do từng game cung cấp)<br/>/internal/health, /internal/rooms/accept"]

    client -- "WSS" --> lb
    browser -- "HTTPS" --> lb
    lb -- "mm.example.com" --> frontend
    lb -- "admin.example.com" --> adminweb
    adminweb -- "proxy /api/admin/*" --> adminapi

    frontend -- "VerifyPlayer (gRPC) hoặc /internal/users/authenticate (HTTP)" --> usersvc
    frontend -- "CreateTicket / ActivateTickets / DeactivateTickets" --> omcore
    frontend -- "khóa ticket, đọc cache game, subscribe kết quả" --> redis

    omcore -- "lưu ticket" --> redis
    director -- "InvokeMatchmakingFunctions" --> omcore
    omcore -- "Run (stream)" --> mmf
    mmf -- "đọc cấu hình mode" --> redis
    director -- "lock, cache máy chủ, cooldown, publish kết quả" --> redis
    director -- "đọc lại cấu hình khi cache miss" --> postgres
    director -- "GET /internal/health, POST /internal/rooms/accept" --> gs

    adminapi -- "CRUD + Audit Log" --> postgres
    adminapi -- "session, cache, publish config.changed" --> redis
    adminapi -. "ping / kiểm tra ngược health" .-> gs
    gs -- "POST /api/internal/servers/register (qua admin-web hoặc trực tiếp)" --> adminapi
    client -. "vào phòng với join_token (giao thức của game)" .-> gs
```

Giải thích:

- **Game Client** chỉ nói chuyện với `frontend` qua WebSocket để tìm/hủy trận, sau đó kết nối thẳng tới Game Logic Server bằng `server_host`, `server_port`, `join_token` nhận được.
- **Admin Browser** tải SPA từ `admin-web`; SPA gọi `/api/admin/*` (cùng origin), Nginx của `admin-web` proxy sang `admin-api`.
- **Game Logic Server** gọi `admin-api` để tự đăng ký (qua `admin-web` ở cổng `8081` hoặc gọi thẳng `admin-api:8082` trong mạng nội bộ). `admin-web` proxy cả `/api/admin/*` lẫn `/api/internal/*`.
- `om-core`, `redis`, `postgres`, `mmf`, `director` và cổng điều khiển của Game Logic Server chỉ nằm trong mạng nội bộ.

---

## 4. Các container

| Container | Công nghệ | Vai trò | Cổng nội bộ | Mở ra host (mặc định) | Trạng thái | Mở rộng ngang |
|---|---|---|---|---|---|---|
| `postgres` | PostgreSQL 16 | Dữ liệu bền vững: `admin_users`, `games`, `registration_keys`, `game_servers`, `audit_logs`. Chạy migration `migrations/*.sql` khi khởi tạo volume lần đầu. | 5432 | Không | Stateful (disk) | 1 node + backup; replica khi cần |
| `redis` | Redis 7 | Ticket của Open Match 2, cache cấu hình game/máy chủ, khóa 1 ticket/user, session Admin, rate limit, cooldown & bộ đếm lỗi máy chủ, Pub/Sub. | 6379 | Không | Stateful (RAM, có AOF) | 1 node giai đoạn đầu |
| `om-core` | Open Match 2 (image chính thức) | Quản lý ticket (tạo, kích hoạt, vô hiệu hóa), lọc pool, gọi MMF, vô hiệu hóa ticket đã ghép. | 50581 (gRPC) | Không | Stateless | Sau gRPC LB |
| `admin-api` | Go | REST API quản trị `/api/admin/*` (đăng nhập, CRUD game, Registration Key, máy chủ game, overview, audit log) + API nội bộ `/api/internal/servers/*` cho máy chủ game tự đăng ký. Chạy migration khi khởi động, seed tài khoản `super_admin` đầu tiên. | 8082 (HTTP) | Không (chỉ qua `admin-web`) | Stateless (session ở Redis) | 1–2 instance |
| `admin-web` | Nginx + React/TS/Vite | Phục vụ SPA quản trị và proxy `/api/admin/*`, `/api/internal/*` sang `admin-api:8082`. | 80 | `127.0.0.1:8081` | Stateless | Nhân bản tùy ý |
| `mmf` | Go | gRPC `open_match2.MatchMakingFunctionService`; áp dụng luật ghép theo `game_id`/`mode` lấy từ cache Redis. | 50502 (gRPC), 9102 (HTTP `/healthz`, `/readyz`) | Không | Stateless | Nhân bản |
| `director` | Go | Định kỳ gọi `InvokeMatchmakingFunctions` cho từng `(game_id, mode, region)`, chọn Game Logic Server (kèm kiểm tra health theo yêu cầu), sinh `join_token`, gọi `POST /internal/rooms/accept` để máy chủ nhận lobby và tạo phòng, publish kết quả. Theo dõi ticket quá `max_wait_sec`. | 9103 (HTTP `/healthz`, `/readyz`) | Không | Stateless (khóa chu kỳ trên Redis) | 1–N instance |
| `frontend` | Go | WebSocket cho Game Client: rate limit, xác thực qua `user_service`, tạo/kích hoạt/hủy ticket, nhận kết quả từ Redis Pub/Sub và đẩy về client. | 8080 (HTTP/WSS) | `8080` | Stateless | Theo số kết nối |
| `mock-game-server` *(tùy chọn, profile `dev`)* | Go | Game Logic Server giả lập cho dev/E2E: tự đăng ký khi bật, phục vụ `/internal/health`, `/internal/rooms/accept`, kiểm tra `join_token` trong RAM, `POST /join` cho test, `deregister` khi `SIGTERM`. | 9000 (control), 7777 (client giả lập) | `127.0.0.1:9000`, `127.0.0.1:7777` | Trong RAM | Nhiều instance với `SERVER_ID` khác nhau |

---

## 5. Luồng ghép trận & xác thực vào phòng bằng join_token

```mermaid
sequenceDiagram
    autonumber
    participant C as Game Client
    participant FE as frontend
    participant US as user_service
    participant R as Redis
    participant OM as om-core
    participant MMF as mmf
    participant D as director
    participant GS as Game Logic Server

    C->>FE: WSS connect + {"type":"find_match", token, game_id, mode, region}
    FE->>FE: Rate limit theo IP
    FE->>R: Đọc cache cấu hình game (game enabled? mode hợp lệ?)
    FE->>US: AUTH_MODE=enabled: VerifyPlayer hoặc HTTP authenticate (access_token, game_code)
    US-->>FE: valid, user_id, is_banned, user_data
    FE->>FE: Rate limit theo user_id
    FE->>R: SET mm:user_ticket:{game_id}:{user_id} NX (khóa 1 ticket/user)
    FE->>OM: CreateTicket(attributes: game_id, mode, region, user_id, mmr; extension mm.user_data)
    FE->>OM: ActivateTickets([ticket_id])
    FE->>R: Lưu mm:ticket:{ticket_id}, ZADD mm:tickets:waiting
    FE-->>C: {"type":"queued", ticket_id, ...}

    loop Mỗi DIRECTOR_INTERVAL_MS
        D->>R: Đọc danh sách (game_id, mode, region) đang có người chờ
        D->>OM: InvokeMatchmakingFunctions(profile, mmf)
        OM->>MMF: Run(profile đã điền pool ticket)
        MMF-->>OM: Stream các Match (đủ team_count × players_per_team)
        OM->>OM: Vô hiệu hóa ticket đã ghép
        OM-->>D: Stream Match
    end

    D->>R: Lấy danh sách máy chủ enabled của (game_id, region), bỏ máy chủ đang cooldown, sắp theo server_id
    D->>D: Sinh match_id + join_token riêng cho từng người chơi
    D->>GS: GET /internal/health (timeout 1–2s)
    GS-->>D: {"alive": true}
    D->>GS: POST /internal/rooms/accept (match_id, player_count, players[{user_id, team, join_token, is_bot}])
    GS->>GS: Tạo phòng, lưu join_token trong RAM theo thời hạn do game server chọn
    GS-->>D: accepted=true, client_host, client_port, token_ttl_seconds (tùy chọn)
    D->>R: PUBLISH mm:match:result:{ticket_id} (match_found + thông tin phòng)

    R-->>FE: Nhận kết quả (FE đang subscribe ticket này)
    FE->>R: Dọn khóa user, ticket state, ZREM waiting
    FE-->>C: {"type":"match_found", match_id, server_host, server_port, join_token, expires_at}
    C->>GS: Vào phòng với join_token (giao thức riêng của game)
    GS->>GS: Kiểm tra join_token trong RAM: tồn tại, chưa dùng, chưa hết hạn → cho vào, đánh dấu đã dùng
```

Các nhánh phụ (chi tiết ở `API_CONTRACTS.md`):

- **Hủy:** client gửi `cancel_match` → `frontend` gọi `DeactivateTickets`, xóa khóa user, trả `canceled` với `reason="client_cancel"`.
- **Rớt mạng:** kết nối WebSocket đóng khi ticket còn `queued` → `frontend` hủy ticket như trên.
- **Quá thời gian chờ:** `director` thấy ticket chờ quá `max_wait_sec` của mode (và mode không bật bot fill) → `DeactivateTickets` + publish `error` `QUEUE_TIMEOUT`.
- **Không có máy chủ:** lobby đã ghép nhưng không có Game Logic Server khả dụng → `director` kích hoạt lại (`ActivateTickets`) các ticket để người chơi tiếp tục chờ; nếu sau `NO_SERVER_REQUEUE_GRACE_SEC` vẫn không cấp được phòng → publish `error` `NO_SERVER_AVAILABLE`.
- **Ready Check / Bot:** Ready Check là Phase 2. Bot fill: Phase 1 chỉ lưu cờ `allow_bot_fill` và MMF tạo slot bot khi bật (xem `DATABASE_AND_CONFIG.md` mục 2).

---

## 6. Thiết kế đa game (multi-game) & cập nhật nóng

### 6.1. Định danh

- `game_id`: chuỗi `^[a-z0-9][a-z0-9_-]{1,63}$`, ví dụ `game_arena_5v5`. Là khóa chính của bảng `games`.
- `mode`: `mode_id` trong `games.modes_json`, cùng quy tắc ký tự, ví dụ `ranked`, `casual`.
- `region`: chuỗi `^[a-z0-9][a-z0-9-]{0,63}$`, ví dụ `ap-southeast`. Nếu client không gửi thì dùng `DEFAULT_REGION`.
- Mỗi tổ hợp `(game_id, mode, region)` là một **hàng đợi độc lập**. Một lobby chỉ gồm người chơi cùng `(game_id, mode, region)`.

### 6.2. Ticket trong Open Match 2

`frontend` tạo ticket với `attributes`:

| Vị trí | Khóa | Giá trị |
|---|---|---|
| `attributes.tags` | — | `game:<game_id>`, `mode:<mode>`, `region:<region>` |
| `attributes.string_args` | `game_id`, `mode`, `region`, `user_id` | chuỗi tương ứng |
| `attributes.double_args` | `mmr` | MMR đọc từ `user_data` |
| `extensions` | `mm.meta` | `google.protobuf.StringValue` chứa JSON `{"user_id","game_id","mode","region","mmr","queued_at"}` (`queued_at` = Unix seconds) |
| `extensions` | `mm.user_data` | `google.protobuf.StringValue` chứa chuỗi JSON `user_data`. MMF đọc `mmr` từ đây. |

`director` tạo profile cho từng `(game_id, mode, region)` với một pool `all` có 3 `tag_present_filters`: `game:<game_id>`, `mode:<mode>`, `region:<region>`.

### 6.3. Cập nhật nóng (không cần khởi động lại)

```mermaid
sequenceDiagram
    autonumber
    participant A as Admin Browser
    participant API as admin-api
    participant PG as postgres
    participant R as Redis
    participant S as frontend / mmf / director

    A->>API: PUT /api/admin/games/{game_id}
    API->>PG: BEGIN → UPDATE games ... → INSERT audit_logs ... → COMMIT
    API->>R: SET mm:cfg:game:{game_id} (JSON cấu hình đầy đủ)
    API->>R: SADD mm:cfg:games:enabled {game_id} (hoặc SREM nếu disabled)
    API->>R: PUBLISH mm:events:config.changed {"entity":"game","game_id":...}
    R-->>S: Nhận sự kiện
    S->>R: Đọc lại mm:cfg:game:{game_id} và cập nhật cache trong RAM
    API-->>A: 200 Game
```

Quy tắc:

- PostgreSQL là **nguồn dữ liệu gốc**. Redis chỉ là cache; nếu mất Redis, service PHẢI tự dựng lại cache từ PostgreSQL (xem bên dưới).
- `admin-api` khi khởi động (sau migration + seed) PHẢI nạp toàn bộ game và máy chủ game từ PostgreSQL vào Redis và publish `{"entity":"all"}`.
- Mỗi service (`frontend`, `mmf`, `director`) giữ cache trong RAM, subscribe `mm:events:config.changed`, và **định kỳ mỗi `CONFIG_RESYNC_INTERVAL_SEC` (mặc định 30s)** đọc lại toàn bộ từ Redis để tự phục hồi nếu lỡ một sự kiện Pub/Sub.
- Nếu key cache không tồn tại trên Redis (cache miss), service CÓ THỂ đọc trực tiếp PostgreSQL (chỉ đọc) rồi ghi lại cache. Vì vậy `director` và `mmf` được cấp `DATABASE_URL`.
- Máy chủ game thay đổi (thêm/sửa/xóa/duyệt/offline) cũng đi theo cơ chế tương tự với `entity="server"`/`"servers"`.

---

## 7. Đăng ký máy chủ Game Logic Server (thủ công + tự động)

### 7.1. Hai phương thức song song

| | Thủ công (`source=manual`) | Tự động (`source=auto`) |
|---|---|---|
| Ai tạo | Admin trên trang web (`POST /api/admin/servers`) | Chính Game Logic Server, gọi **1 lần khi khởi động** `POST /api/internal/servers/register` |
| Xác thực | Session Admin | `Authorization: Bearer <Registration Key>` của game |
| Trạng thái ban đầu | `enabled` (hoặc trạng thái Admin chọn) | `enabled` nếu key `auto_approve=true`, ngược lại `pending` |
| Ai đổi trạng thái | Admin (`enabled`/`draining`/`disabled`), hoặc hệ thống tự chuyển `offline` khi lỗi liên tiếp | Admin, hoặc hệ thống tự chuyển `offline` (deregister hoặc lỗi liên tiếp) |
| Khi nào biến mất khỏi danh sách | Chỉ khi Admin xóa | Admin xóa; hoặc tự đăng ký lại khi khởi động lại (cùng `server_id`) sẽ đưa về `enabled`/`pending` |

### 7.2. Registration Key

- Tạo trên trang Admin, **theo từng `game_id`**, có thể giới hạn thêm một `region`.
- Định dạng key: `mm_reg_` + 43 ký tự base64url (32 byte ngẫu nhiên từ `crypto/rand`).
- Key chỉ hiển thị **đúng một lần** trong response lúc tạo. Database chỉ lưu `key_hash = hex(SHA-256(key))`, `key_prefix` (16 ký tự đầu, để nhận diện) và `key_last4`.
- Thu hồi bằng cách đặt `revoked_at`; key đã thu hồi bị từ chối ngay (`401 REGISTRATION_KEY_REVOKED`).
- Key của game A không dùng được cho `game_id` khác (`403 REGISTRATION_KEY_SCOPE_MISMATCH`); key giới hạn region chỉ dùng cho đúng region đó.
- Xác minh: tính SHA-256 của key trong header, tra `registration_keys.key_hash` (so sánh trên chỉ mục unique).

### 7.3. Luồng tự đăng ký

```mermaid
sequenceDiagram
    autonumber
    participant GS as Game Logic Server
    participant API as admin-api
    participant PG as postgres
    participant R as Redis

    Note over GS: Khởi động, đọc MM_REGISTRATION_KEY, SERVER_ID, GAME_ID, REGION...
    GS->>API: POST /api/internal/servers/register<br/>Authorization: Bearer mm_reg_...<br/>{server_id, game_id, region, health_url, accept_url}
    API->>API: Rate limit theo IP
    API->>PG: Tra registration_keys theo SHA-256(key)
    API->>API: Kiểm tra key chưa thu hồi, đúng game_id, đúng region (nếu key giới hạn)
    API->>PG: Kiểm tra game tồn tại, kiểm tra server_id không thuộc bản ghi manual
    API->>PG: Kiểm tra health_url và accept_url chưa thuộc máy chủ khác
    API->>GS: GET health_url (X-Game-Server-Secret, timeout HEALTHCHECK_TIMEOUT_MS)
    GS-->>API: 200 {"alive": true}
    API->>PG: UPSERT game_servers (source=auto, status = enabled nếu auto_approve, ngược lại pending)
    API->>PG: INSERT audit_logs (actor_type=game_server, action=server.auto_register)
    API->>R: Cập nhật cache mm:cfg:servers + PUBLISH mm:events:config.changed
    API-->>GS: 201 (tạo mới) hoặc 200 (đăng ký lại) {server_id, status, ...}

    opt Tắt êm (SIGTERM)
        GS->>API: POST /api/internal/servers/deregister {server_id}
        API->>PG: UPDATE game_servers SET status='offline' (chỉ source=auto)
        API->>R: Cập nhật cache + publish
        API-->>GS: 200 {server_id, status:"offline"}
    end
```

Kiểm tra ngược (callback health check) chỉ thực hiện **một lần** lúc đăng ký. Nó xác nhận `health_url` thực sự truy cập được từ mạng nội bộ và máy chủ còn sống (`alive: true`). Nếu thất bại → `422 SERVER_HEALTHCHECK_FAILED`, không lưu gì.

Mỗi `health_url` chỉ được thuộc một máy chủ, và mỗi `accept_url` chỉ được thuộc một máy chủ. Ràng buộc này áp dụng khi Admin tạo máy chủ thủ công, khi Admin sửa URL, và khi máy chủ tự đăng ký, trên toàn bộ bảng `game_servers`. Hai URL cùng loại chỉ khác dấu `/` cuối hoặc chữ hoa/thường được coi là trùng. Trùng → `409 CONFLICT` với `details.field` là `health_url` hoặc `accept_url`. Ràng buộc này ngăn hai bản ghi cùng trỏ tới một địa chỉ; nó không xác nhận dịch vụ tại địa chỉ đó tự nhận mình là `server_id` đã khai báo.

### 7.4. Không có gia hạn định kỳ — cách hệ thống biết máy chủ đã chết

Game Logic Server **không** gửi heartbeat hay gia hạn lease định kỳ. Thay vào đó:

1. **Tắt êm (tùy chọn):** khi nhận `SIGTERM`, máy chủ `auto` gọi `deregister` → `status=offline`.
2. **Kiểm tra theo yêu cầu:** mỗi khi cần cấp phòng cho một lobby, `director` gọi `GET /internal/health` (timeout `HEALTHCHECK_TIMEOUT_MS`, mặc định 1500ms) tới các máy chủ ứng viên theo thứ tự `server_id`.
   - Còn sống (HTTP 200 với `alive: true`) → reset bộ đếm lỗi liên tiếp về 0, rồi gọi `POST /internal/rooms/accept` với dữ liệu lobby, `player_count` và `join_token`.
   - Không trả lời, timeout, lỗi mạng, HTTP khác 200, JSON sai hoặc `alive` khác `true` → tính là **một lần lỗi**.
   - `POST /internal/rooms/accept` chấp nhận (`accepted: true`, có `client_host` và `client_port` hợp lệ) → chọn máy chủ này và gửi `match_found` với địa chỉ đó.
   - `POST /internal/rooms/accept` từ chối với `error_code` là `SERVER_FULL` hoặc `DRAINING` → thử máy chủ tiếp theo, không đặt cooldown và không tăng bộ đếm lỗi.
   - `POST /internal/rooms/accept` từ chối với `INTERNAL_ERROR`, thiếu `error_code` hoặc mã không hợp lệ; yêu cầu này không được trả lời, timeout, lỗi kết nối, HTTP lỗi không có `accepted: false`, hoặc JSON không hợp lệ → coi máy chủ đã chết và tính là **một lần lỗi**.
   - `POST /internal/rooms/accept` chấp nhận nhưng thiếu hoặc sai `client_host`/`client_port` → ghi lỗi phản hồi và thử máy chủ tiếp theo.
3. **Cooldown:** máy chủ lỗi bị đặt `mm:server:cooldown:{server_id}` với TTL `SERVER_COOLDOWN_SEC` (mặc định 20s, khoảng khuyến nghị 15–30s) và bị bỏ qua trong thời gian đó.
4. **Đánh dấu offline:** với máy chủ `source=auto` và `source=manual`, mỗi lần lỗi làm tăng `mm:server:failures:{server_id}` (không có TTL); đạt `SERVER_OFFLINE_FAILURE_THRESHOLD` lần liên tiếp (mặc định 3) → `director` cập nhật `game_servers.status='offline'` trong PostgreSQL, cập nhật cache, publish sự kiện và ghi audit `server.auto_offline` (`actor_type=system`). Chỉ máy chủ đang `enabled` bị chuyển sang `offline`.
5. **Quay lại:** máy chủ `auto` khởi động lại thì tự đăng ký lại với cùng `server_id` → về `enabled` (hoặc `pending`). Admin cũng có thể bấm **Ping**; nếu ping thành công với máy chủ `auto` hoặc `manual` đang `offline` thì máy chủ được đưa về `enabled`. Admin cũng có thể đổi trạng thái `offline` sang `enabled`. Máy chủ `manual` không tự đăng ký lại.

### 7.5. Trạng thái máy chủ game

| Trạng thái | Ý nghĩa | Director có chọn không? |
|---|---|---|
| `enabled` | Đang hoạt động | Có |
| `draining` | Chờ bảo trì: không nhận lobby mới, trận đang chạy vẫn tiếp tục | Không |
| `disabled` | Admin tắt thủ công | Không |
| `pending` | Máy chủ `auto` chờ Admin duyệt (key có `auto_approve=false`) | Không |
| `offline` | Máy chủ `auto` đã deregister hoặc lỗi liên tiếp | Không |
| `cooldown` | **Không lưu trong PostgreSQL**; cờ tạm trên Redis (TTL 15–30s) sau một lần lỗi health | Không, cho tới khi hết TTL |

Chuyển trạng thái hợp lệ qua Admin API:

- `pending` → `enabled` chỉ qua `POST /api/admin/servers/{server_id}/approve`.
- `enabled` ↔ `draining` ↔ `disabled` qua `PATCH`.
- `offline` → `enabled` qua `PATCH` (Admin bật lại) hoặc ping thành công (máy chủ `auto` và `manual`) hoặc tự đăng ký lại (máy chủ `auto`).
- `PATCH` sang `pending` hoặc `offline` → `409 INVALID_STATUS_TRANSITION`.

---

## 8. Ủy quyền vào phòng bằng join_token

- Khi lobby đã có máy chủ, `director` sinh `match_id` (`m_` + ULID) và **một `join_token` cho mỗi người chơi thật**: 32 byte ngẫu nhiên, mã hóa base64url không padding (43 ký tự).
- `director` gửi toàn bộ danh sách `players[{user_id, team, join_token, is_bot}]` cùng `player_count` cho Game Logic Server trong `POST /internal/rooms/accept`. Request không chứa `token_ttl_seconds`.
- Thời hạn `join_token` là logic nội bộ của Game Logic Server. Game Logic Server tự chọn thời hạn, lưu trong RAM `join_token → {match_id, user_id, team, expires_at, used}`, và có thể trả `token_ttl_seconds` trong phản hồi chấp nhận.
- `expires_at` trong `match_found` bằng thời điểm nhận phản hồi chấp nhận cộng với `token_ttl_seconds` trả về. Nếu phản hồi thiếu `token_ttl_seconds`, hoặc giá trị là `null`, không phải số nguyên, hay nhỏ hơn hoặc bằng 0, `join_token` không giới hạn thời hạn và `expires_at` là `null`.
- Khi client kết nối vào phòng kèm `join_token`, Game Logic Server kiểm tra **cục bộ trong RAM** (không gọi mạng):
  1. token tồn tại trong phòng;
  2. chưa hết hạn (`now < expires_at`);
  3. chưa dùng;
  4. nếu giao thức của game có gửi `user_id` thì phải khớp.
  Hợp lệ → cho vào và đánh dấu đã dùng. Không hợp lệ → từ chối kết nối.
- Token hết hạn mà người chơi chưa vào: Game Logic Server tự xóa token; cách xử lý slot trống (hủy phòng, thêm bot...) do từng game quyết định.
- Mỗi người chơi chỉ nhận `join_token` của chính mình trong `match_found`.
- Giao tiếp `director`/`admin-api` → Game Logic Server được xác thực bằng header `X-Game-Server-Secret: <GAME_SERVER_SECRET>` (so sánh hằng thời gian).

---

## 9. Trang web Admin

Tách thành 2 container: `admin-web` (Nginx + React SPA) và `admin-api` (Go REST). Các trang:

| Trang | Route SPA | Nội dung |
|---|---|---|
| Đăng nhập | `/login` | Form `username` + `password`, thông báo lỗi, liên kết tới trang đăng ký. |
| Đăng ký | `/register` | Form đăng ký công khai tài khoản admin. Tài khoản mới chờ root duyệt. |
| Chờ duyệt | mọi route khi tài khoản `pending` | Thông báo "Tài khoản của bạn đang chờ duyệt" và nút đăng xuất. |
| Tổng quan | `/` | Số người đang chờ theo game/mode/region, số máy chủ theo trạng thái, danh sách máy chủ đang cooldown, số trận đã tạo. Tự làm mới mỗi 5s. |
| Danh sách game | `/games` | Bảng game, trạng thái, số mode, nút tạo/sửa/xóa, bật/tắt. |
| Chi tiết game | `/games/:gameId` | Form sửa game + trình sửa danh sách mode (theo schema `modes_json`), tab Registration Keys (tạo, xem danh sách, thu hồi; key mới hiện một lần trong hộp thoại có nút copy), tab máy chủ của game. |
| Máy chủ game | `/servers` | Bảng máy chủ, lọc theo `game_id`, `region`, `status`, `source`; thêm thủ công, sửa, đổi trạng thái, duyệt `pending`, ping, xóa. Hiển thị kết quả health gần nhất và cooldown. |
| Audit Log | `/audit-logs` | Bảng nhật ký có lọc và phân trang. |
| Đổi mật khẩu | `/account/password` | Form đổi mật khẩu. |
| Danh sách tài khoản | `/admin-users` | Chỉ root. Xem tài khoản, đổi quyền read/write, disable và bật lại tài khoản admin. |
| Tài khoản chờ duyệt | `/admin-users/pending` | Chỉ root. Duyệt hoặc từ chối tài khoản mới. Từ chối sẽ xóa tài khoản. |

Yêu cầu chung: mọi dữ liệu lấy từ `/api/admin/*`; gặp `401` thì chuyển về `/login`; hiển thị `error.message` từ API khi thao tác thất bại. Ngôn ngữ giao diện: tiếng Việt (có thể để tiếng Anh nếu muốn phục vụ cộng đồng Public, nhưng mặc định tiếng Việt).

Phân quyền: `super_admin` là tài khoản root, luôn có quyền read và write, và là tài khoản duy nhất quản lý tài khoản admin. Tài khoản `super_admin` đầu tiên được seed từ biến môi trường. Admin thường (`operator`) có quyền read, hoặc read và write. Tài khoản chỉ có read xem được game, key, máy chủ, overview và audit log; các thao tác thay đổi dữ liệu yêu cầu quyền write. Root có thể đổi quyền của admin khác, không đổi quyền của chính mình. Admin thường không đổi quyền của bản thân hoặc tài khoản khác. Tài khoản admin mới đăng ký công khai cần root duyệt. Root có thể từ chối tài khoản chờ duyệt, khi đó tài khoản bị xóa; root cũng có thể disable và bật lại tài khoản admin.

---

## 10. Bảo mật & chống lạm dụng (checklist)

- [ ] **Không tin dữ liệu từ client khi bật xác thực:** với `AUTH_MODE=enabled`, `user_id` và `user_data` lấy từ `user_service`; nếu client gửi kèm `user_id` hoặc `user_data` thì bỏ qua. Với `AUTH_MODE=disabled`, `user_data` lấy từ client và `user_id` do server sinh.
- [ ] **Xác thực trực tiếp với `user_service`:** khi `AUTH_MODE=enabled`, gọi `user_service` qua gRPC hoặc HTTP mỗi lần tìm trận, timeout `USER_SERVICE_TIMEOUT_MS` (mặc định 2000ms). `valid=false` → `INVALID_TOKEN` và đóng kết nối; `is_banned=true` → `USER_BANNED` và đóng kết nối. Lỗi/timeout từ `user_service` → `INTERNAL_ERROR` (fail closed, không cho vào hàng đợi).
- [ ] **Rate limit** tại `frontend` theo IP (`RATE_LIMIT_IP_PER_MIN`) và theo `user_id` (`RATE_LIMIT_USER_PER_MIN`), dùng Redis.
- [ ] **Tối đa 1 ticket đang hoạt động cho mỗi `(game_id, user_id)`** bằng `SET NX` trên Redis; gửi `find_match` lần hai → `ALREADY_IN_QUEUE`.
- [ ] **Dọn ticket khi rớt mạng/hủy:** đóng WebSocket hoặc `cancel_match` → `DeactivateTickets` + xóa khóa; khóa và trạng thái ticket có TTL (`TICKET_STATE_TTL_SEC`) để không kẹt vĩnh viễn; ticket trong Open Match 2 tự hết hạn theo `expiration_time`.
- [ ] **Giới hạn kích thước message** WebSocket (`WS_MAX_MESSAGE_BYTES`) và thời gian chờ message đầu tiên (`WS_IDLE_TIMEOUT_SEC`).
- [ ] **`join_token`** ngẫu nhiên 32 byte, dùng một lần, TTL 60s, kiểm tra trong RAM của Game Logic Server.
- [ ] **Registration Key** chỉ lưu SHA-256, hiện một lần, thu hồi được, giới hạn theo game/region.
- [ ] **`X-Game-Server-Secret`** bắt buộc trên `/internal/health` và `/internal/rooms/accept`; so sánh bằng `crypto/subtle.ConstantTimeCompare`.
- [ ] **Chống SSRF khi kiểm tra ngược:** `health_url` và `accept_url` PHẢI là URL đầy đủ dùng `http`/`https`, có đường dẫn của API tương ứng, không chứa userinfo/query/fragment; nếu `REGISTRATION_ALLOWED_CONTROL_CIDRS` khác rỗng thì host phải thuộc một trong các CIDR đó; không đi theo redirect.
- [ ] **Admin session:** cookie `mm_admin_session` với `HttpOnly`, `Secure` (theo `ADMIN_COOKIE_SECURE`), `SameSite=Strict`, `Path=/api/admin`; session lưu Redis, TTL `ADMIN_SESSION_TTL_MIN`; mọi request thay đổi dữ liệu (`POST/PUT/PATCH/DELETE`) PHẢI có header `X-Requested-With: XMLHttpRequest` (chống CSRF bổ sung).
- [ ] **Mật khẩu Admin** băm bằng Argon2id; không log mật khẩu, token, key.
- [ ] **Giới hạn đăng nhập sai:** `ADMIN_LOGIN_MAX_FAILURES` lần trong `ADMIN_LOGIN_WINDOW_SEC` theo `username` + IP → `429 RATE_LIMITED`.
- [ ] **Audit Log** cho mọi thao tác thay đổi: đăng nhập, đăng xuất, đổi mật khẩu, tạo/sửa/xóa game, tạo/thu hồi key, tạo/sửa/xóa/duyệt máy chủ, tự đăng ký, deregister, tự offline.
- [ ] **Tách mạng nội bộ:** `postgres`, `redis`, `om-core`, `mmf`, `director`, `admin-api` không publish cổng ra host; `admin-web` chỉ bind `127.0.0.1` để đặt sau reverse proxy/VPN; production đặt TLS ở Nginx/LB phía trước.
- [ ] **Container chạy bằng user không phải root** (distroless/alpine `nonroot`).

---

## 11. Cấu trúc monorepo

```text
game_matchmaking_server/
├── cmd/
│   ├── frontend/              # main.go: WebSocket server cho Game Client
│   ├── admin-api/             # main.go: Admin REST API + API nội bộ tự đăng ký
│   ├── mmf/                   # main.go: gRPC MatchMakingFunctionService
│   ├── director/              # main.go: vòng lặp ghép trận, chọn máy chủ, cấp join_token
│   └── mock-game-server/      # main.go: Game Logic Server giả lập (dev/E2E)
├── internal/
│   ├── config/                # Đọc & kiểm tra biến môi trường, giá trị mặc định
│   ├── logging/               # slog JSON, LOG_LEVEL
│   ├── ids/                   # Sinh ticket public id, match_id, token, Registration Key
│   ├── httpx/                 # JSON response, error envelope, middleware request-id, recover
│   ├── auth/
│   │   ├── userauth/          # UserAuthClient interface + GrpcUserAuthClient + HTTPUserAuthClient
│   │   └── adminauth/         # Argon2id, session Redis, cookie, CSRF header, login rate limit
│   ├── userauthpb/            # Code sinh từ proto/user_auth.proto
│   ├── ompb/                  # Code sinh từ proto của Open Match 2 (api.proto, mmf.proto, messages.proto)
│   ├── openmatch/             # Client gọi om-core (CreateTicket, Activate, Deactivate, Invoke)
│   ├── storage/
│   │   ├── postgres/          # Kết nối pgx, chạy migrations (embed), repository
│   │   └── redisstore/        # Client Redis, cache cấu hình, Pub/Sub, lock, rate limit, cooldown
│   ├── games/                 # Model Game/Mode, validate modes_json, service quản lý game
│   ├── regkeys/               # Sinh/băm/xác minh Registration Key
│   ├── servers/               # Model máy chủ game, đăng ký thủ công/tự động, health client, cooldown
│   ├── allocator/             # Chọn máy chủ cho lobby + health theo yêu cầu + xử lý lỗi liên tiếp
│   ├── tickets/               # Trạng thái ticket dùng chung giữa frontend và director
│   ├── audit/                 # Ghi audit_logs
│   ├── frontend/              # Handler WebSocket, giao thức message
│   ├── adminapi/              # Router REST /api/admin/*, /api/internal/*
│   ├── matchfunction/         # Luật ghép trận (thuật toán MMF)
│   └── director/              # Vòng lặp director, xử lý lobby, timeout
├── migrations/
│   └── 001_init.sql           # Schema PostgreSQL (xem DATABASE_AND_CONFIG.md)
├── proto/
│   ├── user_auth.proto        # Contract với user_service
│   └── openmatch/             # api.proto, mmf.proto, messages.proto copy từ Open Match 2 (kèm LICENSE)
├── web/
│   └── admin/                 # React + TypeScript + Vite
│       ├── src/
│       │   ├── api/           # Client fetch /api/admin/*, kiểu dữ liệu
│       │   ├── pages/         # Login, Overview, Games, GameDetail, Servers, AuditLogs, ChangePassword
│       │   ├── components/
│       │   └── main.tsx
│       ├── nginx.conf         # Serve SPA + proxy /api/admin/*, /api/internal/*
│       ├── Dockerfile
│       └── package.json
├── scripts/
│   ├── gen-proto.sh           # Sinh code Go từ proto/
│   └── e2e.sh                 # Chạy kịch bản nghiệm thu E2E bằng Docker Compose
├── test/
│   └── e2e/                   # Test E2E (Go test với build tag "e2e" hoặc script)
├── docs/
│   ├── DESIGN.md
│   ├── API_CONTRACTS.md
│   ├── DATABASE_AND_CONFIG.md
│   └── IMPLEMENTATION_PLAN.md
├── .env.example
├── .gitignore
├── .dockerignore
├── Dockerfile                 # Multi-stage Go build, target: frontend, admin-api, mmf, director, mock-game-server
├── docker-compose.yml
├── Makefile                   # build, test, proto, up, down, e2e, lint
├── LICENSE                    # Apache-2.0
└── README.md                  # Hướng dẫn nhanh: clone, cp .env.example .env, docker compose up -d
```

---

## 12. `docker-compose.yml` tham chiếu đầy đủ

Lưu ý quan trọng so với bản thiết kế canvas cũ:

- Image Open Match 2 chính thức là `us-docker.pkg.dev/open-match-public-images/open-match2/om-core` (không phải `ghcr.io/...`).
- Cổng gRPC mặc định của `om-core` là `50581` (`OM_GRPC_PORT`).
- `om-core` đọc Redis qua `OM_REDIS_WRITE_HOST`/`OM_REDIS_READ_HOST` (không có biến `OM_REDIS_ADDR`).
- `om-core` luôn gửi username `default` và mật khẩu tới Redis (mặc định mật khẩu `om-redis`), vì vậy Redis trong compose PHẢI bật `requirepass`. Các service của repo dùng cùng mật khẩu qua `REDIS_USERNAME`/`REDIS_PASSWORD`.

```yaml
name: game_matchmaking_server

x-go-service: &go-service
  build:
    context: .
    dockerfile: Dockerfile
  restart: unless-stopped

x-common-env: &common-env
  LOG_LEVEL: ${LOG_LEVEL:-info}
  REDIS_ADDR: redis:6379
  REDIS_USERNAME: ${REDIS_USERNAME:-default}
  REDIS_PASSWORD: ${REDIS_PASSWORD}
  REDIS_DB: ${REDIS_DB:-0}
  DATABASE_URL: postgres://${POSTGRES_USER:-mm_user}:${POSTGRES_PASSWORD}@postgres:5432/${POSTGRES_DB:-matchmaking}?sslmode=disable
  DEFAULT_REGION: ${DEFAULT_REGION:-ap-southeast}
  CONFIG_RESYNC_INTERVAL_SEC: ${CONFIG_RESYNC_INTERVAL_SEC:-30}

services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_DB: ${POSTGRES_DB:-matchmaking}
      POSTGRES_USER: ${POSTGRES_USER:-mm_user}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
    volumes:
      - pg_data:/var/lib/postgresql/data
      - ./migrations:/docker-entrypoint-initdb.d:ro
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U $${POSTGRES_USER} -d $${POSTGRES_DB}"]
      interval: 5s
      timeout: 3s
      retries: 20
    networks: [backend]
    restart: unless-stopped

  redis:
    image: redis:7-alpine
    environment:
      REDIS_PASSWORD: ${REDIS_PASSWORD}
    command: ['sh', '-c', 'exec redis-server --appendonly yes --requirepass "$$REDIS_PASSWORD"']
    volumes:
      - redis_data:/data
    healthcheck:
      test: ['CMD-SHELL', 'redis-cli -a "$$REDIS_PASSWORD" --no-auth-warning ping | grep -q PONG']
      interval: 5s
      timeout: 3s
      retries: 20
    networks: [backend]
    restart: unless-stopped

  om-core:
    image: ${OM_CORE_IMAGE:-us-docker.pkg.dev/open-match-public-images/open-match2/om-core:latest}
    environment:
      OM_GRPC_PORT: "50581"
      OM_REDIS_WRITE_HOST: redis
      OM_REDIS_WRITE_PORT: "6379"
      OM_REDIS_WRITE_USER: ${REDIS_USERNAME:-default}
      OM_REDIS_WRITE_PASSWORD: ${REDIS_PASSWORD}
      OM_REDIS_READ_HOST: redis
      OM_REDIS_READ_PORT: "6379"
      OM_REDIS_READ_USER: ${REDIS_USERNAME:-default}
      OM_REDIS_READ_PASSWORD: ${REDIS_PASSWORD}
      OM_OTEL_SIDECAR: "false"
      OM_CACHE_TICKET_TTL_MS: ${OM_CACHE_TICKET_TTL_MS:-600000}
      OM_LOGGING_LEVEL: ${LOG_LEVEL:-info}
    depends_on:
      redis:
        condition: service_healthy
    networks: [backend]
    restart: unless-stopped

  admin-api:
    <<: *go-service
    build:
      context: .
      dockerfile: Dockerfile
      target: admin-api
    environment:
      <<: *common-env
      ADMIN_API_HTTP_ADDR: ":8082"
      ADMIN_INIT_USER: ${ADMIN_INIT_USER:-admin}
      ADMIN_INIT_PASSWORD: ${ADMIN_INIT_PASSWORD}
      ADMIN_SESSION_TTL_MIN: ${ADMIN_SESSION_TTL_MIN:-720}
      ADMIN_COOKIE_SECURE: ${ADMIN_COOKIE_SECURE:-false}
      ADMIN_LOGIN_MAX_FAILURES: ${ADMIN_LOGIN_MAX_FAILURES:-5}
      ADMIN_LOGIN_WINDOW_SEC: ${ADMIN_LOGIN_WINDOW_SEC:-900}
      GAME_SERVER_SECRET: ${GAME_SERVER_SECRET}
      HEALTHCHECK_TIMEOUT_MS: ${HEALTHCHECK_TIMEOUT_MS:-1500}
      REGISTRATION_ALLOWED_CONTROL_CIDRS: ${REGISTRATION_ALLOWED_CONTROL_CIDRS:-}
      REGISTRATION_RATE_LIMIT_IP_PER_MIN: ${REGISTRATION_RATE_LIMIT_IP_PER_MIN:-30}
      DB_MIGRATE_ON_START: "true"
    depends_on:
      postgres:
        condition: service_healthy
      redis:
        condition: service_healthy
    healthcheck:
      test: ["CMD", "/app/admin-api", "-healthcheck"]
      interval: 10s
      timeout: 3s
      retries: 10
    networks: [backend]
    restart: unless-stopped

  admin-web:
    build:
      context: ./web/admin
      dockerfile: Dockerfile
    ports:
      - "${ADMIN_WEB_BIND:-127.0.0.1}:${ADMIN_WEB_PORT:-8081}:80"
    depends_on:
      admin-api:
        condition: service_healthy
    networks: [backend]
    restart: unless-stopped

  mmf:
    <<: *go-service
    build:
      context: .
      dockerfile: Dockerfile
      target: mmf
    environment:
      <<: *common-env
      MMF_GRPC_ADDR: ":50502"
      MMF_HTTP_ADDR: ":9102"
    depends_on:
      redis:
        condition: service_healthy
      postgres:
        condition: service_healthy
    networks: [backend]
    restart: unless-stopped

  director:
    <<: *go-service
    build:
      context: .
      dockerfile: Dockerfile
      target: director
    environment:
      <<: *common-env
      DIRECTOR_HTTP_ADDR: ":9103"
      OM_CORE_ADDR: om-core:50581
      MMF_ADDR: mmf:50502
      DIRECTOR_INTERVAL_MS: ${DIRECTOR_INTERVAL_MS:-1000}
      GAME_SERVER_SECRET: ${GAME_SERVER_SECRET}
      HEALTHCHECK_TIMEOUT_MS: ${HEALTHCHECK_TIMEOUT_MS:-1500}
      ACCEPT_TIMEOUT_MS: ${ACCEPT_TIMEOUT_MS:-3000}
      SERVER_COOLDOWN_SEC: ${SERVER_COOLDOWN_SEC:-20}
      SERVER_OFFLINE_FAILURE_THRESHOLD: ${SERVER_OFFLINE_FAILURE_THRESHOLD:-3}
      NO_SERVER_REQUEUE_GRACE_SEC: ${NO_SERVER_REQUEUE_GRACE_SEC:-15}
    depends_on:
      redis:
        condition: service_healthy
      postgres:
        condition: service_healthy
      om-core:
        condition: service_started
      mmf:
        condition: service_started
    networks: [backend]
    restart: unless-stopped

  frontend:
    <<: *go-service
    build:
      context: .
      dockerfile: Dockerfile
      target: frontend
    ports:
      - "${FRONTEND_PORT:-8080}:8080"
    environment:
      <<: *common-env
      FRONTEND_HTTP_ADDR: ":8080"
      OM_CORE_ADDR: om-core:50581
      AUTH_MODE: ${AUTH_MODE:-disabled}
      USER_SERVICE_PROTOCOL: ${USER_SERVICE_PROTOCOL:-grpc}
      USER_SERVICE_ADDR: ${USER_SERVICE_ADDR:-}
      USER_SERVICE_TLS: ${USER_SERVICE_TLS:-false}
      USER_SERVICE_URL: ${USER_SERVICE_URL:-}
      USER_SERVICE_TIMEOUT_MS: ${USER_SERVICE_TIMEOUT_MS:-2000}
      RATE_LIMIT_IP_PER_MIN: ${RATE_LIMIT_IP_PER_MIN:-60}
      RATE_LIMIT_USER_PER_MIN: ${RATE_LIMIT_USER_PER_MIN:-10}
      TICKET_STATE_TTL_SEC: ${TICKET_STATE_TTL_SEC:-900}
      WS_MAX_MESSAGE_BYTES: ${WS_MAX_MESSAGE_BYTES:-4096}
      WS_IDLE_TIMEOUT_SEC: ${WS_IDLE_TIMEOUT_SEC:-30}
      WS_ALLOWED_ORIGINS: ${WS_ALLOWED_ORIGINS:-*}
      TRUST_PROXY_HEADERS: ${TRUST_PROXY_HEADERS:-false}
    depends_on:
      redis:
        condition: service_healthy
      postgres:
        condition: service_healthy
      om-core:
        condition: service_started
    networks: [backend]
    restart: unless-stopped

  mock-game-server:
    <<: *go-service
    profiles: ["dev"]
    build:
      context: .
      dockerfile: Dockerfile
      target: mock-game-server
    ports:
      - "127.0.0.1:${MOCK_GS_CONTROL_PORT:-9000}:9000"
      - "127.0.0.1:${MOCK_GS_CLIENT_PORT:-7777}:7777"
    environment:
      SERVER_ID: ${MOCK_GS_SERVER_ID:-mock-gs-01}
      GAME_ID: ${MOCK_GS_GAME_ID:-game_demo_1v1}
      REGION: ${MOCK_GS_REGION:-ap-southeast}
      CLIENT_HOST: ${MOCK_GS_CLIENT_HOST:-127.0.0.1}
      CLIENT_PORT: ${MOCK_GS_CLIENT_PORT:-7777}
      CONTROL_LISTEN_ADDR: ":9000"
      CONTROL_URL: ${MOCK_GS_CONTROL_URL:-http://mock-game-server:9000}
      MAX_ROOMS: ${MOCK_GS_MAX_ROOMS:-50}
      GAME_SERVER_SECRET: ${GAME_SERVER_SECRET}
      MATCHMAKING_REGISTER_URL: http://admin-api:8082
      MM_REGISTRATION_KEY: ${MOCK_GS_REGISTRATION_KEY:-}
      REGISTER_RETRY_MAX: ${MOCK_GS_REGISTER_RETRY_MAX:-30}
      DEREGISTER_ON_SHUTDOWN: "true"
      MOCK_GS_CLIENT_LISTEN_ADDR: ":7777"
    depends_on:
      admin-api:
        condition: service_healthy
    networks: [backend]
    restart: unless-stopped

networks:
  backend:
    driver: bridge

volumes:
  pg_data:
  redis_data:
```

Ghi chú:

- `$${VAR}` trong `command`/`healthcheck` là cách escape để Compose truyền `$VAR` cho shell bên trong container.
- `admin-api` (và mọi binary Go có HTTP) PHẢI hỗ trợ cờ `-healthcheck`: tự gọi `http://127.0.0.1:<port>/healthz` rồi thoát 0/1, để image distroless/scratch không cần `curl`.
- Healthcheck cho `mmf`, `director`, `frontend` làm tương tự nếu muốn; ở trên chỉ bắt buộc với `admin-api` vì `admin-web` phụ thuộc.
- Nếu máy build không truy cập được `us-docker.pkg.dev`, có thể tự build `om-core` từ mã nguồn Open Match 2 (Apache-2.0) và đặt `OM_CORE_IMAGE` trỏ tới image đó.

---

## 13. Ghi chú về Open Match 2

Những điểm agent cần biết để tích hợp đúng (theo mã nguồn Open Match 2):

1. **Ticket tạo ra ở trạng thái _inactive_.** Sau `CreateTicket`, `frontend` PHẢI gọi `ActivateTickets([ticket_id])` thì ticket mới xuất hiện trong pool gửi cho MMF.
2. **Ticket đã ghép được `om-core` tự chuyển sang inactive** trước/khi trả match cho Director. Muốn cho người chơi chờ tiếp (ví dụ không có máy chủ), `director` gọi `ActivateTickets` lại.
3. **Hủy ticket** = `DeactivateTickets([ticket_id])`. Ticket tự bị xóa khi tới `expiration_time`.
4. `frontend` đặt `ticket.expiration_time = now + TICKET_STATE_TTL_SEC`. `TICKET_STATE_TTL_SEC` PHẢI lớn hơn `max_wait_sec` lớn nhất của mọi mode.
5. **`CreateAssignments`/`WatchAssignments` đã deprecated** và không dùng. Kết quả được chuyển về `frontend` qua Redis Pub/Sub của chính repo này.
6. MMF implement `open_match2.MatchMakingFunctionService.Run(stream ChunkedMmfRunRequest) returns (stream StreamedMmfResponse)`. Nếu profile bị chia nhiều chunk (`num_chunks > 1`), MMF PHẢI gom ticket của các chunk cùng pool trước khi ghép.
7. Thư viện Go: module `github.com/googleforgames/open-match2/v2`, package `github.com/googleforgames/open-match2/v2/pkg/pb`. Có thể import trực tiếp, hoặc copy `proto/` của Open Match 2 vào `proto/openmatch/` rồi tự sinh code (giữ nguyên thông báo bản quyền Apache-2.0).
8. `director` gọi `InvokeMatchmakingFunctions` với `mmfs = [{name: "mmf", host: "mmf", port: 50502, type: GRPC}]` (tách host/port từ `MMF_ADDR`).

---

## 14. Giấy phép & định hướng Public

- Repo dự kiến phát hành **Public** để người khác clone về, chỉnh `.env` và dùng cho dự án của họ.
- License khuyến nghị: **Apache-2.0**, cùng license với Open Match 2; thêm file `LICENSE` và header bản quyền cho các file proto copy từ Open Match 2.
- README cần có: yêu cầu hệ thống (Docker + Docker Compose v2), các bước `cp .env.example .env`, đổi các mật khẩu/secret, `docker compose up -d`, `docker compose --profile dev up -d` để chạy kèm `mock-game-server`, địa chỉ trang Admin `http://127.0.0.1:8081`, và hướng dẫn tích hợp cho Game Logic Server (các endpoint trong `API_CONTRACTS.md` mục 3 và 4).
- Không hardcode secret, domain hay luật riêng của một game vào code; mọi thứ qua `.env` hoặc cấu hình trên Admin.
