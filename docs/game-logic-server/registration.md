# Đăng ký, xác thực và báo đã bật

[← Phát triển Game Logic Server](../game-logic-server.md)

## Đăng ký lần đầu

Gọi `POST /api/internal/servers/register` trên Matchmaking qua HTTPS với `Authorization: Bearer <Registration Key>`. Tạo mã xác nhận riêng từ 32 byte ngẫu nhiên, mã hóa base64url không padding và lưu trước khi gửi. Gửi mã trong trường JSON `verification_code`. Tất cả URL callback phải dùng HTTPS.

Ví dụ request đăng ký:

```http
POST /api/internal/servers/register
Authorization: Bearer <registration_key>
Content-Type: application/json

{
  "game_id": "<game_id>",
  "verification_code": "<verification_code>",
  "health_url": "https://game.example/health",
  "accept_url": "https://game.example/accept",
  "config_url": "https://game.example/config",
  "drain_url": "https://game.example/drain",
  "resume_url": "https://game.example/resume"
}
```

| Trường | Kiểu | Bắt buộc | Ràng buộc |
|---|---|---|---|
| `verification_code` | string | Có | 32 byte ngẫu nhiên, mã hóa base64url không padding |
| `game_id` | string | Có | Phải trùng game của Registration Key |
| `region` | string | Không | Mặc định `DEFAULT_REGION`. Nếu key giới hạn region thì phải trùng region đó |
| `health_url` | string | Có | URL đầy đủ dùng `https://`, không chứa userinfo, query hoặc fragment |
| `start_url` | string | Không | Endpoint POST start |
| `stop_url` | string | Không | Endpoint POST stop |
| `reset_url` | string | Không | Endpoint POST reset |
| `config_url` | string | Có | Endpoint GET và PATCH cấu hình JSON |
| `drain_url` | string | Có | Endpoint POST ngừng nhận trận, đi kèm `resume_url` |
| `resume_url` | string | Có | Endpoint POST tiếp tục nhận trận, đi kèm `drain_url` |
| `accept_url` | string | Có | URL đầy đủ dùng `https://`, không chứa userinfo, query hoặc fragment |
| `metadata` | object | Không | JSON object tùy ý, được lưu và hiển thị trên trang Admin |

Matchmaking trả `201 Created` với trạng thái chờ duyệt. Phản hồi có `status: "offline"` và `is_approved: false`. Phản hồi đăng ký không chứa `server_id` hay mã bí mật. URL Health hoặc Accept đã được dùng sẽ trả `409`.

## API Game Logic Server triển khai

Game Logic Server mở `POST /api/internal/matchmaking/verify` cùng origin HTTPS với `health_url`. Matchmaking gửi yêu cầu này khi Admin duyệt hoặc Registration Key tự duyệt.

```http
POST /api/internal/matchmaking/verify
Authorization: Bearer <verification_code>
Content-Type: application/json

{"server_secret":"<server_secret>"}
```

Đối chiếu mã xác nhận đã lưu. Lưu `server_secret` bền vững rồi trả `204 No Content`. Nếu nhận lại đúng cặp mã đã lưu, trả lại `204` để xử lý mất phản hồi. Từ chối mã xác nhận sai hoặc yêu cầu thay mã bí mật đã lưu. Sau khi Matchmaking nhận `204`, server đủ điều kiện nhận trận. Nếu callback thất bại, Admin có thể thử lại từ danh sách chờ bằng cùng cặp mã.

## Báo đã bật hoặc tắt

Sau khi khởi động lại, gọi `POST /api/internal/servers/online`. Khi tắt êm, gọi `POST /api/internal/servers/deregister`. Cả hai endpoint nhận `Authorization: Bearer <server_secret>`, không cần body, và trả `204 No Content` khi thành công. Matchmaking xác định bản ghi từ mã bí mật. Gọi `/online` khi khởi động lại, giữ luồng đăng ký cho lần tạo bản ghi đầu tiên.
