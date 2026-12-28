# Report match end

[← Game Logic Server guide](../../../game-logic-server.md) · [Error codes](../../../error-codes.md)

`POST /api/internal/servers/match-end`

| | |
|---|---|
| Direction | Game Logic Server → Matchmaking (Admin API, default port 8081) |
| Authentication | `Authorization: Bearer <server_secret>` |
| When | Every time a match ends, including cancelled matches |
| Body limit | 40 MiB |

## Why it matters

Custom Match rooms and teams stay "in match" until this call arrives, and it is how player data is saved. Call it for Solo Matches too.

## Request body

| Field | Type | Required | Rules |
|---|---|---|---|
| `match_id` | string | Yes | From [accept](../server/accept.md), at most 128 characters |
| `players` | array | No | Omit when there is nothing to save |
| `players[].user_id` | string | Yes | The `player_id` from Accept, unique in the array, at most 128 characters |
| `players[].user_data` | object | Yes | The **complete** new data; it replaces the old value |

## Example

```sh
curl -i -X POST https://matchmaking-admin.example.com/api/internal/servers/match-end \
  -H "Authorization: Bearer Qw8eR2tY6uI0oP4aS9dF3gH7jK1lZ5xC8vB2nM6qW0e" \
  -H "Content-Type: application/json" \
  -d '{
    "match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "players": [
      {"user_id": "usr_1001", "user_data": {"mmr": 1510, "wins": 12}},
      {"user_id": "usr_1002", "user_data": {"mmr": 1490, "wins": 7}}
    ]
  }'
```

Cancelled match, nothing to save:

```json
{"match_id":"m_01JFG8W0ABCDEF0123456789AB"}
```

## Success

```http
HTTP/1.1 204 No Content
```

## Errors

**Invalid body; the match is not marked as ended, so fix and resend**

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"success":false,"error_code":"INVALID_PAYLOAD","error_message":"players.user_id is missing or invalid","data":null,"details":{"field":"players.user_id"}}
```

**Wrong secret**

```http
HTTP/1.1 401 Unauthorized
Content-Type: application/json

{"success":false,"error_code":"SERVER_SECRET_INVALID","error_message":"invalid server credential","data":null}
```

**Another server holds this match**

```http
HTTP/1.1 403 Forbidden
Content-Type: application/json

{"success":false,"error_code":"MATCH_SERVER_MISMATCH","error_message":"match belongs to another server","data":null}
```

## Retries and saving data

- Retry on network errors, `429` and `5xx` until you get `204`. Repeating a `match_id` returns `204` again.
- `204` means the end of the match was recorded. It does **not** guarantee the data was saved. A failed save is dropped and appears only in the `admin` logs.
- Only the first call for a `match_id` saves data.
- Data is written with the `version` read when the match started. If it changed since then, the new data is rejected.
- Players who were not in the match are ignored. With `AUTH_MODE=disabled` nothing is saved.
- Matchmaking forgets an unreported match after 30 days.
