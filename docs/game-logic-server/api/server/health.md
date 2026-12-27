# Health

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`GET <health_url>`

| | |
|---|---|
| Direction | Admin API → Game Logic Server |
| Authentication | `Authorization: Bearer <server_secret>` |
| URL | `health_url` |
| Timeout | `HEALTHCHECK_TIMEOUT_MS`, default 1500 ms; response at most 64 KiB |
| Redirects | Not followed |

## When

When an operator presses Ping, and before [stop](stop.md) or [reset](reset.md). Matchmaking does not poll, and allocation does not call it.

## Request

```http
GET /health HTTP/1.1
Host: game.example.com
Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e
Accept: application/json
```

## Response

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"success":true,"error_code":"","error_message":"","data":{"active_matches":12,"player_count":48,"bot_count":16,"max_matches":50,"max_players":200,"max_bots":80,"status":"READY"}}
```

| Field in `data` | Type | Required | Meaning |
|---|---|---|---|
| `active_matches` | integer ≥ 0 | Yes | Running matches |
| `player_count` | integer ≥ 0 | Yes | Humans |
| `bot_count` | integer ≥ 0 | Yes | Bots |
| `max_matches`, `max_players`, `max_bots` | integer ≥ 0 | No | Server-wide limits; omit if unknown |
| `status` | string | Yes | `READY`, `FULL` or `DRAINING` |

The counts are for monitoring. Do not send `latency_ms`; Matchmaking measures it.

## Errors you return

**Wrong or missing secret**

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"UNAUTHORIZED","error_message":"invalid credential","data":null}
```

Any status other than 200, a timeout or a malformed body fails the check. A connection failure or timeout marks the server `unresponsive`.
