# Tích hợp Game Logic Server

Game Logic Server là máy chủ chạy logic trận đấu của từng game. Matchmaking Server chọn Game Logic Server cho lobby đã ghép, yêu cầu máy chủ nhận lobby, rồi gửi địa chỉ máy chủ và `join_token` cho Game Client.

Game Logic Server cần:

1. Cung cấp đủ năm endpoint HTTP cho Health, Accept, Drain, Resume và Config.
2. Tự đăng ký với Registration Key khi khởi chạy.
3. Kiểm tra `join_token` khi Game Client vào phòng.

Game Logic Server không gửi heartbeat hay gia hạn định kỳ.

## Xác thực các lời gọi tới Game Logic Server

Mọi request từ Matchmaking Server tới các endpoint của Game Logic Server có header:

```http
Authorization: Bearer <GAME_SERVER_SECRET>
```

Giá trị phải trùng `GAME_SERVER_SECRET` trong `.env`. Nếu thiếu hoặc sai secret, Game Logic Server trả `401`. Nên so sánh secret theo cách không phụ thuộc thời gian.

Matchmaking Server không đi theo redirect khi gọi các endpoint này.

Mỗi phản hồi có `success` (boolean), `code` và `message` (chuỗi), `data` (object hoặc null). Matchmaking xử lý theo mã và HTTP status. Các lỗi trả `success=false` và `data=null`. Dùng 400 `INVALID_REQUEST`, 401 `UNAUTHORIZED`, 500 `INTERNAL_ERROR` hoặc 503 `SERVICE_UNAVAILABLE` tùy nguyên nhân.

## Tạm dừng và tiếp tục nhận trận

Khi tạo máy chủ hoặc đăng ký lại, gửi đủ năm URL. Hai địa chỉ `drain_url` và `resume_url` phải khác nhau. Không gửi URL rỗng hoặc null.

Admin API gửi `POST` với cùng xác thực Bearer như Health, timeout `HEALTHCHECK_TIMEOUT_MS` và body JSON dạng `{"server_id":"GS-01"}`. Server kiểm tra đúng mã máy chủ và xử lý được cả lệnh lặp.

- Với `drain_url`, ngừng nhận trận mới và giữ nguyên quyền tham gia hoặc kết nối lại các trận đã cấp. Matchmaking đã chặn phân bổ và đồng bộ cache trước khi gửi lệnh.
- Với `resume_url`, mở lại việc nhận trận. Matchmaking chờ xác nhận rồi mới cho phép phân bổ.

Trả HTTP 204 không có nội dung hoặc HTTP 200 với `{"success":true}` sau khi hoàn tất. Nếu kết nối lỗi, hết thời gian, bị chuyển hướng hoặc thiếu xác nhận, Matchmaking giữ tạm dừng. Có thể gửi lại lệnh để đồng bộ sau khi khắc phục sự cố.

## Cấu hình nội bộ

Khai báo `config_url` khi đăng ký hoặc thêm máy chủ trong Admin. Dùng URL HTTP(S) đầy đủ, không chứa thông tin đăng nhập, query hay fragment. Áp dụng cùng quy tắc CIDR, xác thực Bearer và timeout `HEALTHCHECK_TIMEOUT_MS` như Health. Admin API không theo chuyển hướng.

- `GET <config_url>` trả HTTP 200 cùng đối tượng JSON chỉ gồm các trường được phép quản trị.
- `PATCH <config_url>` nhận một đối tượng JSON. Game kiểm tra toàn bộ thay đổi trước khi lưu, thay nguyên giá trị từng khóa cấp cao được gửi và giữ nguyên khóa vắng mặt. Khi lưu thành công, trả HTTP 200 với trường `config` chứa toàn bộ cấu hình hiện tại được phép quản trị, gồm cả các khóa không đổi và giá trị đã chuẩn hóa. Phản hồi thiếu `config` hoặc có `config` không phải đối tượng JSON sẽ khiến Admin API trả 502. Game tự quyết định thời điểm áp dụng từng thay đổi.
- Ví dụ với cấu hình `{"limit":8,"rules":{"mode":"a"}}`, gửi `{"limit":10}` thì phản hồi là `{"config":{"limit":10,"rules":{"mode":"a"}}}`.

Giới hạn 1 MiB mỗi chiều và tối đa 64 cấp lồng nhau. Game phải lọc theo danh sách trường được phép và loại bỏ thông tin xác thực, bí mật và dữ liệu nội bộ trước khi trả JSON. Admin API chặn thêm các tên trường nhạy cảm phổ biến. Phản hồi 400, 409, 422 từ game được chuyển thành lỗi chung cùng mã HTTP. Lỗi kết nối hoặc phản hồi không hợp lệ trả 502, hết thời gian trả 504. Audit chỉ ghi thao tác cập nhật, không lưu nội dung JSON.

## Kiểm tra trạng thái bằng `GET <health_url>`

Không gửi body. Khi đăng ký hoặc khi admin bấm Ping hay Ping All, trả HTTP 200 với JSON như sau.

```json
{"success":true,"code":"OK","message":"Healthy","data":{"active_matches":12,"player_count":48,"bot_count":16,"max_matches":50,"max_players":200,"max_bots":80,"status":"READY"}}
```

Ba số nguyên không âm bắt buộc `active_matches`, `player_count`, `bot_count` lần lượt đếm trận đang chạy, người thật và bot. Ba trường tùy chọn độc lập `max_matches`, `max_players`, `max_bots` là giới hạn tương ứng trên toàn máy chủ (số nguyên không âm). Có thể bỏ qua giới hạn chưa biết. Giá trị 0 được giữ nguyên. Trạng thái `READY`, `FULL` hoặc `DRAINING` đều hợp lệ. Các chỉ số chỉ dùng giám sát. Director gọi thẳng Accept khi phân trận. HTTP khác 200, timeout hoặc phản hồi sai cấu trúc khiến kiểm tra thất bại.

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

Mỗi phần tử có đúng một ID. Game Logic Server dùng `is_room_master` để xác định room master. Với Custom Match, trưởng phòng tại thời điểm bắt đầu cấp trận là room master duy nhất. Mỗi thành viên có token riêng. Tính tổng số thành viên từ độ dài mảng. Director dùng khu vực để chọn server và giữ nguyên danh sách khi thử server khác.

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

Lần đầu, bỏ trường `server_id`. Matchmaking cấp ID trong phản hồi 201. Phía game phải lưu ID bên ngoài tiến trình và cấp lại cho instance mới. Nếu đã có ID, gửi ID đó cùng Registration Key hợp lệ khi khởi động lại. Client cũ tự đặt ID cần đổi trước khi triển khai.

### Registration Key

Admin tạo Registration Key trong trang chi tiết của game, ở tab Registration Keys. Key có dạng `mm_reg_` + 43 ký tự base64url.

- Key chỉ hiển thị đầy đủ một lần lúc tạo. Hãy sao chép và lưu key ngay.
- Key thuộc một game. Key có thể giới hạn thêm một `region`.
- Tự duyệt chỉ áp dụng lần đầu. Khi tắt, máy chủ chờ phê duyệt với `is_approved=false`.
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
  "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
  "region": "ap-southeast",
  "health_url": "http://gs-sg-01:9000/internal/health",
  "accept_url": "http://gs-sg-01:9000/internal/rooms/accept",
  "drain_url": "http://gs-sg-01:9000/internal/drain",
  "resume_url": "http://gs-sg-01:9000/internal/resume",
  "config_url": "http://gs-sg-01:9000/internal/config",
  "start_url": "http://gs-sg-01:9000/internal/lifecycle/start",
  "stop_url": "http://gs-sg-01:9000/internal/lifecycle/stop",
  "reset_url": "http://gs-sg-01:9000/internal/lifecycle/reset",
  "metadata": { "version": "1.0.0" }
}
```

| Trường | Kiểu | Bắt buộc | Ràng buộc |
|---|---|---|---|
| `server_id` | string | Chỉ khi đăng ký lại | Dùng đúng ID đã được cấp. Lần đầu phải bỏ hẳn trường này. Giá trị rỗng hoặc null bị từ chối. |
| `game_id` | string | Có | Phải trùng game của Registration Key |
| `region` | string | Không | Mặc định `DEFAULT_REGION`. Nếu key giới hạn region thì phải trùng region đó |
| `health_url` | string | Có | URL đầy đủ dùng `http://` hoặc `https://`, không chứa userinfo, query hoặc fragment |
| `start_url` | string | Không | Endpoint POST start |
| `stop_url` | string | Không | Endpoint POST stop |
| `reset_url` | string | Không | Endpoint POST reset |
| `config_url` | string | Có | Endpoint GET và PATCH cấu hình JSON |
| `drain_url` | string | Có | Endpoint POST ngừng nhận trận, đi kèm `resume_url` |
| `resume_url` | string | Có | Endpoint POST tiếp tục nhận trận, đi kèm `drain_url` |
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
  "is_approved": true,
  "admission_paused": false,
  "status": "online",
  "registered_at": "2026-12-21T04:10:00Z"
}
```

Đăng ký lại giữ ID, game, region, `is_approved` và `admission_paused`. Server cập nhật URL và metadata theo dữ liệu mới sau khi kiểm tra Health. Khi online, mỗi URL phải giữ host và port tương ứng, có thể đổi đường dẫn. Đăng ký thành công đặt trạng thái online và xóa cooldown, bộ đếm lỗi.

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

- Máy chủ chuyển sang `offline`.
- Máy chủ đã `offline` vẫn trả `200`.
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
| 404 | `SERVER_NOT_FOUND` | Đăng ký lại hoặc hủy đăng ký với ID không tồn tại |
| 409 | `SERVER_ID_CONFLICT` | Sai game, region hoặc host và port không khớp khi đang online |
| 409 | `CONFLICT` | `health_url` hoặc `accept_url` đã thuộc máy chủ khác |
| 422 | `SERVER_HEALTHCHECK_FAILED` | Kiểm tra `GET <health_url>` lúc đăng ký thất bại. `details.reason` mô tả lỗi |
| 429 | `RATE_LIMITED` | Vượt `REGISTRATION_RATE_LIMIT_IP_PER_MIN` request mỗi phút từ một IP |
| 500 | `INTERNAL_ERROR` | Lỗi nội bộ |

## Phát hiện máy chủ chết

Game Logic Server không gửi heartbeat. Hệ thống biết máy chủ không còn dùng được qua các lần kiểm tra khi cần cấp phòng:

1. Khi cần cấp phòng, `director` chọn các máy chủ `online` đã duyệt và không tạm dừng cùng `game_id` và `region`, bỏ máy chủ đang cooldown, rồi thử theo thứ tự `server_id`.
2. `director` xác nhận quyền nhận trận trong PostgreSQL trước khi gọi `POST <accept_url>`. Nếu máy chủ trả `SERVER_FULL` hoặc `DRAINING`, Director thử máy chủ tiếp theo mà không phạt. Khi hết thời gian chờ, Director ghi nhận lỗi rồi thử máy chủ tiếp theo với cùng `match_id` nếu còn thời gian. Máy chủ đã nhận trận nhưng mất phản hồi cần tự dọn trận không có người tham gia.
3. Nếu Accept thất bại theo cách bị coi là máy chủ đã chết, máy chủ bị đặt cooldown trong `SERVER_COOLDOWN_SEC` giây, mặc định 20 giây, và bộ đếm lỗi liên tiếp tăng thêm 1. Trong thời gian cooldown, máy chủ bị bỏ qua.
4. Khi máy chủ đang `online` lỗi liên tiếp đủ `SERVER_OFFLINE_FAILURE_THRESHOLD` lần, mặc định 3, trạng thái chuyển sang `offline`.
5. Máy chủ tắt êm và gọi hủy đăng ký cũng chuyển sang `offline`.

Bộ đếm lỗi liên tiếp về 0 khi máy chủ chấp nhận lobby, khi Ping trên trang Máy chủ game thành công hoặc khi máy chủ tự đăng ký lại.


## Trạng thái máy chủ

Chỉ đăng ký lại thành công đưa máy chủ offline trở về online. Ping, Start và phê duyệt không thay đổi trạng thái. Stop và Reset thành công chuyển sang offline. Khi Reset, instance mới phải đăng ký lại. Máy chủ online cần được duyệt và không bị tạm dừng để được xét phân trận. Cooldown là trạng thái tạm trên Redis.

## API điều khiển vòng đời

Khai báo từng URL đầy đủ khi đăng ký hoặc đăng ký lại. Admin API gửi POST trực tiếp đến URL tương ứng, không tự nối đường dẫn. Bỏ qua URL nào khi đăng ký lại sẽ tắt lệnh đó. Ví dụ

- `/internal/lifecycle/start` khởi động phần xử lý game.
- `/internal/lifecycle/stop` dừng phần xử lý game và giữ API điều khiển hoạt động.
- `/internal/lifecycle/reset` khởi động lại phần xử lý game, giữ cấu hình và dữ liệu lưu trữ.

Kiểm tra Bearer token như với drain và đối chiếu JSON `{"server_id":"gs-sg-01"}` với ID của máy chủ. Trả HTTP 204 hoặc HTTP 200 với `{"success":true}` khi xác nhận. Giữ nguyên cờ tạm dừng nhận trận. Nếu trận đang chạy không thể kết thúc an toàn, từ chối lệnh bằng HTTP 409.
