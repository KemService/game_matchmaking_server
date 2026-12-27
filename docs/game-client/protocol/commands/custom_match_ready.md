# `custom_match_ready` (`0x5A`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Answer the ready check.

**Who and when:** Every human member while the room is `ready`.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `custom_match_id` | string | Yes | ID of the room you are in |
| `ready_id` | string | Yes | From `custom_match_updated` |
| `ready` | boolean | Yes | `true` to accept, `false` to decline |
| `token` | string | No | A new access token, to refresh |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x5A 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "ready_id": "m_01JFG8W7MNPQRSTVWXYZ012345",
    "ready": true
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "CUSTOM_MATCH_READY",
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
  "action": "CUSTOM_MATCH_READY",
  "success": false,
  "error_code": "CUSTOM_MATCH_READY_EXPIRED",
  "error_message": "custom match ready expired",
  "data": null
}
```

## Events

**[`custom_match_updated`](../events/custom_match_updated.md)** to every member. While others have not answered.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "mode": "duel",
    "region": "ap-southeast",
    "public": true,
    "host_id": "usr_1001",
    "state": "ready",
    "members": [
      {
        "member_id": "usr_1001",
        "team": 1,
        "is_bot": false,
        "ready": true,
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
    "ready_id": "m_01JFG8W7MNPQRSTVWXYZ012345",
    "ready_deadline": 1797825630000,
    "expires_at": 0,
    "return_by": 0
  }
}
```

**[`custom_match_updated`](../events/custom_match_updated.md)** to every member, after the last acceptance. A server is being allocated.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "mode": "duel",
    "region": "ap-southeast",
    "public": true,
    "host_id": "usr_1001",
    "state": "starting",
    "members": [
      {
        "member_id": "usr_1001",
        "team": 1,
        "is_bot": false,
        "ready": true,
        "away": false
      },
      {
        "member_id": "usr_1002",
        "team": 2,
        "is_bot": false,
        "ready": true,
        "away": false
      }
    ],
    "ready_id": "m_01JFG8W7MNPQRSTVWXYZ012345",
    "ready_deadline": 1797825680000,
    "expires_at": 0,
    "return_by": 0
  }
}
```

**[`match_found`](../events/match_found.md)** to every human, then. Or `custom_match_start_failed`.

## Errors

| `error_code` | Cause |
|---|---|
| `CUSTOM_MATCH_READY_EXPIRED` | Old or unknown `ready_id`, or the room is not in a ready check |
| `CUSTOM_MATCH_DISABLED` | Game disabled or no Custom Match mode |
| `CUSTOM_MATCH_UNAVAILABLE` | You are not in that room |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

`ready: false` returns the room to `waiting`. An answer that arrives after the deadline succeeds but only resets the room.
