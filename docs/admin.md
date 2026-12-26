# Hướng dẫn trang Admin

Dùng trang Admin để quản lý game, máy chủ và quyền truy cập. Khi chạy Docker Compose trên máy phát triển, mở `http://127.0.0.1:8081`. Khi triển khai, đặt reverse proxy có TLS hoặc VPN phía trước.

## Tài liệu

- [Tài khoản và phân quyền](admin/accounts.md)
- [Game, mode và thuật toán](admin/games-and-modes.md)
- [Máy chủ và Registration Key](admin/servers-and-keys.md)
- [Tổng quan, Ping và audit](admin/monitoring.md)

## Định dạng phản hồi API

Mọi phản hồi JSON của Admin API có đủ `success`, `error_code`, `error_message` và `data`. Phản hồi 204 không có body.

```json
{"success":true,"error_code":"","error_message":"","data":{}}
```

Khi lỗi, `data` là null. `details` chỉ có khi cần thêm thông tin, ví dụ trường sai.

```json
{"success":false,"error_code":"VALIDATION_ERROR","error_message":"<message>","data":null,"details":{"field":"email"}}
```
