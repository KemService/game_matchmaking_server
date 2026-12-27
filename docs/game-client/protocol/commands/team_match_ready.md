# `team_match_ready` (`0x47`)

[← Protocol](../README.md) · [Error codes](../../../error-codes.md)

Answer a ready check.

**Who and when:** Every member while the team is `ready`.

## Fields in `data`

| Field | Type | Required | Description |
|---|---|---|---|
| `game_id` | string | Yes | Game ID from the Admin page, at most 128 characters |
| `ready_id` | string | Yes | From `team_match_updated` |
| `ready` | boolean | Yes | `true` to accept, `false` to decline |
| `token` | string | No | A new access token, to [refresh](../../authentication.md#refreshing-the-token) |

Any other field in `data` is rejected with `INVALID_REQUEST`.

## Request

Frame `0x47 00 00` followed by:

```json
{
  "request_id": 1,
  "data": {
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "ready_id": "tkt_01JFG8W7MNPQRSTVWXYZ012345",
    "ready": true
  }
}
```

## Response

Success (`0x06`):

```json
{
  "request_id": 1,
  "action": "TEAM_MATCH_READY",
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
  "action": "TEAM_MATCH_READY",
  "success": false,
  "error_code": "TEAM_MATCH_READY_EXPIRED",
  "error_message": "Team Match request rejected",
  "data": null
}
```

## Events

**[`team_match_updated`](../events/team_match_updated.md)** to every member. While others have not answered.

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
        "ready": true,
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

**[`queued`](../events/queued.md)** to every member, after the last acceptance. `mode` is the linked Solo Match mode.

```json
{
  "data": {
    "ticket_id": "tkt_01JFG8V2Q3K4M5N6P7R8S9T0VW",
    "game_id": "game_01jfg8v2q3k4m5n6p7r8s9t0vw",
    "mode": "duel",
    "region": "ap-southeast",
    "max_wait_sec": 60,
    "queued_at": 1797825610
  }
}
```

## Errors

| `error_code` | Cause |
|---|---|
| `TEAM_MATCH_READY_EXPIRED` | Old, unknown or expired `ready_id` |
| `TEAM_MATCH_CONDITIONS_NOT_MET` | The search could not start; the last responder gets this error |
| `ALREADY_IN_QUEUE` | A member already has a ticket |
| `TEAM_MATCH_UNAVAILABLE` | You are not in a team of this game |

`INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR` and token errors are described in [general errors](../../../error-codes.md#websocket-general).

## Notes

`ready: false` returns the team to `waiting`. If starting the search fails, every member also sees `start_error` in `team_match_updated`.
