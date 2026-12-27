# `rotate_custom_match_code` (`0x55`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Replace the invite code; the old one stops working at once.

**Who and when:** The host.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `custom_match_id` | string | Yes | ID of the room you are in |
| `token` | string | When auth is enabled and the connection is not authenticated | Access token; a new one [refreshes](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x55 00 00` followed by:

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
  "action": "ROTATE_CUSTOM_MATCH_CODE",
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
  "action": "ROTATE_CUSTOM_MATCH_CODE",
  "success": false,
  "error_code": "CUSTOM_MATCH_HOST_REQUIRED",
  "error_message": "custom match host required",
  "data": null
}
```

## Events

**[`custom_match_invite`](../events/custom_match_invite.md)** to you.

```json
{
  "data": {
    "custom_match_id": "m_01JFG8W0ABCDEF0123456789AB",
    "invite_code": "C00BX4QP"
  }
}
```

**[`custom_match_updated`](../events/custom_match_updated.md)** to every member.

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
| `CUSTOM_MATCH_HOST_REQUIRED` | You are not the host |
| `CUSTOM_MATCH_UNAVAILABLE` | You are not in that room |
| `CUSTOM_MATCH_BUSY` | Ready check or allocation in progress, or a concurrent change |
| `CUSTOM_MATCH_IN_PROGRESS` | The room is `in_match` |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).
