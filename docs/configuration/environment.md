# Environment variables

[← Configuration](../configuration.md)

Create `.env` from [`.env.example`](../../.env.example) and adjust it for your environment.

```powershell
Copy-Item .env.example .env
```

```bash
cp .env.example .env
```

Keep `.env` out of Git. After changing variables, run `docker compose up -d` to apply them to the affected containers.

The defaults below are those of `.env.example` and `docker-compose.yml`.

### Must set before running

These are empty in `.env.example`. Docker Compose refuses to run until they are set.

| Variable | Description |
|---|---|
| `POSTGRES_PASSWORD` | PostgreSQL password. It is placed in `DATABASE_URL`: use letters and digits, or percent-encode other characters |
| `REDIS_PASSWORD` | Redis password. Redis uses `requirepass` because `om-core` always sends a password |
| `ADMIN_INIT_PASSWORD` | First root account password, at least 8 characters |

### General

| Variable | Default | Description |
|---|---|---|
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. JSON logs on stdout |
| `DEFAULT_REGION` | `ap-southeast` | Region used when a Game Client or game server sends no `region` |
| `CONFIG_RESYNC_INTERVAL_SEC` | `30` | Seconds between full reloads of the configuration cache from Redis by `frontend`, `mmf` and `director` |

### PostgreSQL

| Variable | Default | Description |
|---|---|---|
| `POSTGRES_DB` | `matchmaking` | Database name |
| `POSTGRES_USER` | `mm_user` | Database user |
| `POSTGRES_PASSWORD` | none, required | Database password |

`docker-compose.yml` builds `DATABASE_URL` for the Go services from these three, as `postgres://<user>:<password>@postgres:5432/<database>?sslmode=disable`.

### Redis

| Variable | Default | Description |
|---|---|---|
| `REDIS_USERNAME` | `default` | Redis user |
| `REDIS_PASSWORD` | none, required | Redis password |
| `REDIS_DB` | `0` | Must be `0`; Redis is shared with `om-core` |

### Open Match 2

| Variable | Default | Description |
|---|---|---|
| `OM_CORE_IMAGE` | `us-docker.pkg.dev/open-match-public-images/open-match2/om-core@sha256:57003077dae638801826138332f5793364fe13995de78b4475c8951e17e37e54` | `om-core` image, pinned by digest because upstream publishes only the `latest` tag |
| `OM_CACHE_TICKET_TTL_MS` | `3600000` | Longest ticket lifetime `om-core` accepts, in milliseconds |

### frontend

| Variable | Default | Description |
|---|---|---|
| `FRONTEND_PORT` | `8080` | `frontend` port published on the host |
| `AUTH_MODE` | `disabled` | `enabled`: verify players with the [User Service](../user-service.md). `disabled`: no verification, `user_data` comes from the Game Client; for trying things out only |
| `USER_SERVICE_SECRET` | empty | Bearer token for the User Service, required with auth; set on frontend and admin |
| `USER_SERVICE_AUTHENTICATE_URL` | empty | Full URL to authenticate a player (`POST`), required with auth; set on frontend and admin |
| `USER_SERVICE_STATUS_URL` | empty | Full URL to check one player (`POST`), required with auth; set on frontend and admin |
| `USER_SERVICE_BATCH_STATUS_URL` | empty | Full URL to check several players (`POST`), required with auth; set on frontend and admin |
| `USER_SERVICE_DATA_URL` | empty | Full URL to save one player's data (`PUT`), required with auth; set on frontend and admin |
| `USER_SERVICE_BATCH_DATA_URL` | empty | Full URL to save several players' data (`PUT`), required with auth; set on frontend and admin |
| `USER_SERVICE_HEALTHZ_URL` | empty | Full URL to health check (`GET`), required with auth; set on frontend and admin |
| `USER_SERVICE_TIMEOUT_MS` | `2000` | Timeout per User Service request |
| `USER_SERVICE_MAX_RESPONSE_KB` | `2048` | Largest User Service response per player, `user_data` included. Batch calls multiply by the number of players |
| `RATE_LIMIT_IP_PER_MIN` | `60` | Matchmaking requests per minute per IP (`find_solo_match`, team and room commands) |
| `RATE_LIMIT_USER_PER_MIN` | `10` | Matchmaking requests per minute per `user_id` (searches, room commands, team create and join) |
| `TICKET_STATE_TTL_SEC` | `900` | Lifetime of each internal ticket in Redis and Open Match, in seconds. The frontend replaces the internal ticket while the connection is still searching |
| `WS_MAX_MESSAGE_BYTES` | `4096` | Largest WebSocket frame |
| `WS_IDLE_TIMEOUT_SEC` | `30` | Idle timeout of an authenticated WebSocket that is not queued, in a team or room, or holding a match |
| `WS_AUTH_TIMEOUT_SEC` | `10` | Time allowed after connecting to complete `authenticate` |
| `WS_ALLOWED_ORIGINS` | `*` | Comma-separated allowed origins, or `*` |
| `CUSTOM_MATCH_START_TIMEOUT_SEC` | `600` | A room that has not started a match within this time is disbanded. `0` means no limit |
| `TEAM_MATCH_SEARCH_TIMEOUT_SEC` | `600` | A team that has not searched within this time is disbanded. `0` means no limit |
| `MATCH_RETURN_TIMEOUT_SEC` | `60` | After a match, members who have not returned within this time are removed. `0` means no limit |
| `TRUST_PROXY_HEADERS` | `false` | `true`: take the client IP from `X-Forwarded-For`. Only behind a trusted reverse proxy |

### Admin

| Variable | Default | Description |
|---|---|---|
| `ADMIN_WEB_BIND` | `127.0.0.1` | Host bind address for the Admin page and API. Keep on localhost behind a TLS reverse proxy or VPN |
| `ADMIN_WEB_PORT` | `8081` | Host port for the Admin page and API |
| `ADMIN_INTERNAL_PORT` | `8082` | Port the `admin` service listens on in the container |
| `ADMIN_WEB_DIR` | empty when running Go directly | Directory with the React build, e.g. `internal/admin/web/dist`. The Docker image sets `/app/admin-ui` |
| `ADMIN_API_ADVERTISED_URL` | the address the Admin page is opened on | HTTP(S) address Game Logic Servers can reach. The **Registration Keys** tab builds the five copyable URLs from it |
| `ADMIN_INIT_USER` | `admin` | Username of the first root account |
| `ADMIN_INIT_PASSWORD` | none, required | Password of the first root account, at least 8 characters |
| `ADMIN_SESSION_TTL_MIN` | `720` | Admin session lifetime in minutes, extended while in use |
| `ADMIN_COOKIE_SECURE` | `false` | Set `true` when the Admin page is served over HTTPS |
| `ADMIN_LOGIN_MAX_FAILURES` | `5` | Failed sign-ins allowed within `ADMIN_LOGIN_WINDOW_SEC` |
| `ADMIN_LOGIN_WINDOW_SEC` | `900` | Window for counting failed sign-ins, in seconds |

The first root account is created only when no Admin account exists. Changing `ADMIN_INIT_PASSWORD` later does not change the stored password.

`ADMIN_API_ADVERTISED_URL` may be empty on first start; the Admin page then builds URLs from the browser's address. If Game Logic Servers need a different address, set it in `.env` and run `docker compose up -d admin`. When running Go directly, set it in the `admin` process environment before restarting.

### Game Logic Server

| Variable | Default | Description |
|---|---|---|
| `HEALTHCHECK_TIMEOUT_MS` | `1500` | Timeout for health, verify, control and config calls, in milliseconds |
| `ACCEPT_TIMEOUT_MS` | `3000` | Timeout for `POST <accept_url>`, in milliseconds |
| `SERVER_COOLDOWN_SEC` | `20` | Cooldown after a server answers Accept with an error, in seconds. 15–30 recommended |
| `NO_SERVER_REQUEUE_GRACE_SEC` | `15` | Seconds to wait for a server before the client gets `NO_SERVER_AVAILABLE` |
| `REGISTRATION_ALLOWED_CONTROL_CIDRS` | empty | Comma-separated CIDRs allowed for the hosts of the server URLs, e.g. `10.0.0.0/8,172.16.0.0/12`. Empty allows any address; use only on trusted networks |
| `REGISTRATION_RATE_LIMIT_IP_PER_MIN` | `30` | Register, online, offline and deregister requests per minute per IP |

### director

| Variable | Default | Description |
|---|---|---|
| `DIRECTOR_INTERVAL_MS` | `1000` | Matchmaking cycle interval in milliseconds |

## Constraints between variables

- `OM_CACHE_TICKET_TTL_MS` must be at least `TICKET_STATE_TTL_SEC * 1000`. `frontend` sets each ticket's expiry on `om-core` to now plus `TICKET_STATE_TTL_SEC`; `om-core` rejects expiry beyond `OM_CACHE_TICKET_TTL_MS`.
- Mode configuration needs `algorithm` and `algorithm_config`. Prepare new mode configuration before switching versions; old modes are not queued.
- `REDIS_DB` must be `0`.
- With `AUTH_MODE=enabled`, set the six `USER_SERVICE_*_URL` variables and `USER_SERVICE_SECRET`. See the [User Service contract](../user-service.md).
- `ADMIN_INIT_PASSWORD` must have at least 8 characters.
- In `.env.example`, the comments for the passwords, `USER_SERVICE_SECRET` and `REGISTRATION_ALLOWED_CONTROL_CIDRS` are on the line above. With an empty value, Docker Compose would keep a same-line comment as part of the value.
