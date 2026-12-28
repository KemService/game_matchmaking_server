# Operation and deployment

[← Installation and operation](../getting-started.md)

## Stop the stack

Stop and remove containers, keeping PostgreSQL and Redis data:

```sh
docker compose down
```

Or:

```sh
make down
```

Also delete the `postgres_data` and `redis_store` volumes:

```sh
docker compose down -v
```

With `-v` all admin accounts, games, Registration Keys, game servers and audit logs are deleted.

## Health checks

| Service | Endpoint | Healthy result |
|---|---|---|
| `frontend` | `GET http://127.0.0.1:8080/healthz` | `200` with `{"success":true,"error_code":"","error_message":"","data":{"status":"ok"}}` |
| `frontend` | `GET http://127.0.0.1:8080/readyz` | `200` when Redis and configuration are ready, else `503` |
| `admin` | `GET http://127.0.0.1:8081/healthz` | `200` with `{"success":true,"error_code":"","error_message":"","data":{"status":"ok"}}` |
| `admin` | `GET http://127.0.0.1:8081/readyz` | Checks PostgreSQL and Redis |
| `mmf` | `GET /healthz`, `GET /readyz` on internal port `9102` | |
| `director` | `GET /healthz`, `GET /readyz` on internal port `9103` | |

Quick check from the host:

```sh
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/readyz
curl http://127.0.0.1:8081/healthz
docker compose ps
```

Internal ports are not published. `docker compose ps` shows container health checks.

## Upgrade

1. Read the [changelog](../../CHANGELOG.md) for the new version. It says whether the database must be recreated.
2. Back up PostgreSQL:

   ```sh
   docker compose exec postgres sh -c 'pg_dump -U "$POSTGRES_USER" -Fc "$POSTGRES_DB" -f /tmp/matchmaking.dump'
   docker compose cp postgres:/tmp/matchmaking.dump matchmaking.dump
   ```

3. Get the new source and compare `.env.example` with your `.env`:

   ```sh
   git fetch --tags
   git checkout <tag>
   ```

4. Only if the changelog says to recreate the database: `docker compose down -v`. This deletes all PostgreSQL and Redis data, so games, Registration Keys and servers must be set up again.
5. Start the new version:

   ```sh
   docker compose up -d --build --remove-orphans
   ```

With several hosts, see also [Scaling: upgrading](../scaling/operations.md#upgrading).

## Build

Build and check the Go services:

```sh
go build ./...
go vet ./...
```

To run the tests, see [Development](../development.md).

Build the Admin page:

```sh
cd internal/admin/web
npm ci
npm run build
```

`Makefile` targets:

| Target | Effect |
|---|---|
| `make build` | Build Go binaries into `bin/` |
| `make vet` | `go vet ./...` |
| `make lint` | `go vet ./...` |
| `make up` | `docker compose up -d --build` |
| `make down` | `docker compose down` |

## Deployment notes

- `Dockerfile` builds with `golang:1.26-alpine` because `go.mod` requires Go 1.26. Runtime is `gcr.io/distroless/static-debian12:nonroot`.
- Migrations are embedded in the `admin` binary with `go:embed`, and `migrations/` is also copied to `/app/migrations` in the `admin` image and mounted into `/docker-entrypoint-initdb.d` of `postgres`.
- The `admin` image contains the React build and serves it on the same port as the API.
- `OM_CACHE_TICKET_TTL_MS` defaults to `3600000` (1 hour). `frontend` sets a ticket's `expiration_time` to now plus `TICKET_STATE_TTL_SEC` (900 seconds). `om-core` rejects `CreateTicket` beyond `now + OM_CACHE_TICKET_TTL_MS`, so this limit must be at least `TICKET_STATE_TTL_SEC * 1000`.
- `director` sends the MMF address to `om-core` with a `host` like `http://mmf`. `om-core` parses it with `url.Parse("<host>:<port>")`; with plain `mmf`, `mmf` is read as the scheme and `om-core` reports `Failed to connect to MMF`. The `http://` form matches the Open Match 2 API examples and keeps gRPC without TLS.
- `mmf` stops reading the request stream after `num_chunks` chunks. `om-core` does not close its sending side, so waiting for EOF would hang `InvokeMatchmakingFunctions` until timeout.
- In `.env.example`, the comments for the passwords, `USER_SERVICE_SECRET` and `REGISTRATION_ALLOWED_CONTROL_CIDRS` are on the line above: Docker Compose keeps a same-line comment when the value is empty, and `admin` would stop on an invalid CIDR.
- `OM_CORE_IMAGE` is pinned by digest because upstream publishes only the `latest` tag.

## Multiple instances or hosts

See [Scaling and multi-host deployment](../scaling.md).

## Deployment security

- The Admin port binds to `127.0.0.1` by default. For remote access, use a TLS reverse proxy or VPN, and set `ADMIN_COOKIE_SECURE=true` over HTTPS.
- `postgres`, `redis`, `om-core`, `mmf` and `director` publish no host ports.
- Terminate TLS at a reverse proxy or load balancer in front of the `frontend` WebSocket so clients use `wss://`.
- Never commit `.env`, passwords, secrets or Registration Keys.
- An empty `REGISTRATION_ALLOWED_CONTROL_CIDRS` allows any server URL address. Use it only on trusted networks.
- Set `TRUST_PROXY_HEADERS=true` only behind a trusted reverse proxy.
- Redis is shared with `om-core`. Never run `FLUSHDB` or `FLUSHALL` on it.
