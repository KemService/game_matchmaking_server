# `list_custom_matches` (`0x52`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

List public rooms that are waiting for players.

**Who and when:** Any connection that is not in a team.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `page` | integer | No | From 1, default 1, at most 1000000 |
| `page_size` | integer | No | From 1 to 100, default 20 |
| `token` | string | When auth is enabled and the connection is not authenticated | Access token; a new one [refreshes](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x52 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "page": 1,
    "page_size": 20,
    "token": "<access_token>"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "LIST_CUSTOM_MATCHES",
  "success": true,
  "error_code": null,
  "error_message": null,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "page": 1,
    "page_size": 20,
    "total": 1,
    "items": [
      {
        "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
        "mode": "duel",
        "region": "ap-southeast",
        "member_count": 1,
        "capacity": 2
      }
    ]
  }
}
```

Failure:

```json
{
  "request_id": 1,
  "action": "LIST_CUSTOM_MATCHES",
  "success": false,
  "error_code": "CUSTOM_MATCH_DISABLED",
  "error_message": "custom match disabled",
  "data": null
}
```

## Events

None.

## Errors

| `error_code` | Cause |
|---|---|
| `CUSTOM_MATCH_DISABLED` | Game disabled or no Custom Match mode |
| `GAME_NOT_FOUND` | Unknown `game_id` |
| `TEAM_MATCH_BUSY` | You are in a team |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

This is the only command whose response carries `data`. `member_count` includes bots.
