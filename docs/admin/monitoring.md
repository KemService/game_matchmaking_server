# Tổng quan, Ping và audit

[← Hướng dẫn trang Admin](../admin.md)

## Tổng quan

Đường dẫn: `/`. Trang tự làm mới mỗi 5 giây.

Trang hiển thị:

- Số người đang chờ, số trận đã tạo, tổng số máy chủ, số máy chủ đang cooldown và số game.
- Số máy chủ theo từng trạng thái.
- Số người đang chờ theo game, mode và region, cùng thời gian chờ lâu nhất.
- Danh sách máy chủ đang cooldown và thời điểm hết cooldown.

## Ping máy chủ

Chức năng giám sát nằm trong trang **Game Servers** (`/servers`) và tab **Servers** của từng game. Trang Giám sát riêng đã được bỏ; đường dẫn `/monitoring` chuyển sang `/servers`.

Mọi Admin có quyền đọc đều dùng được **Ping** trên từng máy chủ, ở cột cuối của bảng hoặc trong ngăn chi tiết. Kết quả hiển thị trong hộp thoại. Đóng hộp thoại là bỏ kết quả.

Mỗi tài khoản dùng chung thời gian chờ 5 giây cho **Ping** và **Ping again** trên mọi máy chủ. API lưu thời gian chờ trong Redis và trả HTTP `429` kèm `Retry-After` khi cần chờ. Giới hạn áp dụng cả khi mở nhiều tab hoặc thiết bị. Các tab trong cùng trình duyệt đồng bộ bộ đếm qua `localStorage`.

**Ping** một máy chủ gọi `POST /api/admin/servers/{server_id}/ping`. Lần kiểm tra được lưu và ghi audit `server.ping`. Khi tài khoản có quyền ghi Ping, trạng thái **Unresponsive** được cập nhật, và nếu thành công thì cooldown được xóa. Tài khoản chỉ đọc chỉ xem kết quả: cờ **Unresponsive** và cooldown giữ nguyên.

## Audit Log

Đường dẫn: `/audit-logs`.

Nhật ký ghi các thao tác thay đổi, sắp xếp mới nhất trước và tự tải thêm khi cuộn. Nút **Filters** lọc theo loại tác nhân, hành động, loại đối tượng, đối tượng và khoảng ngày.

Tác nhân gồm `admin`, `game_server` và `system`. Loại đối tượng gồm `admin_user`, `game`, `registration_key` và `server`.

Các hành động được ghi gồm đăng nhập, đăng nhập thất bại, đăng xuất, đổi mật khẩu, đăng ký và quản lý tài khoản Admin, tạo, sửa và xóa game, tạo và thu hồi Registration Key, tạo, sửa, xóa, duyệt và Ping máy chủ, tự đăng ký và hủy đăng ký.

Nút **View** trên mỗi dòng mở cửa sổ cho xem dữ liệu trước và sau thao tác. Nhật ký không chứa mật khẩu, Registration Key hoặc giá trị băm của chúng.
