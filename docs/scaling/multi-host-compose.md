# Docker Compose trên nhiều máy

[← Mở rộng và triển khai nhiều máy](../scaling.md)

Ví dụ chia cụm thành ba vai trò. Thay địa chỉ IP bằng IP mạng riêng của bạn.

| Máy | Ví dụ IP | Chạy | Cổng nghe trong mạng riêng |
|---|---|---|---|
| Dữ liệu | `10.0.0.10` | PostgreSQL, Redis | 5432, 6379 |
| Lõi ghép trận | `10.0.0.20` | `om-core`, `mmf`, `director`, `admin` | 50581, 8081 |
| Frontend (một hoặc nhiều) | `10.0.0.31`, `10.0.0.32` | `frontend` | 8080 |
| Load balancer | IP công khai | Nginx | 443 |

Mỗi máy dùng file compose riêng, không ghi đè lên `docker-compose.yml` gốc, vì file gốc gắn cứng tên service và `depends_on` của một máy. Đặt các file này ở thư mục gốc của repo để `build.context: .` tìm được `Dockerfile`.

> Cổng Docker publish đi qua iptables và có thể bỏ qua luật của `ufw`. Luôn bind vào IP mạng riêng như ví dụ và chặn thêm bằng firewall của nhà cung cấp.

## File `.env`

Dùng cùng một `.env` (tạo từ [`.env.example`](../../.env.example)) trên mọi máy, rồi thêm:

```bash
# Địa chỉ trong mạng riêng
DATA_HOST=10.0.0.10
CORE_HOST=10.0.0.20
BIND_IP=10.0.0.10   # IP riêng của chính máy này, khác nhau giữa các máy
TRUST_PROXY_HEADERS=true
GAME_SERVER_API_BASE_URL=http://10.0.0.20:8081
```

Mật khẩu được ghép vào `DATABASE_URL`, nên tránh các ký tự đặc biệt của URL (`@ : / ? #`) hoặc mã hóa chúng.

## Máy dữ liệu: `compose.data.yml`

```yaml
name: mm-data
services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_DB: ${POSTGRES_DB:-matchmaking}
      POSTGRES_USER: ${POSTGRES_USER:-mm_user}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
    volumes:
      - postgres_data:/var/lib/postgresql/data
    ports:
      - "${BIND_IP}:5432:5432"
    restart: unless-stopped

  redis:
    image: redis:7-alpine
    environment:
      REDIS_PASSWORD: ${REDIS_PASSWORD}
    command: ['sh', '-c', 'exec redis-server --appendonly yes --maxmemory-policy noeviction --maxclients 50000 --requirepass "$$REDIS_PASSWORD"']
    ulimits:
      nofile: 65536
    volumes:
      - redis_store:/data
    ports:
      - "${BIND_IP}:6379:6379"
    restart: unless-stopped

volumes:
  postgres_data:
  redis_store:
```

Schema được `admin` tạo khi khởi động (`DB_MIGRATE_ON_START=true`), nên không cần mount thư mục `migrations/`.

Nếu dùng PostgreSQL hoặc Redis dịch vụ quản lý, bỏ máy này và trỏ `DATA_HOST` (hoặc từng địa chỉ) tới dịch vụ đó. Redis phải cho kết nối **không TLS**, không chạy chế độ Cluster.

## Máy lõi ghép trận: `compose.core.yml`

```yaml
name: mm-core

x-common-env: &common-env
  LOG_LEVEL: ${LOG_LEVEL:-info}
  REDIS_ADDR: ${DATA_HOST}:6379
  REDIS_USERNAME: ${REDIS_USERNAME:-default}
  REDIS_PASSWORD: ${REDIS_PASSWORD}
  REDIS_DB: "0"
  DATABASE_URL: postgres://${POSTGRES_USER:-mm_user}:${POSTGRES_PASSWORD}@${DATA_HOST}:5432/${POSTGRES_DB:-matchmaking}?sslmode=disable
  DEFAULT_REGION: ${DEFAULT_REGION:-ap-southeast}
  CONFIG_RESYNC_INTERVAL_SEC: ${CONFIG_RESYNC_INTERVAL_SEC:-30}
  TICKET_STATE_TTL_SEC: ${TICKET_STATE_TTL_SEC:-900}
  HEALTHCHECK_TIMEOUT_MS: ${HEALTHCHECK_TIMEOUT_MS:-1500}
  ACCEPT_TIMEOUT_MS: ${ACCEPT_TIMEOUT_MS:-3000}
  REGISTRATION_ALLOWED_CONTROL_CIDRS: ${REGISTRATION_ALLOWED_CONTROL_CIDRS:-}

services:
  om-core:
    image: ${OM_CORE_IMAGE:-us-docker.pkg.dev/open-match-public-images/open-match2/om-core:latest}
    environment:
      OM_GRPC_PORT: "50581"
      OM_REDIS_WRITE_HOST: ${DATA_HOST}
      OM_REDIS_WRITE_PORT: "6379"
      OM_REDIS_WRITE_USER: ${REDIS_USERNAME:-default}
      OM_REDIS_WRITE_PASSWORD: ${REDIS_PASSWORD}
      OM_REDIS_READ_HOST: ${DATA_HOST}
      OM_REDIS_READ_PORT: "6379"
      OM_REDIS_READ_USER: ${REDIS_USERNAME:-default}
      OM_REDIS_READ_PASSWORD: ${REDIS_PASSWORD}
      OM_OTEL_SIDECAR: "false"
      OM_CACHE_TICKET_TTL_MS: ${OM_CACHE_TICKET_TTL_MS:-3600000}
      OM_LOGGING_LEVEL: ${LOG_LEVEL:-info}
    ports:
      - "${BIND_IP}:50581:50581"
    restart: unless-stopped

  mmf:
    build: { context: ., target: mmf }
    environment:
      <<: *common-env
      MMF_GRPC_ADDR: ":50502"
      MMF_HTTP_ADDR: ":9102"
    restart: unless-stopped

  director:
    build: { context: ., target: director }
    environment:
      <<: *common-env
      DIRECTOR_HTTP_ADDR: ":9103"
      OM_CORE_ADDR: om-core:50581
      MMF_ADDR: mmf:50502
      DIRECTOR_INTERVAL_MS: ${DIRECTOR_INTERVAL_MS:-1000}
      SERVER_COOLDOWN_SEC: ${SERVER_COOLDOWN_SEC:-20}
      SERVER_OFFLINE_FAILURE_THRESHOLD: ${SERVER_OFFLINE_FAILURE_THRESHOLD:-3}
      NO_SERVER_REQUEUE_GRACE_SEC: ${NO_SERVER_REQUEUE_GRACE_SEC:-15}
      USER_DATA_URL: ${USER_DATA_URL:-}
    depends_on: [om-core, mmf]
    restart: unless-stopped

  admin:
    build: { context: ., target: admin }
    environment:
      <<: *common-env
      ADMIN_API_HTTP_ADDR: ":8082"
      GAME_SERVER_API_BASE_URL: ${GAME_SERVER_API_BASE_URL:-}
      ADMIN_INIT_USER: ${ADMIN_INIT_USER:-admin}
      ADMIN_INIT_PASSWORD: ${ADMIN_INIT_PASSWORD}
      ADMIN_SESSION_TTL_MIN: ${ADMIN_SESSION_TTL_MIN:-720}
      ADMIN_COOKIE_SECURE: ${ADMIN_COOKIE_SECURE:-false}
      ADMIN_LOGIN_MAX_FAILURES: ${ADMIN_LOGIN_MAX_FAILURES:-5}
      ADMIN_LOGIN_WINDOW_SEC: ${ADMIN_LOGIN_WINDOW_SEC:-900}
      REGISTRATION_RATE_LIMIT_IP_PER_MIN: ${REGISTRATION_RATE_LIMIT_IP_PER_MIN:-30}
      DB_MIGRATE_ON_START: "true"
    ports:
      - "${BIND_IP}:8081:8082"
    healthcheck:
      test: ["CMD", "/app/admin", "-healthcheck"]
      interval: 10s
      timeout: 3s
      retries: 10
    restart: unless-stopped
```

`mmf:50502` hoạt động vì `om-core` và `mmf` ở cùng máy. Nếu đặt `mmf` ở máy khác, publish cổng 50502 và đổi `MMF_ADDR` thành IP của máy đó.

Muốn có `director` dự phòng, chạy riêng service `director` trên một máy thứ hai bằng `docker compose -f compose.core.yml up -d --build --no-deps director`, sau khi đổi `OM_CORE_ADDR` trong file trên máy đó thành `10.0.0.20:50581`. `MMF_ADDR` vẫn phải là địa chỉ mà máy chạy `om-core` phân giải được, giống hệt instance chính.

## Máy frontend: `compose.frontend.yml`

```yaml
name: mm-frontend
services:
  frontend:
    build: { context: ., target: frontend }
    environment:
      LOG_LEVEL: ${LOG_LEVEL:-info}
      REDIS_ADDR: ${DATA_HOST}:6379
      REDIS_USERNAME: ${REDIS_USERNAME:-default}
      REDIS_PASSWORD: ${REDIS_PASSWORD}
      REDIS_DB: "0"
      DATABASE_URL: postgres://${POSTGRES_USER:-mm_user}:${POSTGRES_PASSWORD}@${DATA_HOST}:5432/${POSTGRES_DB:-matchmaking}?sslmode=disable
      DEFAULT_REGION: ${DEFAULT_REGION:-ap-southeast}
      CONFIG_RESYNC_INTERVAL_SEC: ${CONFIG_RESYNC_INTERVAL_SEC:-30}
      FRONTEND_HTTP_ADDR: ":8080"
      OM_CORE_ADDR: ${CORE_HOST}:50581
      HEALTHCHECK_TIMEOUT_MS: ${HEALTHCHECK_TIMEOUT_MS:-1500}
      ACCEPT_TIMEOUT_MS: ${ACCEPT_TIMEOUT_MS:-3000}
      SERVER_COOLDOWN_SEC: ${SERVER_COOLDOWN_SEC:-20}
      SERVER_OFFLINE_FAILURE_THRESHOLD: ${SERVER_OFFLINE_FAILURE_THRESHOLD:-3}
      REGISTRATION_ALLOWED_CONTROL_CIDRS: ${REGISTRATION_ALLOWED_CONTROL_CIDRS:-}
      AUTH_MODE: ${AUTH_MODE:-disabled}
      USER_SERVICE_SECRET: ${USER_SERVICE_SECRET:-}
      USER_SERVICE_URL: ${USER_SERVICE_URL:-}
      USER_DATA_URL: ${USER_DATA_URL:-}
      USER_SERVICE_DATA_TOKEN_TTL_SEC: ${USER_SERVICE_DATA_TOKEN_TTL_SEC:-3600}
      USER_SERVICE_TIMEOUT_MS: ${USER_SERVICE_TIMEOUT_MS:-2000}
      USER_SERVICE_MAX_RESPONSE_KB: ${USER_SERVICE_MAX_RESPONSE_KB:-2048}
      RATE_LIMIT_IP_PER_MIN: ${RATE_LIMIT_IP_PER_MIN:-60}
      RATE_LIMIT_USER_PER_MIN: ${RATE_LIMIT_USER_PER_MIN:-10}
      TICKET_STATE_TTL_SEC: ${TICKET_STATE_TTL_SEC:-900}
      WS_MAX_MESSAGE_BYTES: ${WS_MAX_MESSAGE_BYTES:-4096}
      WS_IDLE_TIMEOUT_SEC: ${WS_IDLE_TIMEOUT_SEC:-30}
      WS_ALLOWED_ORIGINS: ${WS_ALLOWED_ORIGINS:-*}
      TRUST_PROXY_HEADERS: ${TRUST_PROXY_HEADERS:-false}
    ports:
      - "${BIND_IP}:8080:8080"
    ulimits:
      nofile: 65536
    healthcheck:
      test: ["CMD", "/app/frontend", "-healthcheck"]
      interval: 10s
      timeout: 3s
      retries: 10
    restart: unless-stopped
```

Thêm một `frontend` là chạy file này trên một máy mới và thêm IP của nó vào load balancer. Không dùng `docker compose up --scale frontend=N` với file này: các bản sao sẽ tranh cùng một cổng host.

## Load balancer: Nginx

```nginx
upstream mm_frontend {
    least_conn;
    server 10.0.0.31:8080 max_fails=3 fail_timeout=10s;
    server 10.0.0.32:8080 max_fails=3 fail_timeout=10s;
}

server {
    listen 443 ssl;
    server_name match.example.com;

    ssl_certificate     /etc/nginx/certs/fullchain.pem;
    ssl_certificate_key /etc/nginx/certs/privkey.pem;

    location /ws/matchmaking {
        proxy_pass http://mm_frontend;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_read_timeout 120s;
        proxy_send_timeout 120s;
    }
}
```

- Mỗi WebSocket chiếm hai kết nối trên Nginx. Tăng `worker_connections` và `worker_rlimit_nofile` cho đủ.
- `frontend` gửi ping mỗi 20 giây, nên timeout của proxy phải dài hơn 20 giây.
- `X-Forwarded-For` phải được **ghi đè** bằng `$remote_addr`. `frontend` lấy phần tử đầu tiên của header, nên dùng `$proxy_add_x_forwarded_for` cho phép client giả mạo IP để né rate limit.
- Nếu có `TRUST_PROXY_HEADERS=false` sau load balancer, mọi người chơi mang chung IP của load balancer và dùng chung hạn mức `RATE_LIMIT_IP_PER_MIN`.
- Nếu còn CDN hoặc load balancer khác phía trước Nginx, cấu hình `real_ip` để `$remote_addr` là IP thật của client.

## Trang Admin

Giữ `admin` trong mạng riêng và truy cập qua VPN, hoặc đặt sau reverse proxy có TLS và đặt `ADMIN_COOKIE_SECURE=true`. `admin` không đọc `X-Forwarded-For`: sau proxy, giới hạn tự đăng ký (`REGISTRATION_RATE_LIMIT_IP_PER_MIN`) và IP trong audit log là IP của proxy. Cho Game Logic Server gọi thẳng `admin` qua mạng riêng để tránh việc đó.

## Khởi động

Thứ tự: máy dữ liệu, máy lõi, các máy frontend, rồi load balancer.

```bash
docker compose -f compose.data.yml up -d
```

```bash
docker compose -f compose.core.yml up -d --build
```

```bash
docker compose -f compose.frontend.yml up -d --build
```

Kiểm tra từ trong mạng riêng:

```bash
curl http://10.0.0.20:8081/readyz
curl http://10.0.0.31:8080/readyz
```

Để mọi máy chạy đúng cùng một bản, nên build image một lần, đẩy lên registry rồi thay `build:` bằng `image:`.
