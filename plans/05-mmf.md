# Bước 05 — mmf

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 02.

**Mục tiêu:** xây gRPC MatchMakingFunctionService của Open Match 2, ghép ticket theo cấu hình mode và trả roster theo đội.

## Tài liệu tham chiếu

- [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md), mục 2.3
- [docs/DESIGN.md](../docs/DESIGN.md), mục 6.2 và mục 13
- [docs/API_CONTRACTS.md](../docs/API_CONTRACTS.md), mục 6

## File cần tạo hoặc sửa

| File | Trách nhiệm |
|---|---|
| `cmd/mmf/main.go` | Khởi động gRPC trên `MMF_GRPC_ADDR` và HTTP health trên `MMF_HTTP_ADDR`. Nạp cache cấu hình. Hỗ trợ `-healthcheck`. Tắt êm. |
| `internal/matchfunction/match.go` | Thuật toán ghép thuần túy, nhận danh sách ticket và cấu hình mode, trả các match. Không phụ thuộc mạng để unit test dễ. |
| `internal/matchfunction/match_test.go` | Các ca unit test liệt kê bên dưới. |
| `internal/matchfunction/service.go` | Implement `open_match2.MatchMakingFunctionService.Run`. Gom chunk, đọc tham số profile, đọc cấu hình, chuyển kết quả thành protobuf. |
| `internal/configcache/cache.go` | Dùng cache từ bước 02; chỉ bổ sung hàm đọc mode nếu còn thiếu. |

## Giao thức

MMF implement:

```text
open_match2.MatchMakingFunctionService.Run(stream ChunkedMmfRunRequest) returns (stream StreamedMmfResponse)
```

Dùng kiểu từ `github.com/googleforgames/open-match2/v2/pkg/pb`.

Nếu profile bị chia thành nhiều chunk (`num_chunks > 1`), gom ticket của các chunk thuộc cùng pool trước khi ghép.

Profile do director tạo:

- `profile.name = "mm.<game_id>"`
- pool `all` có `tag_present_filters`: `game:<game_id>`, `mode:<mode>`, `region:<region>`
- `profile.extensions["mm.params"]` là `google.protobuf.StringValue` chứa JSON `{"game_id","mode","region","now"}`

Ticket có:

- tags `game:<game_id>`, `mode:<mode>`, `region:<region>`
- `string_args`: `game_id`, `mode`, `region`, `user_id`
- `double_args["mmr"]`
- extension `mm.meta`: JSON `{"user_id","game_id","mode","region","mmr","queued_at"}`

## Thuật toán

1. Nếu game `disabled`, mode không tồn tại hoặc mode `enabled=false`, không trả match.
2. Đọc `mmr` từ `attributes.double_args["mmr"]`. Đọc `queued_at` từ `mm.meta`; nếu thiếu thì dùng `attributes.creation_time`.
3. `wait(t) = max(0, now - queued_at)`.
4. `allowed(t) = min(max_mmr_range, initial_mmr_range + expand_step * floor(wait(t) / expand_interval_sec))`.
5. Hai ticket tương thích khi `|mmr(a) - mmr(b)| <= min(allowed(a), allowed(b))`.
6. Sắp ticket theo `queued_at` tăng dần, bằng nhau thì theo `ticket.id`.
7. Kích thước lobby `S = team_count × players_per_team`.
8. Với mỗi anchor chưa ghép:
   - Lấy ứng viên chưa ghép, tương thích với anchor.
   - Sắp ứng viên theo độ lệch MMR với anchor tăng dần, rồi `queued_at` tăng dần.
   - Chỉ thêm ứng viên nếu nó tương thích với mọi thành viên hiện có.
   - Đủ `S` người thì tạo match.
   - Chưa đủ, `allow_bot_fill=true` và `wait(anchor) >= max_wait_sec`: tạo match với thành viên hiện có và thêm bot cho đủ `S`.
   - Trường hợp còn lại: để ticket chờ chu kỳ sau.
9. Chỉ ghép ticket cùng `game_id`, `mode`, `region`.
10. Một ticket chỉ thuộc tối đa một match trong một lần chạy.

Chia đội: người thật trước bot, sắp theo MMR giảm dần, chia vòng tròn vào đội 1 đến `team_count`. MMR của bot bằng trung bình MMR của người thật trong lobby.

## Kết quả

Mỗi match có roster `team_1` ... `team_N` chứa ticket của người thật.

`match.extensions["mm.result"]` là `StringValue` chứa JSON:

```json
{
  "game_id": "game_demo_1v1",
  "mode": "duel",
  "region": "ap-southeast",
  "teams": [
    { "team": 1, "members": [ { "ticket_id": "<om_ticket_id>", "user_id": "u_101", "is_bot": false } ] },
    { "team": 2, "members": [ { "ticket_id": "<om_ticket_id>", "user_id": "u_204", "is_bot": false } ] }
  ]
}
```

Bot có `ticket_id` rỗng, `user_id` dạng `bot_<n>`, `is_bot=true`.

## Unit test

- [x] 1v1 ghép hai người có MMR nằm trong khoảng cho phép.
- [x] Chưa đủ người thì không tạo match.
- [x] MMR 1000 và 1180, `initial_mmr_range=100`, `expand_step=50`, `expand_interval_sec=10`: chưa ghép lúc mới vào; sau 20 giây thì ghép.
- [x] Mode 2v2 chia 4 người thành hai đội, MMR cân bằng theo round-robin.
- [x] Bot fill khi anchor chờ quá `max_wait_sec` và mode cho phép.
- [x] Ticket khác `region` không bị ghép chung.
- [x] Mode tắt hoặc game tắt thì không trả match.
- [x] Một ticket không xuất hiện trong hai match.

## Health

`GET /healthz` và `GET /readyz` trên `MMF_HTTP_ADDR`. `/readyz` phản ánh Redis và việc cache cấu hình đã được nạp.

## Điều kiện hoàn thành

- [x] gRPC server đăng ký `MatchMakingFunctionService`.
- [x] Chunk được gom trước khi ghép.
- [x] Kết quả có roster và `mm.result` đúng cấu trúc.
- [x] Các ca unit test ở trên được viết thành file test.
- [x] `go build ./...` thành công.

## Kiểm tra

```sh
go build ./...
```

Việc chạy các unit test được để tới bước 09, khi kiểm chứng tổng thể Phase 1.
