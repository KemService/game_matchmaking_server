# `leave_custom_match` (`0x53`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Leave the room.

**Who and when:** Any member.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `custom_match_id` | string | Yes | ID of the room you are in |
| `token` | string | When auth is enabled and the connection is not authenticated | Access token; a new one [refreshes](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x53 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "LEAVE_CUSTOM_MATCH",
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
  "action": "LEAVE_CUSTOM_MATCH",
  "success": false,
  "error_code": "CUSTOM_MATCH_UNAVAILABLE",
  "error_message": "custom match unavailable",
  "data": null
}
```

## Events

**[`custom_match_left`](../events/custom_match_left.md)** to you.

```json
{
  "data": {
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "reason": "left"
  }
}
```

**[`custom_match_updated`](../events/custom_match_updated.md)** to remaining members. If the host left, the earliest remaining human becomes host and receives `custom_match_invite`.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "mode": "duel",
    "region": "ap-southeast",
    "public": true,
    "host_id": "usr_1002",
    "state": "waiting",
    "members": [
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
| `CUSTOM_MATCH_UNAVAILABLE` | You are not in that room |
| `CUSTOM_MATCH_BUSY` | The server is being allocated |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

A room with no humans left is closed. Leaving during a ready check cancels it.
