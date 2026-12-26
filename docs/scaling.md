# Mở rộng và triển khai nhiều máy

Dùng bộ tài liệu này khi cần phục vụ nhiều người dùng hơn, chạy nhiều instance của một dịch vụ, hoặc đặt các dịch vụ trên nhiều máy. Để chạy trên một máy, xem [Cài đặt và vận hành](getting-started.md).

> Các ví dụ nhiều máy và Kubernetes trong bộ tài liệu này được viết dựa trên mã nguồn hiện tại, chưa được kiểm thử tải hay chạy thử trên hạ tầng nhiều máy. Hãy thử trên môi trường staging trước khi dùng cho production.

## Tài liệu

- [Kiến trúc khi mở rộng](scaling/architecture.md): dịch vụ nào nhân bản được, kết nối giữa các máy, cấu hình phải đồng nhất.
- [Dung lượng và điểm nghẽn](scaling/capacity.md): tài nguyên cần tính và chỉ số cần theo dõi.
- [Docker Compose trên nhiều máy](scaling/multi-host-compose.md): ví dụ đầy đủ kèm Nginx.
- [Kubernetes](scaling/kubernetes.md): manifest mẫu.
- [Vận hành, sự cố và giới hạn](scaling/operations.md): nâng cấp, khôi phục, những gì chưa hỗ trợ, checklist production.

## Lộ trình mở rộng

Mở rộng theo từng bậc, chỉ sang bậc tiếp theo khi số đo cho thấy cần.

| Bậc | Thay đổi | Lý do |
|---|---|---|
| 1 | Một máy, dùng `docker-compose.yml` sẵn có | Đơn giản nhất |
| 2 | Chuyển PostgreSQL và Redis sang máy riêng hoặc dịch vụ quản lý | Tách dữ liệu khỏi tiến trình ứng dụng, sao lưu và cấp tài nguyên riêng |
| 3 | Chạy nhiều `frontend` sau load balancer | `frontend` giữ kết nối WebSocket của người chơi, là phần dễ nhân bản nhất |
| 4 | Chạy thêm một `director` và `admin` dự phòng | Giảm gián đoạn khi một máy chết. Không tăng thông lượng ghép trận |
| 5 | Tăng tài nguyên cho Redis, `director`, `om-core` | Đây là các phần dùng chung, xem [điểm nghẽn](scaling/capacity.md) |
