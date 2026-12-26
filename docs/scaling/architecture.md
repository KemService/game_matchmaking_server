# Kiến trúc khi mở rộng

[← Mở rộng và triển khai nhiều máy](../scaling.md)

## Sơ đồ nhiều instance

```mermaid
flowchart LR
    client["Game Client"] -->|wss| lb["Load balancer"]
    lb --> f1["frontend 1"]
    lb --> f2["frontend N"]
    f1 & f2 -->|gRPC| om["om-core"]
    d["director<br/>(1 hoạt động, 1 dự phòng)"] -->|gRPC| om
    om -->|gRPC| mmf["mmf"]
    f1 & f2 & d & om & mmf --> redis[("Redis")]
    f1 & f2 & d & mmf --> pg[("PostgreSQL")]
    admin["admin"] --> redis
    admin --> pg
    d & admin & f1 & f2 -->|HTTP| gs["Game Logic Server"]
    client -.->|join_token| gs
```

## Dịch vụ nào nhân bản được

| Dịch vụ | Trạng thái giữ ở đâu | Nhiều instance | Ghi chú |
|---|---|---|---|
| `frontend` | Kết nối WebSocket trong bộ nhớ; ticket và phòng trong Redis | Có, nhân bản ngang | Không cần sticky session |
| `director` | Redis | Chỉ để dự phòng | Khóa Redis cho một instance chạy mỗi chu kỳ |
| `admin` | Phiên đăng nhập, rate limit trong Redis; dữ liệu trong PostgreSQL | Có | Migration dùng advisory lock; tạo tài khoản root chịu được chạy đồng thời |
| `mmf` | Cache cấu hình | Được, cần cân bằng tải gRPC | |
| `om-core` | Redis, kèm cache ticket trong bộ nhớ | Được theo Open Match 2, chưa kiểm thử với dự án này | Xem bên dưới |
| Redis | Trạng thái tạm và ticket | Một primary | Không hỗ trợ Cluster hay Sentinel, xem [giới hạn](operations.md#giới-hạn-hiện-tại) |
| PostgreSQL | Dữ liệu bền vững | Một primary | |

### frontend

Mỗi WebSocket nằm trọn trên một instance trong suốt thời gian kết nối, nên load balancer chỉ cần chia kết nối mới. Kết quả ghép trận đi từ `director` qua Redis Pub/Sub tới đúng instance đang giữ người chơi. Phòng Team Match và Custom Match cũng nằm trong Redis, nên các thành viên có thể ở trên những instance khác nhau.

Bộ đếm rate limit nằm trong Redis, nên `RATE_LIMIT_IP_PER_MIN` và `RATE_LIMIT_USER_PER_MIN` áp dụng chung cho mọi instance.

### director

Mỗi chu kỳ, `director` phải lấy được khóa `mm:director:cycle_lock` mới chạy ghép trận. Instance thứ hai vì vậy chủ yếu đứng chờ và tiếp quản khi instance đầu chết. Thêm `director` không làm ghép trận nhanh hơn, và hiện không có cách chia hàng đợi theo game hay region giữa các instance.

Khóa chu kỳ có TTL bằng 2 × `DIRECTOR_INTERVAL_MS` và không được gia hạn. Nếu một chu kỳ kéo dài hơn mức đó, hai instance có thể chạy cùng lúc. Bước chuyển trạng thái ticket trong Redis ngăn một ticket được cấp phòng hai lần, nhưng đây là dấu hiệu cần xem lại tải.

### mmf và om-core

gRPC dùng kết nối HTTP/2 sống lâu. Load balancer tầng TCP (L4) chia theo kết nối, nên mỗi tiến trình gọi thường dồn hết request vào một backend. Muốn chia đều theo request phải dùng proxy hiểu gRPC (L7).

Bắt đầu với **một** `om-core`. Tài liệu [open-match2](https://github.com/googleforgames/open-match2) mô tả việc chạy nhiều instance chung một Redis, đồng bộ qua Redis Stream và nhất quán cuối cùng (eventual consistency). Tài liệu đó không mô tả điều gì xảy ra khi ticket được tạo ở instance này nhưng được kích hoạt ở instance khác trước khi đồng bộ xong. `frontend` làm hai bước này liên tiếp, nên phải kiểm thử kỹ trước khi chạy nhiều `om-core`.

`mmf` không giữ trạng thái riêng ngoài cache cấu hình. Với một `om-core` và chu kỳ ghép trận chỉ do một `director` chạy, một `mmf` thường là đủ; thêm bản thứ hai chủ yếu để dự phòng.

## Kết nối giữa các máy

`docker-compose.yml` gốc dùng tên service (`redis`, `postgres`, `om-core`, `mmf`). Các tên này chỉ phân giải được trong mạng Docker của một máy. Khi tách máy, đổi sang địa chỉ IP riêng hoặc DNS nội bộ.

| Biến | Đặt trên | Giá trị cần trỏ tới | Cổng mặc định |
|---|---|---|---|
| `REDIS_ADDR` | `frontend`, `admin`, `director`, `mmf` | Redis | 6379 |
| `OM_REDIS_WRITE_HOST`, `OM_REDIS_READ_HOST` (và `_PORT`) | `om-core` | Cùng Redis đó | 6379 |
| `DATABASE_URL` | `frontend`, `admin`, `director`, `mmf` | PostgreSQL | 5432 |
| `OM_CORE_ADDR` | `frontend`, `director` | `om-core` | 50581 |
| `MMF_ADDR` | `director` | `mmf`. Địa chỉ này được gửi cho `om-core`, nên phải phân giải được **từ máy chạy `om-core`** | 50502 |

Ngoài ra:

- `director`, `frontend` (khi cấp phòng Custom Match) và `admin` đều gọi HTTP tới Game Logic Server. Mọi máy chạy ba dịch vụ này phải truy cập được `health_url`, `accept_url` và các URL điều khiển khác.
- Game Logic Server phải gọi được API tự đăng ký của `admin`. Đặt `GAME_SERVER_API_BASE_URL` là địa chỉ mà chúng thấy được.
- `client_host` do Game Logic Server trả về phải truy cập được từ Internet hoặc từ mạng của người chơi, không dùng IP nội bộ của Docker hay cụm.
- Đồng bộ giờ (NTP) trên mọi máy. Thời điểm xếp hàng, hết hạn ticket và hết hạn `join_token` đều so theo đồng hồ của máy đang xử lý.
- Cổng 6379, 5432, 50581, 50502, 9102 và 9103 chỉ mở trong mạng riêng. gRPC tới `om-core` và `mmf` không có TLS hay xác thực.

## Cấu hình phải giống nhau

| Biến | Lý do |
|---|---|
| `REDIS_USERNAME`, `REDIS_PASSWORD`, `REDIS_DB=0`, `DATABASE_URL` | Mọi dịch vụ phải thấy cùng dữ liệu |
| `DEFAULT_REGION` | Client và máy chủ game không gửi `region` phải vào cùng hàng đợi |
| `TICKET_STATE_TTL_SEC` | `frontend` và `director` cùng dùng; `OM_CACHE_TICKET_TTL_MS` phải lớn hơn hoặc bằng giá trị này × 1000 |
| `ACCEPT_TIMEOUT_MS`, `HEALTHCHECK_TIMEOUT_MS`, `SERVER_COOLDOWN_SEC`, `SERVER_OFFLINE_FAILURE_THRESHOLD` | Hành vi cấp phòng không được khác nhau giữa các instance |
| `REGISTRATION_ALLOWED_CONTROL_CIDRS` | `admin`, `frontend` và `director` đều kiểm tra. Service nào không nhận biến này sẽ chấp nhận mọi địa chỉ |
| `AUTH_MODE`, `USER_SERVICE_*`, `WS_*`, `RATE_LIMIT_*` | Người chơi phải được đối xử như nhau dù vào `frontend` nào |

Mọi instance của cùng một cụm nên chạy cùng một phiên bản image.
