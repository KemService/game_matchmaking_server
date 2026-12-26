# Biến môi trường

[← Cấu hình](../configuration.md)

Tạo `.env` từ [`.env.example`](../../.env.example) và chỉnh các giá trị theo môi trường triển khai.

```powershell
Copy-Item .env.example .env
```

```bash
cp .env.example .env
```

Giữ `.env` ngoài Git. Sau khi đổi biến môi trường, chạy `docker compose up -d` để áp dụng cho các container liên quan.

Giá trị mặc định dưới đây là giá trị trong `.env.example` và trong `docker-compose.yml`.

### Bắt buộc đổi trước khi chạy

| Biến | Giá trị mẫu | Mô tả |
|---|---|---|
| `POSTGRES_PASSWORD` | `change_me_postgres_password` | Mật khẩu PostgreSQL |
| `REDIS_PASSWORD` | `change_me_redis_password` | Mật khẩu Redis. Redis bật `requirepass` vì `om-core` luôn gửi mật khẩu |
| `ADMIN_INIT_PASSWORD` | `change_me_admin_password` | Mật khẩu tài khoản root đầu tiên, tối thiểu 8 ký tự |

### Chung

| Biến | Mặc định | Mô tả |
|---|---|---|
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` hoặc `error`. Log dạng JSON ghi ra stdout |
| `DEFAULT_REGION` | `ap-southeast` | Region dùng khi Game Client hoặc máy chủ game không gửi `region` |
| `CONFIG_RESYNC_INTERVAL_SEC` | `30` | Chu kỳ, tính bằng giây, để `frontend`, `mmf` và `director` đọc lại toàn bộ cache cấu hình từ Redis |

### PostgreSQL

| Biến | Mặc định | Mô tả |
|---|---|---|
| `POSTGRES_DB` | `matchmaking` | Tên database |
| `POSTGRES_USER` | `mm_user` | User database |
| `POSTGRES_PASSWORD` | `change_me_postgres_password` | Mật khẩu database |

`docker-compose.yml` tạo `DATABASE_URL` cho các dịch vụ Go từ ba biến trên, dạng `postgres://<user>:<password>@postgres:5432/<database>?sslmode=disable`.

### Redis

| Biến | Mặc định | Mô tả |
|---|---|---|
| `REDIS_USERNAME` | `default` | User Redis |
| `REDIS_PASSWORD` | `change_me_redis_password` | Mật khẩu Redis |
| `REDIS_DB` | `0` | Phải là `0`, vì Redis dùng chung với `om-core` |

### Open Match 2

| Biến | Mặc định | Mô tả |
|---|---|---|
| `OM_CORE_IMAGE` | `us-docker.pkg.dev/open-match-public-images/open-match2/om-core:latest` | Image của `om-core`. Khi chạy production, nên ghim tag hoặc digest cụ thể |
| `OM_CACHE_TICKET_TTL_MS` | `3600000` | Thời gian sống tối đa của ticket mà `om-core` chấp nhận, tính bằng mili giây |

### frontend

| Biến | Mặc định | Mô tả |
|---|---|---|
| `FRONTEND_PORT` | `8080` | Cổng của `frontend` mở ra host |
| `AUTH_MODE` | `disabled` | `enabled`: xác thực người chơi với `user_service`. `disabled`: không xác thực, `user_data` lấy từ Game Client |
| `USER_SERVICE_SECRET` | rỗng | Bearer token riêng của User Service, bắt buộc khi bật Auth |
| `USER_SERVICE_URL` | rỗng | URL gốc HTTP hoặc HTTPS của User Service, bắt buộc khi bật Auth |
| `USER_DATA_URL` | rỗng | URL API `user_data` của User Service mà Game Logic Server truy cập được; đặt cho frontend và director. Rỗng thì Accept không có `user_data_url` |
| `USER_SERVICE_TIMEOUT_MS` | `2000` | Thời gian chờ lời gọi `user_service`, tính bằng mili giây |
| `USER_SERVICE_MAX_RESPONSE_KB` | `2048` | Kích thước tối đa của phản hồi `user_service`, gồm cả `user_data`, tính bằng KB |
| `USER_SERVICE_DATA_TOKEN_TTL_SEC` | `3600` | Thời hạn data token của người chơi, từ 1 đến 86400 giây |
| `RATE_LIMIT_IP_PER_MIN` | `60` | Số lần `find_solo_match` tối đa mỗi phút cho một IP |
| `RATE_LIMIT_USER_PER_MIN` | `10` | Số lần `find_solo_match` tối đa mỗi phút cho một `user_id` |
| `TICKET_STATE_TTL_SEC` | `900` | Thời gian sống của từng ticket nội bộ trong Redis và Open Match, tính bằng giây. Frontend thay ticket nội bộ khi kết nối còn đang tìm trận. |
| `WS_MAX_MESSAGE_BYTES` | `4096` | Kích thước tối đa của một frame WebSocket |
| `WS_IDLE_TIMEOUT_SEC` | `30` | Thời gian chờ message hợp lệ đầu tiên trên kết nối WebSocket, tính bằng giây |
| `WS_ALLOWED_ORIGINS` | `*` | Danh sách origin được phép, cách nhau bởi dấu phẩy, hoặc `*` |
| `CUSTOM_MATCH_START_TIMEOUT_SEC` | `600` | Phòng custom match chưa bắt đầu trận quá thời gian này thì giải tán. `0` là không giới hạn |
| `TEAM_MATCH_SEARCH_TIMEOUT_SEC` | `600` | Đội team match chưa tìm trận quá thời gian này thì giải tán. `0` là không giới hạn |
| `MATCH_RETURN_TIMEOUT_SEC` | `60` | Sau khi trận kết thúc, thành viên chưa quay lại phòng quá thời gian này thì bị đưa ra. `0` là không giới hạn |
| `TRUST_PROXY_HEADERS` | `false` | `true`: lấy IP client từ `X-Forwarded-For`. Chỉ bật khi `frontend` nằm sau reverse proxy tin cậy |

### Admin

| Biến | Mặc định | Mô tả |
|---|---|---|
| `ADMIN_WEB_BIND` | `127.0.0.1` | Địa chỉ bind trên host cho giao diện và API Admin. Giữ trên localhost và đặt reverse proxy có TLS hoặc VPN phía trước |
| `ADMIN_WEB_PORT` | `8081` | Cổng host dùng chung cho giao diện và API Admin |
| `ADMIN_INTERNAL_PORT` | `8082` | Cổng mà service `admin` lắng nghe trong container, dùng chung cho giao diện và API |
| `ADMIN_WEB_DIR` | Trống khi chạy Go trực tiếp | Thư mục chứa bản build React, ví dụ `internal/admin/web/dist`. Image Docker đặt sẵn `/app/admin-ui` |
| `GAME_SERVER_API_BASE_URL` | địa chỉ đang mở trang Admin | Địa chỉ HTTP(S) mà Game Logic Server có thể truy cập, gồm giao thức, hostname và cổng nếu cần. Tab **Registration Keys** dùng giá trị này để tạo bốn URL sao chép |
| `ADMIN_INIT_USER` | `admin` | Tên đăng nhập của tài khoản root đầu tiên |
| `ADMIN_INIT_PASSWORD` | `change_me_admin_password` | Mật khẩu của tài khoản root đầu tiên, tối thiểu 8 ký tự |
| `ADMIN_SESSION_TTL_MIN` | `720` | Thời hạn phiên đăng nhập Admin, tính bằng phút. Được gia hạn khi sử dụng |
| `ADMIN_COOKIE_SECURE` | `false` | Đặt `true` khi trang Admin chạy qua HTTPS |
| `ADMIN_LOGIN_MAX_FAILURES` | `5` | Số lần đăng nhập sai tối đa trong khoảng `ADMIN_LOGIN_WINDOW_SEC` |
| `ADMIN_LOGIN_WINDOW_SEC` | `900` | Khoảng thời gian tính số lần đăng nhập sai, tính bằng giây |

Tài khoản root đầu tiên chỉ được tạo khi chưa có tài khoản Admin nào. Đổi `ADMIN_INIT_PASSWORD` sau đó không thay đổi mật khẩu đã lưu.

Có thể để trống `GAME_SERVER_API_BASE_URL` khi build image và khởi động Admin lần đầu. Trang Admin sẽ tạo các URL API dựa trên địa chỉ đang mở trong trình duyệt. Nếu Game Logic Server cần dùng địa chỉ khác, điền địa chỉ đó vào `.env` rồi chạy `docker compose up -d admin` để áp dụng. Khi chạy Go trực tiếp, đặt biến trong môi trường của tiến trình `admin` trước khi khởi động lại.

### Game Logic Server

| Biến | Mặc định | Mô tả |
|---|---|---|
| `HEALTHCHECK_TIMEOUT_MS` | `1500` | Thời gian chờ khi gọi `GET <health_url>`, tính bằng mili giây |
| `ACCEPT_TIMEOUT_MS` | `3000` | Thời gian chờ khi gọi `POST <accept_url>`, tính bằng mili giây |
| `SERVER_COOLDOWN_SEC` | `20` | Thời gian cooldown sau khi máy chủ lỗi, tính bằng giây. Khuyến nghị 15–30 |
| `SERVER_OFFLINE_FAILURE_THRESHOLD` | `3` | Số lần lỗi liên tiếp trước khi máy chủ chuyển sang `offline` |
| `NO_SERVER_REQUEUE_GRACE_SEC` | `15` | Thời gian chờ cấp phòng trước khi Game Client nhận `NO_SERVER_AVAILABLE`, tính bằng giây |
| `REGISTRATION_ALLOWED_CONTROL_CIDRS` | rỗng | Danh sách CIDR được phép cho host của `health_url` và `accept_url`, cách nhau bởi dấu phẩy, ví dụ `10.0.0.0/8,172.16.0.0/12`. Để trống nghĩa là cho phép mọi địa chỉ, chỉ nên dùng trong mạng tin cậy |
| `REGISTRATION_RATE_LIMIT_IP_PER_MIN` | `30` | Số request tự đăng ký và hủy đăng ký tối đa mỗi phút từ một IP |

### director

| Biến | Mặc định | Mô tả |
|---|---|---|
| `DIRECTOR_INTERVAL_MS` | `1000` | Chu kỳ chạy ghép trận, tính bằng mili giây |

## Ràng buộc giữa các biến

- `OM_CACHE_TICKET_TTL_MS` phải lớn hơn hoặc bằng `TICKET_STATE_TTL_SEC * 1000`. `frontend` đặt thời điểm hết hạn của ticket trên `om-core` bằng hiện tại cộng `TICKET_STATE_TTL_SEC`. `om-core` từ chối tạo ticket nếu thời điểm hết hạn vượt quá giới hạn `OM_CACHE_TICKET_TTL_MS`.
- Cấu hình mode phải có `algorithm` và `algorithm_config`. Chuẩn bị cấu hình mode mới trước khi chuyển phiên bản. Mode cũ sẽ không được đưa vào hàng đợi.
- `REDIS_DB` phải là `0`.
- Khi `AUTH_MODE=enabled`, đặt `USER_SERVICE_URL` và `USER_SERVICE_SECRET` trên frontend. Xem [hợp đồng HTTP và JSON của User Service](../game-client/user-service.md).
- `ADMIN_INIT_PASSWORD` phải dài tối thiểu 8 ký tự.
- Trong `.env.example`, chú thích của `USER_SERVICE_SECRET` và `REGISTRATION_ALLOWED_CONTROL_CIDRS` nằm ở dòng phía trên. Nếu đặt chú thích cùng dòng với giá trị để trống, Docker Compose giữ lại chú thích như một phần của giá trị.
