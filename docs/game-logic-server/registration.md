# Đăng ký và hủy đăng ký

[← Phát triển Game Logic Server](../game-logic-server.md)

Gọi hai endpoint bên dưới trên Admin API của Matchmaking. Chuẩn bị [các endpoint Game Logic Server phải cung cấp](../game-logic-server.md) trước khi đăng ký.

## Đưa máy chủ vào danh sách

Game Logic Server đăng ký khi khởi chạy và hủy đăng ký khi tắt êm. Admin API chủ động gọi Health khi cần kiểm tra trạng thái.

### Lưu `server_id` và đăng ký lại

1. **Lần đăng ký đầu tiên.** Gọi `POST /api/internal/servers/register` và bỏ hẳn trường `server_id` trong JSON. Admin API trả HTTP `201 Created` với `server_id` ở cấp ngoài cùng của JSON phản hồi.
2. **Lưu ID ngay sau khi nhận phản hồi thành công.** Lưu `server_id` vào nơi tồn tại qua các lần khởi động hoặc thay container, chẳng hạn file trên volume bền vững hoặc cơ sở dữ liệu. Mỗi Game Logic Server lưu ID của chính mình.
3. **Mỗi lần khởi động lại.** Đọc ID đã lưu, gọi lại cùng endpoint với Registration Key hợp lệ và thêm `"server_id": "<ID đã lưu>"` vào body đăng ký đầy đủ. Admin API trả HTTP `200 OK` khi đăng ký lại thành công. Dùng lại ID này khi gọi API hủy đăng ký lúc tắt êm.

Nếu ID đã lưu trả `404 SERVER_NOT_FOUND`, kiểm tra bản ghi máy chủ trong Admin trước khi đăng ký mới.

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
