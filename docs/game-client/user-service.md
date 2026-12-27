# Tích hợp User Service

[← Phát triển Game Client](../game-client.md)

## Tích hợp `user_service`

`user_service` là hệ thống tài khoản bên ngoài repo này, chỉ được gọi khi `AUTH_MODE=enabled`. `frontend` dùng nó để xác thực người chơi và đọc `user_data`; `admin` dùng nó để [ghi `user_data` khi hết trận](../game-logic-server/match-end.md). Client gửi `token` khi kết nối cần xác thực cho game. Với Solo Match, `frontend` gọi User Service cho mỗi yêu cầu tìm trận đi đến bước xác thực và dùng lại access token trên kết nối đã xác thực cho đến khi client [gửi token mới](protocol.md#đổi-access-token).

Đặt `USER_SERVICE_URL` (URL gốc, không kèm đường dẫn) và `USER_SERVICE_SECRET` cho `frontend` và `admin`. Mỗi request có timeout `USER_SERVICE_TIMEOUT_MS` (mặc định 2000 ms). Phản hồi tối đa `USER_SERVICE_MAX_RESPONSE_KB` (mặc định 2048 KB) cho mỗi người chơi. `game_code` được cấu hình trên trang Admin cho từng game. Mọi request gửi `Authorization: Bearer <USER_SERVICE_SECRET>`.

| API | Dùng khi |
|---|---|
| `POST /internal/users/authenticate` `{"access_token","game_code"}`, trả `user_id` | Xác thực một người |
| `GET /internal/users/{user_id}/data/{game_code}`, trả `user_data`, `version` | Đọc dữ liệu một người |
| `PUT /internal/users/{user_id}/data/{game_code}` `{"user_data","version"}` | Ghi dữ liệu một người |
| `POST /internal/users/authenticate/batch` `{"game_code","access_tokens":[]}` | Bắt đầu Custom Match |
| `GET /internal/data/{game_code}?user_ids=` | Bắt đầu Custom Match |
| `PUT /internal/data/{game_code}` `{"items":[{"user_id","user_data","version"}]}` | Hết trận có nhiều người |

Phòng Custom Match chỉ có một người chơi thật thì dùng API một người.

`user_data` chỉ được đọc khi bắt đầu tìm trận (Solo Match, Team Match) hoặc bắt đầu trận (Custom Match). Tạo và tham gia phòng chỉ xác thực. `user_data` và `version` đọc lúc đó được giữ theo trận: `user_data` [gửi cho Game Logic Server trong Accept](../game-logic-server/accept-and-join.md#dữ-liệu-người-chơi), `version` dùng để ghi khi hết trận.

Mọi phản hồi có đủ `success`, `error_code`, `error_message`, `data`. Khi thành công, `error_code` và `error_message` là chuỗi rỗng.

### API nhiều người

- Mỗi lô tối đa 20 người; lô ghi cũng không vượt 40 MB.
- Mỗi phần tử có `success` riêng. Phần tử nhận `BATCH_LIMIT_EXCEEDED` được gửi lại ở lô sau.
- Khi xác thực hoặc đọc, `INTERNAL_ERROR` của một phần tử được thử lại một lần. Khi ghi thì không thử lại.
- Một người không xác thực hoặc không đọc được dữ liệu thì trận Custom Match không bắt đầu.

### Lỗi

Với HTTP 403 `INVALID_TOKEN` hoặc `USER_BANNED`, frontend gửi nguyên văn `error_message` cho người chơi trong response lỗi. Sau đó WebSocket đóng với mã 1008, trừ `INVALID_TOKEN` trên kết nối đã xác thực. User Service chỉ được đặt nội dung công khai trong trường này. Nếu chuỗi trống, chỉ có khoảng trắng hoặc chứa token vừa gửi, frontend dùng thông báo mặc định. Lỗi kỹ thuật luôn dùng thông báo chung.

| HTTP và `error_code` | Kết quả WebSocket |
|---|---|
| 403 `INVALID_TOKEN` | `INVALID_TOKEN`; chỉ đóng kết nối nếu chưa xác thực |
| 403 `USER_BANNED` | Đóng kết nối với `USER_BANNED` |
| 401 `UNAUTHORIZED` (token dịch vụ), các lỗi khác, timeout hoặc phản hồi sai cấu trúc | `INTERNAL_ERROR`, giữ kết nối |

Khi xác thực thành công, `user_id` và `user_data` lấy từ `user_service`. Dữ liệu danh tính do client gửi lên không được dùng.

Thuật toán MMR đọc `mmr` từ `user_data`. Khi bật xác thực, điểm đến từ User Service. Khi tắt xác thực, điểm đến từ client và server vẫn tự tạo `user_id`. Điểm thiếu hoặc sai kiểu được tính là 0. Khoảng MMR được chấp nhận tăng dần theo thời gian chờ, theo cấu hình mode trên trang Admin.
