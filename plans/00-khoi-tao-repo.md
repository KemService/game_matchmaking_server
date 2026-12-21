# Bước 00 — Khởi tạo repo

**Trạng thái:** Hoàn thành

**Phụ thuộc:** không có.

**Mục tiêu:** chuẩn bị module Go và các file khung của monorepo, để các bước sau có chỗ đặt code và lệnh build chung.

## Tài liệu tham chiếu

- [docs/IMPLEMENTATION_PLAN.md](../docs/IMPLEMENTATION_PLAN.md), bước 0
- [docs/DESIGN.md](../docs/DESIGN.md), mục 11 và mục 14
- [.env.example](../.env.example)
- [LICENSE](../LICENSE)

## File cần tạo hoặc sửa

| File | Việc cần làm |
|---|---|
| `go.mod` | `module github.com/KemNetServices/game_matchmaking_server`, Go `1.24` hoặc mới hơn. |
| `go.sum` | Sinh khi thêm dependency. |
| `.gitignore` | Giữ phần Go và `.env` hiện có. Thêm `node_modules/`, `web/admin/dist/`, `*.log`. |
| `.dockerignore` | Loại `.git`, `.env`, `node_modules`, `web/admin/dist`, `docs`, `plans`, file test và binary. Giữ `migrations/` và mã nguồn. |
| `Makefile` | Các target `build`, `test`, `vet`, `proto`, `lint`, `up`, `down`, `dev`, `e2e`. Target gọi script chưa tồn tại có thể báo rõ là thuộc bước sau. |
| `README.md` | Khung hướng dẫn ngắn: mục đích repo, liên kết tới `docs/` và `plans/`, yêu cầu Docker và Go. Hướng dẫn chạy đầy đủ được hoàn thiện ở bước 09. |
| `cmd/frontend/main.go` | Khung `package main` tối thiểu để `go build ./...` chạy được. |
| `cmd/admin-api/main.go` | Như trên. |
| `cmd/mmf/main.go` | Như trên. |
| `cmd/director/main.go` | Như trên. |
| `cmd/mock-game-server/main.go` | Như trên. |

Giữ nguyên [LICENSE](../LICENSE), [.env.example](../.env.example) và [proto/user_auth.proto](../proto/user_auth.proto).

## Dependency dự kiến

Thêm khi bước dùng tới, hoặc thêm sẵn ở bước này nếu muốn khóa phiên bản:

- `github.com/coder/websocket`
- `github.com/jackc/pgx/v5`
- `github.com/redis/go-redis/v9`
- `google.golang.org/grpc`
- `google.golang.org/protobuf`
- `github.com/oklog/ulid/v2`
- `golang.org/x/crypto`
- `github.com/googleforgames/open-match2/v2`

## Điều kiện hoàn thành

- [x] `go.mod` có đúng module path và phiên bản Go >= 1.24.
- [x] Năm thư mục trong `cmd/` biên dịch được.
- [x] `.gitignore` bỏ qua `.env`, binary Go và `node_modules`.
- [x] `.dockerignore` không loại `migrations/`.
- [x] `go build ./...` thành công.
- [x] `LICENSE` vẫn là Apache-2.0.

## Kiểm tra

```sh
go build ./...
```
