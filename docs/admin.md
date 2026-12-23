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

`game_id` do server tự sinh, dạng `game_` + ULID viết thường, và không sửa được. Game Client dùng `game_id` này trong `find_solo_match`.

### Chi tiết game

Mở một game từ danh sách để vào `/games/<game_id>`. Trang có ba tab:

- Cấu hình: sửa Game code, tên, mô tả, trạng thái và danh sách mode.
- Registration Keys: quản lý key cho Game Logic Server tự đăng ký.
- Máy chủ: danh sách máy chủ của game.

### Cấu hình mode

Mỗi mode có `mode_id`, `display_name`, `enabled`, `ready_check_enabled` và `ready_check_timeout_sec` (5–60 giây). Ready Check hiện chỉ được lưu. Chọn `algorithm` để Admin hiển thị các thông số trong `algorithm_config`. Admin mặc định dùng `mmr` cho mode mới. Chọn `fifo` để ghép theo thứ tự vào hàng.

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

Độ lệch MMR tối đa được chấp nhận khi vừa vào hàng đợi | Không âm |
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

## Registration Key

Registration Key cho phép Game Logic Server tự đăng ký. Key được quản lý trong tab Registration Keys của trang chi tiết game.

Khi tạo key:

- Tên: tùy chọn, tối đa 100 ký tự.
- Region: để trống nghĩa là key dùng được cho mọi region. Nếu nhập region, key chỉ dùng được cho region đó.
- Tự duyệt: nếu bật, máy chủ mới có `is_approved=true`. Nếu tắt, máy chủ có `is_approved=false` và chờ Admin duyệt.

Key đầy đủ chỉ hiện một lần trong hộp thoại Registration Key mới. Hộp thoại có nút sao chép. Sau khi đóng, danh sách chỉ hiển thị phần đầu và 4 ký tự cuối của key.

Danh sách key hiển thị tên, region, tùy chọn tự duyệt, người tạo, ngày tạo, lần dùng cuối và trạng thái.

Thu hồi key ngăn key đó được dùng để đăng ký tiếp. Máy chủ đã đăng ký bằng key đó giữ nguyên trạng thái.

Cách Game Logic Server dùng key nằm trong [Tích hợp Game Logic Server](game-logic-server.md).

## Máy chủ game

Danh sách máy chủ và trang chi tiết game dùng chung bảng Server_Id, Game (tên), game_id, Region, Trạng thái, Cooldown và Thao tác. Chỉ tạo và cập nhật thông tin qua [API đăng ký](game-logic-server.md). Không còn POST tạo máy chủ hoặc PATCH thông tin máy chủ trong Admin.

- **Ping** mở kết quả và cho phép Ping lại. Thành công xóa cooldown và bộ đếm lỗi nhưng không đổi trạng thái. Chỉ đăng ký lại mới đưa máy chủ offline về online.
- **Manager** hiển thị chi tiết, hai công tắc có xác nhận, cấu hình game, điều khiển vòng đời và xóa.
- **Phê duyệt server** gọi POST `/api/admin/servers/{server_id}/approve` với `{"is_approved":true}` để duyệt hoặc `false` để thu hồi. Không thay đổi cờ tạm dừng.
- **Nhận trận mới** bật khi `admission_paused=false`. Chỉ máy chủ online đã duyệt, không bị tạm dừng và đủ điều kiện phân trận mới nhận trận. Máy chủ chưa duyệt vẫn có thể Ping, cấu hình khi online và thực hiện các lệnh vòng đời.

### API quản lý nhận trận và cấu hình

Các đường dẫn dưới đây nối sau `/api/admin/servers/{server_id}`. Cả bốn yêu cầu cần phiên quản trị có quyền ghi. Gửi header `X-Requested-With: XMLHttpRequest` khi thay đổi dữ liệu.

| Phương thức | Đường dẫn | Kết quả HTTP 200 |
|---|---|---|
| POST | `/drain` | Thông tin server với `admission_paused=true` |
| POST | `/resume` | Thông tin server với `admission_paused=false` |
| GET | `/config` | Đối tượng JSON được phép chỉnh sửa |
| PATCH | `/config` | Trường `config` chứa toàn bộ cấu hình hiện tại do game trả về sau khi lưu, kể cả khóa không đổi |

Hai lệnh POST không cần body, chỉ dùng khi online, có thể gọi lặp. Trạng thái khác trả 409. Khi drain thành công, Director không gửi thêm yêu cầu cấp trận dù cache còn cũ. Lượt đang gửi có thể hoàn tất. Trận cũ, người đã có phòng và kết nối lại không bị ảnh hưởng. Nếu đồng bộ Redis thất bại sau khi ghi PostgreSQL, đọc lại trạng thái và thử lại cùng lệnh.

Khi tạm dừng, hệ thống chặn cấp trận trước khi gọi game. Khi tiếp tục, hệ thống chờ game xác nhận rồi mới mở lại.

Khi server đang offline, API cấu hình trả 409. Trong cửa sổ Cấu hình game, sửa JSON rồi chọn Lưu cấu hình. Chỉ khóa cấp cao thay đổi được gửi đi. Không xóa khóa bằng cách bỏ nó khỏi JSON. Xem [hợp đồng cấu hình](game-logic-server.md#cấu-hình-nội-bộ). Lỗi 502 hoặc 504 sau PATCH có thể xảy ra sau khi game đã lưu. Đọc lại trước khi gửi lại.

Áp dụng đầy đủ các migration trong thư mục migrations. Mỗi lần thử cấp trận giữ khóa chia sẻ trên dòng server trong PostgreSQL suốt yêu cầu accept. Theo dõi thời gian chờ và số kết nối khi tăng tải.

## Audit Log

Đường dẫn: `/audit-logs`.

Nhật ký ghi các thao tác thay đổi, sắp xếp mới nhất trước và có phân trang. Có thể lọc theo tác nhân, hành động, loại đối tượng, đối tượng và khoảng thời gian.

Tác nhân gồm `admin`, `game_server` và `system`. Loại đối tượng gồm `admin_user`, `game`, `registration_key` và `server`.

Các hành động được ghi gồm đăng nhập, đăng nhập thất bại, đăng xuất, đổi mật khẩu, đăng ký và quản lý tài khoản Admin, tạo, sửa và xóa game, tạo và thu hồi Registration Key, tạo, sửa, xóa, duyệt và Ping máy chủ, tự đăng ký, hủy đăng ký và tự chuyển sang `offline`.

Cột Thay đổi cho xem dữ liệu trước và sau thao tác. Nhật ký không chứa mật khẩu, Registration Key hoặc giá trị băm của chúng.

## Đổi mật khẩu

Đường dẫn: `/account/password`.

Nhập mật khẩu hiện tại và mật khẩu mới. Mật khẩu mới dài 8–128 ký tự. Sau khi đổi, các phiên đăng nhập khác của cùng tài khoản bị đăng xuất; phiên hiện tại vẫn giữ nguyên.

## Giám sát máy chủ

Admin có quyền đọc mở **Giám sát** (`/monitoring`) sẽ thấy các máy chủ ở trạng thái **Chưa kiểm tra**. Mỗi lần mở lại, tải lại, đổi trang hoặc lọc danh sách, cần bấm nút để lấy số liệu mới. Chọn **Ping** cho một máy chủ hoặc **Ping All** cho tối đa 20 máy chủ đang hiển thị. Trang chỉ kiểm tra khi bấm nút. Hai nút dùng chung thời gian chờ 5 giây theo tài khoản và máy chủ trong `sessionStorage` của tab. Ping All bỏ qua các dòng đang chờ hoặc đang gửi. Các admin có thể kiểm tra độc lập.

`POST /api/admin/servers/monitor` nhận `{"server_ids":["GS-01","GS-02"]}` gồm 1–20 mã khác nhau và trả về `servers` với `server_id` và `last_health` của lần kiểm tra vừa yêu cầu cho từng dòng. Lệnh này giữ nguyên trạng thái phân trận, cooldown và bộ đếm lỗi. Máy chủ offline cần đăng ký lại.

Trang Giám sát chỉ giữ kết quả trong bộ nhớ của lần xem hiện tại. Nếu kiểm tra thất bại, các chỉ số của máy chủ đó trở về dấu gạch ngang. Tổng người chơi và trận chỉ tính các máy chủ kết nối được trên trang hiện tại. API giám sát không ghi kết quả vào Redis hoặc PostgreSQL.

## Điều khiển Game Logic Server


Các lệnh POST yêu cầu quyền ghi và URL tương ứng. Thiếu URL hoặc sai trạng thái trả 409. Kết quả thành công trả 204.

| Lệnh | Điều kiện | Sau khi thành công |
|---|---|---|
| `/api/admin/servers/{server_id}/start` | offline | Chờ đăng ký lại |
| `/api/admin/servers/{server_id}/stop` | online | offline |
| `/api/admin/servers/{server_id}/reset` | online | offline cho đến khi đăng ký lại |

Stop và Reset luôn kiểm tra Health mới. Nếu không xác định đủ ba số liệu, API trả 502 và chặn lệnh. Nếu còn trận, người chơi hoặc bot, API trả 409 `SERVER_BUSY`. Chỉ sau khi admin xác nhận, gửi lại cùng lệnh với tham số truy vấn `confirmed` lấy từ `error.details.confirmation`. Nếu số liệu thay đổi và vẫn còn hoạt động, cần xác nhận lại.

## Cấu hình Custom Match

Khi tạo hoặc chỉnh sửa game, dùng hai công tắc **Solo Match** và **Custom Match**. Tab tương ứng chỉnh danh sách mode và tham số thuật toán riêng. Admin API lưu `solo_match_disabled`, `custom_match_enabled` và `custom_match_modes` bên cạnh `modes` của Solo Match.

Mode phòng chọn thuật toán trong danh sách từ `GET /api/admin/custom-match-algorithms`. Thuật toán `each_team_occupied` dùng `team_count`, `players_per_team` và `allow_bots`. Mỗi đội phải có ít nhất một thành viên trước khi bắt đầu. Bot được tính vào đội hình. `ready_check_enabled` bật lượt xác nhận cho người chơi thật và `ready_check_timeout_sec` mặc định 30 giây cho mode phòng.

Để thêm thuật toán phòng, khai báo mã, schema tham số và hàm kiểm tra đội hình trong registry tại `internal/games/room_rules.go`, sau đó build và triển khai máy chủ. Frontend cần `GAME_SERVER_SECRET` để dùng cùng luồng cấp máy chủ trận với Director. Dùng cấu hình danh sách CIDR và thời hạn accept tương ứng với Director.

## Team Match

Under a game's **Team Match** tab, add a mode and choose an existing Solo Match mode for its shared queue and side size. Choose the `team_mmr` algorithm. Its schema is available at `GET /api/admin/team-match-algorithms`. The game API stores the list in `team_match_modes`.

- `min_members` is the minimum connected roster size. The size of one side from the linked mode is the maximum.
- `initial_mmr_range`, `expand_step`, `expand_interval_sec` and `max_mmr_range` control the widening compatibility range. Team Match compares the average MMR of a premade team with other entries.
- `premade_balance_mmr_tolerance` is the extra difference in average MMR between sides allowed when choosing a placement that distributes premade players more evenly.

A premade team must fit entirely on a side. Multiple teams of the same Team Match mode can share a side or face each other. Team Match fills remaining slots with eligible queued players. Where the solo and team algorithms need a common solo player, matchmaking prioritizes the match with the oldest queue entry.
