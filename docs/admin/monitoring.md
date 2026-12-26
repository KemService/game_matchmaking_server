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

Mọi Admin có quyền đọc đều dùng được **Ping** trên từng máy chủ và **Ping All** cho tối đa 20 máy chủ của trang đang xem. Kết quả hiển thị trong hộp thoại, không hiển thị trên thẻ máy chủ. Hộp thoại Ping All có thêm số máy chủ kết nối được, mất kết nối, tổng người chơi và trận của trang đó. Đóng hộp thoại là bỏ kết quả.

Mỗi tài khoản dùng chung thời gian chờ 5 giây cho **Ping**, **Ping again** và **Ping All** trên mọi máy chủ. API lưu thời gian chờ trong Redis và trả HTTP `429` kèm `Retry-After` khi cần chờ. Giới hạn áp dụng cả khi mở nhiều tab hoặc thiết bị. Các tab trong cùng trình duyệt đồng bộ bộ đếm qua `localStorage`.

**Ping** một máy chủ gọi `POST /api/admin/servers/{server_id}/ping`. Lần kiểm tra được lưu và ghi audit `server.ping`. Khi tài khoản có quyền ghi Ping, trạng thái **Unresponsive** được cập nhật, và nếu thành công thì cooldown và bộ đếm lỗi được xóa. Tài khoản chỉ đọc chỉ xem kết quả: cờ **Unresponsive**, cooldown và bộ đếm lỗi giữ nguyên.

`POST /api/admin/servers/monitor` (Ping All) nhận `{"server_ids":["GS-01","GS-02"]}` gồm 1–20 mã khác nhau và trả về `data.servers` với `server_id` và `last_health` của lần kiểm tra vừa yêu cầu cho từng dòng. Với tài khoản có quyền ghi, lỗi kết nối hoặc timeout bật cờ **Unresponsive** và kiểm tra thành công sẽ xóa cờ. Tài khoản chỉ đọc không bật cũng không tắt cờ. API giữ nguyên giá trị online/offline, cooldown và bộ đếm lỗi. Máy chủ đã xác thực gọi API báo đã bật khi khởi động lại.

## Audit Log

Đường dẫn: `/audit-logs`.

Nhật ký ghi các thao tác thay đổi, sắp xếp mới nhất trước và có phân trang. Có thể lọc theo tác nhân, hành động, loại đối tượng, đối tượng và khoảng thời gian.

Tác nhân gồm `admin`, `game_server` và `system`. Loại đối tượng gồm `admin_user`, `game`, `registration_key` và `server`.

Các hành động được ghi gồm đăng nhập, đăng nhập thất bại, đăng xuất, đổi mật khẩu, đăng ký và quản lý tài khoản Admin, tạo, sửa và xóa game, tạo và thu hồi Registration Key, tạo, sửa, xóa, duyệt và Ping máy chủ, tự đăng ký, hủy đăng ký và tự chuyển sang `offline`.

Nút **View** trên mỗi thẻ mở cửa sổ cho xem dữ liệu trước và sau thao tác. Nhật ký không chứa mật khẩu, Registration Key hoặc giá trị băm của chúng.
