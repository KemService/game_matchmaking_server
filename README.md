# game_matchmaking_server

A Matchmaking Server shared by many games, built on Open Match 2. The repository contains the Go services `frontend`, `admin`, `mmf` and `director`. `admin` serves both the Admin page and the APIs.

Game Clients connect to `frontend` over a WebSocket to find a match. When one is found, the client receives the address of a Game Logic Server and a `join_token`. Administrators manage games, Registration Keys and Game Logic Servers in the Admin page.

Released under the [Apache-2.0](LICENSE) license.

## Requirements

- Docker and Docker Compose v2
- Go 1.26 or newer (only to build outside Docker)
- Node.js 24 (only to build the Admin page outside Docker)
- `make` for the common `Makefile` targets (optional)

## Quick start

1. Create the configuration file from the sample:

   ```sh
   cp .env.example .env
   ```

   On Windows PowerShell: `Copy-Item .env.example .env`.

2. Change the passwords and secrets in `.env`: `POSTGRES_PASSWORD`, `REDIS_PASSWORD` and `ADMIN_INIT_PASSWORD` (at least 8 characters). Never commit `.env`.

3. Start the stack:

   ```sh
   docker compose up -d --build
   ```

4. Check the services:

   ```sh
   curl http://127.0.0.1:8080/healthz
   curl http://127.0.0.1:8081/healthz
   docker compose ps
   ```

5. Open the Admin page at `http://127.0.0.1:8081` and sign in with `ADMIN_INIT_USER` and `ADMIN_INIT_PASSWORD`.

Operating, stopping and building are covered in [Installation and operation](docs/getting-started.md).

## Documentation

For developers integrating a game:

- [Integration guide](docs/integration-guide.md): start here.
- [Game Client guide](docs/game-client.md) and the [`mm.v1` protocol](docs/game-client/protocol/README.md), one page per command and event.
- [Game Logic Server guide](docs/game-logic-server.md), one page per API.
- [Error codes](docs/error-codes.md).
- [User Service contract](docs/user-service.md).

For operators:

- [Installation and operation](docs/getting-started.md)
- [Scaling and multi-host deployment](docs/scaling.md)
- [Admin page guide](docs/admin.md)
- [Configuration](docs/configuration.md)
- [Sample environment variables](.env.example)

## License

Apache-2.0. See [LICENSE](LICENSE).
