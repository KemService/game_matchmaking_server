# Bước 01 — Package dùng chung

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 00.

**Mục tiêu:** tạo các package nền mà mọi service dùng: cấu hình môi trường, log, sinh định danh, phản hồi HTTP và code protobuf của `user_auth`.

## Tài liệu tham chiếu

- [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md), mục 4
- [docs/API_CONTRACTS.md](../docs/API_CONTRACTS.md), mục 0
- [proto/user_auth.proto](../proto/user_auth.proto)
- [.env.example](../.env.example)

## File cần tạo hoặc sửa

| File | Trách nhiệm |
|---|---|
| `internal/config/config.go` | Đọc biến môi trường, áp dụng mặc định đúng mục 4 của DATABASE_AND_CONFIG. Hàm tải cấu hình theo từng service để service chỉ kiểm tra biến nó cần. |
| `internal/config/config_test.go` | Mặc định, parse số, biến bắt buộc bị thiếu, `AUTH_MODE` không hợp lệ. |
| `internal/logging/logging.go` | `slog` xuất JSON ra stdout. `LOG_LEVEL`: `debug`, `info`, `warn`, `error`. |
| `internal/ids/ids.go` | `tkt_` + ULID, `m_` + ULID, `join_token` 32 byte base64url không padding, Registration Key `mm_reg_` + 43 ký tự base64url, `hex(SHA-256(key))`, `key_prefix` 16 ký tự đầu, `key_last4`. Sinh ngẫu nhiên bằng `crypto/rand`. |
| `internal/ids/ids_test.go` | Định dạng và độ dài của từng loại định danh; hash ổn định. |
| `internal/httpx/httpx.go` | Ghi JSON; envelope lỗi `{"error":{"code","message","details"}}`; middleware request-id và recover; hỗ trợ cờ `-healthcheck` bằng cách gọi `GET http://127.0.0.1:<port>/healthz` rồi thoát 0 hoặc 1. |
| `internal/httpx/httpx_test.go` | Định dạng envelope lỗi và kết quả healthcheck. |
| `internal/userauthpb/` | Code Go sinh từ `proto/user_auth.proto`, package `userauthpb`. |
| `scripts/gen-proto.sh` | Gọi `protoc` với plugin Go và gRPC, xuất vào `internal/userauthpb`. Có thể chạy trong container nếu máy không cài `protoc`. |
| `Makefile` | Target `proto` gọi `scripts/gen-proto.sh`. |

## Quy tắc cấu hình

Biến bắt buộc phải báo lỗi nêu đúng tên biến:

- `REDIS_PASSWORD`
- `DATABASE_URL` với service kết nối PostgreSQL
- `ADMIN_INIT_PASSWORD` với `admin-api`, tối thiểu 8 ký tự khi bảng admin còn rỗng; kiểm tra độ dài lúc seed thuộc bước 03
- `GAME_SERVER_SECRET` với `admin-api`, `director`, `mock-game-server`
- `USER_SERVICE_ADDR` khi `AUTH_MODE=grpc`

`AUTH_MODE` chỉ nhận `mock` hoặc `grpc`.

`REDIS_DB` phải là `0`.

Giá trị mặc định lấy đúng bảng biến môi trường, ví dụ:

| Biến | Mặc định |
|---|---|
| `LOG_LEVEL` | `info` |
| `DEFAULT_REGION` | `ap-southeast` |
| `CONFIG_RESYNC_INTERVAL_SEC` | `30` |
| `USER_SERVICE_TIMEOUT_MS` | `2000` |
| `MOCK_AUTH_DEFAULT_MMR` | `1000` |
| `TICKET_STATE_TTL_SEC` | `900` |
| `DIRECTOR_INTERVAL_MS` | `1000` |
| `HEALTHCHECK_TIMEOUT_MS` | `1500` |
| `ALLOCATE_TIMEOUT_MS` | `3000` |
| `SERVER_COOLDOWN_SEC` | `20` |
| `SERVER_OFFLINE_FAILURE_THRESHOLD` | `3` |
| `JOIN_TOKEN_TTL_SEC` | `60` |
| `NO_SERVER_REQUEUE_GRACE_SEC` | `15` |

Không ghi mật khẩu, token hoặc key vào log.

## Protobuf

`proto/user_auth.proto` khai báo:

```text
option go_package = "github.com/KemNetServices/game_matchmaking_server/internal/userauthpb;userauthpb";
```

Code sinh ra phải giữ service `kem.user.v1.UserAuthService` và RPC `VerifyPlayer`.

Open Match 2 không chép proto vào repo ở bước này. Các bước sau import `github.com/googleforgames/open-match2/v2/pkg/pb`.

## Điều kiện hoàn thành

- [x] Cấu hình đọc đúng mặc định và từ chối biến bắt buộc bị thiếu.
- [x] Log là JSON và tôn trọng `LOG_LEVEL`.
- [x] Định danh đúng định dạng ở API_CONTRACTS mục 0.
- [x] Lỗi HTTP có envelope thống nhất.
- [x] `internal/userauthpb` biên dịch được và chứa client/server của `UserAuthService`.
- [x] `go build ./...` thành công.

## Kiểm tra

```sh
go build ./...
```
