# Dữ liệu PostgreSQL và Redis

[← Cấu hình](../configuration.md)

## Dữ liệu trong PostgreSQL

PostgreSQL lưu dữ liệu bền vững. Schema được tạo bởi [`migrations/001_init.sql`](../../migrations/001_init.sql). `admin` chạy migration khi khởi động nếu `DB_MIGRATE_ON_START=true`. Giá trị mặc định và cấu hình Docker Compose đều bật tùy chọn này.

Nếu PostgreSQL đã áp dụng `001_init` từ bản trước khi gộp schema trạng thái Game Logic Server, hãy dùng một database mới để khởi tạo theo schema hiện tại.

| Bảng | Nội dung |
|---|---|
| `schema_migrations` | Danh sách migration đã chạy |
| `admin_users` | Tài khoản Admin: tên đăng nhập, tên hiển thị, email, mật khẩu đã băm bằng Argon2id, vai trò root hoặc admin, trạng thái `pending`, `active` hoặc `disabled`, quyền `can_read` và `can_write` |
| `games` | Game: `game_id`, `game_code`, tên, mô tả, trạng thái `enabled` hoặc `disabled`, và cấu hình mode trong `modes_json` |
| `registration_keys` | Registration Key của từng game: tên, region giới hạn, giá trị băm SHA-256 của key, phần đầu và 4 ký tự cuối, tùy chọn tự duyệt, thời điểm thu hồi. Key gốc không được lưu |
| `game_servers` | Game Logic Server: `server_id`, game, region, `is_approved`, `health_url`, `accept_url`, `drain_url`, `resume_url`, `config_url`, `start_url`, `stop_url`, `reset_url` (tùy chọn), `is_online`, `unresponsive`, `unresponsive_since` (thời điểm bật cờ, NULL khi cờ tắt), `admission_paused` và metadata |
| `audit_logs` | Nhật ký thao tác: tác nhân, hành động, đối tượng, thay đổi, IP và thời gian |

Xóa một game sẽ xóa Registration Key và máy chủ của game đó.

Dữ liệu PostgreSQL nằm trong volume `postgres_data`. Lệnh `docker compose down -v` xóa volume này.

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

Dữ liệu Redis nằm trong volume `redis_store`, và Redis bật AOF.
