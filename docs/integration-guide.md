# Integration guide

This guide is the starting point for Game Client and Game Logic Server developers. It explains how the pieces fit together; the reference pages give every command, event and API with examples.

| You are building | Start here | Then keep open |
|---|---|---|
| A Game Client | [Game Client guide](game-client.md) | [`mm.v1` protocol](game-client/protocol/README.md) |
| A Game Logic Server | [Game Logic Server guide](game-logic-server.md) | [API reference](game-logic-server.md#api-reference) |
| Both | This page | [Error codes](error-codes.md) |

## Components

```mermaid
flowchart LR
    C[Game Client] -- "WebSocket mm.v1" --> M[Matchmaking server]
    C -- "your game protocol + join_token" --> S[Game Logic Server]
    M -- "HTTPS: verify, accept, health, control" --> S
    S -- "HTTPS: register, online, offline, match-end" --> M
    M -- "HTTP: authenticate, user_data" --> U[User Service]
```

| Component | Role |
|---|---|
| Matchmaking server | `frontend` serves the client WebSocket (default port 8080). `admin` serves the Admin page and the server API (default port 8081). Open Match, `director` and `mmf` form the matches |
| Game Client | Your game. Asks for a match, then connects to the Game Logic Server |
| Game Logic Server | Your server. Hosts matches |
| User Service | Your account system. Optional; used only with `AUTH_MODE=enabled` |

## Before you write code

An operator prepares these on the Admin page:

1. A **game**, whose `game_code` your client sends. See [games and modes](admin/games-and-modes.md).
2. One or more **modes** (`mode_id`) for Solo Match, Team Match or Custom Match.
3. A **Registration Key** (`mm_reg_...`) for your Game Logic Server. See [servers and keys](admin/servers-and-keys.md).
4. If `AUTH_MODE=enabled`, the game's `game_code` and a running [User Service](user-service.md).

## End-to-end flow

```mermaid
sequenceDiagram
    participant S as Game Logic Server
    participant M as Matchmaking
    participant C as Game Client
    S->>M: POST /api/internal/servers/register
    M->>S: POST /api/internal/matchmaking/verify (server_secret)
    S-->>M: 204
    C->>M: WebSocket connect, FIND_SOLO_MATCH
    M-->>C: queued
    M->>S: POST accept_url (match_id, players, join tokens)
    S-->>M: 200 client_host, client_port
    M-->>C: match_found (server address, join_token)
    C->>S: connect and send join_token
    S->>M: POST /api/internal/servers/match-end
```

1. The Game Logic Server [registers](game-logic-server/api/matchmaking/register.md) once and answers the [verification call](game-logic-server/api/server/verify.md). It is then online and eligible.
2. The client connects and asks for a match ([Solo](game-client/solo-match.md), [Team](game-client/team-match.md) or [Custom](game-client/custom-match.md)).
3. When a match is formed, Matchmaking calls [Accept](game-logic-server/api/server/accept.md) with the roster and one `join_token` per player.
4. The Game Logic Server creates the room and returns its public address.
5. Each client receives [`match_found`](game-client/protocol/events/match_found.md), connects to that address and presents its token. See [joining a game](game-client/joining-a-game.md).
6. When the match ends, the Game Logic Server calls [match-end](game-logic-server/api/matchmaking/match-end.md). This reopens teams and rooms and saves player data.

## Conventions

**JSON.** Field names use `snake_case`. Text is UTF-8.

**HTTP envelope.** Every HTTP response with a body, in both directions, has four fields:

```json
{"success":true,"error_code":"","error_message":"","data":{}}
```

On success `error_code` is an empty string. On failure `success` is `false` and `data` is `null`.

**WebSocket envelope.** Commands are `{"request_id":1,"data":{...}}`, events are `{"data":{...}}`. See the [protocol](game-client/protocol/README.md).

**Time.** Units differ by field. Check before you compare:

| Field | Unit |
|---|---|
| `queued_at`, `expires_at` in `match_found` | Unix **seconds** |
| `ready_deadline`, `expires_at`, `return_by` in room and team updates | Unix **milliseconds**, `0` means none |

**Identifiers.** Treat all of them as opaque strings.

| ID | Example |
|---|---|
| `game_code` (Game Client) | `chess` (unique, any letter case) |
| `game_id` (Game Logic Server, Admin) | `game_01jfg8v2q3k4m5n6p7r8s9t0vw` |
| `user_id` with auth disabled | `anon_01jfg8v2q3k4m5n6p7r8s9t0vw` (new for each connection) |
| `ticket_id` | `tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW` |
| `match_id`, `custom_match_id` | `m_01JFG8W0ABCDEF0123456789AB` |
| `server_id` | `srv_01jfg8x1a2b3c4d5e6f7g8h9jk` |
| `region` | `ap-southeast` (`^[a-z0-9][a-z0-9-]{0,63}$`) |

## Secrets and tokens

| Secret | Created by | Used for | Lifetime |
|---|---|---|---|
| Registration Key | Operator | `register` | Until revoked |
| `verification_code` | Game Logic Server | Authenticates the verify call | One registration |
| `server_secret` | Matchmaking | All later calls in both directions | Until deregistered |
| `join_token` | Matchmaking | A client entering one match | `token_ttl_seconds` from Accept |
| Access token | Your account system | Identifies a player | Defined by your account system |

Never log any of them, and use TLS (`wss://`, `https://`) in production.

## Authentication mode

| | `AUTH_MODE=enabled` | `AUTH_MODE=disabled` |
|---|---|---|
| Player identity | From the User Service | Generated per connection |
| Client sends | `access_token`, once, in `authenticate` | An empty `authenticate`, then `user_data` |
| `user_data` in Accept | Read from the User Service | Sent by the client, **unverified** |
| Saved at match end | Yes | No |

Use `disabled` only for development or games where untrusted player data is acceptable.
