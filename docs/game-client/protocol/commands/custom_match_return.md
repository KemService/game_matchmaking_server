# `custom_match_return` (`0x5B`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Tell the server you are back on the room screen after a match.

**Who and when:** A member whose `away` is `true`. It is also allowed while the match is still running.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `custom_match_id` | string | Yes | ID of the room you are in |
| `token` | string | No | A new access token, to refresh |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x5B 00 00` followed by:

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
  "action": "CUSTOM_MATCH_RETURN",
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
  "action": "CUSTOM_MATCH_RETURN",
  "success": false,
  "error_code": "CUSTOM_MATCH_UNAVAILABLE",
  "error_message": "custom match unavailable",
  "data": null
}
```

## Events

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
        "away": true
      }
    ],
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826500000,
    "return_by": 1797825960000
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

If you do not send it before `return_by`, you are removed with `reason: "not_returned"`. The host cannot start while anyone is `away`.
