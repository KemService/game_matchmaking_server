# Tích hợp Game Logic Server

Game Logic Server là máy chủ chạy logic trận đấu của từng game. Matchmaking Server chọn Game Logic Server cho lobby đã ghép, yêu cầu máy chủ nhận lobby, rồi gửi địa chỉ máy chủ và `join_token` cho Game Client.

Game Logic Server cần:

1. Cung cấp hai endpoint HTTP: một endpoint kiểm tra máy chủ còn sống và một endpoint nhận lobby.
2. Được đưa vào danh sách máy chủ, bằng cách tự đăng ký với Registration Key hoặc được Admin thêm thủ công.
3. Kiểm tra `join_token` khi Game Client vào phòng.

Game Logic Server không gửi heartbeat hay gia hạn định kỳ.

## Xác thực các lời gọi tới Game Logic Server

Mọi request từ Matchmaking Server tới hai endpoint của Game Logic Server có header:

```http
X-Game-Server-Secret: <GAME_SERVER_SECRET>
```

Giá trị phải trùng `GAME_SERVER_SECRET` trong `.env`. Nếu thiếu hoặc sai secret, Game Logic Server trả `401`. Nên so sánh secret theo cách không phụ thuộc thời gian.

Matchmaking Server không đi theo redirect khi gọi hai endpoint này.

## Endpoint kiểm tra máy chủ còn sống: `GET <health_url>`

`health_url` là URL đầy đủ đã đăng ký. Đường dẫn có thể là bất kỳ đường dẫn nào, ví dụ `http://gs-sg-01:9000/internal/health`.

Endpoint được gọi bởi:

- `director`, khi chọn máy chủ cho một lobby;
- `admin-api`, khi Game Logic Server tự đăng ký;
- `admin-api`, khi Admin bấm Ping.

Thời gian chờ là `HEALTHCHECK_TIMEOUT_MS`, mặc định 1500 ms.

Khi máy chủ còn sống, trả HTTP `200` với JSON:

```json
{ "alive": true }
```

Máy chủ bị coi là không còn sống khi không trả lời, quá thời gian chờ, lỗi kết nối, HTTP khác `200`, JSON không hợp lệ hoặc `alive` khác `true`.

Response không cần chứa `server_id`, `game_id`, số phòng hay tải CPU.

## Endpoint nhận lobby: `POST <accept_url>`

`accept_url` là URL đầy đủ đã đăng ký. Đường dẫn có thể là bất kỳ đường dẫn nào, ví dụ `http://gs-sg-01:9000/internal/rooms/accept`.

Sau khi máy chủ còn sống, `director` gọi endpoint này để hỏi Game Logic Server có nhận lobby hay không. Thời gian chờ là `ACCEPT_TIMEOUT_MS`, mặc định 3000 ms.

Request:

```http
POST <accept_url>
X-Game-Server-Secret: <GAME_SERVER_SECRET>
Content-Type: application/json
```

```json
{
  "match_id": "m_01JFG8W0ABCDEF0123456789AB",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "mode": "duel",
  "region": "ap-southeast",
  "player_count": 2,
  "players": [
    { "user_id": "u_101", "team": 1, "join_token": "<token_a>", "is_bot": false },
    { "user_id": "u_204", "team": 2, "join_token": "<token_b>", "is_bot": false }
  ]
}
```

| Trường | Kiểu | Ghi chú |
|---|---|---|
| `match_id` | string | Định danh trận, dạng `m_` + ULID |
| `game_id` | string | Game của lobby |
| `mode` | string | Mode của lobby |
| `region` | string | Region của lobby |
| `player_count` | integer | Tổng số chỗ trong lobby, gồm cả bot, và bằng số phần tử của `players` |
| `players[].user_id` | string | Định danh người chơi. Bot có `user_id` dạng `bot_<n>` |
| `players[].team` | integer | Đội, từ 1 đến `team_count` của mode |
| `players[].join_token` | string | Token của người chơi, 43 ký tự base64url. Rỗng khi `is_bot=true` |
| `players[].is_bot` | boolean | `true` với bot được thêm khi mode bật `allow_bot_fill` |

Request không chứa `token_ttl_seconds`. Game Logic Server tự chọn thời hạn của `join_token`.

### Chấp nhận lobby

Khi chấp nhận, Game Logic Server tạo phòng và lưu `join_token` của từng người chơi thật trong RAM theo thời hạn do nó chọn. Response HTTP `200`:

```json
{
  "accepted": true,
  "client_host": "127.0.0.1",
  "client_port": 7777,
  "token_ttl_seconds": 60
}
```

| Trường | Kiểu | Bắt buộc | Ghi chú |
|---|---|---|---|
| `accepted` | boolean | Có | `true` |
| `client_host` | string | Có | Chuỗi không rỗng, tối đa 255 ký tự. Được gửi cho Game Client dưới dạng `server_host` trong `match_found` |
| `client_port` | integer | Có | Từ 1 đến 65535. Được gửi cho Game Client dưới dạng `server_port` trong `match_found` |
| `token_ttl_seconds` | integer | Không | Thời hạn `join_token` tính bằng giây |

Nếu `token_ttl_seconds` là số nguyên lớn hơn 0, `expires_at` trong `match_found` bằng thời điểm nhận phản hồi cộng với giá trị này. Nếu trường này thiếu, là `null`, không phải số nguyên hoặc nhỏ hơn hoặc bằng 0, `join_token` được coi là không giới hạn thời hạn và `expires_at` là `null`.

Nếu phản hồi chấp nhận thiếu `client_host` hoặc `client_port`, hoặc hai giá trị này không hợp lệ, `director` thử máy chủ tiếp theo. Phòng có thể đã được tạo, nên Game Logic Server nên tự dọn những phòng không có người chơi vào.

### Gọi lại cùng `match_id`

Gọi lại với cùng `match_id` phải trả kết quả như lần đầu, gồm cùng `client_host`, `client_port` và `token_ttl_seconds`.

### Từ chối lobby

Khi từ chối, Game Logic Server không tạo phòng và không lưu `join_token`. Response có `accepted: false`, `error_code` và `reason`:

```json
{
  "accepted": false,
  "error_code": "SERVER_FULL",
  "reason": "server_full"
}
```

`director` phân loại theo `error_code`, kể cả khi HTTP status là `409` hoặc `503`. `reason` chỉ dùng để mô tả trong log.

| `error_code` | Ý nghĩa | Cách `director` xử lý |
|---|---|---|
| `SERVER_FULL` | Máy chủ đầy, không nhận thêm lobby | Thử máy chủ tiếp theo. Không đặt cooldown và không tăng bộ đếm lỗi |
| `DRAINING` | Máy chủ đang bảo trì, không nhận lobby mới | Thử máy chủ tiếp theo. Không đặt cooldown và không tăng bộ đếm lỗi |
| `INTERNAL_ERROR` | Lỗi nội bộ của máy chủ | Coi máy chủ đã chết |
| Thiếu, rỗng, sai kiểu hoặc mã khác | Mã lỗi không hợp lệ | Coi máy chủ đã chết |

Máy chủ cũng bị coi là đã chết khi không phản hồi, quá thời gian chờ, lỗi kết nối, trả HTTP lỗi mà không có `accepted: false`, hoặc trả JSON không hợp lệ.

Nếu lời gọi quá thời gian chờ, phòng có thể đã được tạo. Game Logic Server nên tự dọn phòng không có ai vào sau thời hạn token do nó chọn cộng thêm 30 giây.

## Kiểm tra `join_token` khi người chơi vào phòng

`director` sinh một `join_token` riêng cho mỗi người chơi thật. Mỗi người chơi chỉ nhận token của chính mình trong `match_found`.

Game Logic Server lưu trong RAM thông tin của từng token, gồm `match_id`, `user_id`, `team`, thời hạn và trạng thái đã dùng.

Khi Game Client kết nối vào phòng kèm `join_token`, Game Logic Server kiểm tra trong RAM:

1. Token tồn tại trong phòng.
2. Token chưa hết hạn, nếu token có thời hạn.
3. Token chưa được dùng.
4. `user_id` khớp, nếu giao thức của game có gửi `user_id`.

Token hợp lệ thì cho người chơi vào phòng và đánh dấu token đã dùng. Token không hợp lệ thì từ chối kết nối.

Nếu token hết hạn mà người chơi chưa vào, Game Logic Server tự xóa token. Cách xử lý chỗ trống do từng game quyết định.

## Đưa máy chủ vào danh sách

Có hai cách:

| | Tự đăng ký (`source=auto`) | Thêm thủ công (`source=manual`) |
|---|---|---|
| Người thực hiện | Game Logic Server gọi API một lần khi khởi động | Admin trên trang Máy chủ game |
| Xác thực | Registration Key của game | Phiên đăng nhập Admin |
| `server_id` | Game Logic Server tự gửi, và nên giữ ổn định qua các lần khởi động lại | Server tự sinh dạng `srv_` + ULID viết thường |
| Trạng thái ban đầu | `enabled` nếu key bật tự duyệt; `pending` nếu key yêu cầu Admin duyệt | `enabled` hoặc `disabled` theo lựa chọn của Admin |

### Registration Key

Admin tạo Registration Key trong trang chi tiết của game, ở tab Registration Keys. Key có dạng `mm_reg_` + 43 ký tự base64url.

- Key chỉ hiển thị đầy đủ một lần lúc tạo. Hãy sao chép và lưu key ngay.
- Key thuộc một game. Key có thể giới hạn thêm một `region`.
- Key có tùy chọn tự duyệt. Nếu tắt, máy chủ tự đăng ký bằng key đó vào trạng thái `pending` và chờ Admin duyệt.
- Key đã thu hồi bị từ chối. Máy chủ đã đăng ký bằng key đó giữ nguyên trạng thái.

### Tự đăng ký: `POST /api/internal/servers/register`

Gọi một lần khi khởi động. Địa chỉ:

- Trong mạng Docker: `http://admin-api:8082/api/internal/servers/register`
- Qua `admin-web`: `http://127.0.0.1:8081/api/internal/servers/register`

```http
POST /api/internal/servers/register
Authorization: Bearer mm_reg_<Registration Key>
Content-Type: application/json

{
  "server_id": "gs-sg-01",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "region": "ap-southeast",
  "health_url": "http://gs-sg-01:9000/internal/health",
  "accept_url": "http://gs-sg-01:9000/internal/rooms/accept",
  "metadata": { "version": "1.0.0" }
}
```

| Trường | Kiểu | Bắt buộc | Ràng buộc |
|---|---|---|---|
| `server_id` | string | Có | Khớp `^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`. Giữ nguyên qua các lần khởi động lại để đăng ký lại nhận ra cùng máy chủ |
| `game_id` | string | Có | Phải trùng game của Registration Key |
| `region` | string | Không | Mặc định `DEFAULT_REGION`. Nếu key giới hạn region thì phải trùng region đó |
| `health_url` | string | Có | URL đầy đủ dùng `http://` hoặc `https://`, không chứa userinfo, query hoặc fragment |
| `accept_url` | string | Có | URL đầy đủ dùng `http://` hoặc `https://`, không chứa userinfo, query hoặc fragment |
| `metadata` | object | Không | JSON object tùy ý, được lưu và hiển thị trên trang Admin |

`client_host`, `client_port` và `max_rooms` không thuộc dữ liệu đăng ký. Nếu request gửi các trường này, chúng bị bỏ qua. Địa chỉ cho client do Game Logic Server trả về khi chấp nhận lobby.

Khi nhận đăng ký, `admin-api` gọi `GET <health_url>` một lần để xác nhận máy chủ còn sống.

Tạo mới trả `201`. Đăng ký lại cùng `server_id` trả `200`:

```json
{
  "server_id": "gs-sg-01",
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "region": "ap-southeast",
  "source": "auto",
  "status": "enabled",
  "registered_at": "2026-12-21T04:10:00Z"
}
```

Khi đăng ký lại, `region`, `health_url`, `accept_url` và `metadata` được cập nhật. Trạng thái mới theo cấu hình tự duyệt của key, trừ khi Admin đã đặt máy chủ ở `draining` hoặc `disabled`; khi đó trạng thái được giữ nguyên. Máy chủ đang `offline` trở lại `enabled` hoặc `pending` khi tự đăng ký lại.

Nếu response có `status` là `"pending"`, máy chủ chưa nhận lobby cho tới khi Admin duyệt. Không cần gọi lại đăng ký.

Nếu `REGISTRATION_ALLOWED_CONTROL_CIDRS` có giá trị, host của `health_url` và `accept_url` phải thuộc một trong các CIDR đó.

### Hủy đăng ký khi tắt êm: `POST /api/internal/servers/deregister`

Lời gọi này là tùy chọn, dùng khi máy chủ tắt êm.

```http
POST /api/internal/servers/deregister
Authorization: Bearer mm_reg_<Registration Key>
Content-Type: application/json

{ "server_id": "gs-sg-01" }
```

Response `200`:

```json
{ "server_id": "gs-sg-01", "status": "offline" }
```

- Máy chủ `source=auto` chuyển sang `offline`.
- Máy chủ đã `offline` vẫn trả `200`.
- Máy chủ `source=manual` không hủy đăng ký bằng API này và nhận `409 SERVER_ID_CONFLICT`.
- `server_id` không tồn tại nhận `404 SERVER_NOT_FOUND`.
- Key phải thuộc đúng game của máy chủ, và đúng region nếu key giới hạn region.

### URL trùng nhau

Mỗi `health_url` chỉ được thuộc một máy chủ, và mỗi `accept_url` chỉ được thuộc một máy chủ, trên toàn bộ danh sách máy chủ. Quy tắc áp dụng khi tự đăng ký, khi Admin thêm máy chủ và khi Admin sửa URL.

Hai URL cùng loại chỉ khác dấu `/` ở cuối hoặc khác chữ hoa/thường được coi là trùng. Trùng với máy chủ khác trả `409 CONFLICT`, với `details.field` là `health_url` hoặc `accept_url`. Đăng ký lại cùng `server_id` với URL của chính máy chủ đó vẫn thành công.

URL được gọi đúng như đã lưu, không ghép thêm đường dẫn.

### Lỗi của API đăng ký

Lỗi HTTP có dạng:

```json
{
  "error": {
    "code": "CONFLICT",
    "message": "...",
    "details": { "field": "health_url" }
  }
}
```

| HTTP | `code` | Khi nào |
|---|---|---|
| 400 | `INVALID_PAYLOAD` | Body sai, hoặc URL không hợp lệ hay nằm ngoài `REGISTRATION_ALLOWED_CONTROL_CIDRS` |
| 401 | `REGISTRATION_KEY_MISSING` | Thiếu header `Authorization: Bearer` |
| 401 | `REGISTRATION_KEY_INVALID` | Key không tồn tại |
| 401 | `REGISTRATION_KEY_REVOKED` | Key đã bị thu hồi |
| 403 | `REGISTRATION_KEY_SCOPE_MISMATCH` | Key thuộc game khác, hoặc key giới hạn region khác |
| 404 | `GAME_NOT_FOUND` | `game_id` không tồn tại |
| 404 | `SERVER_NOT_FOUND` | Hủy đăng ký với `server_id` không tồn tại |
| 409 | `SERVER_ID_CONFLICT` | `server_id` đã thuộc máy chủ thủ công hoặc máy chủ của game khác; hoặc hủy đăng ký máy chủ thủ công |
| 409 | `CONFLICT` | `health_url` hoặc `accept_url` đã thuộc máy chủ khác |
| 422 | `SERVER_HEALTHCHECK_FAILED` | Kiểm tra `GET <health_url>` lúc đăng ký thất bại. `details.reason` mô tả lỗi |
| 429 | `RATE_LIMITED` | Vượt `REGISTRATION_RATE_LIMIT_IP_PER_MIN` request mỗi phút từ một IP |
| 500 | `INTERNAL_ERROR` | Lỗi nội bộ |

## Thêm máy chủ thủ công

Admin thêm máy chủ trên trang Máy chủ game. Máy chủ thủ công có `source=manual`, và `server_id` được sinh tự động. Khi thêm thủ công, hệ thống không gọi kiểm tra health. Admin dùng nút Ping để kiểm tra máy chủ.

Chi tiết thao tác nằm trong [Hướng dẫn trang Admin](admin.md).

## Phát hiện máy chủ chết

Game Logic Server không gửi heartbeat. Hệ thống biết máy chủ không còn dùng được qua các lần kiểm tra khi cần cấp phòng:

1. Khi cần cấp phòng, `director` chọn các máy chủ `enabled` cùng `game_id` và `region`, bỏ máy chủ đang cooldown, rồi thử theo thứ tự `server_id`.
2. `director` gọi `GET <health_url>`. Nếu máy chủ còn sống, bộ đếm lỗi liên tiếp về 0 và `director` gọi `POST <accept_url>`.
3. Nếu health thất bại, hoặc accept thất bại theo cách bị coi là máy chủ đã chết, máy chủ bị đặt cooldown trong `SERVER_COOLDOWN_SEC` giây, mặc định 20 giây, và bộ đếm lỗi liên tiếp tăng thêm 1. Trong thời gian cooldown, máy chủ bị bỏ qua.
4. Khi máy chủ `auto` hoặc `manual` đang `enabled` lỗi liên tiếp đủ `SERVER_OFFLINE_FAILURE_THRESHOLD` lần, mặc định 3, trạng thái chuyển sang `offline`.
5. Máy chủ `auto` tắt êm và gọi hủy đăng ký cũng chuyển sang `offline`.

Bộ đếm lỗi liên tiếp về 0 khi health thành công, khi máy chủ chấp nhận lobby, khi Ping thành công hoặc khi máy chủ tự đăng ký lại.

Máy chủ đang `offline` trở lại `enabled` khi:

- Admin bấm Ping và máy chủ còn sống;
- Admin đổi trạng thái sang `enabled`;
- máy chủ `auto` tự đăng ký lại.

## Trạng thái máy chủ

| Trạng thái | Ý nghĩa | Được chọn để cấp phòng |
|---|---|---|
| `enabled` | Đang hoạt động | Có |
| `draining` | Không nhận lobby mới; trận đang chạy vẫn tiếp tục | Không |
| `disabled` | Admin đã tắt | Không |
| `pending` | Máy chủ tự đăng ký đang chờ Admin duyệt | Không |
| `offline` | Đã hủy đăng ký hoặc lỗi liên tiếp đủ ngưỡng | Không |

Cooldown là trạng thái tạm trên Redis và không thay đổi trạng thái đã lưu. Máy chủ đang cooldown bị bỏ qua cho tới khi hết thời gian cooldown.
