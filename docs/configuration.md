# Cấu hình

Cấu hình triển khai nằm trong file `.env`. Tạo file này từ [`.env.example`](../.env.example):

```sh
cp .env.example .env
```

Trên Windows PowerShell: `Copy-Item .env.example .env`.

Không commit file `.env`. Sau khi đổi biến môi trường, khởi động lại các container liên quan để áp dụng:

```sh
docker compose up -d
```

Cấu hình game, mode và máy chủ game được thay đổi trên trang Admin và có hiệu lực mà không cần khởi động lại. Xem [Hướng dẫn trang Admin](admin.md).

## Biến môi trường

Giá trị mặc định dưới đây là giá trị trong `.env.example` và trong `docker-compose.yml`.

### Bắt buộc đổi trước khi chạy

| Biến | Giá trị mẫu | Mô tả |
|---|---|---|
| `POSTGRES_PASSWORD` | `change_me_postgres_password` | Mật khẩu PostgreSQL |
| `REDIS_PASSWORD` | `change_me_redis_password` | Mật khẩu Redis. Redis bật `requirepass` vì `om-core` luôn gửi mật khẩu |
| `ADMIN_INIT_PASSWORD` | `change_me_admin_password` | Mật khẩu tài khoản root đầu tiên, tối thiểu 8 ký tự |
| `GAME_SERVER_SECRET` | Thay giá trị mẫu | Bearer token cho Health, Accept, Config, Drain và Resume của các Game Logic Server |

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
| `USER_SERVICE_TIMEOUT_MS` | `2000` | Thời gian chờ lời gọi `user_service`, tính bằng mili giây |
| `RATE_LIMIT_IP_PER_MIN` | `60` | Số lần `find_solo_match` tối đa mỗi phút cho một IP |
| `RATE_LIMIT_USER_PER_MIN` | `10` | Số lần `find_solo_match` tối đa mỗi phút cho một `user_id` |
| `TICKET_STATE_TTL_SEC` | `900` | Thời gian sống của từng ticket nội bộ trong Redis và Open Match, tính bằng giây. Frontend thay ticket nội bộ khi kết nối còn đang tìm trận. |
| `WS_MAX_MESSAGE_BYTES` | `4096` | Kích thước tối đa của một frame WebSocket |
| `WS_IDLE_TIMEOUT_SEC` | `30` | Thời gian chờ message hợp lệ đầu tiên trên kết nối WebSocket, tính bằng giây |
| `WS_ALLOWED_ORIGINS` | `*` | Danh sách origin được phép, cách nhau bởi dấu phẩy, hoặc `*` |
| `TRUST_PROXY_HEADERS` | `false` | `true`: lấy IP client từ `X-Forwarded-For`. Chỉ bật khi `frontend` nằm sau reverse proxy tin cậy |

### Admin

| Biến | Mặc định | Mô tả |
|---|---|---|
| `ADMIN_WEB_BIND` | `127.0.0.1` | Địa chỉ host mà cổng `admin-web` bind vào. Giữ trên localhost và đặt reverse proxy có TLS hoặc VPN phía trước |
| `ADMIN_WEB_PORT` | `8081` | Cổng của trang Admin trên host |
| `ADMIN_INIT_USER` | `admin` | Tên đăng nhập của tài khoản root đầu tiên |
| `ADMIN_INIT_PASSWORD` | `change_me_admin_password` | Mật khẩu của tài khoản root đầu tiên, tối thiểu 8 ký tự |
| `ADMIN_SESSION_TTL_MIN` | `720` | Thời hạn phiên đăng nhập Admin, tính bằng phút. Được gia hạn khi sử dụng |
| `ADMIN_COOKIE_SECURE` | `false` | Đặt `true` khi trang Admin chạy qua HTTPS |
| `ADMIN_LOGIN_MAX_FAILURES` | `5` | Số lần đăng nhập sai tối đa trong khoảng `ADMIN_LOGIN_WINDOW_SEC` |
| `ADMIN_LOGIN_WINDOW_SEC` | `900` | Khoảng thời gian tính số lần đăng nhập sai, tính bằng giây |

Tài khoản root đầu tiên chỉ được tạo khi chưa có tài khoản Admin nào. Đổi `ADMIN_INIT_PASSWORD` sau đó không thay đổi mật khẩu đã lưu.

### Game Logic Server

| Biến | Mặc định | Mô tả |
|---|---|---|
| `GAME_SERVER_SECRET` | Thay giá trị mẫu | Bearer token cho Health, Accept, Config, Drain và Resume của các Game Logic Server |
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
- Khi `AUTH_MODE=enabled`, đặt `USER_SERVICE_URL` và `USER_SERVICE_SECRET` trên frontend. Chuyển đồng bộ cả ba dịch vụ sang JSON mới và Bearer token. Không còn hỗ trợ Auth gRPC hoặc phản hồi cũ.
- `ADMIN_INIT_PASSWORD` phải dài tối thiểu 8 ký tự.
- Trong `.env.example`, chú thích của `USER_SERVICE_SECRET` và `REGISTRATION_ALLOWED_CONTROL_CIDRS` nằm ở dòng phía trên. Nếu đặt chú thích cùng dòng với giá trị để trống, Docker Compose giữ lại chú thích như một phần của giá trị.

## Dữ liệu trong PostgreSQL

PostgreSQL lưu dữ liệu bền vững. Schema được tạo bởi [`migrations/001_init.sql`](../migrations/001_init.sql). `admin-api` chạy migration khi khởi động.

| Bảng | Nội dung |
|---|---|
| `schema_migrations` | Danh sách migration đã chạy |
| `admin_users` | Tài khoản Admin: tên đăng nhập, mật khẩu đã băm bằng Argon2id, vai trò root hoặc admin, trạng thái `pending`, `active` hoặc `disabled`, quyền `can_read` và `can_write` |
| `games` | Game: `game_id`, `game_code`, tên, mô tả, trạng thái `enabled` hoặc `disabled`, và cấu hình mode trong `modes_json` |
| `registration_keys` | Registration Key của từng game: tên, region giới hạn, giá trị băm SHA-256 của key, phần đầu và 4 ký tự cuối, tùy chọn tự duyệt, thời điểm thu hồi. Key gốc không được lưu |
| `game_servers` | Game Logic Server: `server_id`, game, region, `is_approved`, `health_url`, `accept_url`, `drain_url`, `resume_url`, `config_url`, `start_url`, `stop_url`, `reset_url` (tùy chọn), `status`, `admission_paused` và metadata |
| `audit_logs` | Nhật ký thao tác: tác nhân, hành động, đối tượng, thay đổi, IP và thời gian |

Xóa một game sẽ xóa Registration Key và máy chủ của game đó.

Dữ liệu PostgreSQL nằm trong volume `pg_data`. Lệnh `docker compose down -v` xóa volume này.

## Dữ liệu trong Redis

Redis lưu trạng thái tạm thời:

- Ticket của Open Match 2 và trạng thái ticket đang chờ.
- Cache cấu hình game và máy chủ game, được đồng bộ từ PostgreSQL.
- Khóa giới hạn mỗi người chơi một ticket cho mỗi game.
- Phiên đăng nhập Admin, số lần đăng nhập sai và bộ đếm rate limit.
- Cooldown, số lần lỗi liên tiếp và kết quả health gần nhất của máy chủ game.
- Kênh Pub/Sub dùng để báo thay đổi cấu hình và gửi kết quả ghép trận tới `frontend`.
- Số trận đã tạo.

Các khóa của ứng dụng dùng tiền tố `mm:`. Open Match 2 dùng khóa riêng trong cùng Redis. Không chạy `FLUSHDB` hoặc `FLUSHALL` trên Redis này.

Dữ liệu Redis nằm trong volume `redis_data`, và Redis bật AOF.

## Cập nhật cấu hình nóng

Khi Admin tạo, sửa hoặc xóa game, hoặc khi danh sách máy chủ game thay đổi, `admin-api` lưu thay đổi vào PostgreSQL, cập nhật cache trên Redis và gửi thông báo thay đổi cấu hình.

`frontend`, `mmf` và `director` nhận thông báo và cập nhật cache trong bộ nhớ. Các dịch vụ này cũng đọc lại toàn bộ cache từ Redis mỗi `CONFIG_RESYNC_INTERVAL_SEC` giây, để phục hồi nếu bỏ lỡ một thông báo.

PostgreSQL là nguồn dữ liệu gốc. Nếu cache trên Redis bị mất, các dịch vụ dựng lại cache từ PostgreSQL.

Thay đổi máy chủ do tự đăng ký, hủy đăng ký hoặc tự chuyển sang `offline` cũng được đồng bộ theo cách này.

### Chuyển đổi sang trạng thái server online và offline

Migration 002 yêu cầu bảng game_servers trống. Dừng các dịch vụ ghi dữ liệu, dọn một lần các bản ghi server cũ cùng cache cấu hình server, Health, cooldown và bộ đếm lỗi tương ứng. Giữ dữ liệu game, Registration Key và tài khoản. Không xóa toàn bộ Redis. Sau khi áp dụng migration, các server cũ phải bỏ ID cũ, đăng ký mới và lưu ID được cấp.
