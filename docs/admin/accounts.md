# Tài khoản và phân quyền

[← Hướng dẫn trang Admin](../admin.md)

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

## Đổi mật khẩu

Đường dẫn: `/account/password`.

Nhập mật khẩu hiện tại và mật khẩu mới. Mật khẩu mới dài 8–128 ký tự. Sau khi đổi, các phiên đăng nhập khác của cùng tài khoản bị đăng xuất; phiên hiện tại vẫn giữ nguyên.
