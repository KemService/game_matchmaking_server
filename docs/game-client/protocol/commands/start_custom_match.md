# `start_custom_match` (`0x59`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Open the ready check.

**Who and when:** The host, while `waiting`.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `custom_match_id` | string | Yes | ID of the room you are in |
| `token` | string | When auth is enabled and the connection is not authenticated | Access token; a new one [refreshes](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x59 00 00` followed by:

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
  "action": "START_CUSTOM_MATCH",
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
  "action": "START_CUSTOM_MATCH",
  "success": false,
  "error_code": "CUSTOM_MATCH_START_CONDITIONS_NOT_MET",
  "error_message": "custom match start conditions not met",
  "data": null
}
```

## Events

**[`custom_match_updated`](../events/custom_match_updated.md)** to every member. Every human, the host included, must now send [`custom_match_ready`](custom_match_ready.md).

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
    "ready_id": "m_01JFG8W7MNPQRSTVWXYZ012345",
    "ready_deadline": 1797825630000,
    "expires_at": 0,
    "return_by": 0
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `CUSTOM_MATCH_START_CONDITIONS_NOT_MET` | Teams do not satisfy the mode's rule, or someone is `away` |
| `CUSTOM_MATCH_HOST_REQUIRED` | You are not the host |
| `CUSTOM_MATCH_UNAVAILABLE` | You are not in that room |
| `CUSTOM_MATCH_UNAVAILABLE` | Not in the room, or its deadline passed |
| `CUSTOM_MATCH_DISABLED` | Game disabled or no Custom Match mode |
| `CUSTOM_MATCH_ALLOCATION_UNAVAILABLE` | Server has no allocator configured |
| `CUSTOM_MATCH_BUSY` | Ready check or allocation in progress, or a concurrent change |
| `CUSTOM_MATCH_IN_PROGRESS` | The room is `in_match` |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

The ready timeout is the mode's `ready_check_timeout_sec` (5 to 60, default 30).
