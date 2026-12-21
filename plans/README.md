# Kế hoạch triển khai theo từng bước

Thư mục này chia Phase 1 của [docs/IMPLEMENTATION_PLAN.md](../docs/IMPLEMENTATION_PLAN.md) thành các file plan độc lập. Mỗi lần chỉ thực hiện **một bước**, chạy phần kiểm tra của bước đó, cập nhật trạng thái trong bảng dưới đây, rồi dừng.

Nguồn đặc tả, theo thứ tự ưu tiên khi có mâu thuẫn:

1. [docs/API_CONTRACTS.md](../docs/API_CONTRACTS.md) và [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md)
2. [docs/DESIGN.md](../docs/DESIGN.md)
3. [docs/IMPLEMENTATION_PLAN.md](../docs/IMPLEMENTATION_PLAN.md)

Nếu phải chọn cách xử lý khác tài liệu, ghi quyết định vào `README.md` của repo, mục "Ghi chú triển khai".

Phase 2 (Ready Check, party, dodge penalty, metrics, Kubernetes) không thuộc các plan này.

## Mục lục và trạng thái

| Bước | File | Phụ thuộc | Trạng thái |
|---|---|---|---|
| 00 | [00-khoi-tao-repo.md](00-khoi-tao-repo.md) | — | Hoàn thành |
| 01 | [01-package-dung-chung.md](01-package-dung-chung.md) | 00 | Hoàn thành |
| 02 | [02-postgresql-redis.md](02-postgresql-redis.md) | 01 | Hoàn thành |
| 03 | [03-admin-api.md](03-admin-api.md) | 02 | Hoàn thành |
| 04 | [04-admin-web.md](04-admin-web.md) | 03 | Hoàn thành |
| 05 | [05-mmf.md](05-mmf.md) | 02 | Hoàn thành |
| 06 | [06-director.md](06-director.md) | 02, 05 | Hoàn thành |
| 07 | [07-frontend.md](07-frontend.md) | 01, 02 | Hoàn thành |
| 08 | [08-mock-game-server.md](08-mock-game-server.md) | 01, 03 | Hoàn thành |
| 09 | [09-docker-e2e.md](09-docker-e2e.md) | 03–08 | Hoàn thành |

Trạng thái dùng một trong các giá trị: `Chưa làm`, `Đang làm`, `Hoàn thành`.

Thứ tự khuyến nghị: 00 → 01 → 02 → 03 → 04 → 05 → 06 → 07 → 08 → 09.

## Quy tắc khi thực hiện một bước

- Chỉ tạo hoặc sửa các file được liệt kê trong plan của bước đó. Nếu cần đụng file của bước khác, chỉ sửa phần tối thiểu để bước hiện tại biên dịch được và ghi lại lý do.
- Không đổi tên trường JSON, endpoint, mã lỗi, tên key Redis hoặc channel Pub/Sub đã đặc tả.
- Không hardcode secret, domain hay luật riêng của một game. Cấu hình đi qua biến môi trường hoặc trang Admin.
- Không thêm endpoint heartbeat hoặc gia hạn định kỳ cho Game Logic Server.
- Sau mỗi bước có mã Go: kiểm tra build/biên dịch bằng `go build ./...`. Không cần chạy test sau từng bước. Kiểm chứng tổng thể, gồm test và E2E, được chạy ở bước 09 khi hoàn thành toàn bộ Phase 1.
- Chỉ đánh dấu bước hoàn thành khi điều kiện hoàn thành trong file plan của bước đó đạt.

## Nguyên tắc thiết kế code

- `cmd/*/main.go` chỉ đọc cấu hình, nối dependency, khởi động server và xử lý tắt êm.
- HTTP dùng `net/http` của thư viện chuẩn, với pattern routing của Go 1.22 trở lên. Không thêm framework web.
- Interface chỉ dùng khi có từ hai cách triển khai. Trường hợp chính là `UserAuthClient`, gồm client gRPC và client mock.
- Tên key Redis và channel Pub/Sub nằm trong `internal/storage/redisstore/keys.go`.
- Lỗi HTTP dùng chung envelope trong `internal/httpx`.
- Protobuf Open Match 2 import từ `github.com/googleforgames/open-match2/v2/pkg/pb`.
- `proto/user_auth.proto` được sinh vào `internal/userauthpb`.
- `regkeys` nằm trong `internal/ids`. Ghi audit nằm trong repository PostgreSQL. Chọn máy chủ nằm trong `internal/director/allocate.go`.
- Cache cấu hình dùng chung cho frontend, mmf và director nằm trong `internal/configcache`.

## Cây file code dự kiến

```text
cmd/
  frontend/main.go
  admin-api/main.go
  mmf/main.go
  director/main.go
  mock-game-server/main.go

internal/
  config/config.go
  logging/logging.go
  ids/ids.go
  httpx/httpx.go
  auth/userauth.go
  auth/adminauth.go
  userauthpb/                         # code sinh từ proto/user_auth.proto
  openmatch/client.go
  storage/postgres/db.go
  storage/postgres/migrate.go
  storage/postgres/repo.go
  storage/redisstore/store.go
  storage/redisstore/keys.go
  configcache/cache.go
  games/modes.go
  servers/health.go
  tickets/state.go
  frontend/ws.go
  frontend/messages.go
  adminapi/router.go
  adminapi/auth.go
  adminapi/games.go
  adminapi/keys.go
  adminapi/servers.go
  adminapi/register.go
  adminapi/overview.go
  matchfunction/match.go
  matchfunction/service.go
  director/loop.go
  director/allocate.go
  mockgs/server.go
  mockgs/rooms.go

migrations/001_init.sql
web/admin/
proto/user_auth.proto
Dockerfile
docker-compose.yml
Makefile
scripts/gen-proto.sh
scripts/e2e.sh
test/e2e/
```

File test đặt cạnh file được kiểm thử, tên `*_test.go`.
