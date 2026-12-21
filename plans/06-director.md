# Bước 06 — director

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 02 và bước 05.

**Mục tiêu:** chạy chu kỳ ghép trận, gọi Open Match 2, chọn Game Logic Server, cấp phòng với `join_token`, và trả kết quả cho frontend qua Redis Pub/Sub.

## Tài liệu tham chiếu

- [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md), mục 2.3, 2.4 và 3
- [docs/DESIGN.md](../docs/DESIGN.md), mục 5, 7.4, 8 và 13
- [docs/API_CONTRACTS.md](../docs/API_CONTRACTS.md), mục 3

## File cần tạo hoặc sửa

| File | Trách nhiệm |
|---|---|
| `cmd/director/main.go` | Kết nối Redis, PostgreSQL, `om-core`. HTTP health trên `DIRECTOR_HTTP_ADDR`. Chạy vòng lặp. Hỗ trợ `-healthcheck`. Tắt êm. |
| `internal/openmatch/client.go` | Client gRPC tới `OM_CORE_ADDR`: `CreateTicket`, `ActivateTickets`, `DeactivateTickets`, `InvokeMatchmakingFunctions`. Phần tạo ticket cũng được frontend ở bước 07 dùng. |
| `internal/director/loop.go` | Chu kỳ, khóa phân tán, gọi MMF qua om-core, xử lý match, timeout, game/mode bị tắt. |
| `internal/director/allocate.go` | Chọn máy chủ, health theo yêu cầu, cooldown, lỗi liên tiếp, tự offline, gọi allocate, sinh token. |
| `internal/director/allocate_test.go` | Thứ tự chọn máy chủ, bỏ cooldown, ngưỡng offline chỉ áp dụng cho `source=auto`. |
| `internal/director/loop_test.go` | Quyết định `QUEUE_TIMEOUT` và `NO_SERVER_AVAILABLE` theo thời gian. |
| `internal/servers/health.go` | Dùng client health từ bước 03. Nếu bước 03 chưa có, tạo file này ở bước này với cùng hành vi. |

## Vòng lặp

- Chạy mỗi `DIRECTOR_INTERVAL_MS`, mặc định 1000 ms.
- Giữ `mm:director:cycle_lock` bằng `SET NX PX`, TTL bằng `2 × DIRECTOR_INTERVAL_MS`, giá trị là `director_id`. Chỉ instance giữ khóa chạy chu kỳ.
- Quét timeout dùng `mm:director:sweep_lock`, TTL 5 giây.
- Đọc `mm:queues:active`, member dạng `{game_id}|{mode}|{region}`. Bỏ member không còn ticket chờ.
- Mỗi tổ hợp gọi `InvokeMatchmakingFunctions` một lần.
- `mmfs = [{name: "mmf", host: "mmf", port: 50502, type: GRPC}]`, tách host và port từ `MMF_ADDR`.
- Profile có pool `all` lọc ba tag `game:<game_id>`, `mode:<mode>`, `region:<region>`, và extension `mm.params`.

Không dùng `CreateAssignments` hoặc `WatchAssignments`.

## Chọn máy chủ

1. Lấy máy chủ `status=enabled` của cùng `game_id` và `region` từ `mm:cfg:servers`.
2. Bỏ máy chủ có `mm:server:cooldown:{server_id}`.
3. Sắp theo `current_rooms` tăng dần, lấy từ `mm:server:health:{server_id}`. Chưa có dữ liệu thì coi là 0.
4. Gọi `GET <control_url>/internal/health` với `X-Game-Server-Secret`, timeout `HEALTHCHECK_TIMEOUT_MS`.
5. Thành công khi HTTP 200, JSON hợp lệ, đủ trường bắt buộc, `server_id` khớp, `status="ready"`, `current_rooms < max_rooms`. Khi đó reset `mm:server:failures:{server_id}` về 0 và chọn máy chủ.
6. Timeout, lỗi mạng, HTTP khác 200, JSON sai, sai định danh, `status` khác `ready`, hoặc hết chỗ: tính một lần lỗi.
7. Máy chủ lỗi nhận cooldown TTL `SERVER_COOLDOWN_SEC`, lưu lý do như `health_timeout`, `overloaded`, `allocate_failed`.
8. Tăng bộ đếm lỗi liên tiếp. Máy chủ `source=auto` đạt `SERVER_OFFLINE_FAILURE_THRESHOLD` thì cập nhật PostgreSQL thành `offline`, cập nhật cache, publish `config.changed`, audit `server.auto_offline` với `actor_type=system`.
9. Máy chủ `source=manual` chỉ bị cooldown.

Lưu kết quả health gần nhất vào `mm:server:health:{server_id}`, TTL 24 giờ.

## Cấp phòng

- Sinh `match_id` dạng `m_` + ULID.
- Sinh một `join_token` riêng cho mỗi người chơi thật: 32 byte ngẫu nhiên, base64url không padding.
- `POST <control_url>/internal/rooms/allocate`, timeout `ALLOCATE_TIMEOUT_MS`, header `X-Game-Server-Secret`.
- Body gồm `match_id`, `game_id`, `mode`, `region`, `players[{user_id, team, join_token, is_bot}]`, `token_ttl_seconds=JOIN_TOKEN_TTL_SEC`. Bot có `join_token` rỗng.
- Từ chối (`accepted=false`) hoặc lỗi/timeout được tính là lỗi máy chủ, rồi thử ứng viên kế tiếp.
- Thành công:
  - `server_host` và `server_port` lấy từ response allocate nếu có, nếu không lấy `client_host` và `client_port` đã đăng ký.
  - Tra public `ticket_id` qua `mm:ticket:om:{om_ticket_id}`.
  - Publish `match_found` lên `mm:match:result:{ticket_id}` cho từng người thật. Mỗi payload chỉ chứa `join_token` của người nhận.
  - `players` trong payload liệt kê người trong lobby, không chứa token của người khác.
  - Tăng `mm:stats:matches_created_total`.
  - Xóa `no_server_since` nếu có.
  - Đánh dấu ticket `matched`.

## Không có máy chủ

Ticket trong match đã bị `om-core` chuyển sang inactive.

- Gọi `ActivateTickets` cho các ticket người thật để họ tiếp tục chờ.
- Đặt `mm:ticket:{ticket_id}.no_server_since` nếu chưa có.
- Nếu `now - no_server_since >= NO_SERVER_REQUEUE_GRACE_SEC`: publish lỗi `NO_SERVER_AVAILABLE`, `DeactivateTickets`, dọn trạng thái ticket, khóa user và hàng đợi chờ.

## Timeout và cấu hình bị tắt

- Ticket có `now - queued_at > max_wait_sec`, mode không bật `allow_bot_fill`: publish `QUEUE_TIMEOUT`, `DeactivateTickets`, dọn trạng thái.
- Mode bật bot fill: để MMF tạo lobby có bot. Nếu ticket vẫn chờ quá `max_wait_sec + 30`, cũng trả `QUEUE_TIMEOUT`.
- Ticket đang chờ mà game bị `disabled` hoặc bị xóa: publish `GAME_DISABLED`.
- Mode bị tắt hoặc không còn: publish `INVALID_MODE`.
- Dọn member của `mm:tickets:waiting` không còn `mm:ticket:{ticket_id}`.

Payload lỗi:

```json
{
  "type": "error",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "code": "QUEUE_TIMEOUT",
  "message": "no match found within max_wait_sec"
}
```

## Điều kiện hoàn thành

- [x] Chỉ instance giữ khóa chu kỳ mới ghép trận.
- [x] Match gọi allocate và publish `match_found` riêng cho từng ticket.
- [x] Health lỗi gây cooldown; máy chủ auto lỗi liên tiếp đủ ngưỡng chuyển offline; máy chủ manual không tự offline.
- [x] Thiếu máy chủ thì kích hoạt lại ticket và hết grace thì báo `NO_SERVER_AVAILABLE`.
- [x] Timeout hàng đợi và game/mode bị tắt được xử lý.
- [x] `go build ./...` thành công.

## Kiểm tra

```sh
go build ./...
```
