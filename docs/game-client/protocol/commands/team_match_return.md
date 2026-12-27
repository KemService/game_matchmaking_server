# `team_match_return` (`0x49`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Tell the server you are back on the team screen after a match.

**Who and when:** A member whose `away` is `true`. It is also allowed while the match is still running.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `token` | string | No | A new access token, to [refresh](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x49 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "TEAM_MATCH_RETURN",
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
  "action": "TEAM_MATCH_RETURN",
  "success": false,
  "error_code": "TEAM_MATCH_BUSY",
  "error_message": "Team Match request rejected",
  "data": null
}
```

## Events

**[`team_match_updated`](../events/team_match_updated.md)** to every member. Your `away` is now `false`.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "squad",
    "region": "ap-southeast",
    "state": "waiting",
    "members": [
      {
        "member_id": "usr_1001",
        "ready": false,
        "away": false
      },
      {
        "member_id": "usr_1002",
        "ready": false,
        "away": true
      }
    ],
    "you_index": 0,
    "leader_index": 0,
    "searching": false,
    "in_match": false,
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826200000,
    "return_by": 1797825960000,
    "invite_code": "T003Q9XB"
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `TEAM_MATCH_BUSY` | The team is searching |
| `TEAM_MATCH_UNAVAILABLE` | You are not in a team of this game |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

If you do not send it before `return_by`, you receive `team_match_left` with `reason: "not_returned"`.
