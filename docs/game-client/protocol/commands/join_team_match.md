# `join_team_match` (`0x43`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Join a team with its invite code.

**Who and when:** A connection that is not queued, in a team or in a room.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `invite_code` | string | Yes | [Team invite code](../../invite-codes.md), starts with `T`; case-insensitive |
| `token` | string | When auth is enabled and the connection is not authenticated | Access token |
| `user_data` | object | No | Auth disabled only |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x43 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "invite_code": "T003Q9XB",
    "token": "<access_token>"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "JOIN_TEAM_MATCH",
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
  "action": "JOIN_TEAM_MATCH",
  "success": false,
  "error_code": "TEAM_MATCH_UNAVAILABLE",
  "error_message": "Team Match request rejected",
  "data": null
}
```

## Events

**[`team_match_updated`](../events/team_match_updated.md)** to every member. Shown as the new member receives it: `you_index` is 1 and there is no `invite_code`.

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
        "away": false
      }
    ],
    "you_index": 1,
    "leader_index": 0,
    "searching": false,
    "in_match": false,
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
| `TEAM_MATCH_UNAVAILABLE` | Unknown, replaced or expired code |
| `TEAM_MATCH_FULL` | No free slot |
| `TEAM_MATCH_BUSY` | The team is in a ready check or searching |
| `TEAM_MATCH_IN_PROGRESS` | The team is in a match |
| `TEAM_MATCH_ALREADY_JOINED` | This player is already in the team |
| `ALREADY_WAITING` | You are already in a team, a room or a queue |
| `GAME_DISABLED` | Game unknown or disabled |
| `INVALID_MODE` | The team's mode is no longer available |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).
