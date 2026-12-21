# Bước 07 — frontend

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 01 và bước 02. Client Open Match ở `internal/openmatch/client.go` có thể đã được tạo ở bước 06; nếu chưa có thì tạo trong bước này.

**Mục tiêu:** cung cấp WebSocket cho Game Client, xác thực người chơi qua `user_service` hoặc mock, đưa ticket vào Open Match 2, và đẩy kết quả ghép trận về đúng kết nối.

## Tài liệu tham chiếu

- [docs/API_CONTRACTS.md](../docs/API_CONTRACTS.md), mục 1, 2 và 6
- [proto/user_auth.proto](../proto/user_auth.proto)
- [docs/DESIGN.md](../docs/DESIGN.md), mục 6.2
- [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md), mục 3.2 và 3.5

## File cần tạo hoặc sửa

| File | Trách nhiệm |
|---|---|
| `cmd/frontend/main.go` | Chọn client xác thực theo `AUTH_MODE`, kết nối Redis, PostgreSQL và om-core, HTTP/WebSocket trên `FRONTEND_HTTP_ADDR`, `-healthcheck`, tắt êm. |
| `internal/auth/userauth.go` | Interface `UserAuthClient`, `GrpcUserAuthClient`, `MockUserAuthClient`. |
| `internal/auth/userauth_test.go` | Các dạng token mock và ánh xạ lỗi gRPC. |
| `internal/frontend/messages.go` | Kiểu JSON của message client gửi và server trả. |
| `internal/frontend/ws.go` | Handshake, vòng đọc message, `find_match`, `cancel_match`, `ping`, subscribe kết quả, hủy khi ngắt kết nối. |
| `internal/frontend/ws_test.go` | Thứ tự lỗi của `find_match`, payload sai, hủy ticket. |
| `internal/openmatch/client.go` | Tạo ticket, kích hoạt, vô hiệu hóa. Dùng chung với director. |
| `internal/tickets/state.go` | Lưu và dọn trạng thái ticket. |

## WebSocket

- Đường dẫn `/ws/matchmaking`.
- Chỉ nhận text frame, mỗi frame là JSON có `type`.
- Mỗi kết nối có tối đa một ticket đang hoạt động.
- Nếu `WS_ALLOWED_ORIGINS` khác `*`, kiểm tra header `Origin`.
- IP client lấy từ phần tử đầu của `X-Forwarded-For` khi `TRUST_PROXY_HEADERS=true`; ngược lại lấy địa chỉ TCP.
- Chưa có ticket và không có message hợp lệ trong `WS_IDLE_TIMEOUT_SEC`: đóng với code `1008`.
- Frame lớn hơn `WS_MAX_MESSAGE_BYTES`: đóng với code `1009`.
- Gửi ping giao thức mỗi 20 giây.
- Message JSON `{"type":"ping"}` nhận `{"type":"pong","server_time":<unix seconds>}`.
- `type` không hỗ trợ → `INVALID_PAYLOAD`, kết nối vẫn mở.
- Thư viện: `github.com/coder/websocket`.

## Xác thực người chơi

`VerifyPlayerRequest` gồm `access_token` và `game_id`.

| Kết quả | Lỗi trả client |
|---|---|
| `valid=false` | `INVALID_TOKEN` |
| `valid=true`, `is_banned=true` | `USER_BANNED` |
| `valid=true`, `user_id` rỗng | `INTERNAL_ERROR` |
| gRPC `Unauthenticated` | `INVALID_TOKEN` |
| Lỗi gRPC khác hoặc quá `USER_SERVICE_TIMEOUT_MS` | `INTERNAL_ERROR` |

`mmr=0` được giữ nguyên. `attributes` lưu cùng trạng thái ticket để Phase 2 dùng sau.

`AUTH_MODE=grpc`: bắt buộc `USER_SERVICE_ADDR`. `USER_SERVICE_TLS=false` dùng plaintext; `true` dùng TLS hệ thống.

`AUTH_MODE=mock`:

| Token | Kết quả |
|---|---|
| `mock:<user_id>:<mmr>` | hợp lệ, MMR chỉ định |
| `mock:<user_id>` | hợp lệ, MMR = `MOCK_AUTH_DEFAULT_MMR` |
| `mock:banned:<user_id>` | hợp lệ, bị ban, MMR 0 |
| `mock:banned:<user_id>:<mmr>` | hợp lệ, bị ban, MMR chỉ định |
| `mock:invalid` hoặc chuỗi khác | không hợp lệ |

`user_id` phải khớp `^[A-Za-z0-9_.-]{1,64}$`. MMR phải là số hữu hạn. `mock:banned:banned` có `user_id` là `banned`.

## `find_match`

Request có `type`, `token`, `game_id`, `mode`, và `region` tùy chọn. Thiếu `region` thì dùng `DEFAULT_REGION`. Bỏ qua `user_id` và `mmr` nếu client gửi kèm.

Dừng ở lỗi đầu tiên:

1. JSON sai, thiếu trường, sai định dạng → `INVALID_PAYLOAD`.
2. Rate limit IP, `RATE_LIMIT_IP_PER_MIN` → `RATE_LIMITED`.
3. Kết nối đã có ticket → `ALREADY_IN_QUEUE`.
4. `VerifyPlayer` theo bảng xác thực.
5. Rate limit user, `RATE_LIMIT_USER_PER_MIN` → `RATE_LIMITED`.
6. Game không tồn tại → `GAME_NOT_FOUND`; game disabled → `GAME_DISABLED`.
7. Mode không có hoặc bị tắt → `INVALID_MODE`; region sai định dạng → `INVALID_PAYLOAD`.
8. `SET mm:user_ticket:{game_id}:{user_id} NX` thất bại → `ALREADY_IN_QUEUE`.
9. Tạo và kích hoạt ticket, lưu trạng thái, trả `queued`.

Lỗi của `find_match` không đóng kết nối.

Ticket Open Match:

- `tags`: `game:<game_id>`, `mode:<mode>`, `region:<region>`
- `string_args`: `game_id`, `mode`, `region`, `user_id`
- `double_args`: `mmr`
- extension `mm.meta`: `StringValue` JSON gồm `user_id`, `game_id`, `mode`, `region`, `mmr`, `queued_at`
- `expiration_time = now + TICKET_STATE_TTL_SEC`

Ticket mới tạo đang inactive, nên phải gọi `ActivateTickets`.

Lưu `mm:ticket:{ticket_id}`, `mm:ticket:om:{om_ticket_id}`, thêm vào `mm:tickets:waiting`, thêm `{game_id}|{mode}|{region}` vào `mm:queues:active`.

Public id là `tkt_` + ULID.

Response `queued` gồm `ticket_id`, `game_id`, `mode`, `region`, `max_wait_sec`, `queued_at`.

Subscribe `mm:match:result:{ticket_id}` ngay sau khi trả `queued`.

## Kết quả và hủy

- Nhận `match_found` hoặc `error` từ Pub/Sub thì chuyển nguyên các trường contract tới client.
- Sau `match_found`, giữ kết nối mở.
- Dọn khóa user, trạng thái ticket và `mm:tickets:waiting` khi ticket kết thúc.
- Nếu nhận `match_found` cho ticket đã hủy, chỉ ghi log.
- `cancel_match`: `ticket_id` tùy chọn, nếu có phải trùng ticket của kết nối. Ticket đang `queued` thì `DeactivateTickets`, xóa khóa và trạng thái, trả `canceled` với `reason="client_cancel"`. Không có ticket, sai id, hoặc ticket đã matched → `TICKET_NOT_FOUND`.
- Client đóng kết nối khi ticket còn `queued`: hủy như trên.
- Tiến trình nhận `SIGTERM`: gửi close code `1012` và hủy các ticket đang chờ của instance.

Message lỗi:

```json
{
  "type": "error",
  "code": "ALREADY_IN_QUEUE",
  "message": "user already has an active ticket for this game",
  "ticket_id": null
}
```

`ticket_id` có giá trị với `QUEUE_TIMEOUT`, `NO_SERVER_AVAILABLE`, `GAME_DISABLED` khi ticket đang chờ, và `TICKET_NOT_FOUND` khi liên quan ticket.

## Health

- `GET /healthz` → `200 {"status":"ok"}`
- `GET /readyz` → `200` khi Redis sẵn sàng và cấu hình đã nạp; ngược lại `503`

## Điều kiện hoàn thành

- [x] Mock auth và gRPC auth dùng cùng interface.
- [x] `find_match` theo đúng thứ tự kiểm tra và không tin `user_id`/`mmr` từ client.
- [x] Ticket được tạo rồi kích hoạt.
- [x] Một user chỉ có một ticket hoạt động cho mỗi game.
- [x] Kết quả Pub/Sub tới đúng kết nối.
- [x] Hủy và ngắt kết nối giải phóng khóa.
- [x] `go build ./...` thành công.

## Kiểm tra

```sh
go build ./...
```
