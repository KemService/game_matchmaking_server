# `rotate_team_match_code` (`0x48`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Replace the invite code; the old one stops working at once.

**Who and when:** The leader.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_code` | string | Yes | Game code from the Admin page, lower case (case-sensitive), at most 255 characters |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x48 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_code": "chess"
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "ROTATE_TEAM_MATCH_CODE",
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
  "action": "ROTATE_TEAM_MATCH_CODE",
  "success": false,
  "error_code": "TEAM_MATCH_LEADER_REQUIRED",
  "error_message": "Team Match request rejected",
  "data": null
}
```

## Events

**[`team_match_invite`](../events/team_match_invite.md)** to you. Current members and any search are unaffected.

```json
{
  "data": {
    "invite_code": "T004M2KD"
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `TEAM_MATCH_LEADER_REQUIRED` | You are not the leader |
| `TEAM_MATCH_UNAVAILABLE` | You are not in a team of this game |

`INVALID_REQUEST`, `NOT_AUTHENTICATED`, `RATE_LIMITED` and `INTERNAL_ERROR` are described in [general errors](../../../error-codes.md#websocket-general).
