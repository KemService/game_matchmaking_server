# Tích hợp Game Client

Game Client dùng WebSocket để yêu cầu tìm trận, hủy tìm trận và nhận kết quả. Khi tìm được trận, client nhận địa chỉ của Game Logic Server cùng `join_token`, rồi kết nối tới Game Logic Server bằng giao thức riêng của game.

## Kết nối

- URL khi chạy local: `ws://127.0.0.1:8080/ws/matchmaking`.
- Khi triển khai sau TLS: `wss://<host>/ws/matchmaking`.
- Cổng lấy từ `FRONTEND_PORT`, mặc định `8080`.
- Chỉ dùng text frame. Mỗi frame là một JSON object có trường `type`.
- Mỗi kết nối có tối đa một ticket đang hoạt động.
- Tên trường JSON dùng `snake_case`.

Giới hạn của kết nối:

| Tình huống | Hành vi |
|---|---|
| Frame lớn hơn `WS_MAX_MESSAGE_BYTES`, mặc định 4096 byte | Server đóng kết nối với close code `1009` |
| Kết nối chưa có ticket và không gửi message hợp lệ trong `WS_IDLE_TIMEOUT_SEC`, mặc định 30 giây | Server đóng kết nối với close code `1008` |
| `AUTH_MODE=enabled` và kết nối chưa xác thực trong `WS_IDLE_TIMEOUT_SEC` giây kể từ lúc kết nối | Server đóng kết nối với close code `1008`. Trong thời gian này, `ping` và `cancel_solo_match` vẫn được xử lý nhưng không đặt lại idle timeout |
| `WS_ALLOWED_ORIGINS` khác `*` | Server kiểm tra header `Origin` khi handshake |
| `frontend` tắt êm | Server đóng kết nối với close code `1012` và hủy các ticket đang chờ |

Server gửi WebSocket ping ở tầng giao thức mỗi 20 giây. Thư viện WebSocket của client thường tự trả pong. Ngoài ra client có thể gửi message JSON `ping`.

Khi `AUTH_MODE=disabled`, kết nối được chấp nhận mà không cần xác thực. Server sinh `user_id` dạng `anon_` + ULID cho mỗi kết nối.

## Message từ client

### `find_solo_match`

Yêu cầu tìm trận.

Khi `AUTH_MODE=disabled`, client gửi `user_data`:

```json
{
  "type": "find_solo_match",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast",
  "user_data": { "mmr": 1200, "rank": "gold" }
}
```

Khi `AUTH_MODE=enabled`, `find_solo_match` đầu tiên của kết nối gửi `token`:

```json
{
  "type": "find_solo_match",
  "token": "<user_access_token>",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast"
}
```

Các lần `find_solo_match` sau trên cùng kết nối không cần gửi lại `token`.

| Trường | Kiểu | Bắt buộc | Ghi chú |
|---|---|---|---|
| `type` | string | Có | `"find_solo_match"` |
| `game_id` | string | Có | `game_id` của game đã tạo trên trang Admin. Server tự sinh ID này khi tạo game |
| `mode` | string | Có | `mode_id` trong cấu hình mode của game |
| `region` | string | Không | Bỏ trống thì dùng `DEFAULT_REGION`, mặc định `ap-southeast`. Định dạng `^[a-z0-9][a-z0-9-]{0,63}$` |
| `token` | string | Khi `AUTH_MODE=enabled` và kết nối chưa xác thực | Access token của người chơi. Sau khi kết nối đã xác thực, `token` gửi thêm bị bỏ qua |
| `user_data` | object | Khi `AUTH_MODE=disabled` | JSON object chứa dữ liệu tìm trận, có thể gồm `mmr`. Khi `AUTH_MODE=enabled`, trường này bị bỏ qua và `user_data` lấy từ `user_service` |

Các trường khác, ví dụ `user_id` hoặc `mmr` đặt ở cấp ngoài cùng, bị bỏ qua.

Nếu thành công, server trả `queued`.

### `cancel_solo_match`

Hủy ticket đang chờ:

```json
{
  "type": "cancel_solo_match",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW"
}
```

`ticket_id` là tùy chọn. Nếu có, giá trị phải trùng ticket của kết nối này.

- Ticket đang chờ: server trả `canceled` với `reason` là `"client_cancel"`.
- Không có ticket đang chờ, `ticket_id` không khớp, hoặc ticket đã nhận `match_found`: server trả lỗi `TICKET_NOT_FOUND`.

### `ping`

```json
{ "type": "ping" }
```

Server trả `pong`.

## Message từ server

### `queued`

Ticket đã vào hàng đợi:

```json
{
  "type": "queued",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast",
  "max_wait_sec": 60,
  "queued_at": 1797825600
}
```

`max_wait_sec` là giới hạn chờ tại lúc vào hàng đợi, tính bằng giây. Giá trị 0 cho phép chờ không giới hạn. Admin có thể đổi giới hạn cho cả ticket đang chờ. Client dựa vào kết quả hoặc lỗi từ server để kết thúc lượt tìm. `queued_at` là Unix seconds.

### `match_found`

Đã tìm được trận và Game Logic Server đã nhận lobby:

```json
{
  "type": "match_found",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "match_id": "m_01JFG8W0ABCDEF0123456789AB",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast",
  "server_id": "gs-sg-01",
  "server_host": "127.0.0.1",
  "server_port": 7777,
  "team": 1,
  "join_token": "<single_use_token>",
  "expires_at": 1797825660,
  "players": [
    { "user_id": "u_101", "team": 1, "is_bot": false },
    { "user_id": "u_204", "team": 2, "is_bot": false }
  ]
}
```

| Trường | Ý nghĩa |
|---|---|
| `match_id` | Định danh trận, dạng `m_` + ULID |
| `server_id` | Game Logic Server đã nhận lobby |
| `server_host`, `server_port` | Địa chỉ client dùng để kết nối tới Game Logic Server. Giá trị lấy từ `client_host` và `client_port` mà Game Logic Server trả về khi nhận lobby |
| `team` | Đội của người nhận message, đánh số từ 1 |
| `join_token` | Token dùng một lần của người nhận, gồm 43 ký tự base64url |
| `expires_at` | Thời điểm `join_token` hết hạn, dạng Unix seconds. Là `null` khi Game Logic Server không giới hạn thời hạn của token |
| `players` | Danh sách người chơi và bot trong lobby. Danh sách này không chứa `join_token` của người khác |

Sau khi gửi `match_found`, Matchmaking Server giữ WebSocket đang hoạt động mở trong cả Solo Match và Custom Match. Client quyết định giữ mở hay chủ động đóng khi chuyển sang Game Logic Server.

### Vào phòng

Client kết nối tới `server_host` và `server_port` bằng giao thức của game, rồi gửi `join_token`. Game Logic Server kiểm tra token trong bộ nhớ của nó: token tồn tại, chưa hết hạn, chưa được dùng, và khớp `user_id` nếu giao thức của game có gửi `user_id`. Token hợp lệ thì người chơi được vào phòng và token được đánh dấu đã dùng.

Giao thức giữa Game Client và Game Logic Server sau khi nhận `match_found` do từng game quyết định.

### `canceled`

```json
{
  "type": "canceled",
  "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
  "reason": "client_cancel"
}
```

### `pong`

```json
{ "type": "pong", "server_time": 1797825600 }
```

`server_time` là Unix seconds.

### `error`

```json
{
  "type": "error",
  "code": "ALREADY_IN_QUEUE",
  "message": "user already has an active ticket for this game",
  "ticket_id": null
}
```

Khi từ chối `find_solo_match`, server gửi một frame JSON `type: "error"` với `code` và `message` khác rỗng. Client xử lý theo `code` và có thể hiển thị `message`. Trước khi vào hàng chờ, `ticket_id` là null. `ticket_id` có giá trị khi lỗi liên quan tới một ticket đã vào hàng đợi, ví dụ `QUEUE_TIMEOUT`, `NO_SERVER_AVAILABLE`, `GAME_DISABLED` hoặc `INVALID_MODE`. Nếu một Game Logic Server từ chối nhưng Director đang thử server khác, ticket vẫn đang chờ.

## Mã lỗi WebSocket

| `code` | Khi nào xảy ra | Ticket |
|---|---|---|
| `INVALID_PAYLOAD` | JSON sai, thiếu trường bắt buộc, sai kiểu, `region` sai định dạng hoặc `type` không được hỗ trợ. Khi `AUTH_MODE=enabled`, kết nối chưa xác thực và `find_solo_match` thiếu `token`. Khi `AUTH_MODE=disabled`, thiếu `user_data` hoặc `user_data` không phải JSON object | Không tạo ticket |
| `INVALID_TOKEN` | `user_service` báo token không hợp lệ. Server đóng kết nối với close code `1008` | Không tạo ticket |
| `USER_BANNED` | `user_service` báo tài khoản bị ban. Server đóng kết nối với close code `1008` | Không tạo ticket |
| `ALREADY_IN_QUEUE` | Kết nối đã có ticket, hoặc cùng `game_id` và `user_id` đã có ticket ở kết nối khác | Không tạo ticket mới |
| `GAME_NOT_FOUND` | `game_id` không tồn tại | Không tạo ticket |
| `GAME_DISABLED` | Game đang `disabled` lúc tìm trận, hoặc game bị tắt hay bị xóa khi ticket đang chờ | Hủy ticket nếu đang chờ |
| `INVALID_MODE` | `mode` không tồn tại hoặc đang tắt. Cũng xảy ra khi mode bị tắt lúc ticket đang chờ | Không tạo ticket, hoặc hủy ticket đang chờ |
| `RATE_LIMITED` | Vượt `RATE_LIMIT_IP_PER_MIN` theo IP hoặc `RATE_LIMIT_USER_PER_MIN` theo `user_id` | Không tạo ticket |
| `NO_SERVER_AVAILABLE` | Lobby đã được ghép nhưng không cấp được phòng trên Game Logic Server sau `NO_SERVER_REQUEUE_GRACE_SEC` | Hủy ticket |
| `QUEUE_TIMEOUT` | Ticket chờ quá `max_wait_sec` của mode | Hủy ticket |
| `TICKET_NOT_FOUND` | `cancel_solo_match` khi không có ticket đang chờ hoặc `ticket_id` không khớp | Không thay đổi |
| `INTERNAL_ERROR` | Lỗi từ `user_service`, `om-core`, Redis hoặc thành phần nội bộ | Nếu ticket đã được tạo thì ticket được dọn |

Khi `find_solo_match` nhận lỗi, kết nối vẫn mở, trừ `INVALID_TOKEN` và `USER_BANNED`.

## Đóng kết nối

Nếu client đóng kết nối hoặc mất mạng khi ticket còn đang chờ, `frontend` hủy ticket đó và giải phóng chỗ trong hàng đợi của người chơi.

Mỗi cặp `(game_id, user_id)` chỉ có một ticket đang hoạt động.

## Tích hợp `user_service`

`user_service` là hệ thống tài khoản bên ngoài repo này. `frontend` chỉ gọi `user_service` khi `AUTH_MODE=enabled`. Mỗi lần `find_solo_match`, `frontend` gọi một lần để xác thực người chơi và lấy `user_data`.

Request gửi `access_token` lấy từ `token` của client và `game_code` của game. `game_code` được cấu hình trên trang Admin cho từng game.

Đặt `USER_SERVICE_URL` và `USER_SERVICE_SECRET` riêng cho frontend. Timeout mặc định là 2000 ms qua `USER_SERVICE_TIMEOUT_MS`.

```http
POST <USER_SERVICE_URL>/internal/users/authenticate
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json
Accept: application/json

{"access_token":"<token người chơi>","game_code":"<mã game>"}
```

Phản hồi thành công HTTP 200

```json
{"success":true,"code":"OK","message":"Authenticated","data":{"user_id":"p1","user_data":{"mmr":1500}}}
```

`user_id` là chuỗi khác rỗng. `user_data` là object, có thể là `{}`. Nếu thiếu MMR hợp lệ thì dùng 0.

Phản hồi lỗi dùng `success=false`, `data=null` và `message` dạng chuỗi.

Với HTTP 403 `INVALID_TOKEN` hoặc `USER_BANNED`, frontend gửi nguyên văn `message` cho người chơi trong frame `error` trước khi đóng WebSocket với mã 1008. User Service chỉ được đặt nội dung công khai trong trường này. Nếu chuỗi trống, chỉ có khoảng trắng hoặc chứa token vừa gửi, frontend dùng thông báo mặc định. Lỗi kỹ thuật luôn dùng thông báo chung.

| HTTP và code | Kết quả WebSocket |
|---|---|
| 403 `INVALID_TOKEN` | Đóng kết nối với `INVALID_TOKEN` |
| 403 `USER_BANNED` | Đóng kết nối với `USER_BANNED` |
| 401 `UNAUTHORIZED` (token dịch vụ), các lỗi khác, timeout hoặc phản hồi sai cấu trúc | `INTERNAL_ERROR`, giữ kết nối |

Khi xác thực thành công, `user_id` và `user_data` lấy từ `user_service`. Dữ liệu danh tính do client gửi lên không được dùng.

Thuật toán MMR đọc `mmr` từ `user_data`. Khi bật xác thực, điểm đến từ User Service. Khi tắt xác thực, điểm đến từ client và server vẫn tự tạo `user_id`. Điểm thiếu hoặc sai kiểu được tính là 0. Khoảng MMR được chấp nhận tăng dần theo thời gian chờ, theo cấu hình mode trên trang Admin.

## Custom Match

Phòng dùng cùng WebSocket với Solo Match. Mỗi yêu cầu phòng gửi `game_id`. Khi `AUTH_MODE=enabled`, gửi `token` nếu kết nối chưa xác thực. Máy chủ xác thực tài khoản theo game khi tạo phòng, tham gia và lấy danh sách. Client dùng các mã thành viên từ sự kiện phòng để chọn mục tiêu thao tác.

Ví dụ tạo phòng công khai:

```json
{"type":"create_custom_match","game_id":"<game_id>","mode":"duel","public":true}
```

| Lệnh | Trường ngoài `type` và `game_id` |
| --- | --- |
| `create_custom_match` | `mode`, `public` mặc định `false`, tùy chọn `region` |
| `list_custom_matches` | `page` mặc định 1, `page_size` mặc định 20, tối đa 100 |
| `join_custom_match` | Một trong hai trường `custom_match_id` hoặc `invite_code` |
| `leave_custom_match`, `rotate_custom_match_code`, `start_custom_match` | `custom_match_id` |
| `kick_custom_match_member`, `remove_custom_match_bot` | `custom_match_id`, `member_id` |
| `change_custom_match_team` | `custom_match_id`, `team` (bắt đầu từ 1) |
| `add_custom_match_bot` | `custom_match_id`, tùy chọn `team`. Máy chủ chọn đội ít thành viên nhất còn chỗ nếu bỏ qua |
| `custom_match_ready` | `custom_match_id`, `ready_id`, `ready` là boolean |

- `custom_match_list` trả `items`, `page`, `page_size` và `total` cho các phòng công khai đang chờ. Phòng riêng cần mã mời. Mã cũ hết hiệu lực khi chủ phòng đổi mã.
- `custom_match_updated` chứa `custom_match_id`, `host_id`, `mode`, `region`, `public`, `state` và toàn bộ `members` với `member_id`, `team`, `is_bot` và `ready`. Thay thế danh sách đang hiển thị bằng danh sách này. Máy chủ gửi lại danh sách cho mọi người còn trong phòng sau mỗi thay đổi.
- `custom_match_invite` gửi riêng cho chủ phòng với `invite_code`. Người bị đá không thể vào lại từ danh sách nhưng có thể dùng mã còn hiệu lực. `custom_match_left` cho biết kết nối đã rời hoặc bị đá.
- Trạng thái `ready` có `ready_id` và `ready_deadline` (Unix mili giây). Mọi người chơi thật, kể cả chủ phòng, phải xác nhận. Hết hạn, từ chối hoặc mất thành viên đưa phòng về `waiting`. Chủ phòng có thể bắt đầu lại.
- Trạng thái `starting` đang cấp máy chủ. `match_found` của phòng có `custom_match_id` thay cho `ticket_id`. Mỗi người nhận `join_token` riêng. Khi cấp máy chủ thất bại, `custom_match_start_failed` báo `CUSTOM_MATCH_ALLOCATION_FAILED` và phòng quay về `waiting`. `CUSTOM_MATCH_ALLOCATION_UNKNOWN` kết thúc phòng vì chưa xác định được Game Logic Server đã nhận trận hay chưa.
- Một người chơi chỉ có một luồng chờ cho mỗi game. Các lỗi thường gặp gồm `ALREADY_WAITING`, `CUSTOM_MATCH_DISABLED`, `CUSTOM_MATCH_UNAVAILABLE`, `CUSTOM_MATCH_FULL`, `CUSTOM_MATCH_BUSY`, `CUSTOM_MATCH_HOST_REQUIRED`, `CUSTOM_MATCH_TEAM_UNAVAILABLE`, `CUSTOM_MATCH_BOTS_DISABLED`, `CUSTOM_MATCH_START_CONDITIONS_NOT_MET` và `CUSTOM_MATCH_READY_EXPIRED`.

## Nhập mã mời

Mã gồm 8 đến 18 ký tự ASCII, chỉ dùng chữ cái và chữ số. Ví dụ `C00AK7M2` có tiền tố `C`, bộ đếm `00A` và hậu tố ngẫu nhiên `K7M2`. Phần bộ đếm dài thêm khi cần. Client kiểm tra ký tự hợp lệ và chuyển mã sang chữ hoa trước khi đọc tiền tố:

| Tiền tố | Lệnh WebSocket |
| --- | --- |
| `C` | `join_custom_match` |
| `T` | `join_team_match` |

Gửi cả `game_id` và `invite_code` với lệnh đã chọn. Mã mời theo định dạng cũ hết hiệu lực. Phòng Custom Match công khai vẫn có thể tham gia qua `custom_match_id`.

## Team Match

Create a Team Match mode in Admin Web and link it to an enabled Solo Match mode. The link supplies the queue, region, lobby dimensions and maximum wait time. Each Team Match mode identifies its own algorithm and settings. Members from different Team Match modes cannot be included in the same match. Players can use the same invite code across frontend instances connected to the same Redis deployment. If a member disconnects while their team is queued, the member leaves the team and the entire search is canceled.

All requests include `game_id`. On create or join, send `token` when authentication is enabled and the connection has not authenticated yet. When authentication is disabled, `user_data` may provide the member's numeric `mmr`. The server assigns member identities.

| Request | Additional fields and behavior |
|---|---|
| `create_team_match` | `mode` is the Team Match mode ID. Optional `region` defaults to the server region. |
| `join_team_match` | `invite_code` returned by the team's frontend. |
| `rotate_team_match_code` | Leader only. Send `game_id`. The frontend returns a new `team_match_invite` and immediately revokes the previous code. Current members and searches are unaffected. |
| `leave_team_match` | The earliest remaining member becomes leader if needed. Disconnect also removes the member immediately. |
| `find_team_match` | Leader only. Starts one search for the entire roster. |
| `cancel_team_match` | Any current team member. Cancels the whole search before the Director reserves it. |
| `team_match_ready` | Send after returning from a match to the team screen. Every current member must be ready before the next search. |

`team_match_updated` carries the Team Match mode, region, roster readiness, the recipient's zero-based `you_index`, `leader_index`, and whether the team is searching. The leader receives the invite code in the update and also receives `team_match_invite` after creating the team or rotating its code. The departing client receives `team_match_left` if still connected. Departure during a queued search cancels that search for everyone.

Each member receives their own `queued` and `match_found` messages, including their individual join token. The `mode` in those two messages identifies the linked Solo Match mode used by the Game Logic Server. Team Match preserves the roster and invite code after allocation. Keep the matchmaking WebSocket open while playing to remain in the team. The client controls when it closes the connection. No Game Logic Server callback is required to make the team ready again.
