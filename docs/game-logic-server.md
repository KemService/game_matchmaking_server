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
Authorization: Bearer <GAME_SERVER_SECRET>
```

Giá trị phải trùng `GAME_SERVER_SECRET` trong `.env`. Nếu thiếu hoặc sai secret, Game Logic Server trả `401`. Nên so sánh secret theo cách không phụ thuộc thời gian.

Matchmaking Server không đi theo redirect khi gọi hai endpoint này.

Mỗi phản hồi có `success` (boolean), `code` và `message` (chuỗi), `data` (object hoặc null). Matchmaking xử lý theo mã và HTTP status. Các lỗi trả `success=false` và `data=null`. Dùng 400 `INVALID_REQUEST`, 401 `UNAUTHORIZED`, 500 `INTERNAL_ERROR` hoặc 503 `SERVICE_UNAVAILABLE` tùy nguyên nhân.

## Kiểm tra trạng thái bằng `GET <health_url>`

Không gửi body. Khi đăng ký, khi Admin bấm Ping và trước khi giao trận, trả HTTP 200 với JSON như sau.

```json
{"success":true,"code":"OK","message":"Healthy","data":{"active_matches":12,"player_count":48,"bot_count":16,"status":"READY"}}
```

Ba số nguyên không âm lần lượt đếm trận đang chạy, người thật và bot. Trạng thái `READY`, `FULL` hoặc `DRAINING` đều hợp lệ. Các chỉ số chỉ dùng giám sát. Director vẫn gọi Accept nếu Health thành công. HTTP khác 200, timeout hoặc phản hồi sai cấu trúc khiến kiểm tra thất bại.

## Nhận trận bằng `POST <accept_url>`

Gửi `Content-Type: application/json` cùng Bearer token của Game Logic Server.

```json
{
  "match_id": "m1",
  "game_id": "g1",
  "mode": "example",
  "players": [
    {"bot_id":"bot_1","team":1,"is_bot":true,"is_room_master":false,"join_token":"<bot token>"},
    {"player_id":"p1","team":2,"is_bot":false,"is_room_master":true,"join_token":"<player token>"}
  ]
}
```

Mỗi phần tử có đúng một ID. Người thật đầu tiên theo thứ tự mảng là chủ phòng duy nhất. Mỗi thành viên có token riêng. Tính tổng số thành viên từ độ dài mảng. Director dùng khu vực để chọn server và giữ nguyên danh sách khi thử server khác.

### Chấp nhận lobby

Trả HTTP 200 khi đã nhận trận và lưu thông tin để kiểm tra token.

```json
{"success":true,"code":"OK","message":"Match accepted","data":{"client_host":"<host>","client_port":7777,"token_ttl_seconds":60}}
```

`client_host` là chuỗi khác rỗng, tối đa 255 ký tự. `client_port` là số nguyên từ 1 đến 65535. `token_ttl_seconds` là số nguyên dương tùy chọn. Nếu bỏ qua, `expires_at` trong `match_found` là null. Nếu cung cấp, Director cộng số giây này vào thời điểm nhận phản hồi.

### Gọi lại cùng `match_id`

Gọi lại với cùng `match_id` phải trả kết quả như lần đầu, gồm cùng `client_host`, `client_port` và `token_ttl_seconds`.

### Từ chối lobby

Khi đầy hoặc ngừng nhận trận, không tạo phòng hay lưu token. Trả HTTP 409 với `SERVER_FULL` hoặc `DRAINING`. Director thử server tiếp theo và không tính lỗi cho server này.

```json
{"success":false,"code":"SERVER_FULL","message":"Server is full","data":null}
```

## Kiểm tra `join_token` khi người chơi vào phòng

`director` sinh một `join_token` riêng cho mỗi người chơi thật và mỗi bot. Mỗi người chơi chỉ nhận token của chính mình trong `match_found`.

Game Logic Server lưu trong RAM thông tin của từng token, gồm `match_id`, `player_id` hoặc `bot_id`, `team`, thời hạn và trạng thái đã dùng.

Khi Game Client kết nối vào phòng kèm `join_token`, Game Logic Server kiểm tra trong RAM:

1. Token tồn tại trong phòng.
2. Token chưa hết hạn, nếu token có thời hạn.
3. Token chưa được dùng.
4. `player_id` khớp với `user_id` của client, nếu giao thức của game có gửi `user_id`.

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
