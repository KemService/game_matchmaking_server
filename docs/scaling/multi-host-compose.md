# Docker Compose on several hosts

[← Scaling and multi-host deployment](../scaling.md)

This example splits the stack into three roles. Replace the IP addresses with your private ones.

| Host | Example IP | Runs | Private ports |
|---|---|---|---|
| Data | `10.0.0.10` | PostgreSQL, Redis | 5432, 6379 |
| Matchmaking core | `10.0.0.20` | `om-core`, `mmf`, `director`, `admin` | 50581, 8081 |
| Frontend (one or more) | `10.0.0.31`, `10.0.0.32` | `frontend` | 8080 |
| Load balancer | Public IP | Nginx | 443 |

Each host uses its own compose file rather than overriding the stock `docker-compose.yml`, which hard-codes single-host service names and `depends_on`. Put these files in the repository root so `build.context: .` finds the `Dockerfile`.

> Ports published by Docker go through iptables and can bypass `ufw` rules. Always bind to the private IP as shown and add your provider's firewall.

## The `.env` file

Use the same `.env` (created from [`.env.example`](../../.env.example)) on every host, then add:

```bash
# Private network addresses
DATA_HOST=10.0.0.10
CORE_HOST=10.0.0.20
BIND_IP=10.0.0.10   # this host's own private IP, differs per host
TRUST_PROXY_HEADERS=true
ADMIN_API_ADVERTISED_URL=http://10.0.0.20:8081
```

Passwords are placed in `DATABASE_URL`, so avoid URL special characters (`@ : / ? #`) or encode them.

## Data host: `compose.data.yml`

```yaml
name: mm-data
services:
  postgres:
    image: postgres:16.16-alpine
    environment:
      POSTGRES_DB: ${POSTGRES_DB:-matchmaking}
      POSTGRES_USER: ${POSTGRES_USER:-mm_user}
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD in .env}
    volumes:
      - postgres_data:/var/lib/postgresql/data
    ports:
      - "${BIND_IP}:5432:5432"
    restart: unless-stopped

  redis:
    image: redis:7.4.12-alpine
    environment:
      REDIS_PASSWORD: ${REDIS_PASSWORD:?set REDIS_PASSWORD in .env}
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

`admin` creates the schema on start (`DB_MIGRATE_ON_START=true`), so `migrations/` need not be mounted.

With managed PostgreSQL or Redis, drop this host and point `DATA_HOST` (or each address) at the service. Redis must accept **non-TLS** connections and not run in Cluster mode.

## Matchmaking core host: `compose.core.yml`

```yaml
name: mm-core

x-common-env: &common-env
  LOG_LEVEL: ${LOG_LEVEL:-info}
  REDIS_ADDR: ${DATA_HOST}:6379
  REDIS_USERNAME: ${REDIS_USERNAME:-default}
  REDIS_PASSWORD: ${REDIS_PASSWORD:?set REDIS_PASSWORD in .env}
  REDIS_DB: "0"
  DATABASE_URL: postgres://${POSTGRES_USER:-mm_user}:${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD in .env}@${DATA_HOST}:5432/${POSTGRES_DB:-matchmaking}?sslmode=disable
  DEFAULT_REGION: ${DEFAULT_REGION:-ap-southeast}
  CONFIG_RESYNC_INTERVAL_SEC: ${CONFIG_RESYNC_INTERVAL_SEC:-30}
  TICKET_STATE_TTL_SEC: ${TICKET_STATE_TTL_SEC:-900}
  HEALTHCHECK_TIMEOUT_MS: ${HEALTHCHECK_TIMEOUT_MS:-1500}
  ACCEPT_TIMEOUT_MS: ${ACCEPT_TIMEOUT_MS:-3000}
  REGISTRATION_ALLOWED_CONTROL_CIDRS: ${REGISTRATION_ALLOWED_CONTROL_CIDRS:-}

services:
  om-core:
    image: ${OM_CORE_IMAGE:-us-docker.pkg.dev/open-match-public-images/open-match2/om-core@sha256:57003077dae638801826138332f5793364fe13995de78b4475c8951e17e37e54}
    environment:
      OM_GRPC_PORT: "50581"
      OM_REDIS_WRITE_HOST: ${DATA_HOST}
      OM_REDIS_WRITE_PORT: "6379"
      OM_REDIS_WRITE_USER: ${REDIS_USERNAME:-default}
      OM_REDIS_WRITE_PASSWORD: ${REDIS_PASSWORD:?set REDIS_PASSWORD in .env}
      OM_REDIS_READ_HOST: ${DATA_HOST}
      OM_REDIS_READ_PORT: "6379"
      OM_REDIS_READ_USER: ${REDIS_USERNAME:-default}
      OM_REDIS_READ_PASSWORD: ${REDIS_PASSWORD:?set REDIS_PASSWORD in .env}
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
      NO_SERVER_REQUEUE_GRACE_SEC: ${NO_SERVER_REQUEUE_GRACE_SEC:-15}
    depends_on: [om-core, mmf]
    restart: unless-stopped

  admin:
    build: { context: ., target: admin }
    environment:
      <<: *common-env
      ADMIN_API_HTTP_ADDR: ":8082"
      AUTH_MODE: ${AUTH_MODE:-disabled}
      USER_SERVICE_SECRET: ${USER_SERVICE_SECRET:-}
      USER_SERVICE_AUTHENTICATE_URL: ${USER_SERVICE_AUTHENTICATE_URL:-}
      USER_SERVICE_STATUS_URL: ${USER_SERVICE_STATUS_URL:-}
      USER_SERVICE_BATCH_STATUS_URL: ${USER_SERVICE_BATCH_STATUS_URL:-}
      USER_SERVICE_DATA_URL: ${USER_SERVICE_DATA_URL:-}
      USER_SERVICE_BATCH_DATA_URL: ${USER_SERVICE_BATCH_DATA_URL:-}
      USER_SERVICE_HEALTHZ_URL: ${USER_SERVICE_HEALTHZ_URL:-}
      USER_SERVICE_TIMEOUT_MS: ${USER_SERVICE_TIMEOUT_MS:-2000}
      USER_SERVICE_MAX_RESPONSE_KB: ${USER_SERVICE_MAX_RESPONSE_KB:-2048}
      ADMIN_API_ADVERTISED_URL: ${ADMIN_API_ADVERTISED_URL:-}
      ADMIN_INIT_USER: ${ADMIN_INIT_USER:-admin}
      ADMIN_INIT_PASSWORD: ${ADMIN_INIT_PASSWORD:?set ADMIN_INIT_PASSWORD in .env}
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

`mmf:50502` works because `om-core` and `mmf` share a host. If `mmf` moves elsewhere, publish port 50502 and set `MMF_ADDR` to that host's IP.

For a standby `director`, run only that service on a second host with `docker compose -f compose.core.yml up -d --build --no-deps director`, after changing `OM_CORE_ADDR` in that host's file to `10.0.0.20:50581`. `MMF_ADDR` must still be an address the `om-core` host resolves, the same as on the primary.

## Frontend hosts: `compose.frontend.yml`

```yaml
name: mm-frontend
services:
  frontend:
    build: { context: ., target: frontend }
    environment:
      LOG_LEVEL: ${LOG_LEVEL:-info}
      REDIS_ADDR: ${DATA_HOST}:6379
      REDIS_USERNAME: ${REDIS_USERNAME:-default}
      REDIS_PASSWORD: ${REDIS_PASSWORD:?set REDIS_PASSWORD in .env}
      REDIS_DB: "0"
      DATABASE_URL: postgres://${POSTGRES_USER:-mm_user}:${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD in .env}@${DATA_HOST}:5432/${POSTGRES_DB:-matchmaking}?sslmode=disable
      DEFAULT_REGION: ${DEFAULT_REGION:-ap-southeast}
      CONFIG_RESYNC_INTERVAL_SEC: ${CONFIG_RESYNC_INTERVAL_SEC:-30}
      FRONTEND_HTTP_ADDR: ":8080"
      OM_CORE_ADDR: ${CORE_HOST}:50581
      HEALTHCHECK_TIMEOUT_MS: ${HEALTHCHECK_TIMEOUT_MS:-1500}
      ACCEPT_TIMEOUT_MS: ${ACCEPT_TIMEOUT_MS:-3000}
      SERVER_COOLDOWN_SEC: ${SERVER_COOLDOWN_SEC:-20}
      REGISTRATION_ALLOWED_CONTROL_CIDRS: ${REGISTRATION_ALLOWED_CONTROL_CIDRS:-}
      AUTH_MODE: ${AUTH_MODE:-disabled}
      USER_SERVICE_SECRET: ${USER_SERVICE_SECRET:-}
      USER_SERVICE_AUTHENTICATE_URL: ${USER_SERVICE_AUTHENTICATE_URL:-}
      USER_SERVICE_STATUS_URL: ${USER_SERVICE_STATUS_URL:-}
      USER_SERVICE_BATCH_STATUS_URL: ${USER_SERVICE_BATCH_STATUS_URL:-}
      USER_SERVICE_DATA_URL: ${USER_SERVICE_DATA_URL:-}
      USER_SERVICE_BATCH_DATA_URL: ${USER_SERVICE_BATCH_DATA_URL:-}
      USER_SERVICE_HEALTHZ_URL: ${USER_SERVICE_HEALTHZ_URL:-}
      USER_SERVICE_TIMEOUT_MS: ${USER_SERVICE_TIMEOUT_MS:-2000}
      USER_SERVICE_MAX_RESPONSE_KB: ${USER_SERVICE_MAX_RESPONSE_KB:-2048}
      RATE_LIMIT_IP_PER_MIN: ${RATE_LIMIT_IP_PER_MIN:-60}
      RATE_LIMIT_USER_PER_MIN: ${RATE_LIMIT_USER_PER_MIN:-10}
      TICKET_STATE_TTL_SEC: ${TICKET_STATE_TTL_SEC:-900}
      WS_MAX_MESSAGE_BYTES: ${WS_MAX_MESSAGE_BYTES:-4096}
      WS_IDLE_TIMEOUT_SEC: ${WS_IDLE_TIMEOUT_SEC:-30}
      WS_AUTH_TIMEOUT_SEC: ${WS_AUTH_TIMEOUT_SEC:-10}
      WS_ALLOWED_ORIGINS: ${WS_ALLOWED_ORIGINS:-*}
      CUSTOM_MATCH_START_TIMEOUT_SEC: ${CUSTOM_MATCH_START_TIMEOUT_SEC:-600}
      TEAM_MATCH_SEARCH_TIMEOUT_SEC: ${TEAM_MATCH_SEARCH_TIMEOUT_SEC:-600}
      MATCH_RETURN_TIMEOUT_SEC: ${MATCH_RETURN_TIMEOUT_SEC:-60}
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

To add a `frontend`, run this file on a new host and add its IP to the load balancer. Do not use `docker compose up --scale frontend=N` with it: the replicas would compete for one host port.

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

- Each WebSocket uses two Nginx connections. Raise `worker_connections` and `worker_rlimit_nofile` accordingly.
- `frontend` pings every 15 seconds, so proxy timeouts must be longer.
- `X-Forwarded-For` must be **overwritten** with `$remote_addr`. `frontend` uses the first entry, so `$proxy_add_x_forwarded_for` would let clients spoof their IP and evade rate limits.
- With `TRUST_PROXY_HEADERS=false` behind a load balancer, all players share its IP and one `RATE_LIMIT_IP_PER_MIN` quota.
- With a CDN or another load balancer in front of Nginx, configure `real_ip` so `$remote_addr` is the real client IP.

## Admin page

Keep `admin` on the private network and use a VPN, or put it behind a TLS reverse proxy with `ADMIN_COOKIE_SECURE=true`. `admin` does not read `X-Forwarded-For`: behind a proxy, the registration limit (`REGISTRATION_RATE_LIMIT_IP_PER_MIN`) and audit log IPs are the proxy's. Let Game Logic Servers call `admin` directly over the private network to avoid that.

## Start

Order: data host, core host, frontend hosts, then the load balancer.

```bash
docker compose -f compose.data.yml up -d
```

```bash
docker compose -f compose.core.yml up -d --build
```

```bash
docker compose -f compose.frontend.yml up -d --build
```

Check from the private network:

```bash
curl http://10.0.0.20:8081/readyz
curl http://10.0.0.31:8080/readyz
```

To keep every host on the same build, build images once, push them to a registry and replace `build:` with `image:`.
