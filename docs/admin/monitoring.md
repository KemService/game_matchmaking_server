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

Admin có quyền đọc mở **Giám sát** (`/monitoring`) sẽ thấy các máy chủ ở trạng thái **Chưa kiểm tra**. Mỗi lần mở lại, tải lại, đổi trang hoặc lọc danh sách, cần bấm nút để lấy số liệu mới. Chọn **Ping** cho một máy chủ hoặc **Ping All** cho tối đa 20 máy chủ đang hiển thị. Trang chỉ kiểm tra khi bấm nút. Hai nút dùng chung thời gian chờ 5 giây theo tài khoản và máy chủ trong `sessionStorage` của tab. Ping All bỏ qua các dòng đang chờ hoặc đang gửi. Các admin có thể kiểm tra độc lập.

`POST /api/admin/servers/monitor` nhận `{"server_ids":["GS-01","GS-02"]}` gồm 1–20 mã khác nhau và trả về `servers` với `server_id` và `last_health` của lần kiểm tra vừa yêu cầu cho từng dòng. Lệnh này giữ nguyên trạng thái phân trận, cooldown và bộ đếm lỗi. Máy chủ đã xác thực gọi API báo đã bật khi khởi động lại.

Trang Giám sát chỉ giữ kết quả trong bộ nhớ của lần xem hiện tại. Nếu kiểm tra thất bại, các chỉ số của máy chủ đó trở về dấu gạch ngang. Tổng người chơi và trận chỉ tính các máy chủ kết nối được trên trang hiện tại. API giám sát không ghi kết quả vào Redis hoặc PostgreSQL.

## Audit Log

Đường dẫn: `/audit-logs`.

Nhật ký ghi các thao tác thay đổi, sắp xếp mới nhất trước và có phân trang. Có thể lọc theo tác nhân, hành động, loại đối tượng, đối tượng và khoảng thời gian.

Tác nhân gồm `admin`, `game_server` và `system`. Loại đối tượng gồm `admin_user`, `game`, `registration_key` và `server`.

Các hành động được ghi gồm đăng nhập, đăng nhập thất bại, đăng xuất, đổi mật khẩu, đăng ký và quản lý tài khoản Admin, tạo, sửa và xóa game, tạo và thu hồi Registration Key, tạo, sửa, xóa, duyệt và Ping máy chủ, tự đăng ký, hủy đăng ký và tự chuyển sang `offline`.

Cột Thay đổi cho xem dữ liệu trước và sau thao tác. Nhật ký không chứa mật khẩu, Registration Key hoặc giá trị băm của chúng.
