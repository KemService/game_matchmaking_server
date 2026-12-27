# Game, mode và thuật toán

[← Hướng dẫn trang Admin](../admin.md)

## Game và mode

### Danh sách game

Đường dẫn: `/games`.

Danh sách hiển thị Game ID, Game code, tên, trạng thái, số mode và thời điểm cập nhật. Có thể lọc theo trạng thái và tìm theo Game ID hoặc tên.

Bấm tạo game để thêm game mới. Tài khoản chỉ có quyền Read xem được game nhưng không tạo, sửa hoặc xóa.

### Tạo game

| Trường | Quy tắc |
|---|---|
| Game code | Bắt buộc, dài 1–255 ký tự sau khi bỏ khoảng trắng hai đầu. Không cần duy nhất. Giá trị này được gửi tới `user_service` khi xác thực người chơi |
| Tên | Bắt buộc, dài 1–100 ký tự |
| Mô tả | Tùy chọn |
| Trạng thái | Enabled (`enabled`) hoặc Disabled (`disabled`) |
| Mode | Ít nhất 1 mode, tối đa 50 mode |

`game_id` do server tự sinh, dạng `game_` + ULID viết thường, và không sửa được. Game Client dùng `game_id` này trong `find_solo_match`.

### Chi tiết game

Mở một game từ danh sách để vào `/games/<game_id>`. Trang có ba tab:

- Cấu hình: sửa Game code, tên, mô tả, trạng thái và danh sách mode.
- Registration Keys: quản lý key cho Game Logic Server tự đăng ký.
- Máy chủ: danh sách máy chủ của game.

### Cấu hình mode

Mỗi mode Solo Match có `mode_id`, `display_name`, `enabled`, `ready_check_enabled` và `ready_check_timeout_sec` (5–60 giây). Ready check của Solo Match hiện chỉ được lưu. Chọn `algorithm` để Admin hiển thị các thông số trong `algorithm_config`. Admin mặc định dùng `mmr` cho mode mới. Chọn `fifo` để ghép theo thứ tự vào hàng.

| Trường MMR | Ý nghĩa |
|---|---|
| `team_count`, `players_per_team` | Mỗi giá trị từ 1 đến 100. Sức chứa trận là tích hai giá trị, tối đa 200. |
| `team_balance_method` | `round_robin` chia lần lượt theo MMR giảm dần, `snake_draft` đảo chiều mỗi lượt, `random` chia ngẫu nhiên. |
| `initial_mmr_range`, `expand_step` | Khoảng chênh lệch ban đầu và mức tăng mỗi chu kỳ. Cả hai đều không âm. |
| `expand_interval_sec`, `max_mmr_range` | Chu kỳ nới ít nhất 1 giây. Khoảng tối đa không nhỏ hơn khoảng ban đầu. |
| `max_wait_sec` | Giới hạn tổng thời gian tìm trận, từ 0 đến 3600 giây. Giá trị 0 cho phép chờ không giới hạn. |
| `allow_bot_fill` | Cho phép thêm bot khi thiếu chỗ. |
| `bot_fill_after_sec` | Số giây chờ trước khi có thể thêm bot. Giá trị 0 cho phép thêm ngay. Nếu đặt giới hạn chờ dương, giới hạn phải lớn hơn mốc thêm bot. |
| `min_real_players` | Số người thật phù hợp tối thiểu để thêm bot, từ 1 đến sức chứa trận. |
| `bot_distribution` | `balanced` chia đều, `random` chọn ngẫu nhiên, `concentrated` dồn bot vào ít đội nhất. |
| `allow_full_bot_team` | Khi tắt, mỗi đội cần ít nhất một người thật. |

Các thiết lập bổ sung bot chỉ áp dụng khi bật `allow_bot_fill`. Mỗi trận luôn cần ít nhất một người thật.

Độ lệch MMR mà một ticket chấp nhận sau thời gian chờ `wait` giây là:

```text
min(max_mmr_range, initial_mmr_range + expand_step × floor(wait / expand_interval_sec))
```

Hai người chơi được ghép khi cả hai đều chấp nhận độ lệch MMR giữa họ. Người chờ lâu hơn được ưu tiên. Mỗi cặp người chơi trong nhóm phải đạt điều kiện này. Người đã được chọn được chia đội theo `team_balance_method`.

Ví dụ: mode có `initial_mmr_range = 100`, `expand_step = 50`, `expand_interval_sec = 10`. Hai người có MMR 1000 và 1180 lệch nhau 180. Lúc mới vào, độ lệch cho phép là 100 nên chưa ghép. Sau 20 giây, độ lệch cho phép là 200 nên hai người được ghép.

Khi đạt giới hạn chờ dương, ticket còn trong hàng đợi nhận lỗi `QUEUE_TIMEOUT`. Nếu chưa đủ người thật ở mốc thêm bot, ticket tiếp tục chờ đến giới hạn này hoặc đến khi ghép được.

Nếu `user_data` thiếu `mmr` hoặc `mmr` không phải số, MMR dùng để ghép là 0.

### Thuật toán FIFO

Máy chủ cấp số thứ tự khi tạo vé trong từng hàng đợi của game, mode và khu vực. FIFO dùng số này để ưu tiên các vé hợp lệ, kể cả khi chúng đến trong cùng một giây. Vé giữ số thứ tự ban đầu khi được tạo lại do thử lại.

FIFO dùng các thiết lập về đội, thời gian chờ và bot trong bảng trên. Khi thiếu chỗ, FIFO thêm bot nếu bật `allow_bot_fill`, vé hợp lệ đầu hàng đã chờ đủ `bot_fill_after_sec` và nhóm đạt `min_real_players`. Nếu tắt `allow_full_bot_team`, mỗi đội cần ít nhất một người thật.

### Thêm thuật toán trong mã nguồn

Tạo package Go trong `internal/matchmaking/algorithms` và triển khai `matchmaking.Algorithm`. Khai báo schema, kiểm tra cấu hình, chọn thuộc tính người chơi và trả về bộ ghép trận có chính sách thời gian chờ. Đăng ký package trong `internal/matchmaking/registry` rồi build và triển khai đồng bộ các dịch vụ Go. Admin tự sinh form cho trường số nguyên, số, boolean và danh sách chọn. API đọc schema là `GET /api/admin/solo-match-algorithms`.

### Xóa game

Xóa game cũng xóa Registration Key và máy chủ của game đó. Nếu game còn máy chủ ở trạng thái `online`, thao tác xóa bị từ chối. Hãy chuyển các máy chủ đó sang `offline` hoặc xóa chúng trước.

### Thay đổi có hiệu lực ngay

Thay đổi game, mode và máy chủ được áp dụng khi các dịch vụ nhận cập nhật. Ticket đang chờ dùng cấu hình mới và giữ thời điểm vào hàng đợi ban đầu. Nếu game bị tắt hoặc bị xóa, hoặc mode bị tắt, các ticket đang chờ của game hoặc mode đó bị hủy và Game Client nhận lỗi.

## Cấu hình Custom Match

Khi tạo hoặc chỉnh sửa game, thêm mode trong tab **Solo Match** hoặc **Custom Match**. Để tắt một loại ghép trận, để trống danh sách mode tương ứng. Admin API lưu các danh sách này trong `modes` và `custom_match_modes`.

Mode phòng chọn thuật toán trong danh sách từ `GET /api/admin/custom-match-algorithms`. Thuật toán `each_team_occupied` dùng `team_count`, `players_per_team` và `allow_bots`. Mỗi đội phải có ít nhất một thành viên trước khi bắt đầu. Bot được tính vào đội hình. Mode phòng luôn có ready check cho người chơi thật; `ready_check_timeout_sec` từ 5 đến 60 giây, mặc định 30. `ready_check_enabled` trong cấu hình cũ bị bỏ qua.

Để thêm thuật toán phòng, khai báo mã, schema tham số và hàm kiểm tra đội hình trong registry tại `internal/games/room_rules.go`, sau đó build và triển khai máy chủ. Frontend dùng mã bí mật riêng của Game Logic Server khi cấp máy chủ trận. Dùng cấu hình danh sách CIDR và thời hạn accept tương ứng với Director.

## Team Match

Trong tab **Team Match** của game, thêm mode, chọn một mode Solo Match đang bật và chọn thuật toán `team_mmr`. Mode Solo Match cung cấp hàng đợi và kích thước mỗi đội. Đội luôn ready trước khi tìm trận; `ready_check_timeout_sec` từ 5 đến 60 giây, mặc định 30. Admin API trả schema thuật toán tại `GET /api/admin/team-match-algorithms` và lưu các mode trong `team_match_modes`.

- `min_members` là số thành viên đang kết nối tối thiểu. Số thành viên tối đa bằng sức chứa một đội trong mode liên kết.
- `initial_mmr_range`, `expand_step`, `expand_interval_sec` và `max_mmr_range` điều khiển cách nới khoảng MMR. Thuật toán dùng MMR trung bình của nhóm đã lập sẵn để so với các mục khác trong hàng đợi.
- `premade_balance_mmr_tolerance` là phần chênh MMR trung bình giữa hai bên có thể chấp nhận thêm khi cách chia đó phân bổ người chơi theo nhóm đồng đều hơn.

Một nhóm đã lập sẵn phải nằm trọn trong cùng một đội. Nhiều nhóm thuộc cùng mode Team Match có thể ở cùng bên hoặc đối đầu. Người chơi Solo Match đủ điều kiện có thể lấp chỗ trống. Nếu một người chơi lẻ phù hợp với cả hai thuật toán, lượt ghép có mục chờ lâu nhất được ưu tiên.

Xem [luồng Team Match phía client](../game-client/team-match.md).
