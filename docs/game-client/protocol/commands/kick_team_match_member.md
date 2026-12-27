# `kick_team_match_member` (`0x4A`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Remove a member from the team.

**Who and when:** The leader, while the team is not searching or in a match.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `member_id` | string | Yes | Another member's `member_id` |
| `token` | string | No | A new access token, to [refresh](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x4A 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "member_id": "usr_1002"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "KICK_TEAM_MATCH_MEMBER",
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
  "action": "KICK_TEAM_MATCH_MEMBER",
  "success": false,
  "error_code": "TEAM_MATCH_LEADER_REQUIRED",
  "error_message": "Team Match request rejected",
  "data": null
}
```

## Events

**[`team_match_left`](../events/team_match_left.md)** to the kicked member.

```json
{
  "data": {
    "reason": "kicked"
  }
}
```

**[`team_match_updated`](../events/team_match_updated.md)** to remaining members.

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
      }
    ],
    "you_index": 0,
    "leader_index": 0,
    "searching": false,
    "in_match": false,
    "ready_id": "",
    "ready_deadline": 0,
    "expires_at": 1797826200000,
    "return_by": 0,
    "invite_code": "T003Q9XB"
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `TEAM_MATCH_LEADER_REQUIRED` | You are not the leader |
| `INVALID_TEAM_MATCH_MEMBER` | Not a member, or yourself |
| `TEAM_MATCH_BUSY` | The team is searching |
| `TEAM_MATCH_IN_PROGRESS` | The team is in a match |
| `TEAM_MATCH_UNAVAILABLE` | You are not in a team of this game |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

A kicked player can join again with a valid code.
