# Error codes

[← Integration guide](integration-guide.md)

Every error code a Game Client or a Game Logic Server can receive or send. Branch on `error_code`, never on `error_message`. Codes of the Admin page API are not listed here.

- [Where errors appear](#where-errors-appear)
- [WebSocket: general](#websocket-general)
- [WebSocket: Solo Match](#websocket-solo-match)
- [WebSocket: Custom Match](#websocket-custom-match)
- [WebSocket: Team Match](#websocket-team-match)
- [WebSocket close codes and other disconnects](#websocket-close-codes)
- [Matchmaking server API](#matchmaking-server-api)
- [Game Logic Server responses](#game-logic-server-responses)
- [User Service responses](#user-service-responses)

## Where errors appear

| Channel | Shape |
|---|---|
| Rejected `mm.v1` command | [Response frame](game-client/protocol/README.md#response-0x06) with `success: false` |
| Queued ticket ends in failure | [`match_failed`](game-client/protocol/events/match_failed.md) event |
| Custom Match allocation fails | [`custom_match_start_failed`](game-client/protocol/events/custom_match_start_failed.md) event |
| Team Match search fails to start | `start_error` in [`team_match_updated`](game-client/protocol/events/team_match_updated.md) |
| HTTP API | JSON envelope with `success: false` |

`error_message` text depends on the command family:

| Family | `error_message` |
|---|---|
| Solo Match and protocol errors | A short English sentence, for example `game not found` |
| Custom Match | The code in lower case with spaces, for example `custom match full` |
| Team Match (including `cancel_solo_match` while in a team) | Always `Team Match request rejected` |
| `INVALID_TOKEN`, `USER_BANNED`, `ACCOUNT_ARCHIVED` | The public message from your User Service when it sends one, otherwise a default |

## WebSocket: general

These can be returned by any command.

| Code | When | What to do | Connection |
|---|---|---|---|
| `INVALID_FRAME` | Text frame, frame shorter than 3 bytes, unknown opcode, `peer_id` not 0, `PING` with a wrong length | Fix the encoder | Stays open |
| `INVALID_REQUEST` | Bad JSON or envelope, `request_id` missing or 0, `data` missing, unknown or duplicate key, wrong type, value out of range | Fix the request; do not retry unchanged | Stays open |
| `UNSUPPORTED_VERSION` | Handshake did not offer `mm.v1`. Returned as HTTP 400, not as a frame | Send `Sec-WebSocket-Protocol: mm.v1` | Never opened |
| `NOT_AUTHENTICATED` | A command other than `authenticate` before the connection is authenticated | Send [`authenticate`](game-client/protocol/commands/authenticate.md) first | Stays open |
| `ALREADY_AUTHENTICATED` | A second `authenticate` | Ignore | Stays open |
| `INVALID_TOKEN` | The User Service rejected the access token, or the sign-in session has ended | Sign in or refresh with your account system, then reconnect | Closed with `1008` |
| `USER_BANNED` | The User Service reports a banned account | Show the message; do not reconnect | Closed with `1008` |
| `ACCOUNT_ARCHIVED` | The account was deleted or is waiting for deletion | Do not reconnect with this account | Closed with `1008` |
| `GAME_NOT_FOUND` | A command with a `game_code` that no game has. The match is case-sensitive and codes are lower case | Check the game code on the Admin page | Stays open |
| `RATE_LIMITED` | Too many requests from the IP address (`RATE_LIMIT_IP_PER_MIN`, default 60) or from the player (`RATE_LIMIT_USER_PER_MIN`, default 10) | Back off for a minute | Stays open |
| `INTERNAL_ERROR` | User Service, Open Match, Redis or another internal failure | Retry with backoff | Stays open |

## WebSocket: Solo Match

| Code | When | What to do |
|---|---|---|
| `ALREADY_IN_QUEUE` | This connection, or another connection of the same player, already has a ticket (or is in a Custom Match room) for this game | Cancel or finish the current flow first |
| `GAME_NOT_FOUND` | Unknown `game_code` | Check the game code on the Admin page |
| `GAME_DISABLED` | The game is disabled or deleted, at request time or while queued | Tell the player the game is unavailable |
| `INVALID_MODE` | The mode does not exist or is disabled, at request time or while queued | Refresh your mode list |
| `TICKET_NOT_FOUND` | [`cancel_solo_match`](game-client/protocol/commands/cancel_solo_match.md) with no queued ticket, a different `ticket_id`, or after a match was already found | Ignore if you have already received `match_found` |
| `QUEUE_TIMEOUT` | `match_failed`: the ticket waited longer than the mode's `max_wait_sec` | Offer to search again |
| `NO_SERVER_AVAILABLE` | `match_failed`: a match was formed but no Game Logic Server accepted it within `NO_SERVER_REQUEUE_GRACE_SEC` (default 15) | Offer to search again later |

## WebSocket: Custom Match

| Code | When |
|---|---|
| `GAME_NOT_FOUND` | Unknown `game_code` |
| `CUSTOM_MATCH_DISABLED` | The game is disabled or has no Custom Match mode (`list`, `create`, `join`, `start`, `ready`) |
| `INVALID_MODE` | `create_custom_match` with an unknown or disabled mode |
| `ALREADY_WAITING` | You are already in a room or queued, and tried to create or join |
| `CUSTOM_MATCH_UNAVAILABLE` | The room does not exist, is private and joined by ID, you were kicked and join by ID, you are not a member, or the room deadline has passed |
| `CUSTOM_MATCH_FULL` | No team has a free slot |
| `CUSTOM_MATCH_BUSY` | The room is in a ready check or is allocating a server, or a concurrent change collided. Wait for the next `custom_match_updated` and retry |
| `CUSTOM_MATCH_IN_PROGRESS` | The room is `in_match`; only `leave_custom_match` and `custom_match_return` are allowed |
| `CUSTOM_MATCH_HOST_REQUIRED` | A host-only command from a member |
| `INVALID_CUSTOM_MATCH_MEMBER` | `member_id` is not a removable member of the right kind (human for kick, bot for remove), or is yourself |
| `CUSTOM_MATCH_TEAM_UNAVAILABLE` | The requested team does not exist or is full |
| `CUSTOM_MATCH_BOTS_DISABLED` | The mode does not allow bots |
| `CUSTOM_MATCH_START_CONDITIONS_NOT_MET` | Team sizes do not satisfy the mode's start rule, or a member has not returned from the last match |
| `CUSTOM_MATCH_READY_EXPIRED` | `custom_match_ready` with an old or unknown `ready_id` |
| `CUSTOM_MATCH_ALLOCATION_UNAVAILABLE` | The server has no allocator configured (deployment problem) |

Sent in `custom_match_start_failed`:

| Code | Meaning | Room afterwards |
|---|---|---|
| `CUSTOM_MATCH_ALLOCATION_FAILED` | Player verification failed, or no Game Logic Server accepted the match | Back to `waiting`; the host can start again |
| `CUSTOM_MATCH_ALLOCATION_UNKNOWN` | It is unknown whether a Game Logic Server received the match | Closed for everyone; create a new room |

## WebSocket: Team Match

| Code | When |
|---|---|
| `GAME_DISABLED` | The game is disabled (an unknown `game_code` returns `GAME_NOT_FOUND`) |
| `INVALID_MODE` | The Team Match mode, or the Solo Match mode it links to, is unknown or disabled |
| `ALREADY_WAITING` | Create or join while already in a team, a room or a queue |
| `TEAM_MATCH_BUSY` | The team is in a ready check or searching; or you sent a Solo Match or Custom Match command while in a team |
| `TEAM_MATCH_UNAVAILABLE` | Unknown or replaced invite code, expired team, or you are not in a team |
| `TEAM_MATCH_FULL` | The team already has `players_per_team` members |
| `TEAM_MATCH_ALREADY_JOINED` | The same player is already in this team |
| `TEAM_MATCH_IN_PROGRESS` | The team is in a match |
| `TEAM_MATCH_LEADER_REQUIRED` | A leader-only command from a member |
| `INVALID_TEAM_MATCH_MEMBER` | Kick target is not another member of the team |
| `TEAM_MATCH_CONDITIONS_NOT_MET` | Team size does not fit the mode, a member has not returned, or a member could not be prepared for the search |
| `TEAM_MATCH_READY_EXPIRED` | Old, unknown or expired `ready_id` |

`start_error` in `team_match_updated` can hold `TEAM_MATCH_CONDITIONS_NOT_MET`, `ALREADY_IN_QUEUE`, `GAME_DISABLED`, `INVALID_MODE` or `INTERNAL_ERROR`. After a search has started, each member gets `match_failed` with the same codes as Solo Match.

## WebSocket close codes

| Close code | When |
|---|---|
| `1001` | The matchmaking server is stopping. Queued tickets are cancelled. Reconnect with backoff |
| `1008` | Idle timeout, authentication timeout, `INVALID_TOKEN`, `USER_BANNED` or `ACCOUNT_ARCHIVED` |
| `1009` | Frame larger than `WS_MAX_MESSAGE_BYTES` (default 4096) |
| `1011` | The server could not set up the connection |

## Matchmaking server API

Returned to a Game Logic Server by `/api/internal/servers/*`. Body:

```json
{"success":false,"error_code":"INVALID_PAYLOAD","error_message":"health_url is required","data":null,"details":{"field":"health_url"}}
```

`details` is present only when a specific field is at fault.

| HTTP | Code | Endpoints | Meaning and action |
|---|---|---|---|
| 400 | `INVALID_PAYLOAD` | register, match-end | Body or field is invalid. Fix and resend |
| 401 | `REGISTRATION_KEY_MISSING` | register | No `Authorization: Bearer` header |
| 401 | `REGISTRATION_KEY_INVALID` | register | Unknown key. Create a new one on the Admin page |
| 401 | `REGISTRATION_KEY_REVOKED` | register | The key was revoked |
| 401 | `SERVER_SECRET_INVALID` | online, offline, deregister, match-end | Unknown secret, or the server was never verified or was deleted. Register again if it was deleted |
| 403 | `REGISTRATION_KEY_SCOPE_MISMATCH` | register | The key is limited to another region |
| 403 | `MATCH_SERVER_MISMATCH` | match-end | The match belongs to another server |
| 404 | `GAME_NOT_FOUND` | register | The key's game no longer exists |
| 404 | `NOT_FOUND` | any | Wrong path or method |
| 409 | `CONFLICT` | register | `health_url` or `accept_url` is already used by another server |
| 429 | `GAME_NOT_FOUND` | A command with a `game_code` that no game has. The match is case-sensitive and codes are lower case | Check the game code on the Admin page | Stays open |
| `RATE_LIMITED` | register, online, offline, deregister; match-end with a bad secret | Over `REGISTRATION_RATE_LIMIT_IP_PER_MIN` (default 30). Retry after a minute |
| 500 | `INTERNAL_ERROR` | any | Retry with backoff |

## Game Logic Server responses

Codes your server may return to Matchmaking. **The HTTP status and the code must match this table**, otherwise the response counts as invalid.

| HTTP | Code | Effect |
|---|---|---|
| 200 | `""` (empty, `success: true`) | Success |
| 400 | `INVALID_REQUEST` | Failure |
| 401 | `UNAUTHORIZED` | Failure: the Bearer secret did not match |
| 403 | `INVALID_TOKEN`, `USER_BANNED` | Accepted by the parser; treated as a failure |
| 409 | `SERVER_FULL`, `DRAINING` | [`accept`](game-logic-server/api/server/accept.md) only: try the next server, no penalty |
| 500 | `INTERNAL_ERROR` | Failure |
| 503 | `SERVICE_UNAVAILABLE` | Failure |

```json
{"success":false,"error_code":"SERVER_FULL","error_message":"Server is full","data":null}
```

For Accept, any failure other than `SERVER_FULL` and `DRAINING` marks your server `unresponsive`, and it receives no matches until it calls [`online`](game-logic-server/api/matchmaking/online.md) or an operator pings it successfully.

## User Service responses

See the [User Service contract](user-service.md#errors). Codes without a defined player outcome (for example `DATA_CONFLICT`) are logged and shown to players as `INTERNAL_ERROR`.
