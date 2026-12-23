# Kiến trúc và container

[← Cài đặt và vận hành](../getting-started.md)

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

1. Game Client mở WebSocket tới `frontend` và gửi `find_solo_match`.
2. Khi `AUTH_MODE=enabled`, `frontend` xác thực người chơi với `user_service`.
3. `frontend` tạo ticket trên `om-core`.
4. `director` định kỳ yêu cầu `om-core` gọi `mmf` để ghép các ticket thành lobby.
5. `director` chọn Game Logic Server đang `enabled`, kiểm tra máy chủ còn sống, rồi yêu cầu máy chủ nhận lobby.
6. Game Logic Server tạo phòng và lưu liên kết giữa `join_token` của từng người chơi và phòng.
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
├── web/
│   └── admin/                 # Trang Admin: React + TypeScript + Vite + Nginx
├── docs/                      # Tài liệu hướng dẫn sử dụng
├── .env.example               # Mẫu biến môi trường
├── Dockerfile                 # Build frontend, admin-api, mmf, director
├── docker-compose.yml
├── Makefile
├── LICENSE                    # Apache-2.0
└── README.md
```
