# `leave_team_match` (`0x44`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Leave your team.

**Who and when:** Any team member.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `token` | string | No | A new access token, to [refresh](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x44 00 00` followed by:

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
  "action": "LEAVE_TEAM_MATCH",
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
  "action": "LEAVE_TEAM_MATCH",
  "success": false,
  "error_code": "TEAM_MATCH_UNAVAILABLE",
  "error_message": "Team Match request rejected",
  "data": null
}
```

## Events

**[`team_match_left`](../events/team_match_left.md)** to you. No `reason` when you leave on purpose.

```json
{
  "data": {}
}
```

**[`team_match_updated`](../events/team_match_updated.md)** to remaining members. If the leader left, the earliest remaining member is the new leader and receives `invite_code`.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "squad",
    "region": "ap-southeast",
    "state": "waiting",
    "members": [
      {
        "member_id": "usr_1002",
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
| `TEAM_MATCH_UNAVAILABLE` | You are not in a team of this game |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

Leaving or disconnecting during a search cancels the search for the whole team.
