# Tổng quan, giám sát và audit

[← Hướng dẫn trang Admin](../admin.md)

## Tổng quan

Đường dẫn: `/`. Trang tự làm mới mỗi 5 giây.

Trang hiển thị:

- Số người đang chờ, số trận đã tạo, tổng số máy chủ, số máy chủ đang cooldown và số game.
- Số máy chủ theo từng trạng thái.
- Số người đang chờ theo game, mode và region, cùng thời gian chờ lâu nhất.
- Danh sách máy chủ đang cooldown và thời điểm hết cooldown.

## Giám sát máy chủ

Admin có quyền đọc mở **Giám sát** (`/monitoring`) sẽ thấy các máy chủ ở trạng thái **Chưa kiểm tra**. Mỗi lần mở lại, tải lại, đổi trang hoặc lọc danh sách, cần bấm nút để lấy số liệu mới. Chọn **Ping** cho một máy chủ hoặc **Ping All** cho tối đa 20 máy chủ đang hiển thị. Trang chỉ kiểm tra khi bấm nút. Ping All tính là một thao tác và bỏ qua các dòng đang gửi.

Mỗi tài khoản dùng chung thời gian chờ 5 giây cho **Ping**, **Ping lại** và **Ping All** trên mọi máy chủ. API lưu thời gian chờ trong Redis và trả HTTP `429` kèm `Retry-After` khi cần chờ. Giới hạn áp dụng cả khi mở nhiều tab hoặc thiết bị. Các tab trong cùng trình duyệt đồng bộ bộ đếm qua `localStorage`.

`POST /api/admin/servers/monitor` nhận `{"server_ids":["GS-01","GS-02"]}` gồm 1–20 mã khác nhau và trả về `servers` với `server_id` và `last_health` của lần kiểm tra vừa yêu cầu cho từng dòng. Lỗi kết nối hoặc timeout bật cờ **Không phản hồi**. Kiểm tra thành công do tài khoản có quyền ghi thực hiện sẽ xóa cờ. API giữ nguyên giá trị online/offline, cooldown và bộ đếm lỗi. Máy chủ đã xác thực gọi API báo đã bật khi khởi động lại.

Trang Giám sát chỉ giữ kết quả trong bộ nhớ của lần xem hiện tại. Nếu kiểm tra thất bại, các chỉ số của máy chủ đó trở về dấu gạch ngang. Tổng người chơi và trận chỉ tính các máy chủ kết nối được trên trang hiện tại. Kết quả Health của lần xem chỉ được trả về trình duyệt.

## Audit Log

Đường dẫn: `/audit-logs`.

Nhật ký ghi các thao tác thay đổi, sắp xếp mới nhất trước và có phân trang. Có thể lọc theo tác nhân, hành động, loại đối tượng, đối tượng và khoảng thời gian.

Tác nhân gồm `admin`, `game_server` và `system`. Loại đối tượng gồm `admin_user`, `game`, `registration_key` và `server`.

Các hành động được ghi gồm đăng nhập, đăng nhập thất bại, đăng xuất, đổi mật khẩu, đăng ký và quản lý tài khoản Admin, tạo, sửa và xóa game, tạo và thu hồi Registration Key, tạo, sửa, xóa, duyệt và Ping máy chủ, tự đăng ký, hủy đăng ký và tự chuyển sang `offline`.

Cột Thay đổi cho xem dữ liệu trước và sau thao tác. Nhật ký không chứa mật khẩu, Registration Key hoặc giá trị băm của chúng.
