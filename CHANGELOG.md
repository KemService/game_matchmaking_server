# Changelog

Versions: `1.0.0-beta`, then `1.0.1-beta`, `1.0.2-beta` and so on. The first stable version is `1.1.0`; there is no stable `1.0.x`. Git tags add a `v` in front.

During the beta, the `mm.v1` protocol, the APIs and the database schema may change in any version. Each entry says whether the database must be recreated.

## 1.0.0-beta (2026-12-29)

First public version, released as source code only. Not for production use.

### Features

- **Solo Match:** players queue alone for a mode and are grouped by MMR or in order of arrival, with an optional ready check and bot fill.
- **Team Match:** players form a team with an invite code, then search together.
- **Custom Match:** private or listed rooms with teams, bots and invite codes.
- **Game Client protocol** (`mm.v1`): WebSocket commands and events, including the lists of games and modes.
- **Game Logic Servers:** registration with a key per game, health checks, drain, start, stop and reset, and moving to another server when one refuses a match.
- **Player authentication:** optional, through an external User Service. The contract matches [Account Service](https://github.com/KemService/account_service) `v1.0.0-beta`.
- **Admin page:** games and modes, Registration Keys, game servers, monitoring, admin accounts and an audit log.

### Known limits

- Only one `director` works at a time; a second one is a standby. See [Current limits](docs/scaling/operations.md#current-limits).
- No TLS to Redis, `om-core` or `mmf`: keep them on a private network.
- With `AUTH_MODE=disabled`, the default, players are not verified. Use it only to try the server out.

### Database

A database created from the source before this version must be recreated, unless its `schema_migrations` table already lists `002_game_code_unique`. That migration is now part of `001_init`.
