# Cập nhật cấu hình khi đang chạy

[← Cấu hình](../configuration.md)

## Cập nhật cấu hình nóng

Khi Admin tạo, sửa hoặc xóa game, hoặc khi danh sách máy chủ game thay đổi, `admin-api` lưu thay đổi vào PostgreSQL, cập nhật cache trên Redis và gửi thông báo thay đổi cấu hình.

`frontend`, `mmf` và `director` nhận thông báo và cập nhật cache trong bộ nhớ. Các dịch vụ này cũng đọc lại toàn bộ cache từ Redis mỗi `CONFIG_RESYNC_INTERVAL_SEC` giây, để phục hồi nếu bỏ lỡ một thông báo.

PostgreSQL là nguồn dữ liệu gốc. Nếu cache trên Redis bị mất, các dịch vụ dựng lại cache từ PostgreSQL.

Thay đổi máy chủ do tự đăng ký, hủy đăng ký hoặc tự chuyển sang `offline` cũng được đồng bộ theo cách này.

### Chuyển đổi sang trạng thái server online và offline

Schema khởi tạo áp dụng cho cơ sở dữ liệu mới.
