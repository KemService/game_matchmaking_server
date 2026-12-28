# Architecture and containers

[← Installation and operation](../getting-started.md)

## Architecture

`game_matchmaking_server` finds and forms matches for many games. Games are separated by `game_id`; each has several modes and regions. Every `(game_id, mode, region)` is an independent queue.

```mermaid
flowchart LR
    client["Game Client"]
    browser["Admin browser"]
    usersvc["external user_service"]
    gs["Game Logic Server"]

    subgraph cluster [Docker Compose stack]
        frontend["frontend<br/>WebSocket /ws/matchmaking"]
        admin["admin<br/>Go + React"]
        omcore["om-core<br/>Open Match 2"]
        mmf["mmf"]
        director["director"]
        redis[("redis")]
        postgres[("postgres")]
    end

    client --> frontend
    browser --> admin
    frontend --> usersvc
    frontend --> omcore
    director --> omcore
    omcore --> mmf
    frontend --> redis
    director --> redis
    admin --> redis
    admin --> postgres
    director --> gs
    admin --> gs
    gs -->|"self-registration"| admin
    client -.->|"join with join_token"| gs
```

Main flow:

1. The Game Client opens a WebSocket to `frontend` and sends `find_solo_match`.
2. With `AUTH_MODE=enabled`, `frontend` verifies the player with the User Service.
3. `frontend` creates a ticket on `om-core`.
4. `director` periodically asks `om-core` to call `mmf`, which groups tickets into lobbies.
5. `director` picks an eligible Game Logic Server and asks it to accept the lobby.
6. The Game Logic Server creates a room and maps each player's `join_token` to it.
7. `frontend` sends `match_found` to each client with the server address and `join_token`.
8. The client connects with the game's own protocol and sends `join_token`.

## Containers

`docker compose up -d` runs 7 containers:

| Container | Role | Host port |
|---|---|---|
| `postgres` | PostgreSQL 16: admin accounts, games, Registration Keys, game servers, audit log | None |
| `redis` | Redis 7: Open Match 2 tickets, configuration cache, Admin sessions, rate limits, cooldown, Pub/Sub | None |
| `om-core` | Open Match 2: manages tickets and calls `mmf` | None |
| `admin` | Admin page, `/api/admin/*` and the server API `/api/internal/servers/*`. Runs migrations and creates the first root account | `127.0.0.1:8081` |
| `mmf` | Applies matching rules from each game's mode configuration | None |
| `director` | Runs the matchmaking loop, picks servers, creates `join_token`, sends results | None |
| `frontend` | Client WebSocket at `/ws/matchmaking` | `8080` |

Change the `frontend` port with `FRONTEND_PORT`, the `admin` bind address and host port with `ADMIN_WEB_BIND` and `ADMIN_WEB_PORT`, and the in-container port with `ADMIN_INTERNAL_PORT`.

## Layout

```text
game_matchmaking_server/
├── cmd/
│   ├── admin/             # Admin service entry point
│   ├── director/          # Matchmaking loop and server selection
│   ├── frontend/          # Game Client WebSocket
│   └── mmf/               # Matching rules
├── internal/              # Packages shared by the Go services
│   └── admin/             # Admin API, server API and UI serving
│       └── web/           # React, TypeScript and Vite source
├── migrations/
│   ├── 001_init.sql       # PostgreSQL schema
│   └── embed.go           # Embeds migrations into the admin binary
├── docs/                  # Documentation
├── CHANGELOG.md           # Changes in each version
├── .env.example           # Sample environment variables
├── Dockerfile             # Builds frontend, admin, mmf, director
├── docker-compose.yml
├── Makefile
├── LICENSE                # Apache-2.0
└── README.md
```
