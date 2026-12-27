# `join_custom_match` (`0x51`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Join a public room by ID, or any room by invite code.

**Who and when:** A connection that is not queued, in a team or in another room.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `custom_match_id` | string | Exactly one of these two | A public room's ID from the list |
| `invite_code` | string | Exactly one of these two | [Room invite code](../../invite-codes.md), starts with `C` |
| `token` | string | When auth is enabled and the connection is not authenticated | Access token; a new one [refreshes](../../authentication.md#refreshing-the-token) |
| `user_data` | object | No | Auth disabled only |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x51 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "invite_code": "C00AK7M2",
    "token": "<access_token>"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "JOIN_CUSTOM_MATCH",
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
  "action": "JOIN_CUSTOM_MATCH",
  "success": false,
  "error_code": "CUSTOM_MATCH_UNAVAILABLE",
  "error_message": "custom match unavailable",
  "data": null
}
```

## Events

**[`custom_match_updated`](../events/custom_match_updated.md)** to every member. The server picks the team with the fewest members.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "mode": "duel",
    "region": "ap-southeast",
    "public": true,
    "host_id": "usr_1001",
    "state": "waiting",
    "members": [
      {
        "member_id": "usr_1001",
        "team": 1,
        "is_bot": false,
        "ready": false,
        "away": false
      },
      {
        "member_id": "usr_1002",
        "team": 2,
        "is_bot": false,
        "ready": false,
        "away": false
      }
    ],
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826200000,
    "return_by": 0
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `CUSTOM_MATCH_UNAVAILABLE` | No such room; joining a private room by ID; or joining by ID after being kicked |
| `CUSTOM_MATCH_FULL` | No free slot |
| `CUSTOM_MATCH_BUSY` | The room is not `waiting` |
| `CUSTOM_MATCH_DISABLED` | Game disabled or no Custom Match mode |
| `ALREADY_WAITING` | Already in a room or queued |
| `INVALID_REQUEST` | Both or neither of `custom_match_id` and `invite_code`, or a malformed code |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).
