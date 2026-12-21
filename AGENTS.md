# AGENTS.md — game_matchmaking_server

## 1. Mục tiêu & Nguồn sự thật duy nhất
Đây là dự án open-source Public (`KemNetServices/game_matchmaking_server`): máy chủ tìm và ghép trận đa game viết bằng Go, sử dụng Open Match 2 (`om-core`), Redis, PostgreSQL và giao diện quản trị web tách container, triển khai bằng Docker.

Mọi quyết định thiết kế, schema, API contract, mã lỗi, biến môi trường và thứ tự triển khai phải bám sát các tài liệu gốc trong repo:
- `docs/DESIGN.md` — kiến trúc tổng thể, container, luồng nghiệp vụ và `docker-compose.yml`
- `docs/API_CONTRACTS.md` — contract WebSocket, gRPC, internal HTTP và Admin REST API
- `docs/DATABASE_AND_CONFIG.md` — SQL migration PostgreSQL, schema `modes_json`, Redis keyspace và biến môi trường
- `docs/IMPLEMENTATION_PLAN.md` — thứ tự triển khai Phase 1 (MVP) và tiêu chí nghiệm thu
- `proto/user_auth.proto` & `.env.example`

Không tự ý đổi tên trường JSON, endpoint, mã lỗi, tên bảng SQL hoặc biến môi trường khác với các file trên. Nếu phát hiện mâu thuẫn, hãy báo rõ trước khi sửa.

## 2. Ràng buộc kiến trúc bắt buộc
- **Open Match 2:** dùng đúng image `us-docker.pkg.dev/open-match-public-images/open-match2/om-core`, cổng gRPC `50581`, cấu hình Redis qua `OM_REDIS_WRITE_HOST` và `OM_REDIS_READ_HOST`.
- **Tách container Admin:** `admin-api` (Go REST API) và `admin-web` (Nginx phục vụ React/TypeScript/Vite SPA, proxy `/api/admin/*` sang `admin-api`) là 2 container độc lập. `web/admin` chỉ gọi REST API và hiển thị dữ liệu.
- **Xác thực người chơi:** không bao giờ tin `user_id` hay `mmr` do client gửi lên. `frontend` luôn gọi qua interface `UserAuthClient` (`VerifyPlayer(access_token, game_id)` gRPC, timeout 1–2s), kèm `MockUserAuthClient` khi `AUTH_MODE=mock`.
- **Đăng ký Game Logic Server (song song 2 chế độ):**
  - `manual`: Admin tạo/sửa/xóa trên trang web.
  - `auto`: máy chủ game gọi `POST /api/internal/servers/register` **1 lần lúc khởi động** kèm `Authorization: Bearer <MM_REGISTRATION_KEY>` (khóa tạo theo `game_id`, lưu mã băm `SHA-256` trong PostgreSQL) + kiểm tra ngược `GET <control_url>/internal/health` 1 lần.
  - **Không viết cơ chế gia hạn/heartbeat định kỳ từ Game Logic Server.** Khi tắt êm có thể gọi `POST /api/internal/servers/deregister`; trường hợp sập đột ngột được xử lý bằng on-demand heartbeat từ `director` (timeout 1–2s, cooldown Redis 15–30s, lỗi liên tiếp N lần tự chuyển máy chủ `auto` sang `offline`).
- **Ủy quyền vào phòng:** `director` sinh `join_token` dùng 1 lần (TTL 60s) và truyền danh sách `players` cho Game Logic Server trong `POST /internal/rooms/allocate`. Game Logic Server tự kiểm tra `join_token` trong RAM.
- **Đồng bộ cấu hình nóng & Audit:** mọi thao tác tạo/sửa/xóa ở `admin-api` phải ghi PostgreSQL, cập nhật/xóa cache Redis + phát sự kiện Redis Pub/Sub để `frontend`, `mmf`, `director` áp dụng ngay không cần restart, và ghi `audit_logs`.

## 3. Quy tắc viết code & Repo Public
- **Tối giản (YAGNI):** tập trung hoàn thiện đúng phạm vi Phase 1 (MVP) trong `docs/IMPLEMENTATION_PLAN.md`; không tự thêm tính năng ngoài đặc tả (Ready Check, Party queue, Prometheus...) khi chưa được yêu cầu.
- **Go Backend (`cmd/`, `internal/`):**
  - Mọi lời gọi HTTP, gRPC, PostgreSQL, Redis đều truyền `context.Context` có timeout rõ ràng.
  - Dùng structured JSON logging (`log/slog`). **Tuyệt đối không log** mật khẩu, cookie phiên, `MM_REGISTRATION_KEY`, `GAME_SERVER_SECRET` hay `join_token`.
  - Áp dụng rate limit theo IP và `user_id`, khóa tối đa 1 active ticket mỗi `user_id` trên Redis, và hủy ticket ngay khi client ngắt WebSocket hoặc bấm Cancel.
- **Bảo mật Admin:** mật khẩu băm bằng Argon2id; phiên đăng nhập lưu Redis với cookie `HttpOnly`, `Secure` (bật cấu hình được cho local HTTP), `SameSite=Strict`.
- **Sẵn sàng cho Public repo:** không hardcode IP, mật khẩu, domain hay luật riêng của bất kỳ game cụ thể nào; mọi cấu hình đưa ra `.env.example` với giá trị mặc định dễ chạy local qua `docker compose up`.

## 4. Quy tắc làm việc & Kiểm chứng
- Triển khai theo đúng thứ tự trong `docs/IMPLEMENTATION_PLAN.md`, lần lượt theo từng file plan trong thư mục `plans/`.
- Tổ chức mã theo cây file trong `plans/README.md`: `internal/auth/userauth.go`, `internal/auth/adminauth.go`, Registration Key trong `internal/ids`, audit trong repository PostgreSQL, chọn máy chủ trong `internal/director/allocate.go`, cache cấu hình dùng chung trong `internal/configcache`. Protobuf Open Match 2 import từ `github.com/googleforgames/open-match2/v2/pkg/pb`.
- Mọi thao tác tạo/sửa/xóa ở `admin-api` ghi `audit_logs`; nội dung audit không chứa mật khẩu, hash mật khẩu, Registration Key hoặc hash của key.
- **Không cần chạy test sau từng bước nhỏ.** Chỉ cần kiểm tra build/biên dịch và chạy kiểm chứng tổng thể khi hoàn thành xong toàn bộ Phase 1 (gồm `docker compose up` với `mock-game-server` để xác nhận chạy thông luồng từ Admin tạo game → mock server tự đăng ký → 2 client ghép trận → nhận `join_token` → vào phòng).
- Khi dùng thêm skill hỗ trợ: chỉ bật skill UI/UX cho phần `web/admin`, và chỉ chạy rà soát bảo mật sau khi hoàn thiện MVP.