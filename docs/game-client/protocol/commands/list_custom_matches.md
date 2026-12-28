# `list_custom_matches` (`0x52`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

List public rooms that are waiting for players.

**Who and when:** Any connection that is not in a team.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_code` | string | Yes | Game code from the Admin page, lower case (case-sensitive), at most 255 characters |
| `page` | integer | No | From 1, default 1, at most 1000000 |
| `page_size` | integer | No | From 1 to 100, default 20 |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x52 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_code": "chess",
    "page": 1,
    "page_size": 20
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
    "game_code": "chess",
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
| `GAME_NOT_FOUND` | Unknown `game_code` |
| `TEAM_MATCH_BUSY` | You are in a team |

`INVALID_REQUEST`, `NOT_AUTHENTICATED`, `RATE_LIMITED` and `INTERNAL_ERROR` are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

`member_count` includes bots.
