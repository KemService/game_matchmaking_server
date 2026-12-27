# Tích hợp User Service

[← Phát triển Game Client](../game-client.md)

## Tích hợp `user_service`

`user_service` là hệ thống tài khoản bên ngoài repo này. `frontend` chỉ gọi `user_service` khi `AUTH_MODE=enabled`. `frontend` dùng dịch vụ này để xác thực tài khoản và lấy `user_data`. Client gửi `token` khi kết nối cần xác thực cho game. Với Solo Match, `frontend` gọi User Service cho mỗi yêu cầu tìm trận đi đến bước xác thực và dùng lại access token trên kết nối đã xác thực cho đến khi client [gửi token mới](protocol.md#đổi-access-token).

Request gửi `access_token` lấy từ `token` của client và `game_code` của game. `game_code` được cấu hình trên trang Admin cho từng game.

Đặt `USER_SERVICE_URL` và `USER_SERVICE_SECRET` riêng cho frontend. Timeout mặc định là 2000 ms qua `USER_SERVICE_TIMEOUT_MS`. Phản hồi tối đa 2048 KB, chỉnh qua `USER_SERVICE_MAX_RESPONSE_KB`; vượt giới hạn được coi là lỗi `INTERNAL_ERROR`.

```http
POST <USER_SERVICE_URL>/internal/users/authenticate
Authorization: Bearer <USER_SERVICE_SECRET>
Content-Type: application/json
Accept: application/json

{"access_token":"<token người chơi>","game_code":"<mã game>","read_user_data":true,"create_data_token":true,"data_token_expires_in":3600}
```

`read_user_data`, `create_data_token` và `data_token_expires_in` chỉ được gửi khi bắt đầu tìm trận (Solo Match, Team Match) hoặc bắt đầu trận (Custom Match). Tạo và tham gia phòng chỉ gửi `access_token` và `game_code` để kiểm tra danh tính; phản hồi khi đó chỉ cần `user_id`. `data_token_expires_in` lấy từ `USER_SERVICE_DATA_TOKEN_TTL_SEC`.

Phản hồi thành công HTTP 200

```json
{"success":true,"error_code":"","error_message":"","data":{"user_id":"p1","user_data":{"mmr":1500},"user_data_version":3,"data_token":"<data token>","data_token_expires_at":"<thời điểm hết hạn>"}}
```

`user_id` là chuỗi khác rỗng. `user_data` là object, có thể là `{}`. Nếu thiếu MMR hợp lệ thì dùng 0. Matchmaking không dùng `user_data_version`. `user_data` không được gửi cho Game Logic Server. `data_token` được [gửi cho Game Logic Server trong Accept](../game-logic-server/accept-and-join.md#data-token-của-người-chơi), không gửi cho Game Client.

Mọi phản hồi có đủ `success`, `error_code`, `error_message`, `data`. Khi thành công, `error_code` và `error_message` là chuỗi rỗng.

Phản hồi lỗi dùng `success=false`, `data=null`, `error_code` là mã lỗi và `error_message` dạng chuỗi.

Với HTTP 403 `INVALID_TOKEN` hoặc `USER_BANNED`, frontend gửi nguyên văn `error_message` cho người chơi trong response lỗi. Sau đó WebSocket đóng với mã 1008, trừ `INVALID_TOKEN` trên kết nối đã xác thực. User Service chỉ được đặt nội dung công khai trong trường này. Nếu chuỗi trống, chỉ có khoảng trắng hoặc chứa token vừa gửi, frontend dùng thông báo mặc định. Lỗi kỹ thuật luôn dùng thông báo chung.

| HTTP và `error_code` | Kết quả WebSocket |
|---|---|
| 403 `INVALID_TOKEN` | `INVALID_TOKEN`; chỉ đóng kết nối nếu chưa xác thực |
| 403 `USER_BANNED` | Đóng kết nối với `USER_BANNED` |
| 401 `UNAUTHORIZED` (token dịch vụ), các lỗi khác, timeout hoặc phản hồi sai cấu trúc | `INTERNAL_ERROR`, giữ kết nối |

Khi xác thực thành công, `user_id` và `user_data` (nếu có yêu cầu) lấy từ `user_service`. Dữ liệu danh tính do client gửi lên không được dùng.

Thuật toán MMR đọc `mmr` từ `user_data`. Khi bật xác thực, điểm đến từ User Service. Khi tắt xác thực, điểm đến từ client và server vẫn tự tạo `user_id`. Điểm thiếu hoặc sai kiểu được tính là 0. Khoảng MMR được chấp nhận tăng dần theo thời gian chờ, theo cấu hình mode trên trang Admin.
