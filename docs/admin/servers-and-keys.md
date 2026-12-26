# Máy chủ và Registration Key

[← Hướng dẫn trang Admin](../admin.md)

## Registration Key

Registration Key cho phép Game Logic Server tự đăng ký. Key được quản lý trong tab Registration Keys của trang chi tiết game.

Trong cùng tab, mục **Game Logic Server API** có nút sao chép cho năm URL đăng ký, báo online, báo offline, báo kết thúc trận và hủy đăng ký. Các URL này dùng chung cho mọi game.

Khi tạo key:

- Tên: tùy chọn, tối đa 100 ký tự.
- Region: để trống nghĩa là key dùng được cho mọi region. Nếu nhập region, key chỉ dùng được cho region đó.
- Tự duyệt: nếu bật, Matchmaking tự gọi API xác thực sau khi lưu đăng ký. Máy chủ chỉ có `is_approved=true` sau khi API trả `204 No Content`. Nếu tắt, máy chủ chờ Admin duyệt.

Key đầy đủ chỉ hiện một lần trong hộp thoại New Registration Key. Hộp thoại có nút sao chép. Sau khi đóng, danh sách chỉ hiển thị phần đầu và 4 ký tự cuối của key.

Danh sách key hiển thị tên, region, tùy chọn tự duyệt, người tạo, ngày tạo, lần dùng cuối và trạng thái.

Thu hồi key ngăn key đó được dùng để đăng ký tiếp. Máy chủ đã đăng ký bằng key đó giữ nguyên trạng thái.

Cách Game Logic Server dùng key nằm trong [Tích hợp Game Logic Server](../game-logic-server.md).

## Máy chủ game

Trang **Game Servers** và tab **Servers** của trang chi tiết game dùng chung một bảng: Server ID, tên game, region, trạng thái và nút **Ping**; bấm vào dòng để mở ngăn chi tiết có game_id, cooldown, thời gian không phản hồi và các điều khiển. Bảng tự tải thêm khi cuộn; nút **Filters** lọc theo game_id (chỉ ở trang Game Servers), region, trạng thái và không phản hồi. Chỉ tạo và cập nhật thông tin qua [API đăng ký](../game-logic-server/registration.md). Không còn POST tạo máy chủ hoặc PATCH thông tin máy chủ trong Admin.

- **Ping** (mọi Admin) mở cửa sổ hiển thị thời điểm, kết quả, độ trễ, mã HTTP, lỗi nếu có, trạng thái Health và số trận, người chơi, bot kèm giới hạn. **Ping** và **Ping again** dùng chung [thời gian chờ 5 giây theo tài khoản](monitoring.md#ping-máy-chủ). Với tài khoản có quyền ghi, Ping thành công xóa cờ **Unresponsive** và cooldown phân trận; lỗi kết nối hoặc timeout bật cờ **Unresponsive** và chặn cấp trận mới. Ping của tài khoản chỉ đọc không đổi các trạng thái này. Giá trị online/offline giữ nguyên. Máy chủ đã xác thực báo online bằng API `/api/internal/servers/online` khi bật lại.
- Ngăn chi tiết có hai công tắc có xác nhận (**Server approved**, **Accept new matches**), **Game config**, **Start**, **Stop**, **Reset** và **Delete server**.
- **Phê duyệt server** gọi POST `/api/admin/servers/{server_id}/approve` với `{"is_approved":true}` để duyệt hoặc `false` để thu hồi. Không thay đổi cờ tạm dừng.
- **Accept new matches** bật khi `admission_paused=false`. Chỉ máy chủ online đã duyệt, không bị tạm dừng và đủ điều kiện phân trận mới nhận trận. Máy chủ chờ xác thực chưa được phân trận.

### API quản lý nhận trận và cấu hình

Các đường dẫn dưới đây nối sau `/api/admin/servers/{server_id}`. Cả bốn yêu cầu cần phiên quản trị có quyền ghi. Gửi header `X-Requested-With: XMLHttpRequest` khi thay đổi dữ liệu.

| Phương thức | Đường dẫn | `data` khi HTTP 200 |
|---|---|---|
| POST | `/drain` | Thông tin server với `admission_paused=true` |
| POST | `/resume` | Thông tin server với `admission_paused=false` |
| GET | `/config` | Đối tượng JSON được phép chỉnh sửa |
| PATCH | `/config` | Trường `config` chứa toàn bộ cấu hình hiện tại do game trả về sau khi lưu, kể cả khóa không đổi |

Hai lệnh POST không cần body, chỉ dùng khi online, có thể gọi lặp. Trạng thái khác trả 409. Khi drain thành công, Director không gửi thêm yêu cầu cấp trận dù cache còn cũ. Lượt đang gửi có thể hoàn tất. Trận cũ, người đã có phòng và kết nối lại không bị ảnh hưởng. Nếu đồng bộ Redis thất bại sau khi ghi PostgreSQL, đọc lại trạng thái và thử lại cùng lệnh.

Khi tạm dừng, hệ thống chặn cấp trận trước khi gọi game. Khi tiếp tục, hệ thống chờ game xác nhận rồi mới mở lại.

Khi server đang offline, API cấu hình trả 409. Trong cửa sổ Cấu hình game, sửa JSON rồi chọn Lưu cấu hình. Chỉ khóa cấp cao thay đổi được gửi đi. Không xóa khóa bằng cách bỏ nó khỏi JSON. Xem [hợp đồng cấu hình](../game-logic-server/controls.md#cấu-hình-nội-bộ). Lỗi 502 hoặc 504 sau PATCH có thể xảy ra sau khi game đã lưu. Đọc lại trước khi gửi lại.

Áp dụng đầy đủ các migration trong thư mục migrations. Mỗi lần thử cấp trận giữ khóa chia sẻ trên dòng server trong PostgreSQL suốt yêu cầu accept. Theo dõi thời gian chờ và số kết nối khi tăng tải.

## Điều khiển Game Logic Server


Các lệnh POST yêu cầu quyền ghi và URL tương ứng. Thiếu URL hoặc sai trạng thái trả 409. Kết quả thành công trả 204.

| Lệnh | Điều kiện | Sau khi thành công |
|---|---|---|
| `/api/admin/servers/{server_id}/start` | offline | Chờ Game Logic Server báo đã bật |
| `/api/admin/servers/{server_id}/stop` | online | offline |
| `/api/admin/servers/{server_id}/reset` | online | offline cho đến khi Game Logic Server báo đã bật |

Stop và Reset luôn kiểm tra Health mới. Nếu không xác định đủ ba số liệu, API trả 502 và chặn lệnh. Nếu còn trận, người chơi hoặc bot, API trả 409 `SERVER_BUSY`. Chỉ sau khi admin xác nhận, gửi lại cùng lệnh với tham số truy vấn `confirmed` lấy từ `error.details.confirmation`. Nếu số liệu thay đổi và vẫn còn hoạt động, cần xác nhận lại.


### Thử lại xác thực

Duyệt thủ công và tự duyệt đều gọi API xác thực trên Game Logic Server. Nếu chưa nhận `204 No Content`, máy chủ chuyển sang **Chờ xác thực**. Lọc theo trạng thái này, mở máy chủ và chọn **Thử lại xác thực**. Matchmaking gửi lại cùng cặp mã đã lưu. Xem [hợp đồng API Game Logic Server](../game-logic-server/registration.md).
