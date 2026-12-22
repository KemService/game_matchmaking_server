# Hướng dẫn trang Admin

Trang Admin dùng để quản lý game, mode, Registration Key, Game Logic Server và tài khoản quản trị.

Địa chỉ mặc định: `http://127.0.0.1:8081`. Cổng này chỉ bind vào `127.0.0.1`. Khi triển khai thật, đặt reverse proxy có TLS hoặc VPN phía trước.

## Đăng nhập

Tài khoản đầu tiên lấy từ `ADMIN_INIT_USER` và `ADMIN_INIT_PASSWORD`. Tài khoản này chỉ được tạo khi bảng `admin_users` còn trống. Vì vậy, đổi `ADMIN_INIT_PASSWORD` về sau không ghi đè mật khẩu đã đổi trên trang Admin.

Tài khoản đầu tiên là root (`super_admin`), có quyền Read + Write.

Đăng nhập sai quá `ADMIN_LOGIN_MAX_FAILURES` lần trong `ADMIN_LOGIN_WINDOW_SEC` giây, tính theo tên đăng nhập và IP, sẽ bị tạm chặn với lỗi giới hạn tần suất.

Phiên đăng nhập có thời hạn `ADMIN_SESSION_TTL_MIN` phút, mặc định 720, và được gia hạn khi sử dụng. Nút Đăng xuất nằm ở cuối thanh menu.

## Đăng ký tài khoản Admin

Người dùng mới đăng ký tại `http://127.0.0.1:8081/register`, hoặc qua liên kết Đăng ký trên trang đăng nhập.

- Tên đăng nhập dài 3–64 ký tự, chỉ gồm chữ, số, dấu chấm, gạch dưới hoặc gạch ngang. Tên đăng nhập không được trùng, không phân biệt chữ hoa và chữ thường.
- Mật khẩu dài 8–128 ký tự.
- Mỗi IP được đăng ký tối đa 10 lần trong một phút.

Tài khoản mới ở trạng thái chờ duyệt. Sau khi đăng ký, người dùng được đăng nhập và chỉ thấy thông báo "Tài khoản của bạn đang chờ duyệt" cùng nút Đăng xuất, cho tới khi root duyệt.

Tài khoản mới được duyệt có quyền Read.

## Quyền

| Loại tài khoản | Quyền |
|---|---|
| Root | Read + Write. Là tài khoản duy nhất quản lý tài khoản Admin |
| Admin · Read + Write | Xem dữ liệu và thay đổi game, Registration Key, máy chủ game |
| Admin · Read | Xem tổng quan, game, Registration Key, máy chủ game và audit log. Các nút thay đổi dữ liệu bị ẩn |

Quyền hiện tại hiển thị dưới tên đăng nhập ở cuối thanh menu.

## Quản lý tài khoản Admin

Chỉ root thấy hai mục này trên menu.

### Tài khoản chờ duyệt

Đường dẫn: `/admin-users/pending`.

- Duyệt: tài khoản chuyển sang đang hoạt động với quyền Read.
- Từ chối: tài khoản chờ duyệt bị xóa. Audit log vẫn giữ tên đăng nhập của tài khoản bị xóa.

### Danh sách tài khoản

Đường dẫn: `/admin-users`.

- Lọc theo trạng thái đang hoạt động hoặc đã disable.
- Đổi quyền giữa Read và Read + Write.
- Disable tài khoản đang hoạt động. Mọi phiên đăng nhập của tài khoản đó bị xóa, và tài khoản không đăng nhập được.
- Bật lại tài khoản đã disable.

Root không đổi được quyền của chính mình và không disable được tài khoản root.

## Tổng quan

Đường dẫn: `/`. Trang tự làm mới mỗi 5 giây.

Trang hiển thị:

- Số người đang chờ, số trận đã tạo, tổng số máy chủ, số máy chủ đang cooldown và số game.
- Số máy chủ theo từng trạng thái.
- Số người đang chờ theo game, mode và region, cùng thời gian chờ lâu nhất.
- Danh sách máy chủ đang cooldown và thời điểm hết cooldown.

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
| Trạng thái | Đang bật (`enabled`) hoặc Đã tắt (`disabled`) |
| Mode | Ít nhất 1 mode, tối đa 50 mode |

`game_id` do server tự sinh, dạng `game_` + ULID viết thường, và không sửa được. Game Client dùng `game_id` này trong `find_match`.

### Chi tiết game

Mở một game từ danh sách để vào `/games/<game_id>`. Trang có ba tab:

- Cấu hình: sửa Game code, tên, mô tả, trạng thái và danh sách mode.
- Registration Keys: quản lý key cho Game Logic Server tự đăng ký.
- Máy chủ: danh sách máy chủ của game.

### Cấu hình mode

Mỗi mode có các trường:

| Trường | Ý nghĩa | Ràng buộc |
|---|---|---|
| `mode_id` | Định danh mode mà Game Client gửi trong `find_match` | Khớp `^[a-z0-9][a-z0-9_-]{1,63}$`, không trùng trong cùng game |
| `display_name` | Tên hiển thị | 1–100 ký tự |
| `enabled` | Bật hoặc tắt mode | |
| `team_count` | Số đội trong một trận. `1` nghĩa là mọi người chung một nhóm | 1–100 |
| `players_per_team` | Số người mỗi đội. Số người trong lobby bằng `team_count × players_per_team` | 1–100; tích với `team_count` không quá 200 |
| `initial_mmr_range` | Độ lệch MMR tối đa được chấp nhận khi vừa vào hàng đợi | Không âm |
| `expand_step` | Mức tăng độ lệch MMR sau mỗi chu kỳ nới | Không âm |
| `expand_interval_sec` | Số giây chờ giữa hai lần nới | Ít nhất 1 |
| `max_mmr_range` | Độ lệch MMR tối đa sau khi nới | Không nhỏ hơn `initial_mmr_range` |
| `max_wait_sec` | Thời gian chờ tối đa | 5–3600 giây, và nhỏ hơn `TICKET_STATE_TTL_SEC` |
| `allow_bot_fill` | Cho phép thêm bot vào chỗ trống khi ticket chờ quá `max_wait_sec` | |
| `ready_check_enabled` | Được lưu nhưng hiện chưa được sử dụng | |
| `ready_check_timeout_sec` | Được lưu cùng ready check | 5–60 giây |

Độ lệch MMR mà một ticket chấp nhận sau thời gian chờ `wait` giây là:

```text
min(max_mmr_range, initial_mmr_range + expand_step × floor(wait / expand_interval_sec))
```

Hai người chơi được ghép khi cả hai đều chấp nhận độ lệch MMR giữa họ. Người chờ lâu hơn được ưu tiên. Các thành viên được chia vào các đội sao cho MMR giữa các đội cân bằng.

Ví dụ: mode có `initial_mmr_range = 100`, `expand_step = 50`, `expand_interval_sec = 10`. Hai người có MMR 1000 và 1180 lệch nhau 180. Lúc mới vào, độ lệch cho phép là 100 nên chưa ghép. Sau 20 giây, độ lệch cho phép là 200 nên hai người được ghép.

Khi ticket chờ quá `max_wait_sec` và mode không bật `allow_bot_fill`, Game Client nhận lỗi `QUEUE_TIMEOUT`.

Nếu `user_data` thiếu `mmr` hoặc `mmr` không phải số, MMR dùng để ghép là 0.

### Xóa game

Xóa game cũng xóa Registration Key và máy chủ của game đó. Nếu game còn máy chủ ở trạng thái `enabled`, thao tác xóa bị từ chối. Hãy chuyển các máy chủ đó sang `disabled` hoặc xóa chúng trước.

### Thay đổi có hiệu lực ngay

Thay đổi game, mode và máy chủ được áp dụng mà không cần khởi động lại dịch vụ. Nếu game bị tắt hoặc bị xóa, hoặc mode bị tắt, các ticket đang chờ của game hoặc mode đó bị hủy và Game Client nhận lỗi.

## Registration Key

Registration Key cho phép Game Logic Server tự đăng ký. Key được quản lý trong tab Registration Keys của trang chi tiết game.

Khi tạo key:

- Tên: tùy chọn, tối đa 100 ký tự.
- Region: để trống nghĩa là key dùng được cho mọi region. Nếu nhập region, key chỉ dùng được cho region đó.
- Tự duyệt: nếu bật, máy chủ tự đăng ký vào trạng thái `enabled`. Nếu tắt, máy chủ vào trạng thái `pending` và chờ Admin duyệt.

Key đầy đủ chỉ hiện một lần trong hộp thoại Registration Key mới. Hộp thoại có nút sao chép. Sau khi đóng, danh sách chỉ hiển thị phần đầu và 4 ký tự cuối của key.

Danh sách key hiển thị tên, region, tùy chọn tự duyệt, người tạo, ngày tạo, lần dùng cuối và trạng thái.

Thu hồi key ngăn key đó được dùng để đăng ký tiếp. Máy chủ đã đăng ký bằng key đó giữ nguyên trạng thái.

Cách Game Logic Server dùng key nằm trong [Tích hợp Game Logic Server](game-logic-server.md).

## Máy chủ game

Đường dẫn: `/servers`. Tab Máy chủ trong trang chi tiết game hiển thị máy chủ của riêng game đó.

Danh sách hiển thị Server ID, game, region, nguồn, Health URL, Accept URL, trạng thái, cooldown và kết quả health gần nhất. Có thể lọc theo game, region, trạng thái và nguồn.

Nguồn có hai giá trị:

- Thủ công (`manual`): Admin thêm trên trang này.
- Tự đăng ký (`auto`): Game Logic Server tự đăng ký bằng Registration Key.

### Thêm máy chủ thủ công

Chọn game, nhập region, Health URL và Accept URL, rồi chọn trạng thái ban đầu là đang bật hoặc đã tắt. Region để trống thì dùng `DEFAULT_REGION`.

`server_id` được sinh tự động, dạng `srv_` + ULID viết thường.

Health URL và Accept URL là URL đầy đủ dùng `http://` hoặc `https://`. Mỗi URL chỉ được thuộc một máy chủ. Nếu URL đã thuộc máy chủ khác, thao tác bị từ chối.

Thêm thủ công không kiểm tra máy chủ còn sống. Dùng nút Ping để kiểm tra.

### Các thao tác

Tài khoản có quyền Read + Write có các thao tác:

| Thao tác | Tác dụng |
|---|---|
| Sửa | Đổi region, Health URL, Accept URL và metadata |
| Duyệt | Chuyển máy chủ `pending` sang `enabled` |
| Đổi trạng thái | Chọn `enabled`, `draining` hoặc `disabled` theo các chuyển đổi được phép |
| Ping | Gọi Health URL để kiểm tra máy chủ còn sống |
| Xóa | Xóa máy chủ khỏi danh sách |

Chuyển trạng thái:

- `enabled`, `draining` và `disabled` chuyển qua lại với nhau.
- `pending` chỉ chuyển sang `enabled` bằng nút Duyệt.
- `offline` chỉ chuyển sang `enabled`.
- Không thể đặt thủ công trạng thái `pending` hoặc `offline`.

Ping thành công khi máy chủ trả HTTP `200` với [phản hồi Health hợp lệ](game-logic-server.md). Cột Health hiển thị số trận, số người thật, số bot và trạng thái tại thời điểm kiểm tra. Các số liệu chỉ phục vụ giám sát. Ping thành công xóa cooldown và bộ đếm lỗi liên tiếp. Nếu máy chủ đang `offline`, Ping thành công đưa máy chủ về `enabled`. Kết quả Ping được hiển thị ở cột Health gần nhất, kể cả khi kiểm tra thất bại.

Ý nghĩa các trạng thái nằm trong [Tích hợp Game Logic Server](game-logic-server.md#trạng-thái-máy-chủ).

## Audit Log

Đường dẫn: `/audit-logs`.

Nhật ký ghi các thao tác thay đổi, sắp xếp mới nhất trước và có phân trang. Có thể lọc theo tác nhân, hành động, loại đối tượng, đối tượng và khoảng thời gian.

Tác nhân gồm `admin`, `game_server` và `system`. Loại đối tượng gồm `admin_user`, `game`, `registration_key` và `server`.

Các hành động được ghi gồm đăng nhập, đăng nhập thất bại, đăng xuất, đổi mật khẩu, đăng ký và quản lý tài khoản Admin, tạo, sửa và xóa game, tạo và thu hồi Registration Key, tạo, sửa, xóa, duyệt và Ping máy chủ, tự đăng ký, hủy đăng ký và tự chuyển sang `offline`.

Cột Thay đổi cho xem dữ liệu trước và sau thao tác. Nhật ký không chứa mật khẩu, Registration Key hoặc giá trị băm của chúng.

## Đổi mật khẩu

Đường dẫn: `/account/password`.

Nhập mật khẩu hiện tại và mật khẩu mới. Mật khẩu mới dài 8–128 ký tự. Sau khi đổi, các phiên đăng nhập khác của cùng tài khoản bị đăng xuất; phiên hiện tại vẫn giữ nguyên.
