# Vận hành, sự cố và giới hạn

[← Mở rộng và triển khai nhiều máy](../scaling.md)

## Nâng cấp phiên bản

1. Đọc thay đổi trong `migrations/`. Sao lưu PostgreSQL.
2. Cập nhật `admin` trước để migration chạy.
3. Cập nhật `mmf` và `director`.
4. Cập nhật `frontend` lần lượt từng instance.

Khi một `frontend` tắt, nó đóng mọi WebSocket với mã `1012` (service restart) và hủy các ticket đang chờ của instance đó. **Game Client phải tự kết nối lại và tìm trận lại**; hãy xử lý mã này ở client. Rút instance khỏi load balancer trước khi tắt để kết nối mới không đi vào nó. Cho container ít nhất 20 giây để tắt (quá trình tắt chờ tối đa 15 giây); với Compose dùng `docker compose stop -t 30`.

Chạy lẫn phiên bản cũ và mới chưa được bảo đảm tương thích. Nếu bản mới đổi định dạng dữ liệu trong Redis hoặc schema, lên kế hoạch dừng ngắn thay vì rolling update.

## Khi một thành phần gặp sự cố

| Thành phần | Ảnh hưởng | Khôi phục |
|---|---|---|
| Một `frontend` | Người chơi trên instance đó mất kết nối | Client kết nối lại vào instance khác. Phòng Custom Match bỏ rơi được instance còn lại dọn |
| `director` | Không có trận mới | Instance dự phòng tiếp quản sau khi khóa hết hạn. Không có dự phòng thì khởi động lại |
| `om-core` | Không tạo được ticket, không ghép được | Khởi động lại. Giữ `restart: unless-stopped` |
| `mmf` | Không ghép được trận mới | Khởi động lại |
| `admin` | Không quản trị được, máy chủ game không tự đăng ký được. Ghép trận vẫn chạy | Khởi động lại |
| Redis | Toàn bộ tìm trận dừng. `om-core` thoát khi mất Redis | Khôi phục Redis, để các dịch vụ tự khởi động lại, kiểm tra `/readyz` |
| PostgreSQL | Đăng nhập Admin và cấp phòng lỗi (`director` đọc PostgreSQL khi chọn máy chủ) | Khôi phục PostgreSQL |
| Một máy chủ game | `director` thử máy chủ khác; máy lỗi bị cooldown rồi chuyển `offline` | Xem [health](../game-logic-server/health.md) |

## Sao lưu

PostgreSQL là nguồn dữ liệu gốc. Sao lưu định kỳ và diễn tập khôi phục:

```bash
docker compose -f compose.data.yml exec -T postgres pg_dump -U mm_user -Fc matchmaking > matchmaking.dump
```

Redis chỉ chứa trạng thái tạm. Cache cấu hình được dựng lại từ PostgreSQL khi thiếu; ticket, phòng và phiên đăng nhập Admin sẽ mất nếu mất dữ liệu Redis.

Failover Redis hoặc PostgreSQL phải giữ **cùng một địa chỉ** (DNS hoặc IP ảo), vì ứng dụng không tự tìm primary mới.

## Giới hạn hiện tại

Những điểm sau chưa được hỗ trợ trong mã nguồn. Muốn có phải sửa code.

| Giới hạn | Cách xử lý bằng hạ tầng |
|---|---|
| Dịch vụ Go không kết nối Redis qua TLS | Đặt Redis trong mạng riêng; qua mạng không tin cậy thì dùng VPN (ví dụ WireGuard) |
| Không hỗ trợ Redis Sentinel hay Cluster | Một primary, failover sau một địa chỉ cố định |
| gRPC tới `om-core` và `mmf` không TLS, không xác thực | Mạng riêng, firewall, NetworkPolicy |
| `director` không chia tải giữa nhiều instance | Máy mạnh hơn, độ trễ thấp; hoặc tách thành nhiều cụm độc lập |
| Không có endpoint metrics của ứng dụng | Thu thập từ Redis, PostgreSQL, log và `/readyz` |
| Không có triển khai nhiều vùng dùng chung một cụm | Mỗi vùng một cụm độc lập, client chọn địa chỉ theo vùng |

PostgreSQL hỗ trợ TLS qua `sslmode` trong `DATABASE_URL`.

## Checklist trước khi lên production

- [ ] Đã đổi mọi mật khẩu và secret mẫu.
- [ ] Redis, PostgreSQL, `om-core`, `mmf`, `director` không truy cập được từ Internet.
- [ ] Game Client dùng `wss://`.
- [ ] `TRUST_PROXY_HEADERS` đúng với topology, proxy ghi đè `X-Forwarded-For`.
- [ ] `WS_ALLOWED_ORIGINS` không còn `*` nếu client chạy trên trình duyệt.
- [ ] `AUTH_MODE=enabled` nếu không tin dữ liệu do client gửi.
- [ ] `REGISTRATION_ALLOWED_CONTROL_CIDRS` được đặt trên `admin`, `frontend` và `director`.
- [ ] `ADMIN_COOKIE_SECURE=true` khi Admin chạy qua HTTPS.
- [ ] `OM_CORE_IMAGE` được ghim tag hoặc digest.
- [ ] `maxclients`, `ulimit` và `max_connections` đủ cho tải dự kiến.
- [ ] NTP chạy trên mọi máy.
- [ ] Đã diễn tập khôi phục PostgreSQL và tắt thử từng thành phần.
- [ ] Đã kiểm thử tải trên staging.
