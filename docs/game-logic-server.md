# Game Logic Server guide

[← Integration guide](integration-guide.md)

A Game Logic Server hosts matches. It calls Matchmaking to register and report state, and exposes an HTTPS API that Matchmaking and the Admin API call.

## Quick start

1. Get a [Registration Key](admin/servers-and-keys.md) for your game.
2. Implement [verify](game-logic-server/api/server/verify.md), [health](game-logic-server/api/server/health.md), [accept](game-logic-server/api/server/accept.md), [drain](game-logic-server/api/server/drain.md), [resume](game-logic-server/api/server/resume.md) and [config](game-logic-server/api/server/get-config.md) behind HTTPS.
3. Generate and store a `verification_code`, then [register](game-logic-server/api/matchmaking/register.md).
4. Approve the server on the Admin page (unless the key auto-approves) and store the `server_secret` delivered to verify.
5. Accept matches, admit players by `join_token`, and [report each match end](game-logic-server/api/matchmaking/match-end.md).
6. [Test the whole flow](game-logic-server/testing.md).

## Guides

- [Authentication](game-logic-server/authentication.md)
- [Server lifecycle and states](game-logic-server/server-lifecycle.md)
- [Rooms and players](game-logic-server/rooms-and-players.md)
- [Testing your integration](game-logic-server/testing.md)

## API reference

### You call Matchmaking

| API | Purpose |
|---|---|
| [`POST /api/internal/servers/register`](game-logic-server/api/matchmaking/register.md) | First registration |
| [`POST /api/internal/servers/online`](game-logic-server/api/matchmaking/online.md) | Ready for matches |
| [`POST /api/internal/servers/offline`](game-logic-server/api/matchmaking/offline.md) | Temporary shutdown |
| [`POST /api/internal/servers/deregister`](game-logic-server/api/matchmaking/deregister.md) | Remove the registration |
| [`POST /api/internal/servers/match-end`](game-logic-server/api/matchmaking/match-end.md) | A match finished |

### You implement

| API | Required | Purpose |
|---|---|---|
| [`POST /api/internal/matchmaking/verify`](game-logic-server/api/server/verify.md) | Yes | Receive the `server_secret` |
| [`GET health_url`](game-logic-server/api/server/health.md) | Yes | Status and counts |
| [`POST accept_url`](game-logic-server/api/server/accept.md) | Yes | Receive a match |
| [`POST drain_url`](game-logic-server/api/server/drain.md) | Yes | Stop taking matches |
| [`POST resume_url`](game-logic-server/api/server/resume.md) | Yes | Take matches again |
| [`GET config_url`](game-logic-server/api/server/get-config.md) | Yes | Read editable settings |
| [`PATCH config_url`](game-logic-server/api/server/update-config.md) | Yes | Change settings |
| [`POST start_url`](game-logic-server/api/server/start.md) | No | Start game logic |
| [`POST stop_url`](game-logic-server/api/server/stop.md) | No | Stop game logic |
| [`POST reset_url`](game-logic-server/api/server/reset.md) | No | Restart game logic |

## Checklist

- [ ] Every URL is HTTPS and reachable from Matchmaking.
- [ ] `verification_code` and `server_secret` are stored durably and never logged.
- [ ] Incoming requests check the Bearer value in constant time.
- [ ] Every response with a body has `success`, `error_code`, `error_message`, `data`.
- [ ] Accept is idempotent per `match_id` and answers within 3 seconds.
- [ ] After a restart you call `online` instead of registering again.
- [ ] `match-end` is retried until `204`.
