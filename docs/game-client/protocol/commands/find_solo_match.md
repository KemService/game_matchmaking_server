# `find_solo_match` (`0x40`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Put the player in the matchmaking queue.

**Who and when:** Any connection that is not already queued, in a team or in a Custom Match room.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `mode` | string | Yes | `mode_id` of an enabled Solo Match mode |
| `region` | string | No | Default `DEFAULT_REGION` (`ap-southeast`). Format `^[a-z0-9][a-z0-9-]{0,63}$` |
| `token` | string | First request when auth is enabled | Access token. Later requests reuse the connection's token |
| `user_data` | object | When auth is disabled | Matchmaking data, for example `{"mmr":1200}`. Ignored when auth is enabled |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

With `AUTH_MODE=disabled`, send `"user_data": {"mmr": 1200}` instead of `token`.

Frame `0x40 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "region": "ap-southeast",
    "token": "<access_token>"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "FIND_SOLO_MATCH",
  "success": true,
  "error_code": null,
  "error_message": null,
  "data": null
}
```

Failure:

```json
{
  "request_id": 1,
  "action": "FIND_SOLO_MATCH",
  "success": false,
  "error_code": "ALREADY_IN_QUEUE",
  "error_message": "connection already has an active ticket",
  "data": null
}
```

## Events

**[`queued`](../events/queued.md)** to you. Arrives before the response.

```json
{
  "data": {
    "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "region": "ap-southeast",
    "max_wait_sec": 60,
    "queued_at": 1797825600
  }
}
```

**[`match_found`](../events/match_found.md)** to you, later. The search succeeded.

**[`match_failed`](../events/match_failed.md)** to you, later. The queued search ended with an error.

## Errors

| `error_code` | Cause |
|---|---|
| `ALREADY_IN_QUEUE` | This connection or this player already has a ticket or a room for the game |
| `GAME_NOT_FOUND` | Unknown `game_id` |
| `GAME_DISABLED` | The game is disabled |
| `INVALID_MODE` | Unknown or disabled mode |
| `TEAM_MATCH_BUSY` | You are in a team |
| `INVALID_REQUEST` | Missing `game_id` or `mode`, bad `region`, missing `token` (auth enabled, first request) or `user_data` (auth disabled) |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).
