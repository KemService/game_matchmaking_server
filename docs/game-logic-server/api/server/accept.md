# Accept a match

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST <accept_url>`

| | |
|---|---|
| Direction | Matchmaking → Game Logic Server |
| Authentication | `Authorization: Bearer <server_secret>` |
| URL | `accept_url` |
| Timeout | `ACCEPT_TIMEOUT_MS`, default 3000 ms; response at most 64 KiB |
| Redirects | Not followed |

## When

A match has been formed and needs a server. Create the room, remember which room each `join_token` belongs to, and return your public address.

## Request

```http
POST /accept HTTP/1.1
Host: game.example.com
Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e
Content-Type: application/json
Accept: application/json

{
  "match_id": "m_01JFG8W0ABCDEF0123456789AB",
  "mode": "duel",
  "players": [
    {"player_id": "usr_1001", "team": 1, "is_bot": false, "is_room_master": true,
     "join_token": "<join_token 1>", "user_data": {"mmr": 1500}},
    {"bot_id": "bot_1", "team": 2, "is_bot": true, "is_room_master": false,
     "join_token": "<join_token 2>"}
  ]
}
```

## Request fields

| Field | Type | Notes |
|---|---|---|
| `match_id` | string | Use it in [match-end](../matchmaking/match-end.md) |
| `mode` | string | Mode of the match |
| `players[].player_id` | string | Humans only |
| `players[].bot_id` | string | Bots only, starts with `bot_` |
| `players[].team` | integer | From 1 |
| `players[].is_bot` | boolean | |
| `players[].is_room_master` | boolean | Exactly one human is `true`. In a Custom Match it is the host |
| `players[].join_token` | string | What that client will present to you |
| `players[].user_data` | object | Humans only. May be absent for Custom Match with auth disabled |

Count human and bot slots from `players`. See [rooms and players](../../rooms-and-players.md).

## Success response

```http
HTTP/1.1 200 OK
Content-Type: application/json

{"success":true,"error_code":"","error_message":"","data":{"client_host":"play.example.com","client_port":7777,"token_ttl_seconds":60}}
```

| Field in `data` | Type | Required | Rules |
|---|---|---|---|
| `client_host` | string | Yes | Non-blank, at most 255 characters |
| `client_port` | integer | Yes | 1 to 65535 |
| `token_ttl_seconds` | integer | No | Positive. Sets `expires_at` in `match_found`; omit for no expiry |

## Refusing a match

**Full. Create no room and store no token**

```http
HTTP/1.1 409 Conflict
Content-Type: application/json

{"success":false,"error_code":"SERVER_FULL","error_message":"Server is full","data":null}
```

**Not taking new matches**

```http
HTTP/1.1 409 Conflict
Content-Type: application/json

{"success":false,"error_code":"DRAINING","error_message":"Server is draining","data":null}
```

Matchmaking tries the next server and does not penalise yours.

## Other failures

| What happens | Effect on your server |
|---|---|
| Timeout or connection failure | Marked `unresponsive` |
| Another error code, a status that does not [match the code](../../../error-codes.md#game-logic-server-responses), or a body without the four envelope fields | Marked `unresponsive` and put on cooldown (`SERVER_COOLDOWN_SEC`, default 20) |
| `token_ttl_seconds` zero or negative | Same as above |
| `200` with a bad `client_host` or `client_port` | Skipped for this match, no penalty |

For Solo and Team Match, another server is then tried. For a Custom Match, a timeout, connection failure or unreadable answer ends the room with `CUSTOM_MATCH_ALLOCATION_UNKNOWN`, because the server may already hold the match.

## Idempotency

The same `match_id` received again must return the same `client_host`, `client_port` and `token_ttl_seconds`. If you accepted a match but the answer was lost, the players may never arrive: clean up rooms that nobody joins.
