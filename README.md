# game_matchmaking_server

Matchmaking Server dùng chung cho nhiều game, dựa trên Open Match 2. Repo gồm các dịch vụ Go `frontend`, `admin-api`, `mmf`, `director`, `mock-game-server` và trang web Admin.

Mã nguồn được phát hành theo giấy phép [Apache-2.0](LICENSE).

## Tài liệu

- Thiết kế: [docs/DESIGN.md](docs/DESIGN.md)
- Hợp đồng API: [docs/API_CONTRACTS.md](docs/API_CONTRACTS.md)
- Cơ sở dữ liệu và cấu hình: [docs/DATABASE_AND_CONFIG.md](docs/DATABASE_AND_CONFIG.md)
- Lộ trình triển khai: [docs/IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md)
- Kế hoạch theo từng bước: [plans/README.md](plans/README.md)
- Mẫu biến môi trường: [.env.example](.env.example)

## Yêu cầu

- Go 1.24 hoặc mới hơn
- Docker và Docker Compose v2
- `make` để dùng các lệnh chung trong `Makefile`

## Lệnh build

```sh
go build ./...
make build
make test
make vet
```

Hướng dẫn chạy đầy đủ bằng Docker Compose sẽ được hoàn thiện ở bước 09.
