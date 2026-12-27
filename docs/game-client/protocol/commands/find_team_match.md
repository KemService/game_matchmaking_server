# `find_team_match` (`0x45`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Open a ready check; the team searches once everyone is ready.

**Who and when:** The leader, while the team is `waiting`.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `token` | string | No | A new access token, to [refresh](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x45 00 00` followed by:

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
  "action": "FIND_TEAM_MATCH",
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
  "action": "FIND_TEAM_MATCH",
  "success": false,
  "error_code": "TEAM_MATCH_LEADER_REQUIRED",
  "error_message": "Team Match request rejected",
  "data": null
}
```

## Events

**[`team_match_updated`](../events/team_match_updated.md)** to every member. Each member must now send [`team_match_ready`](team_match_ready.md), the leader included.

```json
{
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "squad",
    "region": "ap-southeast",
    "state": "ready",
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
    "you_index": 0,
    "leader_index": 0,
    "searching": false,
    "in_match": false,
    "ready_id": "tkt_01JFG8W7MNPQRSTVWXYZ012345",
    "ready_deadline": 1797825630000,
    "expires_at": 0,
    "return_by": 0,
    "invite_code": "T003Q9XB"
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `TEAM_MATCH_LEADER_REQUIRED` | You are not the leader |
| `TEAM_MATCH_CONDITIONS_NOT_MET` | Team size does not fit the mode, or a member has not returned |
| `TEAM_MATCH_BUSY` | A ready check or search is already running |
| `TEAM_MATCH_IN_PROGRESS` | The team is in a match |
| `GAME_DISABLED` | Game disabled |
| `INVALID_MODE` | Mode no longer available |
| `TEAM_MATCH_UNAVAILABLE` | You are not in a team of this game |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).
