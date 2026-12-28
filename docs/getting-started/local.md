# Run locally

[← Installation and operation](../getting-started.md)

## Requirements

- Docker and Docker Compose v2.
- Go 1.26 or newer, only to build Go services outside Docker.
- Node.js 24, only to build the Admin page outside Docker.
- `make`, if you want the `Makefile` targets.

## Start

1. Create the configuration file:

   ```sh
   cp .env.example .env
   ```

   On Windows PowerShell:

   ```powershell
   Copy-Item .env.example .env
   ```

2. Edit `.env` and set:

   - `POSTGRES_PASSWORD`, letters and digits only because it is placed in a URL
   - `REDIS_PASSWORD`
   - `ADMIN_INIT_PASSWORD`, at least 8 characters
   - To authenticate players, `AUTH_MODE=enabled` with the `USER_SERVICE_*_URL` variables and `USER_SERVICE_SECRET` for your User Service (see the [contract](../user-service.md#configuration)).

   Never commit `.env`.

3. Start the stack and build the images:

   ```sh
   docker compose up -d --build
   ```

   Or with the Makefile:

   ```sh
   make up
   ```

4. Check the containers:

   ```sh
   docker compose ps
   ```

5. Follow a service log:

   ```sh
   docker compose logs -f director
   ```

`AUTH_MODE=disabled` by default, so you can test matchmaking without a User Service. In this mode players are not verified and `user_data` is whatever the client sends: do not expose it to real players.

When upgrading from a Compose file with `admin-api` or `admin-web` containers, run `docker compose up -d --build --remove-orphans` to remove them and move the Admin port to `admin`.

## Addresses

| Service | Default address |
|---|---|
| Admin page | `http://127.0.0.1:8081` |
| Admin account registration | `http://127.0.0.1:8081/register` |
| Game Client WebSocket | `ws://127.0.0.1:8080/ws/matchmaking` |
| Game Logic Server registration API | `https://<internal-proxy>/api/internal/servers/register` |

The first account comes from `ADMIN_INIT_USER` and `ADMIN_INIT_PASSWORD`. See the [Admin page guide](../admin.md).

When a Game Logic Server connects from a development environment, put an internal TLS proxy in front of the Admin API. Use HTTPS for the registered callbacks and configure a matching CA on both sides. See [registration](../game-logic-server/api/matchmaking/register.md).
