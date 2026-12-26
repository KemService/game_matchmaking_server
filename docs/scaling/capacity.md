# Dung lượng và điểm nghẽn

[← Mở rộng và triển khai nhiều máy](../scaling.md)

Dự án chưa công bố số đo hiệu năng. Trang này liệt kê những giới hạn suy ra từ mã nguồn, để bạn biết cần đo gì khi kiểm thử tải.

## Kết nối Redis

Đây thường là giới hạn đụng đầu tiên.

- Mỗi người chơi đang tìm trận giữ **một kết nối Pub/Sub riêng** tới Redis để chờ kết quả.
- Mỗi người chơi trong phòng Team Match hoặc Custom Match giữ thêm một kết nối để theo dõi phòng.
- Kết nối Pub/Sub nằm ngoài connection pool thông thường của client Redis.

Ước lượng: `số kết nối ≈ số người đang tìm trận + số người trong phòng + pool của từng instance + om-core`.

Redis mặc định `maxclients 10000`. Với số người chơi đồng thời gần mức này, hãy tăng `maxclients`, tăng giới hạn file descriptor (`ulimit -n`) của Redis, và kiểm tra giới hạn kết nối nếu dùng Redis dịch vụ quản lý:

```yaml
command: ['sh', '-c', 'exec redis-server --appendonly yes --maxclients 50000 --requirepass "$$REDIS_PASSWORD"']
ulimits:
  nofile: 65536
```

## Vòng lặp ghép trận

Mỗi chu kỳ, `director` đọc **từng ticket đang chờ** từ Redis, một lần khi ghép và một lần khi quét timeout. Sau đó nó gọi `mmf` lần lượt cho từng hàng đợi `(game_id, mode, region)` và cấp phòng tuần tự cho từng trận.

Hệ quả:

- Thời gian một chu kỳ tăng theo số ticket đang chờ, số hàng đợi và số trận phải cấp phòng.
- Độ trễ mạng giữa `director` và Redis được nhân lên theo số ticket. Đặt `director`, `om-core`, `mmf` và Redis **cùng vùng, độ trễ thấp**.
- Game Logic Server phản hồi `accept` chậm làm cả chu kỳ chậm theo.
- Một instance `director` xử lý toàn bộ. Khi nó không theo kịp, cách mở rộng hiện có là cấp máy mạnh hơn và giảm độ trễ, hoặc tách thành nhiều cụm độc lập (mỗi cụm một Redis, PostgreSQL và một địa chỉ riêng cho một nhóm game hay region).

## PostgreSQL

`frontend`, `admin`, `director` và `mmf` đều mở pool tới PostgreSQL. Mặc định mỗi instance tối đa `max(4, số CPU)` kết nối. Chỉnh bằng tham số trong `DATABASE_URL`:

```text
postgres://mm_user:<password>@10.0.0.10:5432/matchmaking?sslmode=require&pool_max_conns=10
```

Tổng `số instance × pool_max_conns` phải nhỏ hơn `max_connections` của PostgreSQL (mặc định 100), chừa lại kết nối cho quản trị và sao lưu. Trong lúc gọi `accept`, `director` giữ một transaction, nên pool quá nhỏ sẽ làm các thao tác khác phải chờ.

## Redis: bộ nhớ và độ bền

- Giữ AOF bật.
- Đặt `maxmemory-policy noeviction`. Redis đang giữ ticket và khóa, nên việc tự xóa khóa sẽ làm sai trạng thái.
- Cảnh báo khi bộ nhớ vượt khoảng 70% giới hạn.
- Không chạy `FLUSHDB` hay `FLUSHALL`.

## frontend

Tài nguyên tiêu thụ tăng theo số WebSocket đang mở: bộ nhớ, file descriptor và một kết nối Redis cho mỗi người đang tìm. Đặt `ulimit -n` đủ lớn trên `frontend` và load balancer. Mỗi instance cũng tự dọn phòng Custom Match bỏ rơi mỗi 15 giây.

## Chỉ số cần theo dõi

Ứng dụng chưa có endpoint metrics. Thu thập từ hạ tầng:

| Cần biết | Cách lấy |
|---|---|
| Số kết nối Redis | `redis-cli info clients` (`connected_clients`), `info stats` (`rejected_connections`) |
| Bộ nhớ và độ trễ Redis | `redis-cli info memory`, `redis-cli --latency` |
| Số ticket đang chờ | `redis-cli zcard mm:tickets:waiting` |
| Số trận đã tạo | Trang Tổng quan Admin, hoặc `redis-cli get mm:stats:matches_created_total` |
| Kết nối PostgreSQL | `SELECT count(*) FROM pg_stat_activity;` |
| Sức khỏe dịch vụ | `GET /readyz` của từng instance |
| Lỗi | Log JSON trên stdout. Theo dõi `matchmaking cycle failed`, `invoke matchmaking functions failed`, `renew matchmaking ticket failed` |

## Kiểm thử tải

Giả lập client mở WebSocket theo [giao thức Game Client](../game-client.md), tăng dần số người đồng thời, và ghi lại: thời gian từ `queued` tới `match_found`, `connected_clients`, CPU của `director`, `om-core`, Redis. Đặt `RATE_LIMIT_IP_PER_MIN=0` (tắt giới hạn) trên môi trường thử nếu mọi client giả lập chung một IP.
