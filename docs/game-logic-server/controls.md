# Điều khiển nhận trận, cấu hình và vòng đời

[← Phát triển Game Logic Server](../game-logic-server.md)

Áp dụng [xác thực request](authentication.md) cho các lời gọi điều khiển từ Admin API.

## Tạm dừng và tiếp tục nhận trận

Khi đăng ký lần đầu, gửi đủ năm URL HTTPS. Hai địa chỉ `drain_url` và `resume_url` phải khác nhau. Không gửi URL rỗng hoặc null.

Admin API gửi `POST` với cùng xác thực Bearer như Health, timeout `HEALTHCHECK_TIMEOUT_MS` và body JSON rỗng `{}`. Server kiểm tra Bearer token và xử lý được cả lệnh lặp.

- Với `drain_url`, ngừng nhận trận mới và giữ nguyên quyền tham gia hoặc kết nối lại các trận đã cấp. Matchmaking đã chặn phân bổ và đồng bộ cache trước khi gửi lệnh.
- Với `resume_url`, mở lại việc nhận trận. Matchmaking chờ xác nhận rồi mới cho phép phân bổ.

Trả HTTP 204 không có nội dung hoặc HTTP 200 với `{"success":true,"error_code":"","error_message":"","data":null}` sau khi hoàn tất. Nếu kết nối lỗi, hết thời gian, bị chuyển hướng hoặc thiếu xác nhận, Matchmaking giữ tạm dừng. Có thể gửi lại lệnh để đồng bộ sau khi khắc phục sự cố.

## Cấu hình nội bộ

Khai báo `config_url` khi đăng ký hoặc thêm máy chủ trong Admin. Dùng URL HTTPS đầy đủ, không chứa thông tin đăng nhập, query hay fragment. Áp dụng cùng quy tắc CIDR, xác thực Bearer và timeout `HEALTHCHECK_TIMEOUT_MS` như Health. Admin API không theo chuyển hướng.

- `GET <config_url>` trả HTTP 200 với `data` là đối tượng JSON chỉ gồm các trường được phép quản trị, ví dụ `{"success":true,"error_code":"","error_message":"","data":{"limit":8}}`. JSON trần không có envelope bị Admin API trả 502.
- `PATCH <config_url>` nhận một đối tượng JSON. Game kiểm tra toàn bộ thay đổi trước khi lưu, thay nguyên giá trị từng khóa cấp cao được gửi và giữ nguyên khóa vắng mặt. Khi lưu thành công, trả HTTP 200 với trường `data.config` chứa toàn bộ cấu hình hiện tại được phép quản trị, gồm cả các khóa không đổi và giá trị đã chuẩn hóa. Phản hồi thiếu `data.config` hoặc có `data.config` không phải đối tượng JSON sẽ khiến Admin API trả 502. Game tự quyết định thời điểm áp dụng từng thay đổi.
- Ví dụ với cấu hình `{"limit":8,"rules":{"mode":"a"}}`, gửi `{"limit":10}` thì phản hồi là `{"success":true,"error_code":"","error_message":"","data":{"config":{"limit":10,"rules":{"mode":"a"}}}}`.

Giới hạn 1 MiB mỗi chiều và tối đa 64 cấp lồng nhau. Game phải lọc theo danh sách trường được phép và loại bỏ thông tin xác thực, bí mật và dữ liệu nội bộ trước khi trả JSON. Admin API chặn thêm các tên trường nhạy cảm phổ biến. Phản hồi 400, 409, 422 từ game được chuyển thành lỗi chung cùng mã HTTP. Lỗi kết nối hoặc phản hồi không hợp lệ trả 502, hết thời gian trả 504. Audit chỉ ghi thao tác cập nhật, không lưu nội dung JSON.

## API điều khiển vòng đời

Khai báo các URL HTTPS đầy đủ khi đăng ký lần đầu. Admin API gửi POST trực tiếp đến URL tương ứng, không tự nối đường dẫn. Chỉ các lệnh có URL được khai báo mới khả dụng. Ví dụ

- `/internal/lifecycle/start` khởi động phần xử lý game.
- `/internal/lifecycle/stop` dừng phần xử lý game và giữ API điều khiển hoạt động.
- `/internal/lifecycle/reset` khởi động lại phần xử lý game, giữ cấu hình và dữ liệu lưu trữ.

Kiểm tra Bearer token như với drain. Trả HTTP 204 hoặc HTTP 200 với `{"success":true,"error_code":"","error_message":"","data":null}` khi xác nhận. Giữ nguyên cờ tạm dừng nhận trận. Stop và Reset được xác nhận sẽ đặt server offline và bật cờ `unresponsive`. Nếu Game Server đã báo `/online` hợp lệ từ khi lệnh bắt đầu, phản hồi Stop hoặc Reset đến sau giữ nguyên trạng thái của thông báo online. Nếu trận đang chạy không thể kết thúc an toàn, từ chối lệnh bằng HTTP 409.
